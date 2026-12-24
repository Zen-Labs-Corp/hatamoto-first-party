package main

import (
	"hatamoto.dev/sdk"
	"net/url"
	"testing"
	"time"
)

const signDef = `{"version":1,"steps":[{"title":"One","fields":[
 {"type":"email","key":"mail","label":"Email"},
 {"type":"text","key":"city","label":"City","required":true},
 {"type":"consent","key":"agree","label":"I agree","text":"privacy","text_version":1},
 {"type":"consent","key":"news_ok","label":"News","text":"news","text_version":1}]}]}`

func TestPGSubmitOnce(t *testing.T) {
	e := openPG(t)
	e.settings = `{"notify_email":"desk@example.com"}`
	seed(t, e, `INSERT INTO pti_forms (slug, title, status, site_start, retention_months, current_version) VALUES ('new-visit', 'Intake form', 'live', true, 12, 1)`)
	seed(t, e, `INSERT INTO pti_form_versions (form, version, definition, published_at) SELECT id, 1, $1::jsonb, now() FROM pti_forms`, signDef)

	// The first step creates the response and saves its answers.
	res, _ := serve(post(routeStep, url.Values{qForm: {"new-visit"}, qStep: {"1"}, pGo: {goSave}, pName: {"Jane Smith"},
		"a.mail": {"jane@example.com"}, "a.city": {"Springfield"}, "a.agree": {"yes"}}))
	u, err := url.Parse(res.Headers["Location"])
	if err != nil || res.Status != 303 || u.Query().Get(qStep) != "1s" {
		t.Fatalf("first step = %d %v", res.Status, res.Headers)
	}
	tok := u.Query().Get(qToken)

	sign := url.Values{qToken: {tok}, qStep: {"1"}, pGo: {goNext}, pSign: {"Jane Smith"},
		"a.mail": {"jane@example.com"}, "a.city": {"Springfield"}, "a.agree": {"yes"}, "a.news_ok": {"yes"}}
	res, _ = serve(post(routeSign, sign))
	if got := res.Headers["Location"]; got != "/intake/done?t="+tok {
		t.Fatalf("sign = %d %v", res.Status, res.Headers)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE status = 'done' AND submitted_at IS NOT NULL AND draft_until IS NULL AND keep_until > now() + interval '11 months'`); n != 1 {
		t.Errorf("response not done with a keep date")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_consents WHERE signer = 'self' AND typed_name = 'Jane Smith' AND version = 1`); n != 2 {
		t.Errorf("%d consent rows, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_consents WHERE text_key = 'news' AND marketing`); n != 1 {
		t.Error("the news consent was not recorded as ticked")
	}
	// The receipt and the staff notice went out in the same request, privately,
	// and left the queue.
	if len(e.mails) != 2 || e.mails[0].To[0] != "jane@example.com" || e.mails[1].To[0] != "desk@example.com" || !e.mails[0].Private || !e.mails[1].Private {
		t.Errorf("mails sent = %+v", e.mails)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue`); n != 0 {
		t.Errorf("%d mail rows left, want 0", n)
	}

	// A second run of the same statement (a double submit that got past the
	// status check) changes and queues nothing, and returns no ids.
	var ids []int64
	if err := dbJSON(sqlSubmit, &ids, count(t, e, `SELECT id FROM pti_responses`), time.Now().UTC().Format(time.RFC3339), 0, 12,
		[]mailRow{{Kind: "receipt", To: "x@example.com", Subject: "S", Body: "B"}}); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 0 || count(t, e, `SELECT count(*) FROM pti_mail_queue`) != 0 {
		t.Errorf("a second submit returned %v and left %d rows", ids, count(t, e, `SELECT count(*) FROM pti_mail_queue`))
	}
	// The done page opens, the form does not.
	res, _ = serve(post(routeSign, sign))
	if res.Headers["Location"] != "/intake/done?t="+tok || len(e.mails) != 2 {
		t.Errorf("a post after submit = %v, %d mails", res.Headers, len(e.mails))
	}
}

// A failing mail service never fails the submit: the rows stay queued for the
// upkeep.
func TestPGSubmitMailFailureKeepsQueue(t *testing.T) {
	e := openPG(t)
	e.settings = `{"notify_email":"desk@example.com"}`
	e.mailErr = &sdk.HostError{Code: sdk.ErrInvalidArgument}
	seed(t, e, `INSERT INTO pti_forms (slug, title, status, site_start, retention_months, current_version) VALUES ('new-visit', 'Intake form', 'live', true, 12, 1)`)
	seed(t, e, `INSERT INTO pti_form_versions (form, version, definition, published_at) SELECT id, 1, $1::jsonb, now() FROM pti_forms`, signDef)
	res, _ := serve(post(routeStep, url.Values{qForm: {"new-visit"}, qStep: {"1"}, pGo: {goSave}, pName: {"Jane Smith"},
		"a.mail": {"jane@example.com"}, "a.city": {"Springfield"}, "a.agree": {"yes"}}))
	u, err := url.Parse(res.Headers["Location"])
	if err != nil || res.Status != 303 {
		t.Fatalf("first step = %d %v", res.Status, res.Headers)
	}
	tok := u.Query().Get(qToken)
	res, _ = serve(post(routeSign, url.Values{qToken: {tok}, qStep: {"1"}, pGo: {goNext}, pSign: {"Jane Smith"},
		"a.mail": {"jane@example.com"}, "a.city": {"Springfield"}, "a.agree": {"yes"}, "a.news_ok": {"yes"}}))
	if got := res.Headers["Location"]; got != "/intake/done?t="+tok {
		t.Fatalf("sign = %d %v", res.Status, res.Headers)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue`); n != 2 {
		t.Errorf("%d mail rows, want 2", n)
	}
	if len(e.mails) != 0 {
		t.Errorf("mails sent = %+v", e.mails)
	}
}

const oneStepDef = `{"version":1,"steps":[{"title":"Only","fields":[
 {"type":"text","key":"city","label":"City","required":true},
 {"type":"consent","key":"agree","label":"I agree","text":"privacy","text_version":1},
 {"type":"signature","key":"sig","label":"Signature","required":true}]}]}`

// A form whose first step is also its last has no token on its page: the page
// must post to /step, which creates the draft and sends the form (JS off).
func TestPGOneStepFormFromSiteStart(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO pti_forms (slug, title, status, site_start, retention_months, current_version) VALUES ('quick', 'Quick consent', 'live', true, 12, 1)`)
	seed(t, e, `INSERT INTO pti_form_versions (form, version, definition, published_at) SELECT id, 1, $1::jsonb, now() FROM pti_forms`, oneStepDef)

	res, err := serve(sdk.HTTPRequest{Method: "GET", Path: routeStart, Pattern: routeStart, Query: url.Values{qForm: {"quick"}}})
	if err != nil {
		t.Fatal(err)
	}
	u := redirect(t, res)
	b := show(t, u)
	if b.Type != secStep || b.Content["action"] != routePrefix+routeStep || b.Content["next_label"] != "Send my form" {
		t.Fatalf("the page of a site start shows %s action %v", b.Type, b.Content["action"])
	}

	res, err = serve(post(routeStep, url.Values{qForm: {"quick"}, qStep: {"1"}, pGo: {goNext}, pName: {"Jane Smith"},
		"a.city": {"Springfield"}, "a.agree": {"yes"}, "a.sig": {"Jane Smith"}}))
	if err != nil {
		t.Fatal(err)
	}
	u = redirect(t, res)
	if u.Path != pathDone || u.Query().Get(qToken) == "" || show(t, u).Type != secDone {
		t.Fatalf("the post went to %s?%s", u.Path, u.RawQuery)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE status = 'done' AND submitted_at IS NOT NULL`); n != 1 {
		t.Errorf("%d responses done, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_consents WHERE typed_name = 'Jane Smith'`); n != 1 {
		t.Errorf("%d consent rows, want 1", n)
	}
}

// The receipt address is checked again at sign time: an address saved with
// "save and finish later" that is not an address gets no receipt.
func TestPGReceiptAddressRevalidated(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO pti_forms (slug, title, status, site_start, retention_months, current_version) VALUES ('new-visit', 'Intake form', 'live', true, 12, 1)`)
	seed(t, e, `INSERT INTO pti_form_versions (form, version, definition, published_at) SELECT id, 1, $1::jsonb, now() FROM pti_forms`, signDef)

	res, _ := serve(post(routeStep, url.Values{qForm: {"new-visit"}, qStep: {"1"}, pGo: {goSave}, pName: {"Jane Smith"}, "a.mail": {"not an address"}}))
	tok := redirect(t, res).Query().Get(qToken)
	if tok == "" {
		t.Fatal("no draft")
	}
	seed(t, e, `UPDATE pti_people SET email = 'not an address' WHERE email IS NULL OR email = ''`)
	res, _ = serve(post(routeSign, url.Values{qToken: {tok}, qStep: {"1"}, pGo: {goNext}, pSign: {"Jane Smith"},
		"a.city": {"Springfield"}, "a.agree": {"yes"}}))
	if redirect(t, res).Path != pathDone {
		t.Fatalf("sign = %d %v", res.Status, res.Headers)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue WHERE kind = 'receipt'`); n != 0 {
		t.Errorf("%d receipts queued for an invalid address", n)
	}
}

// A claimed row still queued with a future next_at is a send that hung or
// failed: a later submit must not send inline, and sends again once none is.
func TestPGSendNowSkipsWhileAClaimedRowIsQueued(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO pti_mail_queue (kind, "to", subject, body, attempts, next_at) VALUES ('receipt', 'a@example.com', 'S', 'B', 1, now() + interval '10 minutes')`)
	seed(t, e, `INSERT INTO pti_mail_queue (kind, "to", subject, body) VALUES ('receipt', 'b@example.com', 'S', 'B')`)
	id := count(t, e, `SELECT id FROM pti_mail_queue WHERE attempts = 0`)
	sendNow([]int64{id})
	if len(e.mails) != 0 {
		t.Fatalf("sent inline while a claimed row is queued: %+v", e.mails)
	}
	seed(t, e, `DELETE FROM pti_mail_queue WHERE attempts > 0`)
	sendNow([]int64{id})
	if len(e.mails) != 1 || e.mails[0].To[0] != "b@example.com" {
		t.Fatalf("mails = %+v, want one to b@example.com", e.mails)
	}
}

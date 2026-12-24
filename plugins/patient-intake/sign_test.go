package main

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// signPost posts the last step.
func signPost(extra url.Values) url.Values {
	v := url.Values{qToken: {testTok}, qStep: {"4"}, pGo: {goNext}, "a.extra": {"marker-answer"}, pSign: {"Jane Smith"}}
	for k, vals := range extra {
		v[k] = vals
	}
	return v
}

// execs lists the statements that match one of the words.
func execs(h *fakeHost, word string) []call {
	var out []call
	for _, c := range h.calls {
		if strings.Contains(c.sql, word) {
			out = append(out, c)
		}
	}
	return out
}

// argJSON decodes a statement argument the way the database receives it.
func argJSON(t *testing.T, a any, out any) {
	t.Helper()
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatal(err)
	}
}

// fullDraft is a draft with every step before the last one saved.
func fullDraft() map[int]answers {
	return map[int]answers{
		1: {"birth_date": {"1990-02-03"}, "city": {"Springfield"}},
		2: {"agree": {"yes"}},
	}
}

func TestSignRefusesAMissingRequiredAnswer(t *testing.T) {
	pf := newPageFlow(t, map[int]answers{1: {"birth_date": {"1990-02-03"}, "city": {"Springfield"}}})
	res, _ := serve(post(routeSign, signPost(nil)))
	if got := location(t, res); got != "/intake?step=2e&t="+testTok {
		t.Errorf("Location = %q, want step 2 with errors", got)
	}
	if n := len(execs(pf.h, "SET status = 'done'")); n != 0 {
		t.Errorf("%d submits ran", n)
	}
}

func TestSignNeedsAName(t *testing.T) {
	pf := newPageFlow(t, fullDraft())
	res, _ := serve(post(routeSign, signPost(url.Values{pSign: {" "}})))
	if got := location(t, res); got != "/intake?step=4e&t="+testTok {
		t.Errorf("Location = %q", got)
	}
	if n := len(execs(pf.h, "SET status = 'done'")); n != 0 {
		t.Errorf("%d submits ran", n)
	}
}

// queueMailAnswers makes the fake host answer the submit with the ids 11 and
// 12 and the claim of one of them with the mail row that was posted for it.
func queueMailAnswers(pf *pageFlow) {
	inner := pf.h.answer
	var posted []mailRow
	pf.h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "SET status = 'done'"):
			posted, _ = c.args[4].([]mailRow)
			return `[11,12]`, nil
		case strings.Contains(c.sql, "attempts = 0"):
			id := c.args[2].(int64)
			if id < 11 || int(id-11) >= len(posted) {
				return "null", nil
			}
			m := posted[id-11]
			raw, _ := json.Marshal(map[string]any{"id": id, "to": m.To, "subject": m.Subject, "body": m.Body, "attempts": 1})
			return string(raw), nil
		}
		return inner(c)
	}
}

func TestSignRecordsConsentsAndQueuesMail(t *testing.T) {
	pf := newPageFlow(t, fullDraft())
	pf.email = "jane@example.com"
	pf.h.settings = `{"notify_email":"desk@example.com","contact_phone":"555-0100"}`
	queueMailAnswers(pf)
	res, _ := serve(post(routeSign, signPost(nil)))
	if got := location(t, res); got != "/intake/done?t="+testTok {
		t.Fatalf("Location = %q", got)
	}
	var rows []consentRow
	cs := execs(pf.h, "INSERT INTO pti_consents")
	if len(cs) != 1 {
		t.Fatalf("%d consent statements, want 1", len(cs))
	}
	argJSON(t, cs[0].args[2], &rows)
	want := map[string]consentRow{
		"privacy": {TextKey: "privacy", Version: 2, TypedName: "Jane Smith", Signer: "self"},
		"news":    {TextKey: "news", Version: 1, TypedName: "Jane Smith", Signer: "self"},
	}
	if len(rows) != 2 {
		t.Fatalf("consent rows = %+v", rows)
	}
	for _, r := range rows {
		if r != want[r.TextKey] {
			t.Errorf("row %s = %+v, want %+v", r.TextKey, r, want[r.TextKey])
		}
	}
	var mails []mailRow
	sub := execs(pf.h, "SET status = 'done'")
	if len(sub) != 1 || !strings.Contains(sub[0].sql, "status = 'started'") {
		t.Fatalf("submit statements = %v", sub)
	}
	argJSON(t, sub[0].args[4], &mails)
	if len(mails) != 2 || mails[0].Kind != "receipt" || mails[0].To != "jane@example.com" || mails[1].Kind != "staff_notice" || mails[1].To != "desk@example.com" {
		t.Fatalf("mail rows = %+v", mails)
	}
	for _, m := range mails {
		for _, text := range []string{m.Subject, m.Body} {
			for _, bad := range []string{"marker-answer", "Springfield", "Intake form", "1990"} {
				if strings.Contains(text, bad) {
					t.Errorf("%s mail carries %q: %q", m.Kind, bad, text)
				}
			}
		}
		if strings.Contains(m.Subject, "Jane") || strings.Contains(m.Subject, "Smith") {
			t.Errorf("%s subject carries the name: %q", m.Kind, m.Subject)
		}
	}
	if sub[0].args[2] != 0 && sub[0].args[2] != 1 {
		t.Errorf("flags = %v", sub[0].args[2])
	}
	// The same request sent both, privately, and deleted the rows.
	if len(pf.h.mails) != 2 || pf.h.mails[0].To[0] != "jane@example.com" || pf.h.mails[1].To[0] != "desk@example.com" {
		t.Fatalf("mails sent = %+v", pf.h.mails)
	}
	for _, m := range pf.h.mails {
		if !m.Private {
			t.Errorf("mail to %v is not private", m.To)
		}
		for _, bad := range []string{"marker-answer", "Springfield", "Intake form", "1990"} {
			if strings.Contains(m.Subject, bad) || strings.Contains(m.Text, bad) {
				t.Errorf("sent mail carries %q", bad)
			}
		}
	}
	if n := len(execs(pf.h, "DELETE FROM pti_mail_queue")); n != 2 {
		t.Errorf("%d deletes, want 2", n)
	}
}

func TestSignMailFailureStillDone(t *testing.T) {
	pf := newPageFlow(t, fullDraft())
	pf.email = "jane@example.com"
	pf.h.settings = `{"notify_email":"desk@example.com"}`
	queueMailAnswers(pf)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnMailSend {
			return &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		return inner(fn, args, out)
	}
	res, _ := serve(post(routeSign, signPost(nil)))
	if got := location(t, res); got != "/intake/done?t="+testTok {
		t.Fatalf("Location = %q", got)
	}
	if n := len(execs(pf.h, "DELETE FROM pti_mail_queue")); n != 0 {
		t.Errorf("%d deletes after a failed send", n)
	}
	for _, l := range pf.h.logs {
		if strings.Contains(l, "@") {
			t.Errorf("log carries an address: %q", l)
		}
	}
}

func TestSignNewsTickedAndGuardian(t *testing.T) {
	d := fullDraft()
	d[1] = answers{"birth_date": {"2018-05-01"}, "city": {"Springfield"}}
	d[2] = answers{"agree": {"yes"}, "news_ok": {"yes"}}
	d[3] = answers{"g_name": {"Pat Parent"}}
	pf := newPageFlow(t, d)
	res, _ := serve(post(routeSign, signPost(url.Values{pSign: {"Pat Parent"}})))
	if got := location(t, res); got != "/intake/done?t="+testTok {
		t.Fatalf("Location = %q", got)
	}
	var rows []consentRow
	argJSON(t, execs(pf.h, "INSERT INTO pti_consents")[0].args[2], &rows)
	for _, r := range rows {
		if r.Signer != "guardian" || r.GuardianName != "Pat Parent" || r.TypedName != "Pat Parent" || (r.TextKey == "news") != r.Marketing {
			t.Errorf("row = %+v", r)
		}
	}
}

func TestSignWithoutNotifyEmailQueuesOnlyTheReceipt(t *testing.T) {
	pf := newPageFlow(t, fullDraft())
	pf.email = "jane@example.com"
	serve(post(routeSign, signPost(nil)))
	var mails []mailRow
	argJSON(t, execs(pf.h, "SET status = 'done'")[0].args[4], &mails)
	if len(mails) != 1 || mails[0].Kind != "receipt" {
		t.Errorf("mail rows = %+v", mails)
	}
	var skipped bool
	for _, l := range pf.h.logs {
		skipped = skipped || l == "staff notice skipped response=7"
	}
	if !skipped {
		t.Errorf("no skip line in %q", pf.h.logs)
	}
}

func TestSignOnASentResponseWritesNothing(t *testing.T) {
	pf := newPageFlow(t, fullDraft())
	pf.status = "done"
	res, _ := serve(post(routeSign, signPost(nil)))
	if got := location(t, res); got != "/intake/done?t="+testTok {
		t.Errorf("Location = %q", got)
	}
	for _, c := range pf.h.calls {
		if !strings.HasPrefix(strings.TrimSpace(c.sql), "SELECT") {
			t.Errorf("wrote: %.60s", c.sql)
		}
	}
}

func TestSignBackAndSaveKeepTheDraft(t *testing.T) {
	pf := newPageFlow(t, fullDraft())
	res, _ := serve(post(routeSign, signPost(url.Values{pGo: {goBack}})))
	if got := location(t, res); got != "/intake?step=2&t="+testTok {
		t.Errorf("back = %q", got)
	}
	res, _ = serve(post(routeSign, signPost(url.Values{pGo: {goSave}})))
	if got := location(t, res); got != "/intake?step=4s&t="+testTok {
		t.Errorf("save = %q", got)
	}
	if n := len(execs(pf.h, "SET status = 'done'")); n != 0 {
		t.Errorf("%d submits ran", n)
	}
}

func TestSignRefusesWhatIsNotTheLastStep(t *testing.T) {
	pf := newPageFlow(t, fullDraft())
	res, _ := serve(post(routeSign, signPost(url.Values{qStep: {"2"}})))
	if got := location(t, res); got != "/intake?step=2&t="+testTok {
		t.Errorf("Location = %q", got)
	}
	if n := len(execs(pf.h, "SET status = 'done'")); n != 0 {
		t.Errorf("%d submits ran", n)
	}
}

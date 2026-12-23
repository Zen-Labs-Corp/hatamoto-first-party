package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// TestPGSendCreatesTheLinkAndMail: a send queues one form_link mail whose
// link opens the form, keeps the token only as a hash, and stays valid for 14
// days whatever a save does.
func TestPGSendCreatesTheLinkAndMail(t *testing.T) {
	e := openPG(t)
	e.settings = `{"contact_phone":"555-0100"}`
	seedLiveForm(t, e, "first-visit", false)
	seed(t, e, `UPDATE pti_form_versions SET definition = $1::jsonb`, twoStepDef)
	base := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)
	orig := now
	t.Cleanup(func() { now = orig })
	at := func(d time.Duration) { now = func() time.Time { return base.Add(d) } }
	at(0)

	code, body := adminSend(t, http.MethodPost, "/admin/send", "", asEditor, sendJSON)
	if code != http.StatusOK || body["expires"] != base.Add(14*24*time.Hour).Format(time.RFC3339) {
		t.Fatalf("send = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue WHERE kind = 'form_link' AND "to" = 'jane@example.com'`); n != 1 {
		t.Fatalf("%d form_link mails, want 1", n)
	}
	mail := queryText(t, e, `SELECT body FROM pti_mail_queue WHERE kind = 'form_link'`)
	const prefix = "https://site.example/intake?t="
	i := strings.Index(mail, prefix)
	if i < 0 {
		t.Fatalf("mail body has no link: %q", mail)
	}
	rest := mail[i+len(prefix):]
	tok := rest[:strings.IndexAny(rest, "\n ")]
	if got := queryText(t, e, `SELECT token_hash FROM pti_links WHERE kind = 'sent'`); got != tokenHash(tok) {
		t.Errorf("stored hash %q is not the token's", got)
	}
	for name, rows := range dumpTables(t, e) {
		if strings.Contains(rows, tok) && name != "pti_mail_queue" {
			t.Errorf("table %s holds the token", name)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE source = 'sent' AND status = 'started' AND kind = 'full' AND form_version = 1`); n != 1 {
		t.Error("no started sent response")
	}

	pageAt := func(q url.Values) sdk.Block { return show(t, &url.URL{Path: pathIntake, RawQuery: q.Encode()}) }
	at(13 * 24 * time.Hour)
	if b := pageAt(url.Values{qToken: {tok}}); b.Type != secStep {
		t.Errorf("at +13 days the link shows %s", b.Type)
	}
	at(24 * time.Hour)
	res, err := serve(post(routeStep, url.Values{qToken: {tok}, qStep: {"1"}, pGo: {goNext}, "a.city": {"Town"}}))
	if err != nil {
		t.Fatal(err)
	}
	if u := redirect(t, res); u.Path != pathIntake {
		t.Fatalf("save goes to %s", u.Path)
	}
	if got := queryText(t, e, `SELECT (expires_at = $1::timestamptz)::text FROM pti_links WHERE kind = 'sent'`, base.Add(14*24*time.Hour).Format(time.RFC3339)); got != "true" {
		t.Error("a save moved the link expiry from +14 days")
	}
	at(15 * 24 * time.Hour)
	if b := pageAt(url.Values{qToken: {tok}}); b.Type != secNotice || b.Content["title"] != "This form has expired" {
		t.Errorf("at +15 days the link shows %s %v", b.Type, b.Content["title"])
	}
}

// TestPGSendReusesTheSamePerson: the same email and name is one person; the
// same email with another name is another.
func TestPGSendReusesTheSamePerson(t *testing.T) {
	e := openPG(t)
	seedLiveForm(t, e, "first-visit", false)
	for _, name := range []string{"Jane Smith", " jane  smith ", "John Smith"} {
		body := `{"form":"first-visit","email":"jane@example.com","name":"` + name + `"}`
		if code, _ := adminSend(t, http.MethodPost, "/admin/send", "", asOwner, body); code != http.StatusOK {
			t.Fatalf("send %q = %d", name, code)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM pti_people`); n != 2 {
		t.Errorf("%d people, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE source = 'sent'`); n != 3 {
		t.Errorf("%d responses, want 3", n)
	}
}

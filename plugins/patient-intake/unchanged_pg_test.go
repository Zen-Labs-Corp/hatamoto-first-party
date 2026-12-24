package main

import (
	"net/url"
	"reflect"
	"testing"
	"time"
)

// unchangedTok gives the new response of r a booking link and fixes the clock.
func unchangedTok(t *testing.T, e *pgEnvT, r returning) string {
	t.Helper()
	tok, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `INSERT INTO pti_links (token_hash, response, kind, expires_at) VALUES ($1, $2, 'booking', $3::timestamptz + interval '3 days')`, tokenHash(tok), r.fresh, storeNow)
	old := now
	now = func() time.Time { return storeNow }
	t.Cleanup(func() { now = old })
	return tok
}

// TestPGUnchangedSame: A5, "No changes" finishes the response.
func TestPGUnchangedSame(t *testing.T) {
	e := openPG(t)
	r := seedReturning(t, e, "30 days")
	seed(t, e, `UPDATE pti_people SET email = 'jane@example.com'`)
	tok := unchangedTok(t, e, r)

	res, err := serve(post(routeUnchanged, url.Values{qToken: {tok}, pGo: {goSame}}))
	if err != nil {
		t.Fatal(err)
	}
	if got := location(t, res); got != "/intake/done?t="+tok {
		t.Fatalf("redirect = %q", got)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE id = $1 AND kind = 'unchanged' AND status = 'done' AND draft_until IS NULL AND keep_until > submitted_at`, r.fresh); n != 1 {
		t.Errorf("response not marked unchanged and done")
	}
	if len(e.mails) != 1 || e.mails[0].To[0] != "jane@example.com" || !e.mails[0].Private {
		t.Errorf("mails sent = %+v, want one private receipt", e.mails)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue`); n != 0 {
		t.Errorf("%d mail rows left, want 0", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_consents WHERE response = $1`, r.fresh) + count(t, e, `SELECT count(*) FROM pti_response_steps WHERE response = $1`, r.fresh); n != 0 {
		t.Errorf("%d consents or steps copied", n)
	}
	// A second post queues and sends nothing more.
	res, _ = serve(post(routeUnchanged, url.Values{qToken: {tok}, pGo: {goSame}}))
	if got := location(t, res); got != "/intake/done?t="+tok {
		t.Errorf("second redirect = %q", got)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue`); n != 0 || len(e.mails) != 1 {
		t.Errorf("%d queued and %d sent after a second post", n, len(e.mails))
	}
}

// TestPGUnchangedTooOld: a prior response past valid_months does not count.
func TestPGUnchangedTooOld(t *testing.T) {
	e := openPG(t)
	r := seedReturning(t, e, "13 months")
	tok := unchangedTok(t, e, r)
	res, err := serve(post(routeUnchanged, url.Values{qToken: {tok}, pGo: {goSame}}))
	if err != nil {
		t.Fatal(err)
	}
	if got := location(t, res); got != "/intake?step=1&t="+tok {
		t.Errorf("redirect = %q", got)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE id = $1 AND kind = 'full' AND status = 'started'`, r.fresh); n != 1 {
		t.Error("response changed")
	}
}

// TestPGUnchangedChanged: Q1, "Something changed" on a sent link prefills step 1 under the
// new response's own context and leaves the earlier response alone.
func TestPGUnchangedChanged(t *testing.T) {
	e := openPG(t)
	r := seedReturning(t, e, "30 days")
	sealed, err := sealValue(responseStepContext(r.prior, 1), `{"city":["Oslo"],"agree":["yes"]}`)
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `INSERT INTO pti_response_steps (response, step, sealed) VALUES ($1, 1, $2)`, r.prior, sealed)
	seed(t, e, `UPDATE pti_responses SET source = 'sent' WHERE id = $1`, r.fresh)
	tok := unchangedTok(t, e, r)

	res, err := serve(post(routeUnchanged, url.Values{qToken: {tok}, pGo: {goChanged}}))
	if err != nil {
		t.Fatal(err)
	}
	if got := location(t, res); got != "/intake?step=1&t="+tok {
		t.Fatalf("redirect = %q", got)
	}
	var fresh string
	f, err := flowByToken(tok)
	if err != nil || f == nil {
		t.Fatalf("flowByToken = %v, %v", f, err)
	}
	fresh = f.Saved[1]
	if fresh == "" || len(f.Saved) != 1 {
		t.Fatalf("saved steps = %d", len(f.Saved))
	}
	plain, ok := openValue(responseStepContext(r.fresh, 1), fresh)
	if !ok {
		t.Fatal("copied step does not open under the new response")
	}
	got, err := unmarshalAnswers([]byte(plain))
	if err != nil || !reflect.DeepEqual(got, answers{"city": {"Oslo"}}) {
		t.Errorf("copied answers = %v, %v", got, err)
	}
	if _, ok := openValue(responseStepContext(r.prior, 1), fresh); ok {
		t.Error("copied step opens under the old response")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_response_steps WHERE response = $1 AND sealed = $2`, r.prior, sealed); n != 1 {
		t.Error("the old response changed")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE kind = 'unchanged'`); n != 0 {
		t.Error("a response became unchanged")
	}
	// With a saved step the short form is gone: a second post copies nothing.
	if _, err := serve(post(routeUnchanged, url.Values{qToken: {tok}, pGo: {goChanged}})); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_response_steps WHERE response = $1`, r.fresh); n != 1 {
		t.Errorf("%d steps after a second post", n)
	}
}

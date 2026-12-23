package main

import (
	"net/url"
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
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue WHERE kind = 'receipt' AND "to" = 'jane@example.com'`); n != 1 {
		t.Errorf("%d receipts queued, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_consents WHERE response = $1`, r.fresh) + count(t, e, `SELECT count(*) FROM pti_response_steps WHERE response = $1`, r.fresh); n != 0 {
		t.Errorf("%d consents or steps copied", n)
	}
	// A second post queues nothing more.
	res, _ = serve(post(routeUnchanged, url.Values{qToken: {tok}, pGo: {goSame}}))
	if got := location(t, res); got != "/intake/done?t="+tok {
		t.Errorf("second redirect = %q", got)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue`); n != 1 {
		t.Errorf("%d mails after a second post", n)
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

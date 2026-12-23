package main

import (
	"net/url"
	"testing"
	"time"
)

// openedByBooking opens a booking link for the given person data on the form
// of r and returns the new response's flow and token.
func openedByBooking(t *testing.T, r returning, ref, name, email, birth string) (*flow, string) {
	t.Helper()
	tok, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	s := bookingStart(t, r.form, ref, name, email, birth)
	s.TokHash = tokenHash(tok)
	if _, _, err := openBookingResponse(s); err != nil {
		t.Fatal(err)
	}
	old := now
	now = func() time.Time { return storeNow }
	t.Cleanup(func() { now = old })
	f, err := flowByToken(tok)
	if err != nil || f == nil {
		t.Fatalf("flowByToken = %v, %v", f, err)
	}
	return f, tok
}

// seedKnownPerson gives the returning person of r the keys of a real email
// and birth date, and a saved step on the earlier full response.
func seedKnownPerson(t *testing.T, e *pgEnvT, r returning, email, birth string) {
	t.Helper()
	ek, err := emailKey(email)
	if err != nil {
		t.Fatal(err)
	}
	bk, err := birthKey(birth)
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE pti_people SET email_key = $1, birth_key = $2 WHERE id = $3`, ek, bk, r.person)
	sealed, err := sealValue(responseStepContext(r.prior, 1), `{"city":["Oslo"]}`)
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `INSERT INTO pti_response_steps (response, step, sealed) VALUES ($1, 1, $2)`, r.prior, sealed)
}

// TestPGBookingLinkIdentity: holding a booking link does not prove who you
// are. The short form and the copy of earlier answers need the birth date to
// match too, or a link the staff sent.
func TestPGBookingLinkIdentity(t *testing.T) {
	const email = "jane@example.com"
	cases := []struct {
		name              string
		ref, name_, birth string
		sent              bool
		setup             func(t *testing.T, e *pgEnvT, r returning)
		short             bool
	}{
		{name: "name only", ref: "BK0001", name_: "Jane Smith", short: false},
		{name: "name only, link has a birth date the person lacks", ref: "BK0002", name_: "Jane Smith", birth: "1990-05-17", short: false,
			setup: func(t *testing.T, e *pgEnvT, r returning) { seed(t, e, `UPDATE pti_people SET birth_key = ''`) }},
		{name: "birth date matches", ref: "BK0003", name_: "Jane Smith", birth: "1990-05-17", short: true},
		{name: "birth date matches, other name", ref: "BK0004", name_: "J. Smith", birth: "1990-05-17", short: true},
		{name: "other birth date", ref: "BK0005", name_: "Jane Smith", birth: "2015-01-02", short: false},
		{name: "sent link", sent: true, short: true},
		{name: "two people share the email and the name", ref: "BK0006", name_: "Jane Smith", short: false,
			setup: func(t *testing.T, e *pgEnvT, r returning) {
				seed(t, e, `INSERT INTO pti_people (name, email_key, birth_key) SELECT 'Jane Smith', email_key, '' FROM pti_people WHERE id = $1`, r.person)
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := openPG(t)
			r := seedReturning(t, e, "30 days")
			seedKnownPerson(t, e, r, email, "1990-05-17")
			if tc.setup != nil {
				tc.setup(t, e, r)
			}
			var f *flow
			var tok string
			if tc.sent {
				tok = unchangedTok(t, e, r)
				seed(t, e, `UPDATE pti_responses SET source = 'sent' WHERE id = $1`, r.fresh)
				var err error
				if f, err = flowByToken(tok); err != nil || f == nil {
					t.Fatalf("flowByToken = %v, %v", f, err)
				}
			} else {
				f, tok = openedByBooking(t, r, tc.ref, tc.name_, email, tc.birth)
			}
			prior, err := priorValid(f, storeNow)
			if err != nil {
				t.Fatal(err)
			}
			if (prior != nil) != tc.short {
				t.Fatalf("short form offered = %v, want %v", prior != nil, tc.short)
			}
			// Choosing "Something changed" by hand never reaches an old answer.
			if _, err := serve(post(routeUnchanged, url.Values{qToken: {tok}, pGo: {goChanged}})); err != nil {
				t.Fatal(err)
			}
			got, err := flowByToken(tok)
			if err != nil || got == nil {
				t.Fatalf("flowByToken = %v, %v", got, err)
			}
			if tc.short && len(got.Saved) != 1 {
				t.Errorf("%d steps copied, want 1", len(got.Saved))
			}
			if !tc.short && len(got.Saved) != 0 {
				t.Errorf("%d steps copied into a full form", len(got.Saved))
			}
		})
	}
}

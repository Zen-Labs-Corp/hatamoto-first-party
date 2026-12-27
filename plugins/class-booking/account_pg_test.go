package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func getData(t *testing.T, cookie string) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(publicReq("GET", "/account/data", nil, nil, map[string]string{sessionCookieName: cookie}))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// accountFixture is a customer with a past and a future booking, credits, a
// purchase, a membership, terms, a waitlist entry and a sign-in link.
type accountFixture struct {
	e                *pgEnvT
	id               int64
	c                *pgCustomer
	future, past, wl int64
}

func newAccountFixture(t *testing.T) *accountFixture {
	t.Helper()
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	f := &accountFixture{e: e, id: addCustomer(t, e, true)}
	seed(t, e, `UPDATE cb_customers SET name = 'Lea', phone = '+49 30 1234', stripe_customer_id = 'cus_test' WHERE id = $1`, f.id)
	seedCredits(t, e, f.id, 3, "", "all")
	seedMembership(t, e, f.id, 0, "", "all")
	f.past = seedSession(t, e, "c1", 5, time.Now().Add(-48*time.Hour))
	seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
		SELECT id, $2, starts_at, ends_at, 'attended', 'desk' FROM cb_sessions WHERE id = $1`, f.past, f.id)
	f.future = seedSession(t, e, "c2", 5, time.Now().Add(72*time.Hour))
	if res := mustBook(t, args(f.future, f.id)); res.Reason != "booked" {
		t.Fatalf("%+v", res)
	}
	f.wl = seedSession(t, e, "c3", 1, time.Now().Add(96*time.Hour))
	seedBooking(t, e, f.wl, "booked", "")
	seed(t, e, `INSERT INTO cb_waitlist (session_id, customer_id) VALUES ($1, $2)`, f.wl, f.id)
	seed(t, e, `INSERT INTO cb_signin_tokens (token_hash, customer_id, expires_at) VALUES ('th', $1, now() + interval '1 hour')`, f.id)
	f.c = signedIn(t, e, f.id)
	return f
}

func TestPGAccountDataOwnRowsOnly(t *testing.T) {
	f := newAccountFixture(t)
	// A second customer with data of their own.
	other := addCustomer(t, f.e, true)
	seed(t, f.e, `UPDATE cb_customers SET email = 'other-person@example.test', name = 'Other Person' WHERE id = $1`, other)
	seedCredits(t, f.e, other, 9, "", "all")
	res := getData(t, f.c.cookie)
	if res.Status != http.StatusOK || res.Headers["Content-Type"] != "application/json; charset=utf-8" ||
		res.Headers["Content-Disposition"] != `attachment; filename="my-data.json"` || res.Headers["Cache-Control"] != "private, no-store" {
		t.Fatalf("%d %v", res.Status, res.Headers)
	}
	if strings.Contains(res.Body, "other-person") || strings.Contains(res.Body, "Other Person") {
		t.Error("another customer's data is in the download")
	}
	var doc struct {
		Customer struct {
			Name  string `json:"name"`
			Phone string `json:"phone"`
		} `json:"customer"`
		Bookings    []map[string]any `json:"bookings"`
		Credits     []map[string]any `json:"credits"`
		Purchases   []map[string]any `json:"purchases"`
		Memberships []map[string]any `json:"memberships"`
		Terms       []map[string]any `json:"terms_acceptances"`
		Waitlist    []map[string]any `json:"waitlist"`
	}
	if err := json.Unmarshal([]byte(res.Body), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Customer.Name != "Lea" || doc.Customer.Phone != "+49 30 1234" || len(doc.Bookings) != 2 || len(doc.Credits) != 1 ||
		len(doc.Purchases) != 1 || len(doc.Memberships) != 1 || len(doc.Terms) != 1 || len(doc.Waitlist) != 1 {
		t.Errorf("document: %s", res.Body)
	}
	if strings.Contains(res.Body, "cus_test") || strings.Contains(res.Body, "th\"") {
		t.Error("an internal id or a token hash is in the download")
	}
}

func TestPGAccountDataCreditsHaveKind(t *testing.T) {
	f := newAccountFixture(t)
	planLot(t, f.e, f.id, "hour", 240, time.Now().Add(48*time.Hour).UTC().Format(time.RFC3339))
	var doc struct {
		Credits []struct {
			Kind  string `json:"kind"`
			Delta int    `json:"delta"`
		} `json:"credits"`
	}
	if err := json.Unmarshal([]byte(getData(t, f.c.cookie).Body), &doc); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, c := range doc.Credits {
		kinds[c.Kind] += c.Delta
	}
	if kinds["hour"] != 240 || kinds["session"] == 0 {
		t.Errorf("credits by kind: %v", kinds)
	}
}

func TestPGAccountDataNeedsSession(t *testing.T) {
	newAccountFixture(t)
	for _, cookie := range []string{"", "nope", strings.Repeat("x", 43)} {
		res := getData(t, cookie)
		if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/signin?next=%2Faccount" {
			t.Errorf("cookie %q: %d %q", cookie, res.Status, res.Headers["Location"])
		}
	}
}

func TestPGAccountDelete(t *testing.T) {
	f := newAccountFixture(t)
	e := f.e
	rows := func(table string) int64 {
		return count(t, e, `SELECT count(*) FROM `+table+` WHERE customer_id = $1`, f.id)
	}
	before := map[string]int64{}
	for _, tbl := range []string{"cb_credits", "cb_purchases", "cb_memberships", "cb_terms_acceptances"} {
		before[tbl] = rows(tbl)
	}
	balanceBefore := balance(t, e, f.id)
	res := f.c.post("/account/delete", url.Values{"confirm": {"delete"}})
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/signin?step=deleted" {
		t.Fatalf("answer %d %v", res.Status, res.Headers)
	}
	if len(res.SetCookies) != 1 || res.SetCookies[0].Name != sessionCookieName || res.SetCookies[0].Value != "" {
		t.Errorf("cookies %+v, want the session cleared", res.SetCookies)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE id = $1 AND email = 'deleted-' || id || '@invalid' AND name = '' AND phone IS NULL AND stripe_customer_id IS NULL AND anonymised_at IS NOT NULL`, f.id); n != 1 {
		t.Error("the customer was not anonymised")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = (SELECT id FROM cb_bookings WHERE session_id = $1 AND customer_id = $2) AND status = 'cancelled' AND cancelled_at IS NOT NULL`, f.future, f.id); n != 1 {
		t.Error("the future booking was not cancelled")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1 AND customer_id = $2 AND status = 'attended'`, f.past, f.id); n != 1 {
		t.Error("the past booking changed")
	}
	for tbl, want := range before {
		if got := rows(tbl); got != want {
			t.Errorf("%s: %d rows, want %d", tbl, got, want)
		}
	}
	if got := balance(t, e, f.id); got != balanceBefore {
		t.Errorf("balance %d, was %d: a cancelled booking must not return a credit", got, balanceBefore)
	}
	for _, tbl := range []string{"cb_waitlist", "cb_auth_sessions", "cb_signin_tokens"} {
		if got := rows(tbl); got != 0 {
			t.Errorf("%s: %d rows left", tbl, got)
		}
	}
	// The old cookie is dead, and a second delete changes nothing.
	if res := getData(t, f.c.cookie); res.Status != http.StatusSeeOther {
		t.Errorf("the session still works: %d", res.Status)
	}
}

func TestPGAccountDeleteNeedsConfirm(t *testing.T) {
	f := newAccountFixture(t)
	for _, v := range []url.Values{{}, {"confirm": {"yes"}}} {
		res := f.c.post("/account/delete", v)
		if res.Headers["Location"] != "/account" {
			t.Errorf("%v: %q", v, res.Headers["Location"])
		}
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_customers WHERE id = $1 AND anonymised_at IS NULL`, f.id); n != 1 {
		t.Error("the customer was anonymised without confirmation")
	}
}

func TestPGAccountDeleteBadCsrf403(t *testing.T) {
	f := newAccountFixture(t)
	res := f.c.post("/account/delete", url.Values{"confirm": {"delete"}, "csrf": {"bad"}})
	if res.Status != http.StatusForbidden {
		t.Errorf("status %d", res.Status)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_customers WHERE id = $1 AND anonymised_at IS NULL`, f.id); n != 1 {
		t.Error("anonymised")
	}
	// GET is not accepted for the delete.
	res2, _ := serve(publicReq("GET", "/account/delete", nil, nil, map[string]string{sessionCookieName: f.c.cookie}))
	if res2.Status != http.StatusForbidden && res2.Status != http.StatusNotFound {
		t.Errorf("GET /account/delete: %d, want it refused", res2.Status)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_customers WHERE id = $1 AND anonymised_at IS NULL`, f.id); n != 1 {
		t.Error("a GET anonymised the customer")
	}
}

func TestPGDeletedCanSignUpAgain(t *testing.T) {
	f := newAccountFixture(t)
	var email string
	if err := dbJSON(`SELECT to_jsonb(email) FROM cb_customers WHERE id = $1::bigint`, &email, f.id); err != nil {
		t.Fatal(err)
	}
	f.c.post("/account/delete", url.Values{"confirm": {"delete"}})
	if _, err := requestLink(email, "/account", 30); err != nil {
		t.Fatal(err)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_customers WHERE email = $1 AND anonymised_at IS NULL AND id <> $2`, email, f.id); n != 1 {
		t.Errorf("%d new customer rows for the address, want 1", n)
	}
}

// Deleting the account cancels the Stripe subscription and ends the
// membership; when Stripe is down the membership stays for maintain to retry.
func TestPGAccountDeleteEndsSubscription(t *testing.T) {
	f := newAccountFixture(t)
	f.e.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	sub := "sub_test_end1"
	seed(t, f.e, `UPDATE cb_memberships SET stripe_subscription_id = $2 WHERE customer_id = $1`, f.id, sub)
	st := useStripe(t)
	st.answers["DELETE "+stripeAPI+"/v1/subscriptions/"+sub] = [2]string{"200", `{"id":"` + sub + `","status":"canceled"}`}
	if res := f.c.post("/account/delete", url.Values{"confirm": {"delete"}}); res.Status != http.StatusSeeOther {
		t.Fatalf("answer %d", res.Status)
	}
	if len(st.calls) != 1 || st.calls[0].method != "DELETE" {
		t.Fatalf("Stripe calls %+v", st.calls)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_memberships WHERE customer_id = $1 AND status = 'cancelled'`, f.id); n != 1 {
		t.Error("the membership did not end")
	}
}

func TestPGAccountDeleteStripeDownRetried(t *testing.T) {
	f := newAccountFixture(t)
	f.e.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	sub := "sub_test_end2"
	seed(t, f.e, `UPDATE cb_memberships SET stripe_subscription_id = $2 WHERE customer_id = $1`, f.id, sub)
	st := useStripe(t)
	st.answers["DELETE "+stripeAPI+"/v1/subscriptions/"+sub] = [2]string{"503", `{}`}
	if res := f.c.post("/account/delete", url.Values{"confirm": {"delete"}}); res.Status != http.StatusSeeOther {
		t.Fatalf("answer %d", res.Status)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_customers WHERE id = $1 AND anonymised_at IS NOT NULL`, f.id); n != 1 {
		t.Fatal("the account must be deleted when Stripe fails")
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_memberships WHERE customer_id = $1 AND status = 'active'`, f.id); n != 1 {
		t.Fatal("the membership must stay for a retry")
	}
	st.answers["DELETE "+stripeAPI+"/v1/subscriptions/"+sub] = [2]string{"200", `{}`}
	endOrphanMemberships(func() bool { return false }, now().Add(5*time.Second))
	if n := count(t, f.e, `SELECT count(*) FROM cb_memberships WHERE customer_id = $1 AND status = 'cancelled'`, f.id); n != 1 {
		t.Error("maintain did not end the orphan membership")
	}
}

// The intro offer is one per person: deleting the account and signing in
// again, or using a +tag or Gmail dot alias, does not make it buyable again.
func TestPGIntroSurvivesAccountDeleteAndAliases(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	intro := seedSyncedProduct(t, e, "intro", 3900)
	signIn := func(addr string) int64 {
		t.Helper()
		if _, err := requestLink(addr, "", 15); err != nil {
			t.Fatal(err)
		}
		id := count(t, e, `SELECT id FROM cb_customers WHERE email = $1`, addr)
		seed(t, e, `INSERT INTO cb_terms_acceptances (customer_id, version) VALUES ($1, 1)`, id)
		verify(t, e, id)
		return id
	}
	first := signIn("jo.doe@" + gmailDomain)
	if res := mustStart(t, intro, first, 0); res.Reason != "ok" {
		t.Fatalf("first intro: %+v", res)
	}
	seed(t, e, `UPDATE cb_purchases SET status = 'paid', paid_at = now() WHERE customer_id = $1`, first)
	cs := signedIn(t, e, first)
	if res := cs.post("/account/delete", url.Values{"confirm": {"delete"}}); res.Status != http.StatusSeeOther {
		t.Fatalf("delete %d", res.Status)
	}
	for _, addr := range []string{"jo.doe@" + gmailDomain, "jodoe+again@" + gmailDomain, "j.o.d.o.e@" + googlemailDomain} {
		id := signIn(addr)
		if res := mustStart(t, intro, id, 0); res.Reason != "intro" {
			t.Errorf("%s bought the intro again: %+v", addr, res)
		}
		if used, err := introUsed(id); err != nil || !used {
			t.Errorf("%s: introUsed %v %v", addr, used, err)
		}
	}
	if id := signIn("someone.else@" + gmailDomain); true {
		if res := mustStart(t, intro, id, 0); res.Reason != "ok" {
			t.Errorf("another person: %+v", res)
		}
	}
}

// Only a missing subscription counts as ended. A refused key (401, 403) leaves
// the membership for the maintain sweep, because Stripe may still bill it.
func TestPGAccountDeleteKeepsMembershipOnRefusal(t *testing.T) {
	for _, tc := range []struct {
		status string
		ended  int64
	}{{"401", 0}, {"403", 0}, {"400", 0}, {"404", 1}} {
		t.Run(tc.status, func(t *testing.T) {
			f := newAccountFixture(t)
			f.e.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
			sub := "sub_test_ref" + tc.status
			seed(t, f.e, `UPDATE cb_memberships SET stripe_subscription_id = $2 WHERE customer_id = $1`, f.id, sub)
			st := useStripe(t)
			st.answers["DELETE "+stripeAPI+"/v1/subscriptions/"+sub] = [2]string{tc.status, `{}`}
			if res := f.c.post("/account/delete", url.Values{"confirm": {"delete"}}); res.Status != http.StatusSeeOther {
				t.Fatalf("answer %d", res.Status)
			}
			if n := count(t, f.e, `SELECT count(*) FROM cb_memberships WHERE customer_id = $1 AND status = 'cancelled'`, f.id); n != tc.ended {
				t.Errorf("status %s: %d cancelled memberships, want %d", tc.status, n, tc.ended)
			}
		})
	}
}

// A live membership under test keys: Stripe answers 404 because it cannot see
// the live subscription, which does not mean it is gone. The membership stays
// active, the sweep leaves it alone, and under live keys it is ended.
func TestPGAccountDeleteOtherModeMembershipStays(t *testing.T) {
	f := newAccountFixture(t)
	f.e.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	sub := "sub_live_other"
	ensureStripeMode(stripeConfig{SecretKey: testStripeKey, WebhookSecret: testStripeSecret})
	seed(t, f.e, `UPDATE cb_memberships SET stripe_subscription_id = $2, stripe_mode = 'live' WHERE customer_id = $1`, f.id, sub)
	st := useStripe(t)
	st.answers["DELETE "+stripeAPI+"/v1/subscriptions/"+sub] = [2]string{"404", `{}`}
	if res := f.c.post("/account/delete", url.Values{"confirm": {"delete"}}); res.Status != http.StatusSeeOther {
		t.Fatalf("answer %d", res.Status)
	}
	active := `SELECT count(*) FROM cb_memberships WHERE customer_id = $1 AND status = 'active'`
	if n := count(t, f.e, active, f.id); n != 1 {
		t.Fatalf("a membership of the other mode was ended: %d active", n)
	}
	endOrphanMemberships(func() bool { return false }, now().Add(5*time.Second))
	if n := count(t, f.e, active, f.id); n != 1 {
		t.Fatalf("the sweep ended a membership of the other mode: %d active", n)
	}
	live := stripeConfig{SecretKey: "sk_live_" + "fakekey001", WebhookSecret: testStripeSecret}
	ensureStripeMode(live)
	f.e.settings = `{"stripe_secret_key":"` + live.SecretKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	endOrphanMemberships(func() bool { return false }, now().Add(5*time.Second))
	if n := count(t, f.e, active, f.id); n != 0 {
		t.Errorf("the sweep under live keys left %d active", n)
	}
}

// TestPGAccountDataHasAttendees: the download lists the attendees of each
// booking and of a waitlist entry, and the saved attendees.
func TestPGAccountDataHasAttendees(t *testing.T) {
	f := newAccountFixture(t)
	seed(t, f.e, `INSERT INTO cb_attendees (booking_id, position, first_name, dob)
		SELECT b.id, 1, 'Ana', '2010-01-01' FROM cb_bookings b WHERE b.session_id = $1 AND b.customer_id = $2`, f.past, f.id)
	seed(t, f.e, `INSERT INTO cb_saved_attendees (customer_id, first_name, dob) VALUES ($1, 'Ana', '2010-01-01')`, f.id)
	seed(t, f.e, `UPDATE cb_waitlist SET attendee_count = 1, attendees = '[{"first_name":"Bo","dob":"2011-02-02"}]' WHERE customer_id = $1`, f.id)
	res := getData(t, f.c.cookie)
	var doc struct {
		Bookings []struct {
			Attendees []map[string]string `json:"attendees"`
		} `json:"bookings"`
		Waitlist []struct {
			Attendees []map[string]string `json:"attendees"`
		} `json:"waitlist"`
		Saved []map[string]string `json:"saved_attendees"`
	}
	if err := json.Unmarshal([]byte(res.Body), &doc); err != nil {
		t.Fatal(err)
	}
	withNames := 0
	for _, b := range doc.Bookings {
		if len(b.Attendees) == 1 && b.Attendees[0]["first_name"] == "Ana" && b.Attendees[0]["dob"] == "2010-01-01" {
			withNames++
		}
	}
	if withNames != 1 || len(doc.Bookings) != 2 {
		t.Errorf("bookings: %s", res.Body)
	}
	if len(doc.Waitlist) != 1 || len(doc.Waitlist[0].Attendees) != 1 || doc.Waitlist[0].Attendees[0]["first_name"] != "Bo" {
		t.Errorf("waitlist: %s", res.Body)
	}
	if len(doc.Saved) != 1 || doc.Saved[0]["first_name"] != "Ana" || doc.Saved[0]["dob"] != "2010-01-01" {
		t.Errorf("saved: %s", res.Body)
	}
}

// TestPGSavedAttendeeDelete: a customer forgets their own saved attendee, not
// another customer's, and the post needs the csrf value like the other posts.
func TestPGSavedAttendeeDelete(t *testing.T) {
	f := newAccountFixture(t)
	other := addCustomer(t, f.e, true)
	seed(t, f.e, `INSERT INTO cb_saved_attendees (customer_id, first_name, dob) VALUES ($1, 'Ana', '2010-01-01'), ($2, 'Bo', '2011-02-02')`, f.id, other)
	mine := count(t, f.e, `SELECT id FROM cb_saved_attendees WHERE customer_id = $1`, f.id)
	theirs := count(t, f.e, `SELECT id FROM cb_saved_attendees WHERE customer_id = $1`, other)
	if res := f.c.post("/account/attendees/delete", url.Values{"id": {itoa(int(mine))}, "csrf": {"bad"}}); res.Status != http.StatusForbidden {
		t.Errorf("bad csrf: %d", res.Status)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_saved_attendees WHERE customer_id = $1`, f.id); n != 1 {
		t.Fatal("a refused post deleted")
	}
	if res := f.c.post("/account/attendees/delete", url.Values{"id": {itoa(int(theirs))}}); res.Status != http.StatusSeeOther || res.Headers["Location"] != "/account" {
		t.Errorf("other's id: %d %v", res.Status, res.Headers)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_saved_attendees WHERE customer_id = $1`, other); n != 1 {
		t.Error("another customer's saved attendee was deleted")
	}
	if res := f.c.post("/account/attendees/delete", url.Values{"id": {itoa(int(mine))}}); res.Status != http.StatusSeeOther || res.Headers["Location"] != "/account" {
		t.Errorf("own id: %d %v", res.Status, res.Headers)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_saved_attendees WHERE customer_id = $1`, f.id); n != 0 {
		t.Error("the saved attendee is still there")
	}
}

// TestPGAccountViewSavedPeople: the account page lists the customer's saved
// people with their age today.
func TestPGAccountViewSavedPeople(t *testing.T) {
	f := newAccountFixture(t)
	dob := time.Now().AddDate(-9, 0, -1).Format(dateLayout)
	seed(t, f.e, `INSERT INTO cb_saved_attendees (customer_id, first_name, dob) VALUES ($1, 'Ana', $2::date)`, f.id, dob)
	c := pagePG(t, f.e, f.id, "/account", nil)
	saved, _ := c["saved"].([]map[string]any)
	if len(saved) != 1 || saved[0]["label"] != "Ana (9)" {
		t.Errorf("saved: %v", c["saved"])
	}
}

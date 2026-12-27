package main

import (
	"strings"
	"testing"
)

// daysBookRig is a hold of two desk days by a customer, a room with arrival
// text, and the signed token of the hold.
type daysBookRig struct {
	e    *pgEnvT
	d    deskDays
	cust int64
	pid  int64
	tok  string
	key  []byte
}

const rigArrival = "Door code 4711\nSecond floor"

func newDaysBookRig(t *testing.T, verified bool) *daysBookRig {
	t.Helper()
	e := openPG(t)
	hookEnv(e)
	withBookHost(t)
	r := &daysBookRig{e: e, d: seedDeskDays(t, e, 2, 4)}
	seed(t, e, `UPDATE cb_rooms SET arrival_text = $2 WHERE id = $1`, r.d.room, rigArrival)
	r.cust = addCustomer(t, e, false)
	if verified {
		verify(t, e, r.cust)
	}
	hold := mustHold(t, r.cust, r.d.dates)
	if hold.Reason != "ok" {
		t.Fatalf("%+v", hold)
	}
	r.pid = hold.PurchaseID
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	r.key, r.tok = key, signID(key, "hold", r.pid)
	return r
}

func (r *daysBookRig) content(t *testing.T, step string, sess *customerSession) map[string]any {
	t.Helper()
	c, err := daysBookContent(map[string]string{"step": step, "hold": r.tok}, sess, pgSettings(), r.key)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (r *daysBookRig) pay(t *testing.T) {
	t.Helper()
	seed(t, r.e, `UPDATE cb_purchases SET status = 'paid', paid_at = now() WHERE id = $1`, r.pid)
	seed(t, r.e, `UPDATE cb_bookings SET status = 'booked', hold_expires_at = NULL WHERE purchase_id = $1`, r.pid)
}

func ownerSess(r *daysBookRig) *customerSession {
	return &customerSession{CustomerID: r.cust, CSRF: "c5"}
}

func renderBook(t *testing.T, c map[string]any) string {
	t.Helper()
	return renderSection(t, "class_book", c)
}

func TestDaysBookDetailsOwner(t *testing.T) {
	r := newDaysBookRig(t, true)
	c := r.content(t, "details", ownerSess(r))
	out := renderBook(t, c)
	has(t, "details", out, []string{"Your desk days", "2 days, EUR 50", "Free to cancel until", "Held until",
		`name="terms"`, "I accept the house rules (version 1)", `action="/p/class-booking/checkout"`, `name="hold" value="` + r.tok + `"`,
		`name="csrf" value="c5"`, "Pay EUR 50", "Pay at the desk"}, "Door code", "Use 2 day")
	// terms accepted: no checkbox; day credits enough: the credits button
	seed(t, r.e, `INSERT INTO cb_terms_acceptances (customer_id, version) VALUES ($1, 1)`, r.cust)
	seed(t, r.e, `INSERT INTO cb_products (name, kind, price_cents, currency, applies_to, credits) VALUES ('Day pack', 'pack', 20000, 'EUR', 'kind:day', 2)`)
	seed(t, r.e, `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, credits, paid_at)
		SELECT $1, max(id), 20000, 'EUR', 'stripe', 'paid', 2, now() FROM cb_products`, r.cust)
	seed(t, r.e, `INSERT INTO cb_credits (customer_id, delta, reason, purchase_id) SELECT $1, 2, 'purchase', max(id) FROM cb_purchases`, r.cust)
	out = renderBook(t, r.content(t, "details", ownerSess(r)))
	has(t, "credits", out, []string{"Use 2 day credits"}, `name="terms"`)
}

func TestDaysBookDetailsOtherCustomer(t *testing.T) {
	r := newDaysBookRig(t, true)
	other := addCustomer(t, r.e, true)
	verify(t, r.e, other)
	c := r.content(t, "details", &customerSession{CustomerID: other, CSRF: "x9"})
	out := renderBook(t, c)
	has(t, "other", out, []string{"This hold has ended."}, `name="hold"`, "Pay EUR", r.tok, "EUR 50")
	// a signed-out visitor with a verified owner's token sees a sign-in link, nothing of the hold
	out = renderBook(t, r.content(t, "details", nil))
	has(t, "anonymous", out, []string{"Sign in"}, `name="hold"`, "Pay EUR", "EUR 50")
}

func TestDaysBookDetailsGuest(t *testing.T) {
	r := newDaysBookRig(t, false)
	out := renderBook(t, r.content(t, "details", nil))
	has(t, "guest", out, []string{"Pay EUR 50", `name="ft"`, `name="terms"`}, `name="csrf"`, "Pay at the desk", "day credits")
	// the hold lapsed: a link back to the strip with the dates
	seed(t, r.e, `UPDATE cb_bookings SET hold_expires_at = now() - interval '1 minute' WHERE purchase_id = $1`, r.pid)
	out = renderBook(t, r.content(t, "details", nil))
	has(t, "lapsed", out, []string{"This hold has ended.", `href="/day-pass?dates=` + r.d.dates[0] + `,` + r.d.dates[1] + `"`}, "Pay EUR")
}

func TestDaysBookBookedOwnerSeesArrival(t *testing.T) {
	r := newDaysBookRig(t, true)
	if out := renderBook(t, r.content(t, "booked", ownerSess(r))); !strings.Contains(out, "We are waiting for the payment.") || strings.Contains(out, "Door code") {
		t.Errorf("unpaid: %s", out)
	}
	r.pay(t)
	out := renderBook(t, r.content(t, "booked", ownerSess(r)))
	has(t, "owner", out, []string{"You're booked", "Desk room", "Door code 4711", "Second floor", "cb-arrival", "/p/class-booking/ics/", "08:00 to 19:00"}, "in your email")
	// no arrival text: the owner's default fills in, else nothing
	seed(t, r.e, `UPDATE cb_rooms SET arrival_text = NULL WHERE id = $1`, r.d.room)
	has(t, "empty", renderBook(t, r.content(t, "booked", ownerSess(r))), nil, "cb-arrival")
}

func TestDaysBookBookedHidesArrival(t *testing.T) {
	r := newDaysBookRig(t, false)
	r.pay(t)
	for name, sess := range map[string]*customerSession{"guest": nil} {
		out := renderBook(t, r.content(t, "booked", sess))
		has(t, name, out, []string{"Your booking details are in your email.", "/p/class-booking/ics/"}, "Door code", "Second floor", "cb-arrival")
	}
	// a signed-in other customer gets nothing of it either
	other := addCustomer(t, r.e, true)
	verify(t, r.e, other)
	out := renderBook(t, r.content(t, "booked", &customerSession{CustomerID: other}))
	has(t, "other", out, []string{"This hold has ended."}, "Door code", "ics")
	// a bad token
	c, err := daysBookContent(map[string]string{"step": "booked", "hold": "1.deadbeef"}, nil, pgSettings(), r.key)
	if err != nil || !strings.Contains(renderBook(t, c), "This hold has ended.") {
		t.Errorf("bad token: %v %v", c, err)
	}
}

func TestDaysBookBookedAfterCredits(t *testing.T) {
	r := newDaysBookRig(t, true)
	seed(t, r.e, `INSERT INTO cb_terms_acceptances (customer_id, version) VALUES ($1, 1)`, r.cust)
	seed(t, r.e, `INSERT INTO cb_products (name, kind, price_cents, currency, applies_to, credits) VALUES ('Day pack', 'pack', 20000, 'EUR', 'kind:day', 2)`)
	seed(t, r.e, `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, credits, paid_at)
		SELECT $1, max(id), 20000, 'EUR', 'stripe', 'paid', 2, now() FROM cb_products`, r.cust)
	seed(t, r.e, `INSERT INTO cb_credits (customer_id, delta, reason, purchase_id) SELECT $1, 2, 'purchase', max(id) FROM cb_purchases`, r.cust)
	res, err := convertHold(r.pid, r.cust, "credit", pgSettings())
	if err != nil || res.Reason != "ok" {
		t.Fatalf("%+v %v", res, err)
	}
	out := renderBook(t, r.content(t, "booked", ownerSess(r)))
	has(t, "paid with credits", out, []string{"You're booked", "Door code 4711"})
	if n := strings.Count(out, "/p/class-booking/ics/"); n != 2 {
		t.Errorf("%d calendar links, want 2", n)
	}
}

func TestDaysBookStepDays(t *testing.T) {
	r := newDaysBookRig(t, true)
	q := map[string]string{"step": "days", "dates": r.d.dates[0] + "," + r.d.dates[1]}
	c, err := daysBookContent(q, nil, pgSettings(), r.key)
	if err != nil {
		t.Fatal(err)
	}
	has(t, "guest days", renderBook(t, c), []string{`action="/p/class-booking/days/hold"`, `name="dates" value="` + q["dates"] + `"`, `name="email"`, `name="action" value="hold"`, "2 days, EUR 50"})
	c, _ = daysBookContent(map[string]string{"step": "days"}, nil, pgSettings(), r.key)
	has(t, "no dates", renderBook(t, c), []string{"Pick your days first."}, "<form")
}

func TestDaysBookBookedAfterDesk(t *testing.T) {
	r := newDaysBookRig(t, true)
	seed(t, r.e, `INSERT INTO cb_terms_acceptances (customer_id, version) VALUES ($1, 1)`, r.cust)
	if res := convertTo(t, r.pid, r.cust, "desk", true); res.Reason != "ok" {
		t.Fatalf("%+v", res)
	}
	out := renderBook(t, r.content(t, "booked", ownerSess(r)))
	has(t, "desk", out, []string{"You're booked", "Door code 4711"}, "This hold has ended.")
}

func TestDaysBookBookedIgnoresOtherBookings(t *testing.T) {
	r := newDaysBookRig(t, true)
	seed(t, r.e, `UPDATE cb_purchases SET status = 'expired' WHERE id = $1`, r.pid)
	seed(t, r.e, `UPDATE cb_bookings SET status = 'cancelled', hold_expires_at = NULL WHERE hold_id = $1`, r.pid)
	// a later credit-paid day of the same customer must not show under the old hold
	seed(t, r.e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
		SELECT id, $2, starts_at, ends_at, 'booked', 'credit' FROM cb_sessions WHERE id = $1`, r.d.sessions[0], r.cust)
	out := renderBook(t, r.content(t, "booked", ownerSess(r)))
	has(t, "old hold", out, []string{"This hold has ended."}, "You're booked", "/p/class-booking/ics/")
}

// The details of a hold a plan covers in part or in full, and the step before it.
func TestDaysBookPlanLines(t *testing.T) {
	for name, tc := range map[string]struct {
		left int
		want []string
		not  string
	}{
		"mixed":   {1, []string{"1 desk day from your plan", "2 days by card", "To pay", "EUR 40", "Pay EUR 40"}, "Book days"},
		"covered": {3, []string{"3 desk days from your plan", "To pay", "EUR 0", "Book days"}, "Pay EUR"},
	} {
		t.Run(name, func(t *testing.T) {
			r, tok := dayHoldRig(t, tc.left)
			key, _ := signingKey()
			sess := &customerSession{CustomerID: r.cust.id, CSRF: "c5"}
			c, err := daysBookContent(map[string]string{"step": "details", "hold": tok}, sess, pgSettings(), key)
			if err != nil {
				t.Fatal(err)
			}
			out := renderBook(t, c)
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("missing %q in\n%s", w, out)
				}
			}
			if strings.Contains(out, tc.not) {
				t.Errorf("unexpected %q", tc.not)
			}
		})
	}
}

func TestDaysStepPlanLines(t *testing.T) {
	r, _ := dayHoldRig(t, 0)
	seed(t, r.e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, expires_at)
		SELECT $1, 'day', 2, 'purchase', max(id), now() + interval '20 days' FROM cb_purchases WHERE membership_id IS NOT NULL`, r.cust.id)
	key, _ := signingKey()
	q := map[string]string{"step": "days", "dates": strings.Join(r.d.dates[:3], ",")}
	c, err := daysBookContent(q, &customerSession{CustomerID: r.cust.id, CSRF: "c5"}, pgSettings(), key)
	if err != nil {
		t.Fatal(err)
	}
	out := renderBook(t, c)
	for _, w := range []string{"3 days at member rate", "EUR 60", "From your included days", "-2 days", "To pay", "EUR 20", "You have 2 of 2 desk days left in"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in\n%s", w, out)
		}
	}
	anon, _ := daysBookContent(q, nil, pgSettings(), key)
	if anon["allowance"] != nil {
		t.Error("anonymous visitors see plan lines")
	}
}

package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const (
	paidSessionCell = `{"session_id":"cs_test_old1","payment_intent":"pi_test_1","kind":"deposit","amount_cents":51600}`
	cancelledSQLHas = "UPDATE stay_bookings SET status = 'cancelled'"
)

// cancelHostT is a payHost whose booking is confirmed and paid in full, with a
// paid session in the books and a Stripe that refunds. The cancellation
// statement flips the booking to cancelled, as the database does.
type cancelHostT struct {
	*payHostT
	paid string // answer of the paid session lookup
}

func newCancelHost(t *testing.T, mods ...string) *cancelHostT {
	h := &cancelHostT{payHostT: newPayHost(t), paid: paidSessionCell}
	h.booking = confirmedCell(mods...)
	h.answers[refundsURL] = [2]string{"200", `{"id":"re_test_1"}`}
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			return `{"url":"` + siteURL + `/book"}`, nil
		}
		return roomsList, nil
	}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM stay_payments WHERE booking_id = $1 AND status = 'paid'"):
			if h.paid == `null` {
				return `[]`, nil
			}
			return "[" + h.paid + "]", nil
		case strings.Contains(c.sql, cancelledSQLHas):
			h.booking = strings.Replace(h.booking, `"status":"confirmed"`, `"status":"cancelled"`, 1)
			return `{"done":true}`, nil
		}
		return inner(c)
	}
	return h
}

func (h *cancelHostT) refunds() []fetched {
	var out []fetched
	for _, f := range h.fetches {
		if f.method+" "+f.url == refundsURL {
			out = append(out, f)
		}
	}
	return out
}

func cancelPost(extra url.Values) sdk.HTTPRequest {
	v := url.Values{"t": {detailToken()}, "intent": {"cancel"}}
	for k, vals := range extra {
		v[k] = vals
	}
	r := formReq(v.Encode(), map[string]string{"origin": siteURL})
	r.Pattern, r.Path = routeCancel, routeCancel
	return r
}

func atDay(t *testing.T, y int, m time.Month, d int) {
	t.Helper()
	old := now
	t.Cleanup(func() { now = old })
	now = func() time.Time { return time.Date(y, m, d, 9, 0, 0, 0, time.UTC) }
}

func TestCancelRefundsOnce(t *testing.T) {
	h := newCancelHost(t)
	for i := 0; i < 2; i++ { // a double click
		loc := post(t, cancelPost(nil))
		if loc.Get("_path") != "/my-booking" || loc.Get("step") != stepCancelled || loc.Get("t") != detailToken() {
			t.Fatalf("post %d: location = %v", i+1, loc)
		}
	}
	refunds := h.refunds()
	if len(refunds) != 1 {
		t.Fatalf("%d refund calls, want 1: %v", len(refunds), h.order)
	}
	f, _ := url.ParseQuery(refunds[0].body)
	if f.Get("amount") != "51600" || f.Get("payment_intent") != "pi_test_1" || refunds[0].headers["Idempotency-Key"] != idemKey("sbtestpay01", "refund") {
		t.Errorf("refund form %v headers %v", f, refunds[0].headers)
	}
	done := h.statements(cancelledSQLHas)
	if len(done) != 1 || done[0].args[1] != int64(51600) || done[0].args[2] != `[{"session":"cs_test_old1","cents":51600,"refund":"re_test_1"}]` {
		t.Fatalf("bookkeeping = %+v", done)
	}
	// The refund is stored before the mails are queued.
	var wrote, mailed int
	for i, c := range h.dbCalls() {
		switch {
		case strings.Contains(c.sql, cancelledSQLHas):
			wrote = i
		case strings.Contains(c.sql, "INSERT INTO stay_mail_queue") && mailed == 0:
			mailed = i
		}
	}
	if mailed < wrote {
		t.Error("a mail was queued before the refund was stored")
	}
	if k := h.mailKinds(); len(k) != 2 || k[0] != mailCancel || k[1] != mailOwnerCancel {
		t.Errorf("mails = %v", k)
	}
	if len(h.statements("DELETE FROM stay_nights")) != 1 || !strings.Contains(h.statements("DELETE FROM stay_nights")[0].sql, "WHERE booking_id = (SELECT id FROM u)") {
		t.Error("the nights are released only for this booking, in the same statement")
	}
}

func TestCancelStripeErrorKeepsBooking(t *testing.T) {
	h := newCancelHost(t)
	h.answers[refundsURL] = [2]string{"500", `{}`}
	loc := post(t, cancelPost(nil))
	if loc.Get("step") != stepTryAgain {
		t.Fatalf("location = %v", loc)
	}
	if len(h.statements(cancelledSQLHas)) != 0 || len(h.statements("stay_nights")) != 0 || len(h.mailKinds()) != 0 {
		t.Error("the booking changed after a failed refund")
	}
	if rel := h.statements("cancel_claimed_at = NULL WHERE id = $1 AND status = 'confirmed'"); len(rel) != 1 {
		t.Error("the claim was not released, the guest could not retry")
	}
	// The retry sends the same idempotency key, so Stripe answers with one refund.
	h.answers[refundsURL] = [2]string{"200", `{"id":"re_test_1"}`}
	if loc := post(t, cancelPost(nil)); loc.Get("step") != stepCancelled {
		t.Fatalf("retry: %v", loc)
	}
	r := h.refunds()
	if len(r) != 2 || r[0].headers["Idempotency-Key"] != r[1].headers["Idempotency-Key"] {
		t.Errorf("refund calls = %+v", r)
	}
}

func TestCancelPayAtHotelNoStripe(t *testing.T) {
	h := newCancelHost(t, `"paid_cents":51600`, `"paid_cents":0`, `"pay_now_cents":51600`, `"pay_now_cents":0`, `"balance_cents":0`, `"balance_cents":51600`)
	if loc := post(t, cancelPost(nil)); loc.Get("step") != stepCancelled {
		t.Fatalf("location = %v", loc)
	}
	h.noStripe(t)
	done := h.statements(cancelledSQLHas)
	if len(done) != 1 || done[0].args[1] != int64(0) || done[0].args[2] != "[]" || len(h.statements("FROM stay_payments WHERE booking_id = $1 AND status = 'paid'")) != 0 {
		t.Errorf("bookkeeping = %+v", done)
	}
	if len(h.mailKinds()) != 2 {
		t.Errorf("mails = %v", h.mailKinds())
	}
}

func TestCancelNonRefundable(t *testing.T) {
	h := newCancelHost(t, `"cancel_deadline":"2027-06-05"`, `"cancel_deadline":""`)
	if loc := post(t, cancelPost(nil)); loc.Get("step") != stepCancelled {
		t.Fatalf("location = %v", loc)
	}
	h.noStripe(t)
	done := h.statements(cancelledSQLHas)
	if len(done) != 1 || done[0].args[1] != int64(0) || !strings.Contains(done[0].sql, "DELETE FROM stay_nights") {
		t.Errorf("a non-refundable cancel refunds 0 and releases the nights: %+v", done)
	}
}

func TestCancelDepositRefundsWhatWasPaid(t *testing.T) {
	h := newCancelHost(t, `"paid_cents":51600`, `"paid_cents":15480`, `"balance_cents":0`, `"balance_cents":36120`)
	post(t, cancelPost(nil))
	if r := h.refunds(); len(r) != 1 || !strings.Contains(r[0].body, "amount=15480") {
		t.Errorf("refunds = %+v", r)
	}
}

func TestCancelAfterDeadlineRefused(t *testing.T) {
	h := newCancelHost(t)
	atDay(t, 2027, 6, 6)
	loc := post(t, cancelPost(nil))
	if loc.Get("_path") != "/my-booking" || loc.Get("step") != "" {
		t.Fatalf("location = %v", loc)
	}
	h.noStripe(t)
	if len(h.statements(cancelledSQLHas)) != 0 || len(h.statements("cancel_claimed_at = now()")) != 0 {
		t.Error("a refused cancel changed the booking")
	}
}

func TestCancelAfterCheckInRefusedWhenNonRefundable(t *testing.T) {
	h := newCancelHost(t, `"cancel_deadline":"2027-06-05"`, `"cancel_deadline":""`)
	atDay(t, 2027, 6, 20)
	if loc := post(t, cancelPost(nil)); loc.Get("step") != "" || len(h.statements(cancelledSQLHas)) != 0 {
		t.Errorf("location = %v", loc)
	}
}

func TestCancelRefusedByLibraryWhenRuleDenies(t *testing.T) {
	// cancelBooking applies the rule itself, for callers other than the route.
	h := newCancelHost(t)
	atDay(t, 2027, 6, 6)
	res, err := cancelBooking(4, "guest")
	if err != nil || res.Outcome != cancelRefused {
		t.Fatalf("res = %+v %v", res, err)
	}
	h.noStripe(t)
	if len(h.statements("cancel_claimed_at = NULL")) != 1 {
		t.Error("the claim stayed")
	}
}

func TestAskUsSendsHotelMail(t *testing.T) {
	h := newCancelHost(t)
	atDay(t, 2027, 6, 6)
	loc := post(t, cancelPost(url.Values{"intent": {"ask"}, "message": {"  Could we move\nby a day?  "}}))
	if loc.Get("_path") != "/my-booking" || loc.Get("step") != stepAsked || loc.Get("t") != detailToken() {
		t.Fatalf("location = %v", loc)
	}
	q := h.statements("INSERT INTO stay_mail_queue")
	if len(q) != 1 || q[0].args[0] != mailAsk || q[0].args[1] != int64(4) || q[0].args[2] != "Could we move by a day?" {
		t.Fatalf("queue = %+v", q)
	}
	h.noStripe(t)
	if len(h.statements(cancelledSQLHas)) != 0 || len(h.statements("UPDATE stay_bookings")) != 0 {
		t.Error("asking changed the booking")
	}
	for _, l := range h.logs {
		if strings.Contains(l, "Could we") {
			t.Errorf("the message was logged: %q", l)
		}
	}
}

func TestAskRefusedBeforeDeadline(t *testing.T) {
	h := newCancelHost(t)
	loc := post(t, cancelPost(url.Values{"intent": {"ask"}, "message": {"hello"}}))
	if loc.Get("step") != "" || len(h.mailKinds()) != 0 {
		t.Errorf("location = %v mails %v", loc, h.mailKinds())
	}
}

func TestAskMessageRules(t *testing.T) {
	for name, msg := range map[string]string{"empty": "", "blank": "  \t ", "too long": strings.Repeat("é", 501)} {
		h := newCancelHost(t)
		atDay(t, 2027, 6, 6)
		loc := post(t, cancelPost(url.Values{"intent": {"ask"}, "message": {msg}}))
		if loc.Get("step") != "" || len(h.mailKinds()) != 0 {
			t.Errorf("%s: location %v mails %v", name, loc, h.mailKinds())
		}
	}
	h := newCancelHost(t)
	atDay(t, 2027, 6, 6)
	if loc := post(t, cancelPost(url.Values{"intent": {"ask"}, "message": {strings.Repeat("é", 500)}})); loc.Get("step") != stepAsked || len(h.mailKinds()) != 1 {
		t.Errorf("500 runes are allowed: %v", loc)
	}
}

func TestCancelUnknownIntent(t *testing.T) {
	h := newCancelHost(t)
	loc := post(t, cancelPost(url.Values{"intent": {"refund-me"}}))
	if loc.Get("_path") != "/my-booking" || loc.Get("step") != "" || loc.Get("t") != detailToken() {
		t.Fatalf("location = %v", loc)
	}
	h.noStripe(t)
	if len(h.statements("UPDATE stay_bookings")) != 0 {
		t.Error("an unknown intent changed the booking")
	}
}

func TestCancelNoIntentCancels(t *testing.T) {
	h := newCancelHost(t)
	r := formReq("t="+detailToken(), map[string]string{"origin": siteURL})
	r.Pattern, r.Path = routeCancel, routeCancel
	if loc := post(t, r); loc.Get("step") != stepCancelled || len(h.refunds()) != 1 {
		t.Errorf("location = %v", loc)
	}
}

func TestCancelBadToken(t *testing.T) {
	good := detailToken()
	for name, tok := range map[string]string{
		"tampered":     good[:len(good)-1] + "0",
		"ics token":    signCode(testKeyBytes(), kindICS, detailSecret),
		"other secret": signCode(testKeyBytes(), kindBooking, strings.Repeat("2", 32)),
		"junk":         "nope",
		"empty":        "",
	} {
		h := newCancelHost(t)
		inner := h.answer
		h.answer = func(c call) (string, error) {
			if strings.Contains(c.sql, "FROM stay_bookings b") && c.args[0] != detailSecret {
				return `null`, nil
			}
			return inner(c)
		}
		loc := post(t, cancelPost(url.Values{"t": {tok}}))
		if loc.Get("_path") != "/my-booking" || loc.Get("t") != tok || loc.Get("step") != "" {
			t.Errorf("%s: location = %v", name, loc)
		}
		h.noStripe(t)
		if len(h.statements("UPDATE stay_bookings")) != 0 || len(h.mailKinds()) != 0 {
			t.Errorf("%s: a bad token changed something", name)
		}
	}
}

func TestCancelFormRules(t *testing.T) {
	cases := map[string]struct {
		r    sdk.HTTPRequest
		want int
	}{
		"json":      {formReq("t=x", map[string]string{"content-type": "application/json"}), 415},
		"too large": {formReq("t="+strings.Repeat("x", 16<<10), nil), 413},
		"origin":    {formReq("t=x", map[string]string{"origin": "https://evil.example"}), 403},
	}
	for name, c := range cases {
		h := newCancelHost(t)
		c.r.Method, c.r.Pattern, c.r.Path = http.MethodPost, routeCancel, routeCancel
		res, err := serve(c.r)
		if err != nil || res.Status != c.want {
			t.Errorf("%s: %+v %v, want %d", name, res, err, c.want)
		}
		if n := len(h.statements("stay_")); n != 0 {
			t.Errorf("%s: %d statements", name, n)
		}
	}
}

// Guests cancel and ask without Stripe keys, whatever Allow pay at hotel says,
// as the manage page lets them.
func TestCancelWorksWithoutKeys(t *testing.T) {
	h := newCancelHost(t, `"paid_cents":51600`, `"paid_cents":0`)
	h.settings = `{}`
	loc := post(t, cancelPost(nil))
	if loc.Get("_path") != "/my-booking" || loc.Get("step") != stepCancelled {
		t.Fatalf("location = %v", loc)
	}
	if len(h.statements(cancelledSQLHas)) != 1 {
		t.Error("the booking was not cancelled")
	}
	h.noStripe(t)
}

func TestAskUsWorksWithoutKeys(t *testing.T) {
	h := newCancelHost(t)
	h.settings = `{}`
	atDay(t, 2027, 6, 6)
	loc := post(t, cancelPost(url.Values{"intent": {"ask"}, "message": {"hello"}}))
	if loc.Get("step") != stepAsked || len(h.mailKinds()) != 1 || h.mailKinds()[0] != mailAsk {
		t.Errorf("location = %v, mails = %v", loc, h.mailKinds())
	}
	h.noStripe(t)
}

func TestRefundWithoutKeysTriesAgain(t *testing.T) {
	h := newCancelHost(t)
	h.settings = `{}`
	loc := post(t, cancelPost(nil))
	if loc.Get("step") != stepTryAgain || len(h.statements(cancelledSQLHas)) != 0 {
		t.Fatalf("location = %v", loc)
	}
	if len(h.statements("cancel_claimed_at = NULL")) != 1 {
		t.Error("the claim stayed")
	}
	h.noStripe(t)
}

func TestCancelPaidWithoutPaymentIntentAlertsOwner(t *testing.T) {
	h := newCancelHost(t)
	h.paid = `null`
	loc := post(t, cancelPost(nil))
	if loc.Get("step") != stepTryAgain || len(h.statements(cancelledSQLHas)) != 0 {
		t.Fatalf("location = %v", loc)
	}
	if k := h.mailKinds(); len(k) != 1 || k[0] != mailOwnerAlert {
		t.Errorf("mails = %v", k)
	}
	h.noStripe(t)
}

func TestManifestCancelRouteIsTheOnlyOne(t *testing.T) {
	m := loadManifest(t)
	var cancel int
	for _, r := range m.Routes {
		if r.Path == "/my-booking/cancel" && r.Method == "POST" && r.Public {
			cancel++
		}
		if r.Path == "/cancel" || r.Path == "/ask" || strings.HasSuffix(r.Path, "/ask") || (strings.HasSuffix(r.Path, "/cancel") && r.Path != "/my-booking/cancel") {
			t.Errorf("route %s is not in the contract", r.Path)
		}
	}
	if cancel != 1 {
		t.Errorf("%d cancel routes, want exactly one for cancel and ask", cancel)
	}
}

func TestCancelSQLShape(t *testing.T) {
	for _, sql := range []string{claimCancelSQL, cancelledSQL} {
		assertGuardWords(t, sql)
	}
	if !strings.Contains(claimCancelSQL, "status = 'confirmed'") || !strings.Contains(claimCancelSQL, "cancel_claimed_at IS NULL") {
		t.Error("the claim must be one guarded update")
	}
}

// confirmedPG is a booking confirmed and paid on real Postgres, with a
// cancellation deadline in the future (the fixture's plan is non-refundable).
func confirmedPG(t *testing.T, s *pgShop, rt string, plan int64, in, out, session string) int64 {
	t.Helper()
	id, _, _ := pgBooking(t, s.pgEnvT, rt, plan, in, out, nil)
	seed(t, s.pgEnvT, `UPDATE stay_bookings SET cancel_deadline = '2027-05-20', pay_code = $2 WHERE id = $1`, id, "sbpg"+session)
	if err := recordPayment(id, session, "https://checkout.stripe.com/c/pay/"+session, 20000, "EUR", payKindDeposit); err != nil {
		t.Fatal(err)
	}
	if got, err := confirmBooking(id, 20000, "EUR"); err != nil || got != outConfirmed {
		t.Fatalf("confirm = %q %v", got, err)
	}
	if err := markPaymentPaid(id, session, "pi_"+session[3:]); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPGCancelRefundsOnceAndReleasesOwnNights(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 2)
	id := confirmedPG(t, s, rt, plan, "2027-06-01", "2027-06-03", "cs_test_pg1")
	other := confirmedPG(t, s, rt, plan, "2027-06-01", "2027-06-03", "cs_test_pg2")

	// Only one claim wins, however many cancel at once.
	var wins int64
	done := make(chan bool)
	for i := 0; i < 8; i++ {
		go func() { ok, err := claimCancel(id); done <- ok && err == nil }()
	}
	for i := 0; i < 8; i++ {
		if <-done {
			wins++
		}
	}
	if wins != 1 {
		t.Fatalf("%d claims won, want 1", wins)
	}
	if res, err := cancelBooking(id, "guest"); err != nil || res.Outcome != cancelBusy {
		t.Fatalf("a claimed booking: %+v %v", res, err)
	}
	releaseCancel(id)

	res, err := cancelBooking(id, "guest")
	if err != nil || res.Outcome != cancelDone || res.Refunded != 20000 {
		t.Fatalf("cancel = %+v %v", res, err)
	}
	if res, err := cancelBooking(id, "guest"); err != nil || res.Outcome != cancelRefused {
		t.Errorf("second cancel = %+v %v", res, err)
	}
	if len(s.fetches) != 1 || s.fetches[0] != refundsURL {
		t.Errorf("fetches = %v", s.fetches)
	}
	b := s.view(t, id)
	if b.Status != "cancelled" || b.RefundedCents != 20000 || b.PaidCents != 20000 {
		t.Errorf("booking = %+v", b)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE booking_id = $1 AND status = 'refunded' AND refund_id = 're_test_1' AND refunded_cents = 20000`, id); n != 1 {
		t.Error("payment not marked refunded")
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_nights WHERE booking_id = $1`, id); n != 0 {
		t.Errorf("%d nights left for the cancelled booking", n)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_nights WHERE booking_id = $1`, other); n != 2 {
		t.Errorf("the other booking has %d nights, want 2", n)
	}
	if o := s.view(t, other); o.Status != "confirmed" || o.RefundedCents != 0 {
		t.Errorf("other booking = %+v", o)
	}
	var kinds []string
	if err := dbJSON(`SELECT coalesce(jsonb_agg(kind ORDER BY id), '[]'::jsonb) FROM stay_mail_queue WHERE kind IN ('cancel', 'owner_cancel')`, &kinds); err != nil || strings.Join(kinds, ",") != "cancel,owner_cancel" {
		t.Errorf("mails = %v %v", kinds, err)
	}
	// The room is bookable again.
	if h, err := hold(stayReq(rt, plan, "2027-06-01", "2027-06-03")); err != nil || h.Status != "held" {
		t.Errorf("the released room: %+v %v", h, err)
	}
}

func TestCancelRefusesForeignOrigin(t *testing.T) {
	h := newCancelHost(t)
	r := cancelPost(nil)
	r.Headers["origin"] = "https://evil.example"
	if res, _ := serve(r); res.Status != http.StatusForbidden {
		t.Errorf("foreign origin: %d", res.Status)
	}
	// Nor can a site address that is not known vouch for any Origin.
	h.entities = func(string, map[string]any) (string, error) { return `{}`, nil }
	if res, _ := serve(cancelPost(nil)); res.Status != http.StatusForbidden {
		t.Errorf("unknown site address: %d", res.Status)
	}
	h.noStripe(t)
	if len(h.statements("UPDATE stay_bookings")) != 0 {
		t.Error("a refused post changed a booking")
	}
}

func TestCancelKeylessPayAtHotel(t *testing.T) {
	h := newCancelHost(t, `"paid_cents":51600`, `"paid_cents":0`, `"pay_now_cents":51600`, `"pay_now_cents":0`, `"balance_cents":0`, `"balance_cents":51600`)
	h.settings = keylessSettings
	if loc := post(t, cancelPost(nil)); loc.Get("step") != stepCancelled {
		t.Fatalf("location = %v", loc)
	}
	h.noStripe(t)
	if len(h.statements(cancelledSQLHas)) != 1 {
		t.Error("the booking was not cancelled")
	}
}

func TestRefundPlan(t *testing.T) {
	dep := paidSession{SessionID: "cs_d", PaymentIntent: "pi_d", Kind: payKindDeposit, Amount: 20000}
	bal := paidSession{SessionID: "cs_b", PaymentIntent: "pi_b", Kind: payKindBalance, Amount: 30000}
	cases := []struct {
		name   string
		amount int64
		paid   []paidSession
		want   []int64
	}{
		{"spans both", 50000, []paidSession{bal, dep}, []int64{30000, 20000}},
		{"less than the balance", 10000, []paidSession{bal, dep}, []int64{10000}},
		{"into the deposit", 35000, []paidSession{bal, dep}, []int64{30000, 5000}},
		{"only the deposit", 20000, []paidSession{dep}, []int64{20000}},
		{"zero", 0, []paidSession{bal, dep}, nil},
		{"nothing paid", 100, nil, nil},
	}
	for _, c := range cases {
		parts := refundPlan(c.amount, c.paid)
		if len(parts) != len(c.want) {
			t.Errorf("%s: %+v", c.name, parts)
			continue
		}
		for i, p := range parts {
			if p.Cents != c.want[i] {
				t.Errorf("%s: part %d = %d, want %d", c.name, i, p.Cents, c.want[i])
			}
		}
	}
	if refundable(refundPlan(50000, []paidSession{dep}), 50000) {
		t.Error("a plan short of the amount must not be refundable")
	}
	if refundKey("sbx", payKindDeposit) != "sb-sbx-refund" || refundKey("sbx", payKindBalance) != "sb-sbx-refund-balance" {
		t.Error("idempotency keys")
	}
}

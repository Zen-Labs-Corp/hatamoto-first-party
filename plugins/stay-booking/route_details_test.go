package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const (
	siteURL      = "https://hotel.example"
	sessionOK    = `{"id":"cs_test_new1","url":"https://checkout.stripe.com/c/pay/cs_test_new1"}`
	stripeSess   = "POST https://api.stripe.com/v1/checkout/sessions"
	stripeOldGet = "GET https://api.stripe.com/v1/checkout/sessions/cs_test_old1"
)

// payHostT is flowHost plus a Stripe that answers http.fetch by "METHOD url",
// and a log of the order in which the plugin extended the hold and called
// Stripe.
type payHostT struct {
	*flowHostT
	answers    map[string][2]string
	fetches    []fetched
	order      []string
	extends    []bool // answers of successive hold extensions, then true
	extendArgs [][]any
	open       string   // answer of the open payment lookup
	openAfter  string   // what it answers once a payment row was recorded
	outcome    string   // answer of confirmBooking
	outcomes   []string // answers of the first confirmations, then outcome
	seen       string   // answer of the webhook event lookup
	dbErr      error    // returned by the webhook event lookup
	hotelCount string   // answer of the pay at hotel count of the address
	opens      string   // answer of the list of every open payment
	paying     string   // answer of who a paid session of a confirmed booking is for
	kind       string   // answer of the kind of a session of the booking
}

// heldBookingCell is the Screen 4 booking with the columns the routes read.
func heldBookingCell(mods ...string) string {
	s := strings.Replace(screen4Booking, `"status":"held",`, `"status":"held","hold_id":7,"pay_code":"sbtestpay01",`, 1)
	for i := 0; i+1 < len(mods); i += 2 {
		s = strings.Replace(s, mods[i], mods[i+1], 1)
	}
	return s
}

func newPayHost(t *testing.T, mods ...string) *payHostT {
	h := &payHostT{flowHostT: flowHost(t), answers: map[string][2]string{stripeSess: {"200", sessionOK}},
		open: `null`, outcome: `{"outcome":"confirmed"}`, seen: `false`, opens: `[]`, paying: `"own"`, kind: `"deposit"`, hotelCount: `0`}
	h.booking = heldBookingCell(mods...)
	h.held = `{"held":true,"hold_id":8,"code":"ABCDEFGHJK","unit_id":12,"expires_at":"2027-05-10T10:30:00Z"}`
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "UPDATE stay_holds SET expires_at = GREATEST"):
			h.order = append(h.order, "extend")
			h.extendArgs = append(h.extendArgs, c.args)
			ok := true
			if len(h.extends) > 0 {
				ok, h.extends = h.extends[0], h.extends[1:]
			}
			return `{"extended":` + strconv.FormatBool(ok) + `}`, nil
		case strings.Contains(c.sql, "INSERT INTO stay_payments"):
			if h.openAfter != "" {
				h.open = h.openAfter
			}
			return `null`, nil
		case strings.Contains(c.sql, "UPDATE stay_payments SET status = 'expired'"):
			h.open = `null`
			if h.openAfter != "" {
				h.open = h.openAfter
			}
			return `null`, nil
		case strings.Contains(c.sql, "pay_mode = 'pay_at_hotel' AND confirmed_at > now()"):
			return h.hotelCount, nil
		case strings.Contains(c.sql, "SELECT to_jsonb(EXISTS (SELECT 1 FROM over))"):
			return `false`, nil
		case c.sql == payingSessionSQL:
			return h.paying, nil
		case strings.Contains(c.sql, "SELECT to_jsonb(kind) FROM stay_payments"):
			return h.kind, nil
		case strings.Contains(c.sql, "ORDER BY id), '[]'::jsonb)"):
			return h.opens, nil
		case strings.Contains(c.sql, "FROM stay_payments WHERE booking_id"):
			return h.open, nil
		case strings.Contains(c.sql, "WITH b AS (SELECT id, hold_id, status, pay_now_cents"):
			h.order = append(h.order, "confirm")
			if len(h.outcomes) > 0 {
				o := h.outcomes[0]
				h.outcomes = h.outcomes[1:]
				return `{"outcome":"` + o + `"}`, nil
			}
			return h.outcome, nil
		case strings.Contains(c.sql, "FROM stay_webhook_events"):
			return h.seen, h.dbErr
		case strings.Contains(c.sql, "UPDATE stay_bookings SET status = $2::text"):
			return `{"done":true,"hold_id":7}`, nil
		}
		return inner(c)
	}
	h.settings = keysSettings
	db := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnHTTPFetch {
			return db(fn, args, out)
		}
		a := args.(map[string]any)
		f := fetched{method: a["method"].(string), url: a["url"].(string), headers: a["headers"].(map[string]string)}
		f.body, _ = a["body"].(string)
		h.fetches = append(h.fetches, f)
		h.order = append(h.order, f.method+" "+f.url)
		ans, ok := h.answers[f.method+" "+f.url]
		if !ok {
			ans = [2]string{"404", `{}`}
		}
		return jsonInto(`{"status":`+ans[0]+`,"body":`+jsonText(ans[1])+`}`, out)
	}
	return h
}

// detailsPost is a details form post for the Screen 4 booking.
func detailsPost(extra url.Values, route string) sdk.HTTPRequest {
	v := url.Values{"t": {detailToken()}, "name": {"Ana Lopez"}, "email": {"ana@example.com"}, "phone": {"+34 600 000 000"},
		"arrival": {"18:30"}, "terms": {"1"}, "pay": {"now"}}
	for k, vals := range extra {
		v[k] = vals
	}
	r := formReq(v.Encode(), map[string]string{"origin": siteURL})
	r.Pattern, r.Path = route, route
	return r
}

func post(t *testing.T, r sdk.HTTPRequest) url.Values {
	t.Helper()
	res, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	return location(t, res)
}

func (h *payHostT) createForm(t *testing.T) url.Values {
	t.Helper()
	for _, f := range h.fetches {
		if f.method+" "+f.url == stripeSess {
			v, err := url.ParseQuery(f.body)
			if err != nil {
				t.Fatal(err)
			}
			return v
		}
	}
	t.Fatalf("no Stripe session was created: %v", h.order)
	return nil
}

func (h *payHostT) noStripe(t *testing.T) {
	t.Helper()
	if len(h.fetches) != 0 {
		t.Errorf("Stripe was called: %v", h.order)
	}
}

// ISC-2: nothing is priced from the request; Stripe is asked for the stored
// pay-now amount and currency.
func TestTamperedFormIgnored(t *testing.T) {
	h := newPayHost(t)
	loc := post(t, detailsPost(url.Values{"price": {"1"}, "total": {"1"}, "rate": {"saver"}, "room": {"r2"}, "extra": {"3"},
		"nights": {"9"}, "deposit": {"1"}, "currency": {"USD"}, "pay_now": {"1"}, "amount": {"1"}, "checkin": {"2027-01-02"}}, routeDetails))
	if loc.Get("_path") != "/book/details" || loc.Get("step") != stepPay || loc.Get("t") != detailToken() || len(loc) != 3 {
		t.Fatalf("location = %v", loc)
	}
	f := h.createForm(t)
	if f.Get("line_items[0][price_data][unit_amount]") != "51600" || f.Get("line_items[0][price_data][currency]") != "eur" ||
		f.Get("client_reference_id") != "sbtestpay01" || f.Get("metadata[booking_id]") != "4" || f.Get("customer_email") != "ana@example.com" {
		t.Errorf("session form = %v", f)
	}
	if f.Get("success_url") != siteURL+"/book/confirmed?t="+detailToken() ||
		f.Get("cancel_url") != siteURL+"/book/details?step=pay&t="+detailToken() {
		t.Errorf("return urls = %q %q", f.Get("success_url"), f.Get("cancel_url"))
	}
	for _, c := range h.statements("stay_bookings") {
		for _, a := range c.args {
			if s, ok := a.(string); ok && (s == "USD" || s == "saver" || s == "r2" || s == "2027-01-02") {
				t.Errorf("a form value reached the database: %v", c.args)
			}
		}
	}
	pay := h.statements("INSERT INTO stay_payments")
	if len(pay) != 1 || pay[0].args[1] != "cs_test_new1" || pay[0].args[3] != int64(51600) || pay[0].args[4] != "EUR" {
		t.Errorf("payment row = %+v", pay)
	}
}

func TestDepositChargesDepositOnly(t *testing.T) {
	h := newPayHost(t, `"pay_mode":"full"`, `"pay_mode":"deposit"`, `"pay_now_cents":51600`, `"pay_now_cents":15480`, `"balance_cents":0`, `"balance_cents":36120`)
	post(t, detailsPost(url.Values{"deposit": {"51600"}, "total": {"51600"}}, routeDetails))
	if got := h.createForm(t).Get("line_items[0][price_data][unit_amount]"); got != "15480" {
		t.Errorf("charged %s, want the 30%% deposit 15480", got)
	}
}

// ISC-3: the hold is extended to cover the session, before Stripe is asked.
func TestPayExtendsHold(t *testing.T) {
	h := newPayHost(t)
	post(t, detailsPost(nil, routeDetails))
	if len(h.order) != 2 || h.order[0] != "extend" || h.order[1] != stripeSess {
		t.Fatalf("order = %v", h.order)
	}
	if a := h.extendArgs[0]; a[0] != int64(7) || a[1] != float64(holdGraceMinutes) && a[1] != holdGraceMinutes {
		t.Errorf("extend args = %v", a)
	}
	life, _ := strconv.ParseInt(h.createForm(t).Get("expires_at"), 10, 64)
	if d := time.Unix(life, 0).Sub(now()); d < 30*time.Minute || d > holdGraceMinutes*time.Minute {
		t.Errorf("session lives %v, the hold %d min", d, holdGraceMinutes)
	}
}

func TestDetailsLapsedHoldRetakes(t *testing.T) {
	t.Run("a unit is free again", func(t *testing.T) {
		h := newPayHost(t)
		h.extends = []bool{false, true}
		loc := post(t, detailsPost(nil, routeDetails))
		if loc.Get("step") != stepPay {
			t.Fatalf("location = %v", loc)
		}
		set := h.statements("UPDATE stay_bookings SET hold_id")
		if len(set) != 1 || set[0].args[1] != int64(8) || set[0].args[2] != int64(12) {
			t.Errorf("booking not pointed at the new hold: %+v", set)
		}
		if h.extendArgs[1][0] != int64(8) {
			t.Errorf("extends = %v", h.extendArgs)
		}
		h.createForm(t)
	})
	t.Run("nothing free", func(t *testing.T) {
		h := newPayHost(t)
		h.extends = []bool{false}
		h.held = `{"held":false}`
		loc := post(t, detailsPost(nil, routeDetails))
		if loc.Get("_path") != "/book/details" || loc.Get("step") != "" || loc.Get("t") != detailToken() {
			t.Fatalf("location = %v", loc)
		}
		failed := h.statements("UPDATE stay_bookings SET status = $2::text")
		if len(failed) != 1 || failed[0].args[1] != "expired" {
			t.Errorf("booking not expired: %+v", failed)
		}
		h.noStripe(t)
	})
}

func TestDetailsRefusedWithoutKeys(t *testing.T) {
	for name, settings := range map[string]string{"none": `{}`, "secret only": `{"stripe_secret_key":"sk_test_abcdefghij12"}`} {
		h := newPayHost(t)
		h.settings = settings
		for _, route := range []string{routeDetails, routePay} {
			loc := post(t, detailsPost(nil, route))
			if loc.Get("_path") != "/book" || len(loc) != 1 {
				t.Errorf("%s %s: location = %v", name, route, loc)
			}
		}
		if n := len(h.dbCalls()); n != 0 {
			t.Errorf("%s: %d database calls without keys", name, n)
		}
		h.noStripe(t)
	}
}

func TestDetailsStripeFailureKeepsHeld(t *testing.T) {
	for name, ans := range map[string][2]string{"500": {"500", `{}`}, "refused": {"402", `{}`},
		"foreign url": {"200", `{"id":"cs_test_new1","url":"https://evil.example/pay"}`}} {
		h := newPayHost(t)
		h.answers[stripeSess] = ans
		loc := post(t, detailsPost(nil, routeDetails))
		if loc.Get("_path") != "/book/details" || loc.Get("step") != stepPay {
			t.Errorf("%s: location = %v", name, loc)
		}
		if n := len(h.statements("INSERT INTO stay_payments")); n != 0 {
			t.Errorf("%s: %d payment rows for a session that did not open", name, n)
		}
		for _, sub := range []string{"UPDATE stay_bookings SET status", "WITH b AS (SELECT id, hold_id", "DELETE FROM stay_holds"} {
			if n := len(h.statements(sub)); n != 0 {
				t.Errorf("%s: %q ran %d times; the booking must stay held", name, sub, n)
			}
		}
	}
}

func TestDetailsPayAtHotelConfirmsNoStripe(t *testing.T) {
	deposit := []string{`"pay_mode":"full"`, `"pay_mode":"deposit"`, `"pay_now_cents":51600`, `"pay_now_cents":15480`, `"balance_cents":0`, `"balance_cents":36120`}
	t.Run("confirms", func(t *testing.T) {
		h := newPayHost(t, deposit...)
		h.settings = `{"allow_pay_at_hotel":true,"stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"whsec_abcdefghij12"}`
		loc := post(t, detailsPost(url.Values{"pay": {"hotel"}}, routeDetails))
		if loc.Get("_path") != "/book/confirmed" || loc.Get("t") != detailToken() || len(loc) != 2 {
			t.Fatalf("location = %v", loc)
		}
		h.noStripe(t)
		plan := h.statements("SET pay_mode = $2")
		if len(plan) != 1 || plan[0].args[1] != "pay_at_hotel" || plan[0].args[2] != int64(0) || plan[0].args[3] != int64(51600) {
			t.Errorf("pay plan = %+v", plan)
		}
		conf := h.statements("WITH b AS (SELECT id, hold_id")
		if len(conf) != 1 || conf[0].args[0] != int64(4) || conf[0].args[1] != int64(0) || conf[0].args[2] != "EUR" {
			t.Errorf("confirm = %+v", conf)
		}
		mails := h.statements("INSERT INTO stay_mail_queue")
		if len(mails) != 2 || mails[0].args[0] != mailConfirm || mails[1].args[0] != mailOwnerNew {
			t.Errorf("mails = %+v", mails)
		}
	})
	t.Run("too many for the address today", func(t *testing.T) {
		h := newPayHost(t, deposit...)
		h.settings = `{"allow_pay_at_hotel":true,"stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"whsec_abcdefghij12"}`
		h.hotelCount = `3`
		loc := post(t, detailsPost(url.Values{"pay": {"hotel"}}, routeDetails))
		if loc.Get("_path") != "/book/details" || loc.Get("step") != stepHotelCap {
			t.Errorf("location = %v", loc)
		}
		if len(h.statements("WITH b AS (SELECT id, hold_id")) != 0 || len(h.statements("INSERT INTO stay_mail_queue")) != 0 || len(h.statements("guest_email = $")) != 0 {
			t.Error("a booking was confirmed or a mail queued past the limit")
		}
	})
	t.Run("not allowed by the owner", func(t *testing.T) {
		h := newPayHost(t)
		loc := post(t, detailsPost(url.Values{"pay": {"hotel"}}, routeDetails))
		if loc.Get("step") != stepInvalid || len(h.statements("WITH b AS (SELECT id, hold_id")) != 0 {
			t.Errorf("location = %v", loc)
		}
	})
	t.Run("lapsed: the stored plan comes back, no mail", func(t *testing.T) {
		h := newPayHost(t, deposit...)
		h.settings = `{"allow_pay_at_hotel":true,"stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"whsec_abcdefghij12"}`
		h.outcome = `{"outcome":"lapsed"}`
		loc := post(t, detailsPost(url.Values{"pay": {"hotel"}}, routeDetails))
		if loc.Get("_path") != "/book/details" || loc.Get("step") != "" {
			t.Errorf("location = %v", loc)
		}
		plan := h.statements("SET pay_mode = $2")
		if len(plan) != 2 || plan[1].args[1] != "deposit" || plan[1].args[2] != int64(15480) || plan[1].args[3] != int64(36120) {
			t.Errorf("pay plan = %+v", plan)
		}
		if n := len(h.statements("INSERT INTO stay_mail_queue")); n != 0 {
			t.Errorf("%d mails for an unconfirmed booking", n)
		}
	})
}

func TestDetailsGuestValidation(t *testing.T) {
	bad := map[string]url.Values{
		"no name":        {"name": {"  "}},
		"long name":      {"name": {strings.Repeat("a", 101)}},
		"control name":   {"name": {"Ana\nBcc: x@example.com"}},
		"no email":       {"email": {""}},
		"bad email":      {"email": {"ana@"}},
		"display email":  {"email": {"Ana <ana@example.com>"}},
		"long phone":     {"phone": {strings.Repeat("1", 41)}},
		"bad arrival":    {"arrival": {"25:00"}},
		"terms not met":  {"terms": {""}},
		"no pay choice":  {"pay": {""}},
		"unknown choice": {"pay": {"free"}},
	}
	for name, v := range bad {
		h := newPayHost(t)
		loc := post(t, detailsPost(v, routeDetails))
		if loc.Get("_path") != "/book/details" || loc.Get("step") != stepInvalid || loc.Get("t") != detailToken() {
			t.Errorf("%s: location = %v", name, loc)
		}
		if n := len(h.statements("UPDATE stay_bookings")) + len(h.statements("stay_payments")); n != 0 {
			t.Errorf("%s: wrote %d statements", name, n)
		}
		h.noStripe(t)
	}
	h := newPayHost(t)
	post(t, detailsPost(url.Values{"phone": {""}, "arrival": {""}, "optin": {"1"}}, routeDetails))
	g := h.statements("SET guest_name")
	if len(g) != 1 || g[0].args[1] != "Ana Lopez" || g[0].args[2] != "ana@example.com" || g[0].args[3] != "" || g[0].args[5] != true {
		t.Errorf("guest = %+v", g)
	}
}

func TestDetailsBadTokenAndStatus(t *testing.T) {
	h := newPayHost(t)
	r := detailsPost(url.Values{"t": {strings.Repeat("0", 32) + "." + strings.Repeat("0", 32)}}, routeDetails)
	if loc := post(t, r); loc.Get("_path") != "/book" {
		t.Errorf("forged token: %v", loc)
	}
	h.booking = `null`
	if loc := post(t, detailsPost(nil, routeDetails)); loc.Get("_path") != "/book" {
		t.Errorf("unknown booking: %v", loc)
	}
	for status, path := range map[string]string{"confirmed": "/book/confirmed", "expired": "/book/details", "cancelled": "/book/details"} {
		h.booking = heldBookingCell(`"status":"held"`, `"status":"`+status+`"`)
		if loc := post(t, detailsPost(nil, routeDetails)); loc.Get("_path") != path || loc.Get("t") != detailToken() {
			t.Errorf("%s: %v", status, loc)
		}
	}
	h.noStripe(t)
	if n := len(h.statements("UPDATE stay_bookings")) + len(h.statements("stay_payments")); n != 0 {
		t.Errorf("wrote %d statements for bookings that are not held", n)
	}
}

func TestPayRestartExpiresOldSession(t *testing.T) {
	old := `{"id":5,"session_id":"cs_test_old1","checkout_url":"https://checkout.stripe.com/c/pay/cs_test_old1"}`
	t.Run("one open session after the restart", func(t *testing.T) {
		h := newPayHost(t)
		h.open = old
		h.answers[stripeOldGet] = [2]string{"200", `{"id":"cs_test_old1","status":"open","payment_status":"unpaid"}`}
		h.answers["POST https://api.stripe.com/v1/checkout/sessions/cs_test_old1/expire"] = [2]string{"200", `{}`}
		h.openAfter = `{"id":6,"session_id":"cs_test_new1","checkout_url":"https://checkout.stripe.com/c/pay/cs_test_new1"}`
		loc := post(t, detailsPost(nil, routePay))
		if loc.Get("_path") != "/book/details" || loc.Get("step") != stepPay {
			t.Fatalf("location = %v", loc)
		}
		want := []string{"GET https://api.stripe.com/v1/checkout/sessions/cs_test_old1", "extend", stripeSess,
			"POST https://api.stripe.com/v1/checkout/sessions/cs_test_old1/expire"}
		if strings.Join(h.order, "|") != strings.Join(want, "|") {
			t.Errorf("order = %v, want the old session closed after the new one exists", h.order)
		}
		exp := h.statements("UPDATE stay_payments SET status = 'expired'")
		if len(exp) != 1 || exp[0].args[0] != int64(5) {
			t.Errorf("old session not closed in the books: %+v", exp)
		}
		if n := len(h.statements("INSERT INTO stay_payments")); n != 1 {
			t.Errorf("%d new sessions recorded", n)
		}
	})
	t.Run("a failed restart keeps the old session", func(t *testing.T) {
		h := newPayHost(t)
		h.open = old
		h.answers[stripeOldGet] = [2]string{"200", `{"id":"cs_test_old1","status":"open","payment_status":"unpaid"}`}
		h.answers[stripeSess] = [2]string{"500", `{}`}
		loc := post(t, detailsPost(nil, routePay))
		if loc.Get("step") != stepPay || len(h.statements("INSERT INTO stay_payments"))+len(h.statements("UPDATE stay_payments")) != 0 || len(h.fetches) != 2 {
			t.Errorf("location = %v, order = %v", loc, h.order)
		}
	})
	t.Run("a paid session is never replaced", func(t *testing.T) {
		h := newPayHost(t)
		h.open = old
		h.answers[stripeOldGet] = [2]string{"200", `{"id":"cs_test_old1","status":"complete","payment_status":"paid"}`}
		loc := post(t, detailsPost(nil, routePay))
		if loc.Get("_path") != "/book/confirmed" {
			t.Errorf("location = %v", loc)
		}
		if len(h.fetches) != 1 || len(h.statements("INSERT INTO stay_payments")) != 0 {
			t.Errorf("order = %v", h.order)
		}
	})
	t.Run("Stripe cannot be asked: the old session stays", func(t *testing.T) {
		h := newPayHost(t)
		h.open = old
		loc := post(t, detailsPost(nil, routePay)) // the fake answers 404
		if loc.Get("step") != stepPay || len(h.statements("INSERT INTO stay_payments")) != 0 || len(h.statements("UPDATE stay_payments")) != 0 {
			t.Errorf("location = %v, order = %v", loc, h.order)
		}
	})
	t.Run("nothing open: a new session", func(t *testing.T) {
		h := newPayHost(t)
		post(t, detailsPost(nil, routePay))
		h.createForm(t)
		if len(h.fetches) != 1 {
			t.Errorf("order = %v", h.order)
		}
	})
}

func TestPayRefusesConfirmed(t *testing.T) {
	h := newPayHost(t, `"status":"held"`, `"status":"confirmed"`)
	loc := post(t, detailsPost(nil, routePay))
	if loc.Get("_path") != "/book/confirmed" || loc.Get("t") != detailToken() {
		t.Errorf("location = %v", loc)
	}
	h.noStripe(t)
}

func TestDetailsRepeatedPostReusesOpenSession(t *testing.T) {
	h := newPayHost(t)
	h.open = `{"id":5,"session_id":"cs_test_old1","checkout_url":"https://checkout.stripe.com/c/pay/cs_test_old1"}`
	loc := post(t, detailsPost(nil, routeDetails))
	if loc.Get("step") != stepPay {
		t.Fatalf("location = %v", loc)
	}
	h.noStripe(t)
}

func TestFormPostRulesBothRoutes(t *testing.T) {
	for _, route := range []string{routeDetails, routePay} {
		cases := map[string]struct {
			r    sdk.HTTPRequest
			want int
		}{
			"json":      {formReq("t=x", map[string]string{"content-type": "application/json"}), 415},
			"base64":    {sdk.HTTPRequest{BodyB64: "AAEC", Headers: map[string]string{"content-type": "application/x-www-form-urlencoded"}}, 400},
			"too large": {formReq("t="+strings.Repeat("x", 16<<10), nil), 413},
			"origin":    {formReq("t=x", map[string]string{"origin": "https://evil.example"}), 403},
		}
		for name, c := range cases {
			h := newPayHost(t)
			c.r.Method, c.r.Pattern, c.r.Path = http.MethodPost, route, route
			if c.want == 403 {
				h.entities = func(string, map[string]any) (string, error) { return `{"url":"` + siteURL + `/book"}`, nil }
			}
			res, err := serve(c.r)
			if err != nil || res.Status != c.want {
				t.Errorf("%s %s: %+v %v, want %d", route, name, res, err, c.want)
			}
			if n := len(h.statements("stay_")); n != 0 {
				t.Errorf("%s %s: %d statements", route, name, n)
			}
		}
	}
}

func TestManifestHasDetailsAndPayRoutes(t *testing.T) {
	m := loadManifest(t)
	got := map[string]bool{}
	for _, r := range m.Routes {
		if r.Public {
			got[r.Method+" "+r.Path] = true
		}
	}
	for _, want := range []string{"POST /book/details", "POST /book/pay"} {
		if !got[want] {
			t.Errorf("manifest lacks the public route %s", want)
		}
	}
}

func TestDetailsPageShowsRefusedForm(t *testing.T) {
	h := flowHost(t)
	h.booking = screen4Booking
	c := detailsPage(t, h, map[string]string{"step": stepInvalid}).Blocks[0].Content
	if c["problem"] == nil || !strings.Contains(renderSection(t, "stay_details", c), `role="alert"`) {
		t.Errorf("content = %+v", c)
	}
	if plain := detailsPage(t, h, nil).Blocks[0].Content; plain["problem"] != nil {
		t.Errorf("problem shown without a refusal: %v", plain["problem"])
	}
}

// The return URLs Stripe gets come from the /book entry's url only. A header
// the sender sets is never trusted: with no known site address the routes
// close, and a post from another origin is refused.
func TestReturnURLNeverFromOriginHeader(t *testing.T) {
	for _, route := range []string{routeDetails, routePay} {
		h := newPayHost(t)
		h.entities = func(string, map[string]any) (string, error) { return `{}`, nil } // the entry has no url
		for _, origin := range []string{siteURL, "https://evil.example"} {
			r := detailsPost(nil, route)
			r.Headers["origin"] = origin
			res, err := serve(r)
			if err != nil || res.Status != http.StatusServiceUnavailable {
				t.Errorf("%s with Origin %s and no site address: %d %v, want 503", route, origin, res.Status, err)
			}
		}
		h.noStripe(t)
		if n := len(h.statements("UPDATE stay_bookings")) + len(h.statements("INSERT INTO stay_payments")); n != 0 {
			t.Errorf("%s: %d writes without a site address", route, n)
		}
	}
	h := flowHost(t)
	h.entities = func(string, map[string]any) (string, error) { return `{}`, nil }
	res, _ := serve(holdForm(t, nil))
	if res.Status != http.StatusServiceUnavailable || len(h.statements("INSERT INTO stay_")) != 0 {
		t.Errorf("hold without a site address: %d", res.Status)
	}
}

func TestReturnURLUsesEntityOriginNotHeader(t *testing.T) {
	h := newPayHost(t)
	h.entities = func(string, map[string]any) (string, error) { return `{"url":"https://hotel.example/book"}`, nil }
	r := detailsPost(nil, routeDetails)
	r.Headers["origin"] = "https://hotel.example"
	post(t, r)
	f := h.createForm(t)
	if !strings.HasPrefix(f.Get("success_url"), "https://hotel.example/") || !strings.HasPrefix(f.Get("cancel_url"), "https://hotel.example/") {
		t.Errorf("return urls = %q %q", f.Get("success_url"), f.Get("cancel_url"))
	}
	// A foreign Origin is refused before anything is read or written.
	h2 := newPayHost(t)
	h2.entities = h.entities
	r = detailsPost(nil, routeDetails)
	r.Headers["origin"] = "https://evil.example"
	if res, _ := serve(r); res.Status != http.StatusForbidden || len(h2.fetches) != 0 || len(h2.statements("stay_bookings")) != 0 {
		t.Errorf("foreign origin: %d", res.Status)
	}
}

// Pay at hotel closes the open card session first: otherwise the guest could
// still pay it and be charged for a booking that is confirmed another way.
func TestPayAtHotelClosesOpenCardSession(t *testing.T) {
	const expire = "POST https://api.stripe.com/v1/checkout/sessions/cs_test_old1/expire"
	setup := func(t *testing.T) *payHostT {
		h := newPayHost(t)
		h.settings = `{"allow_pay_at_hotel":true,"stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"whsec_abcdefghij12"}`
		h.opens = `[` + oldSession + `]`
		return h
	}
	hotel := func(t *testing.T) url.Values { return post(t, detailsPost(url.Values{"pay": {"hotel"}}, routeDetails)) }
	confirms := func(h *payHostT) int { return len(h.statements("WITH b AS (SELECT id, hold_id")) }

	t.Run("expired first, then confirmed", func(t *testing.T) {
		h := setup(t)
		h.answers[expire] = [2]string{"200", `{}`}
		if loc := hotel(t); loc.Get("_path") != "/book/confirmed" {
			t.Fatalf("location = %v", loc)
		}
		if len(h.order) == 0 || h.order[0] != expire || confirms(h) != 1 {
			t.Errorf("order = %v, confirms %d", h.order, confirms(h))
		}
		if n := len(h.statements("UPDATE stay_payments SET status = 'expired'")); n != 1 {
			t.Errorf("session closed in the books %d times", n)
		}
	})
	t.Run("cannot be closed: no confirmation", func(t *testing.T) {
		h := setup(t)
		h.answers[expire] = [2]string{"400", `{}`}
		h.answers[stripeOldGet] = [2]string{"200", `{"id":"cs_test_old1","status":"open","payment_status":"unpaid"}`}
		if loc := hotel(t); loc.Get("_path") != "/book/details" || loc.Get("step") != stepPay || confirms(h) != 0 {
			t.Errorf("location = %v, confirms %d", loc, confirms(h))
		}
	})
	t.Run("already paid: to the confirmation, no pay at hotel", func(t *testing.T) {
		h := setup(t)
		h.answers[expire] = [2]string{"400", `{}`}
		h.answers[stripeOldGet] = [2]string{"200", `{"id":"cs_test_old1","status":"complete","payment_status":"paid"}`}
		if loc := hotel(t); loc.Get("_path") != "/book/confirmed" || confirms(h) != 0 || len(h.statements("SET pay_mode = $2")) != 0 {
			t.Errorf("location = %v, confirms %d", loc, confirms(h))
		}
	})
}

// hotelPlanMods turns the Screen 4 booking into a pay at hotel plan booking.
var hotelPlanMods = []string{`"pay_mode":"full"`, `"pay_mode":"pay_at_hotel"`, `"pay_now_cents":51600`, `"pay_now_cents":0`,
	`"balance_cents":0`, `"balance_cents":51600`, `"cancel_deadline":"2027-06-05"`, `"cancel_deadline":null`}

func TestDetailsKeylessPayAtHotelConfirms(t *testing.T) {
	h := newPayHost(t, hotelPlanMods...)
	h.settings = keylessSettings
	loc := post(t, detailsPost(url.Values{"pay": {"hotel"}}, routeDetails))
	if loc.Get("_path") != "/book/confirmed" || loc.Get("t") != detailToken() {
		t.Fatalf("location = %v", loc)
	}
	h.noStripe(t)
	if len(h.statements("WITH b AS (SELECT id, hold_id")) != 1 {
		t.Error("the booking was not confirmed")
	}
}

func TestDetailsKeylessRefusesCard(t *testing.T) {
	h := newPayHost(t, hotelPlanMods...)
	h.settings = keylessSettings
	if loc := post(t, detailsPost(url.Values{"pay": {"now"}}, routeDetails)); loc.Get("step") != stepInvalid {
		t.Errorf("hotel plan, pay now: %v", loc)
	}
	h = newPayHost(t) // a refundable card plan: no card, and no hotel button either
	h.settings = keylessSettings
	for _, pay := range []string{"now", "hotel"} {
		if loc := post(t, detailsPost(url.Values{"pay": {pay}}, routeDetails)); loc.Get("step") != stepInvalid {
			t.Errorf("card plan, pay=%s: %v", pay, loc)
		}
	}
	h.noStripe(t)
}

func TestPayRouteKeyless(t *testing.T) {
	h := newPayHost(t)
	h.settings = keylessSettings
	if loc := post(t, detailsPost(nil, routePay)); loc.Get("_path") != "/book/details" || loc.Get("t") != detailToken() {
		t.Errorf("location = %v", loc)
	}
	h.noStripe(t)
	if len(h.statements("stay_payments")) != 0 {
		t.Error("a payment was looked up or written")
	}
}

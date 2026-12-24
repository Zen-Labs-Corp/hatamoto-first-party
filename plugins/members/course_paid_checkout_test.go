package main

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const courseCheckoutURL = "https://checkout.stripe.com/c/pay/cs_test_c1"

// paidFix is an enrolFix selling "basics" for EUR 89 with Stripe on.
type paidFix struct {
	*enrolFix
	st        *stripeFake
	orders    [][]any
	orderRows string // what the insert answers, an id list
	sessions  [][]any
	abandoned []int64
	bundleHad int // courses of the bundle the signed-in member already holds
}

func newPaidFix(t *testing.T, extra string) *paidFix {
	t.Helper()
	f := &paidFix{enrolFix: newEnrolFix(t), orderRows: "[11]"}
	f.row = enrolCourseRow(paidOffer, false)
	f.h.settings = `{"courses_enabled":"on",` + enrolKeys + extra + `}`
	f.st = useStripe(t)
	f.st.answers["POST "+stripeAPI+"/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_c1","url":"` + courseCheckoutURL + `"}`}
	f.h.db[sqlInsertOrder] = func(a []any) (string, int64, error) {
		f.orders = append(f.orders, a)
		return f.orderRows, 1, nil
	}
	f.h.db[sqlOrderSession] = func(a []any) (string, int64, error) {
		f.sessions = append(f.sessions, a)
		return "", 1, nil
	}
	f.h.db[sqlOrderAbandon] = func(a []any) (string, int64, error) {
		f.abandoned = append(f.abandoned, argInt(a, 0))
		return "", 1, nil
	}
	f.h.db[sqlCoursesEnrolled] = func([]any) (string, int64, error) { return `{"n":` + string(rune('0'+f.bundleHad)) + `}`, 0, nil }
	return f
}

func (f *paidFix) created() []fetched {
	var out []fetched
	for _, c := range f.st.calls {
		if c.method == "POST" && strings.HasSuffix(c.url, "/v1/checkout/sessions") {
			out = append(out, c)
		}
	}
	return out
}

func (f *paidFix) buy(vals url.Values, cookies map[string]string) sdk.HTTPResponse {
	if vals.Get("course") == "" && vals.Get("offer") == "" {
		vals.Set("course", "basics")
	}
	return enrolPost(vals, cookies)
}

func TestPaidEnrolSignedOut(t *testing.T) {
	f := newPaidFix(t, `,"stripe_tax":false`)
	res := f.buy(url.Values{"email": {"New@Example.com"}, "name": {"Nia"}, "newsletter": {"1"}, "waiver": {"1"}}, nil)
	if res.Status != 200 || !strings.Contains(res.Body, courseCheckoutURL) || len(res.SetCookies) != 0 {
		t.Fatalf("%d %+v %s", res.Status, res.SetCookies, res.Body)
	}
	calls := f.created()
	if len(calls) != 1 {
		t.Fatalf("%d checkout calls", len(calls))
	}
	got := calls[0].form()
	want := url.Values{
		"mode": {"payment"}, "line_items[0][price]": {"price_1"}, "line_items[0][quantity]": {"1"}, "payment_method_types[0]": {"card"},
		"allow_promotion_codes": {"true"}, "adaptive_pricing[enabled]": {"false"}, "metadata[hm_course_order]": {"11"}, "metadata[hm_course_offer]": {"7"},
		"payment_intent_data[metadata][hm_course_order]": {"11"},
		"success_url":    {enrolOrigin + "/welcome?session_id={CHECKOUT_SESSION_ID}"},
		"cancel_url":     {enrolOrigin + "/enrol?course=basics"},
		"customer_email": {"new@example.com"},
	}
	for k, w := range want {
		if g := got[k]; len(g) != 1 || g[0] != w[0] {
			t.Errorf("%s = %v, want %v", k, g, w)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("unexpected form key %s", k)
		}
		if strings.Contains(k, "amount") || strings.Contains(k, "subscription") || strings.Contains(k, "hm_tier") {
			t.Errorf("forbidden key %s", k)
		}
	}
	if calls[0].headers["Idempotency-Key"] != "hm-course-checkout-11" {
		t.Errorf("idempotency key %q", calls[0].headers["Idempotency-Key"])
	}
	if len(f.orders) != 1 || len(f.sessions) != 1 || argStr(f.sessions[0], 1) != "cs_test_c1" || argInt(f.sessions[0], 0) != 11 {
		t.Fatalf("orders %v sessions %v", f.orders, f.sessions)
	}
	a := f.orders[0]
	if argInt(a, 0) != 7 || argInt(a, 1) != 0 || argStr(a, 2) != "new@example.com" || argStr(a, 3) != "Nia" || !argBool(a, 4) || a[5] == nil {
		t.Errorf("order args %v", a)
	}
	if len(f.enrolled) != 0 || f.students != 0 || len(f.h.mails) != 0 {
		t.Errorf("paid order granted or mailed before payment")
	}
	assertNoSecrets(t, f.h.logs, testStripeKey)
}

func TestPaidEnrolIgnoresPostedPrices(t *testing.T) {
	f := newPaidFix(t, "")
	res := f.buy(url.Values{"email": {"new@example.com"}, "amount": {"1"}, "price": {"price_evil"}, "currency": {"USD"}, "unit_amount": {"1"}, "price_id": {"price_evil"}}, nil)
	if res.Status != 200 {
		t.Fatalf("%d", res.Status)
	}
	g := f.created()[0].form()
	if g.Get("line_items[0][price]") != "price_1" || strings.Contains(f.created()[0].body, "evil") || strings.Contains(f.created()[0].body, "USD") {
		t.Errorf("form %v", g)
	}
	if len(f.orders[0]) != 7 {
		t.Errorf("order args %v", f.orders[0])
	}
	for _, v := range f.orders[0] {
		if v == "price_evil" || v == "USD" {
			t.Errorf("posted value reached the order: %v", f.orders[0])
		}
	}
}

func TestPaidEnrolWaiver(t *testing.T) {
	for name, c := range map[string]struct {
		extra, waiver string
		stored        bool
	}{
		"on and ticked":  {"", "1", true},
		"on, not ticked": {"", "", false},
		"off but ticked": {`,"eu_waiver":false`, "1", false},
	} {
		f := newPaidFix(t, c.extra)
		vals := url.Values{"email": {"new@example.com"}}
		if c.waiver != "" {
			vals.Set("waiver", c.waiver)
		}
		f.buy(vals, nil)
		if len(f.orders) != 1 || (f.orders[0][5] != nil) != c.stored {
			t.Errorf("%s: waiver arg %v", name, f.orders)
		}
	}
}

func TestPaidEnrolTaxAndCustomer(t *testing.T) {
	f := newPaidFix(t, `,"stripe_tax":true`)
	f.buy(url.Values{"email": {"new@example.com"}}, nil)
	g := f.created()[0].form()
	if g.Get("automatic_tax[enabled]") != "true" || g.Has("customer_update[address]") || g.Get("customer_email") != "new@example.com" {
		t.Errorf("tax, signed out: %v", g)
	}

	f = newPaidFix(t, `,"stripe_tax":true`)
	f.member(1, "ada@example.com", "active")
	f.m.plans[1] = planState{CustomerID: "cus_123"}
	cookies, csrf := f.signIn(t, 1)
	res := f.buy(url.Values{"csrf": {csrf}, "newsletter": {"1"}, "name": {"Zed"}, "email": {"other@example.com"}}, cookies)
	if res.Status != 200 || !strings.Contains(res.Body, courseCheckoutURL) {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	g = f.created()[0].form()
	if g.Get("customer") != "cus_123" || g.Get("customer_update[address]") != "auto" || g.Get("customer_update[name]") != "auto" ||
		g.Has("customer_email") || g.Get("client_reference_id") != "1" || g.Get("automatic_tax[enabled]") != "true" {
		t.Errorf("signed in with customer: %v", g)
	}
	a := f.orders[0]
	if argInt(a, 1) != 1 || argStr(a, 2) != "ada@example.com" || argStr(a, 3) != "" || argBool(a, 4) {
		t.Errorf("signed-in order args %v", a)
	}

	f = newPaidFix(t, "")
	f.member(1, "ada@example.com", "active")
	cookies, csrf = f.signIn(t, 1)
	f.buy(url.Values{"csrf": {csrf}}, cookies)
	g = f.created()[0].form()
	if g.Get("customer_email") != "ada@example.com" || g.Has("customer") || g.Has("automatic_tax[enabled]") || g.Has("customer_update[address]") {
		t.Errorf("signed in, no customer, no tax: %v", g)
	}
}

func TestPaidEnrolRefusals(t *testing.T) {
	closed := strings.Replace(enrolCourseRow(paidOffer, false), `"open":true,"lessons"`, `"open":false,"lessons"`, 1)
	changed := strings.Replace(enrolCourseRow(paidOffer, false), `"price_amount":8900`, `"price_amount":9900`, 1)
	for name, c := range map[string]struct {
		row, extra string
		vals       url.Values
		keys       bool
		want       string
	}{
		"foreign offer": {enrolCourseRow(paidOffer, false), "", url.Values{"course": {"basics"}, "offer": {"9"}}, true, noticeUnavailable},
		"closed":        {closed, "", url.Values{"course": {"basics"}}, true, noticeClosed},
		"no price":      {enrolCourseRow(unsynced, false), "", url.Values{"course": {"basics"}}, true, noticeSoon},
		"price changed": {changed, "", url.Values{"course": {"basics"}}, true, noticeSoon},
		"no keys":       {enrolCourseRow(paidOffer, false), "", url.Values{"course": {"basics"}}, false, noticeSoon},
	} {
		f := newPaidFix(t, c.extra)
		f.row = c.row
		if !c.keys {
			f.h.settings = `{"courses_enabled":"on"}`
		}
		c.vals.Set("email", "new@example.com")
		res := enrolPost(c.vals, nil)
		if res.Status != 200 || !strings.Contains(res.Body, strings.ReplaceAll(c.want, "'", "&#39;")) {
			t.Errorf("%s: %d %s", name, res.Status, res.Body)
		}
		if len(f.st.calls) != 0 || len(f.orders) != 0 {
			t.Errorf("%s: %d Stripe calls, %d orders", name, len(f.st.calls), len(f.orders))
		}
	}
}

func TestPaidEnrolOfferClosedUnderUs(t *testing.T) {
	f := newPaidFix(t, "")
	f.orderRows = "[]"
	res := f.buy(url.Values{"email": {"new@example.com"}}, nil)
	if res.Status != 200 || !strings.Contains(res.Body, "Enrolment opens soon") || len(f.st.calls) != 0 {
		t.Fatalf("%d %d calls", res.Status, len(f.st.calls))
	}
}

func TestPaidEnrolBadAddress(t *testing.T) {
	f := newPaidFix(t, "")
	if res := f.buy(url.Values{"email": {"nope"}}, nil); res.Status != 422 || len(f.orders) != 0 || len(f.st.calls) != 0 {
		t.Errorf("%d", res.Status)
	}
}

func TestPaidEnrolStripeFailure(t *testing.T) {
	for name, c := range map[string][2]string{
		"unavailable": {"503", `{"error":{"message":"` + testStripeKey + `"}}`},
		"refused":     {"400", `{}`},
		"bad url":     {"200", `{"id":"cs_test_c1","url":"https://evil.example/pay"}`},
		"bad id":      {"200", `{"id":"x","url":"` + courseCheckoutURL + `"}`},
	} {
		f := newPaidFix(t, "")
		f.st.answers["POST "+stripeAPI+"/v1/checkout/sessions"] = c
		res := f.buy(url.Values{"email": {"new@example.com"}}, nil)
		if res.Status != 503 || !strings.Contains(res.Body, "Try again later") || strings.Contains(res.Body, "checkout.stripe.com") {
			t.Errorf("%s: %d %s", name, res.Status, res.Body)
		}
		if len(f.abandoned) != 1 || f.abandoned[0] != 11 || len(f.sessions) != 0 {
			t.Errorf("%s: abandoned %v sessions %v", name, f.abandoned, f.sessions)
		}
		assertNoSecrets(t, f.h.logs, testStripeKey)
	}
}

func TestPaidEnrolBundle(t *testing.T) {
	f := newPaidFix(t, "")
	f.row = "null"
	f.member(1, "ada@example.com", "active")
	cookies, csrf := f.signIn(t, 1)
	vals := url.Values{"offer": {"9"}, "csrf": {csrf}}
	res := f.buy(vals, cookies)
	if res.Status != 200 || !strings.Contains(res.Body, courseCheckoutURL) {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	g := f.created()[0].form()
	if g.Get("line_items[0][price]") != "price_2" || g.Get("metadata[hm_course_offer]") != "9" || g.Get("cancel_url") != enrolOrigin+"/enrol?offer=9" {
		t.Errorf("bundle form %v", g)
	}
	if argInt(f.orders[0], 0) != 9 {
		t.Errorf("order %v", f.orders[0])
	}
	// Holding every course already: nothing to buy.
	f.bundleHad = 2
	n := len(f.st.calls)
	res = f.buy(vals, cookies)
	if res.Status != 200 || !strings.Contains(res.Body, "already enrolled") || len(f.st.calls) != n || len(f.orders) != 1 {
		t.Errorf("already enrolled: %d %s", res.Status, res.Body)
	}
	// Holding some: still sold.
	f.bundleHad = 1
	if res = f.buy(vals, cookies); !strings.Contains(res.Body, courseCheckoutURL) {
		t.Errorf("partial: %s", res.Body)
	}
}

func TestPaidCheckoutSQLGuardWords(t *testing.T) {
	for _, q := range []string{sqlInsertOrder, sqlOrderSession, sqlOrderAbandon, sqlCoursesEnrolled} {
		assertGuardWords(t, q)
	}
	if strings.Contains(sqlInsertOrder, "$8") {
		t.Error("the order takes an amount argument")
	}
}

package main

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// hookRig is a fake host with the webhook's statements. Every write is
// recorded in call order as "grant", "release", "invoice", ... or
// "record:<id>".
type hookRig struct {
	h       *fakeHost
	seen    map[string]bool
	writes  []string
	failing string // "seen" | "record" | "effect": that step fails
	grant   string // what grantSQL answers
}

func newHookRig(t *testing.T) *hookRig {
	t.Helper()
	fixedNow(t, time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC))
	r := &hookRig{h: newFakeHost(t), seen: map[string]bool{}, grant: `{"granted":true,"booked":true,"known":false,"lapsed_booking":null}`}
	r.h.withStripeSettings()
	boom := func(step string) error {
		if r.failing == step {
			return &sdk.HostError{Code: sdk.ErrInternal, Message: "boom " + testStripeSecret}
		}
		return nil
	}
	r.h.answer = func(c call) (string, error) {
		switch c.sql {
		case eventSeenSQL:
			if err := boom("seen"); err != nil {
				return "", err
			}
			return strconv.FormatBool(r.seen[c.args[0].(string)]), nil
		case recordEventSQL:
			if err := boom("record"); err != nil {
				return "", err
			}
			r.seen[c.args[0].(string)] = true
			r.writes = append(r.writes, "record:"+c.args[0].(string))
			return "null", nil
		}
		if err := boom("effect"); err != nil {
			return "", err
		}
		switch c.sql {
		case grantSQL:
			r.writes = append(r.writes, "grant")
			return r.grant, nil
		case releaseSQL:
			r.writes = append(r.writes, "release")
			return `{"released":true,"bookings":1}`, nil
		case invoicePaidSQL:
			r.writes = append(r.writes, "invoice")
			return `{"found":false,"inserted":false}`, nil
		case invoiceFailedSQL:
			r.writes = append(r.writes, "failed")
			return `{"found":true,"changed":true}`, nil
		case subscriptionSQL:
			r.writes = append(r.writes, "subscription")
			return `{"found":true,"applied":true}`, nil
		case refundSQL:
			r.writes = append(r.writes, "refund")
			return `{"found":true,"voided":3}`, nil
		}
		return "null", nil
	}
	return r
}

func hookReq(body, sig string) sdk.HTTPRequest {
	h := map[string]string{"content-type": "application/json"}
	if sig != "" {
		h["Stripe-Signature"] = sig
	}
	return sdk.HTTPRequest{Method: http.MethodPost, Pattern: "/stripe/webhook", Headers: h, Body: body}
}

func signedHookReq(body string) sdk.HTTPRequest {
	ts := strconv.FormatInt(now().Unix(), 10)
	return hookReq(body, "t="+ts+",v1="+sign(testStripeSecret, ts, body))
}

func postHook(t *testing.T, r sdk.HTTPRequest) (int, string) {
	t.Helper()
	res, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	return res.Status, res.Body
}

func eventBody(id, typ, object string) string {
	return `{"id":"` + id + `","type":"` + typ + `","created":1800000000,"data":{"object":` + object + `}}`
}

const (
	completedObj = `{"id":"cs_test_1","mode":"payment","payment_status":"paid","customer":"cus_1","payment_intent":"pi_1","metadata":{"cb_purchase":"31","cb_booking":"32","cb_site":"` + testSite + `"}}`
	completedEv  = `{"id":"evt_c1","type":"checkout.session.completed","created":1800000000,"data":{"object":` + completedObj + `}}`
)

func TestWebhookRejects(t *testing.T) {
	body := completedEv
	ts := strconv.FormatInt(now().Unix(), 10)
	good := sign(testStripeSecret, ts, body)
	rig := newHookRig(t)
	stale, future := strconv.FormatInt(now().Unix()-301, 10), strconv.FormatInt(now().Unix()+301, 10)
	cases := map[string]sdk.HTTPRequest{
		"no header":    hookReq(body, ""),
		"garbage":      hookReq(body, "v1=zz"),
		"wrong secret": hookReq(body, "t="+ts+",v1="+sign("whsec_otherfake01", ts, body)),
		"stale":        hookReq(body, "t="+stale+",v1="+sign(testStripeSecret, stale, body)),
		"future":       hookReq(body, "t="+future+",v1="+sign(testStripeSecret, future, body)),
		"body changed": hookReq(strings.Replace(body, "paid", "unpaid", 1), "t="+ts+",v1="+good),
		"base64":       {Method: "POST", Pattern: "/stripe/webhook", Headers: map[string]string{"content-type": "application/json"}, BodyB64: "AAEC"},
		"too large":    signedHookReq(strings.Repeat("x", maxWebhookBody+1)),
		"text/plain": {Method: "POST", Pattern: "/stripe/webhook", Body: body,
			Headers: map[string]string{"content-type": "text/plain", "stripe-signature": "t=" + ts + ",v1=" + good}},
		"not json":    signedHookReq("not json"),
		"id not evt_": signedHookReq(strings.Replace(body, "evt_c1", "xyz_1", 1)),
		"empty":       signedHookReq(""),
	}
	for name, req := range cases {
		rig.h.calls = nil
		if status, out := postHook(t, req); status != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, status, out)
		}
		if len(rig.h.calls) != 0 || len(rig.writes) != 0 {
			t.Errorf("%s: %d db calls", name, len(rig.h.calls))
		}
	}
}

func TestWebhookUnconfigured(t *testing.T) {
	for _, doc := range []string{`{}`, `{"stripe_secret_key":"` + testStripeKey + `"}`} {
		rig := newHookRig(t)
		rig.h.settings = doc
		if status, out := postHook(t, signedHookReq(completedEv)); status != http.StatusBadRequest || strings.Contains(out, "whsec") {
			t.Errorf("%d %s", status, out)
		}
		if len(rig.h.logs) != 0 || len(rig.h.calls) != 0 {
			t.Errorf("logs %v, %d calls", rig.h.logs, len(rig.h.calls))
		}
	}
}

func TestWebhookIgnoredType(t *testing.T) {
	rig := newHookRig(t)
	status, out := postHook(t, signedHookReq(eventBody("evt_x1", "customer.created", `{"id":"cus_1"}`)))
	if status != 200 || out != `{"status":"ignored"}` || len(rig.h.calls) != 0 {
		t.Errorf("%d %s, %d calls", status, out, len(rig.h.calls))
	}
}

func TestWebhookReplayThrice(t *testing.T) {
	rig := newHookRig(t)
	want := []string{`{"status":"granted"}`, `{"status":"duplicate"}`, `{"status":"duplicate"}`}
	for i, w := range want {
		if status, out := postHook(t, signedHookReq(completedEv)); status != 200 || out != w {
			t.Errorf("delivery %d: %d %s", i+1, status, out)
		}
	}
	if strings.Join(rig.writes, ",") != "grant,record:evt_c1" {
		t.Errorf("writes %v", rig.writes)
	}
}

func TestWebhookRecordAfterEffect(t *testing.T) {
	rig := newHookRig(t)
	rig.failing = "effect"
	if status, out := postHook(t, signedHookReq(completedEv)); status != http.StatusServiceUnavailable || strings.Contains(out, "boom") {
		t.Errorf("%d %s", status, out)
	}
	if rig.seen["evt_c1"] || len(rig.writes) != 0 {
		t.Errorf("recorded after a failed effect: %v", rig.writes)
	}
	rig.failing = "record"
	if status, _ := postHook(t, signedHookReq(completedEv)); status != http.StatusServiceUnavailable {
		t.Errorf("record failure: %d", status)
	}
	if strings.Join(rig.writes, ",") != "grant" {
		t.Errorf("writes %v: the effect runs before the record", rig.writes)
	}
	rig.failing = "seen"
	if status, _ := postHook(t, signedHookReq(completedEv)); status != http.StatusServiceUnavailable {
		t.Errorf("seen failure: %d", status)
	}
}

func TestWebhookRetryUnknownMembership(t *testing.T) {
	rig := newHookRig(t)
	inv := `{"id":"in_1","customer":"cus_1","subscription":"sub_1","subscription_details":{"metadata":{"cb_purchase":"41","cb_site":"` + testSite + `"}},"lines":{"data":[{"period":{"end":1802900000}}]}}`
	if status, _ := postHook(t, signedHookReq(eventBody("evt_i1", "invoice.paid", inv))); status != http.StatusServiceUnavailable {
		t.Errorf("status %d, want 503", status)
	}
	if rig.seen["evt_i1"] {
		t.Error("recorded")
	}
	// a subscription that is not ours is answered 200
	foreign := `{"id":"in_2","customer":"cus_9","subscription":"sub_9","lines":{"data":[]}}`
	if status, out := postHook(t, signedHookReq(eventBody("evt_i2", "invoice.paid", foreign))); status != 200 || out != `{"status":"ignored"}` {
		t.Errorf("foreign: %d %s", status, out)
	}
}

func TestWebhookGrantNotStoredYetRetries(t *testing.T) {
	rig := newHookRig(t)
	rig.grant = `{"granted":false,"booked":false,"known":false,"lapsed_booking":null}`
	if status, _ := postHook(t, signedHookReq(completedEv)); status != http.StatusServiceUnavailable {
		t.Errorf("status %d, want 503", status)
	}
	rig.grant = `{"granted":false,"booked":false,"known":true,"lapsed_booking":null}`
	if status, out := postHook(t, signedHookReq(completedEv)); status != 200 || out != `{"status":"known"}` {
		t.Errorf("replayed grant: %d %s", status, out)
	}
}

func TestWebhookUnpaidWaits(t *testing.T) {
	rig := newHookRig(t)
	body := eventBody("evt_u1", "checkout.session.completed", strings.Replace(completedObj, `"paid"`, `"unpaid"`, 1))
	if status, out := postHook(t, signedHookReq(body)); status != 200 || out != `{"status":"waiting"}` {
		t.Errorf("%d %s", status, out)
	}
	if strings.Join(rig.writes, ",") != "record:evt_u1" {
		t.Errorf("writes %v: an unpaid session must not grant", rig.writes)
	}
	for _, ps := range []string{"no_payment_required", "bogus"} {
		rig.writes = nil
		b := eventBody("evt_u2"+ps[:2], "checkout.session.completed", strings.Replace(completedObj, `"paid"`, `"`+ps+`"`, 1))
		postHook(t, signedHookReq(b))
		for _, w := range rig.writes {
			if w == "grant" {
				t.Errorf("%s granted", ps)
			}
		}
	}
}

func TestWebhookAsyncAndRelease(t *testing.T) {
	rig := newHookRig(t)
	postHook(t, signedHookReq(eventBody("evt_a1", "checkout.session.async_payment_succeeded", completedObj)))
	postHook(t, signedHookReq(eventBody("evt_a2", "checkout.session.async_payment_failed", completedObj)))
	postHook(t, signedHookReq(eventBody("evt_a3", "checkout.session.expired", completedObj)))
	if got := strings.Join(rig.writes, ","); got != "grant,record:evt_a1,release,record:evt_a2,release,record:evt_a3" {
		t.Errorf("writes %s", got)
	}
}

func TestWebhookNotOursIs200(t *testing.T) {
	rig := newHookRig(t)
	foreign := `{"id":"cs_test_9","mode":"payment","payment_status":"paid","metadata":{}}`
	if status, out := postHook(t, signedHookReq(eventBody("evt_f1", "checkout.session.completed", foreign))); status != 200 || out != `{"status":"ignored"}` {
		t.Errorf("%d %s", status, out)
	}
	setup := strings.Replace(completedObj, `"payment"`, `"setup"`, 1)
	if status, out := postHook(t, signedHookReq(eventBody("evt_f2", "checkout.session.completed", setup))); status != 200 || out != `{"status":"ignored"}` {
		t.Errorf("%d %s", status, out)
	}
	if status, _ := postHook(t, signedHookReq(eventBody("evt_f3", "checkout.session.completed", `{"id":"cs/../x","mode":"payment"}`))); status != 400 {
		t.Errorf("a bad id: %d", status)
	}
	for _, w := range rig.writes {
		if w == "grant" {
			t.Error("granted")
		}
	}
}

func TestWebhookLogsNoSecrets(t *testing.T) {
	rig := newHookRig(t)
	rig.failing = "effect"
	rig.h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	postHook(t, signedHookReq(completedEv))
	rig.failing = "record"
	postHook(t, signedHookReq(completedEv))
	if len(rig.h.logs) != 2 {
		t.Fatalf("logs %v", rig.h.logs)
	}
	for _, l := range rig.h.logs {
		for _, bad := range []string{testStripeSecret, testStripeKey, "cs_test_1", "pi_1", "cus_1", "evt_c1", "boom", "example.test", "31"} {
			if strings.Contains(l, bad) {
				t.Errorf("log %q contains %q", l, bad)
			}
		}
	}
}

func TestWebhookDispatchesEveryType(t *testing.T) {
	rig := newHookRig(t)
	objs := map[string]string{
		"invoice.payment_failed":        `{"id":"in_1","subscription":"sub_1"}`,
		"customer.subscription.updated": `{"id":"sub_1","status":"active","items":{"data":[{"current_period_end":1803000000}]}}`,
		"customer.subscription.deleted": `{"id":"sub_1","status":"canceled","ended_at":1800000000}`,
		"charge.refunded":               `{"id":"ch_1","payment_intent":"pi_1","amount":100,"amount_refunded":100,"refunded":true}`,
	}
	want := map[string]string{"invoice.payment_failed": "failed", "customer.subscription.updated": "subscription",
		"customer.subscription.deleted": "subscription", "charge.refunded": "refund"}
	i := 0
	for typ, obj := range objs {
		i++
		rig.writes = nil
		id := "evt_d" + strconv.Itoa(i)
		if status, out := postHook(t, signedHookReq(eventBody(id, typ, obj))); status != 200 {
			t.Errorf("%s: %d %s", typ, status, out)
		}
		if len(rig.writes) != 2 || rig.writes[0] != want[typ] {
			t.Errorf("%s: writes %v", typ, rig.writes)
		}
	}
}

// testSite is the marker the tests give this install; siteOrigin needs a host
// the unit tests do not fake.
const testSite = "site-test-1"

func init() { siteMarker = func() string { return testSite } }

// A Stripe account shared by two sites: an event without this install's
// marker, or with another's, is answered 200 and never retried.
func TestWebhookOtherSiteIgnored(t *testing.T) {
	rig := newHookRig(t)
	rig.grant = `{"granted":false,"booked":false,"known":false,"lapsed_booking":null}`
	for i, meta := range []string{`{"cb_purchase":"31"}`, `{"cb_purchase":"31","cb_site":"another"}`} {
		n := strconv.Itoa(i)
		obj := `{"id":"cs_x","mode":"payment","payment_status":"paid","metadata":` + meta + `}`
		if status, out := postHook(t, signedHookReq(eventBody("evt_o1"+n, "checkout.session.completed", obj))); status != 200 || out != `{"status":"ignored"}` {
			t.Errorf("%s: %d %s", meta, status, out)
		}
		inv := `{"id":"in_o","customer":"cus_o","subscription":"sub_o","subscription_details":{"metadata":` + meta + `},"lines":{"data":[]}}`
		if status, out := postHook(t, signedHookReq(eventBody("evt_o2"+n, "invoice.paid", inv))); status != 200 || out != `{"status":"ignored"}` {
			t.Errorf("invoice %s: %d %s", meta, status, out)
		}
	}
	if markerOf("https://a.example") == markerOf("https://b.example") || markerOf("https://a.example") != markerOf("https://a.example") {
		t.Error("markerOf does not tell sites apart")
	}
}

// When this install's marker is unknown (the host did not answer) an event that
// carries a marker cannot be told from one of ours: it is retried, not ignored.
func TestWebhookUnknownSiteMarkerRetries(t *testing.T) {
	rig := newHookRig(t)
	rig.grant = `{"granted":false,"booked":false,"known":false,"lapsed_booking":null}`
	old := siteMarker
	siteMarker = func() string { return "" }
	t.Cleanup(func() { siteMarker = old })
	obj := `{"id":"cs_x","mode":"payment","payment_status":"paid","metadata":{"cb_purchase":"31","cb_site":"` + testSite + `"}}`
	if status, out := postHook(t, signedHookReq(eventBody("evt_u1", "checkout.session.completed", obj))); status != 503 {
		t.Errorf("checkout: %d %s", status, out)
	}
	none := `{"id":"cs_x","mode":"payment","payment_status":"paid","metadata":{"cb_purchase":"31"}}`
	if status, out := postHook(t, signedHookReq(eventBody("evt_u2", "checkout.session.completed", none))); status != 200 {
		t.Errorf("no marker: %d %s", status, out)
	}
}

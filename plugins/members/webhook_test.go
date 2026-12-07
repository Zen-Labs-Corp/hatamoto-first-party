package main

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// stripeHookRig is a fake host with the webhook statements: the event table and the
// plan effects, every write recorded in call order.
type stripeHookRig struct {
	h       *fakeHost
	seen    map[string]bool
	writes  []string // "effect" or "record:<id>", in call order
	failing string   // "effect" | "seen" | "record": that step fails
	applied *planRig
}

func newStripeHookRig(t *testing.T) *stripeHookRig {
	t.Helper()
	pr := newPlanRig(t)
	pr.heldSub, pr.heldCustomer = "sub_test1", "cus_test1"
	r := &stripeHookRig{h: pr.h, seen: map[string]bool{}, applied: pr}
	r.h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	fail := func(step string) error {
		if r.failing == step {
			return &sdk.HostError{Code: sdk.ErrInternal, Message: "boom " + testStripeSecret}
		}
		return nil
	}
	r.h.db[sqlEventSeen] = func(a []any) (string, int64, error) {
		if err := fail("seen"); err != nil {
			return "", 0, err
		}
		return strconv.FormatBool(r.seen[argStr(a, 0)]), 0, nil
	}
	r.h.db[sqlRecordEvent] = func(a []any) (string, int64, error) {
		if err := fail("record"); err != nil {
			return "", 0, err
		}
		r.seen[argStr(a, 0)] = true
		r.writes = append(r.writes, "record:"+argStr(a, 0))
		return "", 1, nil
	}
	inner := r.h.db[sqlApplySubscription]
	r.h.db[sqlApplySubscription] = func(a []any) (string, int64, error) {
		if err := fail("effect"); err != nil {
			return "", 0, err
		}
		r.writes = append(r.writes, "effect")
		return inner(a)
	}
	return r
}

func hookRequest(body, sig string) sdk.HTTPRequest {
	h := map[string]string{"content-type": "application/json"}
	if sig != "" {
		h["Stripe-Signature"] = sig
	}
	return sdk.HTTPRequest{Method: http.MethodPost, Pattern: "/hooks/stripe", Headers: h, Body: body}
}

func signedHook(body string) sdk.HTTPRequest {
	ts := strconv.FormatInt(now().Unix(), 10)
	return hookRequest(body, "t="+ts+",v1="+sign(testStripeSecret, ts, body))
}

func postHook(t *testing.T, r sdk.HTTPRequest) (int, string) {
	t.Helper()
	res, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	return res.Status, res.Body
}

const subUpdatedBody = `{"id":"evt_u1","type":"customer.subscription.updated","created":1800100000,"data":{"object":{"id":"sub_test1","customer":"cus_test1","status":"active","metadata":{"hm_tier":"pro"},"items":{"data":[{"current_period_end":1803800000,"price":{"recurring":{"interval":"month"}}}]}}}}`

func TestStripeWebhook(t *testing.T) {
	t.Run("bad requests are 400 and write nothing", func(t *testing.T) {
		body := subUpdatedBody
		ts := strconv.FormatInt(now().Unix(), 10)
		stale := strconv.FormatInt(now().Unix()-301, 10)
		future := strconv.FormatInt(now().Unix()+301, 10)
		good := sign(testStripeSecret, ts, body)
		cases := map[string]sdk.HTTPRequest{
			"missing header": hookRequest(body, ""),
			"bad v1":         hookRequest(body, "t="+ts+",v1="+strings.Repeat("0", 64)),
			"stale":          hookRequest(body, "t="+stale+",v1="+sign(testStripeSecret, stale, body)),
			"future":         hookRequest(body, "t="+future+",v1="+sign(testStripeSecret, future, body)),
			"body changed":   hookRequest(strings.Replace(body, "active", "trialing", 1), "t="+ts+",v1="+good),
			"wrong secret":   hookRequest(body, "t="+ts+",v1="+sign("whsec_otherfake01", ts, body)),
			"garbage":        hookRequest(body, "v1=zz"),
			"not json":       signedHook("not json"),
			"id not evt_":    signedHook(strings.Replace(body, "evt_u1", "xyz_1", 1)),
			"form type": {Method: "POST", Pattern: "/hooks/stripe", Body: body,
				Headers: map[string]string{"content-type": "application/x-www-form-urlencoded", "stripe-signature": "t=" + ts + ",v1=" + good}},
			"empty":     signedHook(""),
			"base64":    {Method: "POST", Pattern: "/hooks/stripe", Headers: map[string]string{"content-type": "application/json"}, BodyB64: "AAEC"},
			"too large": signedHook(strings.Repeat("x", maxWebhookBody+1)),
		}
		for name, req := range cases {
			rig := newStripeHookRig(t)
			if status, out := postHook(t, req); status != 400 {
				t.Errorf("%s: %d %s", name, status, out)
			}
			if len(rig.writes) != 0 || len(rig.h.callsOf(sdk.FnDBExec)) != 0 {
				t.Errorf("%s: wrote %v", name, rig.writes)
			}
		}
	})

	t.Run("no webhook secret stored", func(t *testing.T) {
		rig := newStripeHookRig(t)
		rig.h.settings = `{"stripe_secret_key":"` + testStripeKey + `"}`
		if status, out := postHook(t, signedHook(subUpdatedBody)); status != 400 || strings.Contains(out, testStripeSecret) {
			t.Fatalf("%d %s", status, out)
		}
	})

	t.Run("a header name in any case is read", func(t *testing.T) {
		newStripeHookRig(t)
		r := signedHook(subUpdatedBody)
		r.Headers = map[string]string{"Content-Type": "application/json; charset=utf-8", "STRIPE-SIGNATURE": r.Headers["Stripe-Signature"]}
		if status, out := postHook(t, r); status != 200 {
			t.Fatalf("%d %s", status, out)
		}
	})

	t.Run("a valid event runs its effect, then is recorded once", func(t *testing.T) {
		rig := newStripeHookRig(t)
		status, out := postHook(t, signedHook(subUpdatedBody))
		if status != 200 || out != `{"status":"ok"}` {
			t.Fatalf("%d %s", status, out)
		}
		if got := strings.Join(rig.writes, ","); got != "effect,record:evt_u1" {
			t.Fatalf("writes %s", got)
		}
	})

	t.Run("a replayed event is a duplicate and writes nothing", func(t *testing.T) {
		rig := newStripeHookRig(t)
		rig.seen["evt_u1"] = true
		status, out := postHook(t, signedHook(subUpdatedBody))
		if status != 200 || out != `{"status":"duplicate"}` || len(rig.writes) != 0 {
			t.Fatalf("%d %s writes %v", status, out, rig.writes)
		}
	})

	t.Run("an unknown signed type is ignored with no write", func(t *testing.T) {
		rig := newStripeHookRig(t)
		body := strings.Replace(subUpdatedBody, "customer.subscription.updated", "charge.refunded", 1)
		status, out := postHook(t, signedHook(body))
		if status != 200 || out != `{"status":"ignored"}` || len(rig.writes) != 0 || len(rig.h.dbCalls()) != 0 {
			t.Fatalf("%d %s writes %v", status, out, rig.writes)
		}
	})

	t.Run("another product on the account is ignored and not recorded", func(t *testing.T) {
		rig := newStripeHookRig(t)
		body := strings.Replace(strings.Replace(subUpdatedBody, `"hm_tier":"pro"`, `"other":"x"`, 1), "sub_test1", "sub_other", 1)
		status, out := postHook(t, signedHook(body))
		pr := rig.applied
		if status != 200 || out != `{"status":"ignored"}` || rig.seen["evt_u1"] {
			t.Fatalf("%d %s writes %v", status, out, rig.writes)
		}
		for _, w := range rig.writes {
			if strings.HasPrefix(w, "record:") {
				t.Fatalf("recorded: %v", rig.writes)
			}
		}
		if pr.updated != 0 || pr.heldSub != "sub_test1" {
			t.Fatalf("a member changed: updated %d sub %q", pr.updated, pr.heldSub)
		}
	})

	t.Run("a failing effect is a 503 and is not recorded", func(t *testing.T) {
		rig := newStripeHookRig(t)
		rig.failing = "effect"
		status, out := postHook(t, signedHook(subUpdatedBody))
		if status != http.StatusServiceUnavailable || len(rig.writes) != 0 || rig.seen["evt_u1"] {
			t.Fatalf("%d %s writes %v", status, out, rig.writes)
		}
		assertNoSecrets(t, rig.h.logs, testStripeSecret)
		rig.failing = ""
		if status, _ := postHook(t, signedHook(subUpdatedBody)); status != 200 {
			t.Fatalf("redelivery: %d", status)
		}
	})

	t.Run("a member who is not known yet is retried", func(t *testing.T) {
		rig := newStripeHookRig(t)
		rig.applied.heldSub, rig.applied.heldCustomer = "", ""
		status, _ := postHook(t, signedHook(subUpdatedBody))
		if status != http.StatusServiceUnavailable || rig.seen["evt_u1"] {
			t.Fatalf("status %d seen %v", status, rig.seen)
		}
	})

	t.Run("database trouble before the effect is a 503", func(t *testing.T) {
		for _, step := range []string{"seen", "record"} {
			rig := newStripeHookRig(t)
			rig.failing = step
			if status, _ := postHook(t, signedHook(subUpdatedBody)); status != http.StatusServiceUnavailable {
				t.Errorf("%s: status %d", step, status)
			}
			assertNoSecrets(t, rig.h.logs, testStripeSecret)
		}
	})

	t.Run("settings unavailable is a 503", func(t *testing.T) {
		rig := newStripeHookRig(t)
		rig.h.hostErr[sdk.FnSettingsGet] = errors.New("down")
		if status, _ := postHook(t, signedHook(subUpdatedBody)); status != http.StatusServiceUnavailable {
			t.Fatalf("status %d", status)
		}
	})

	t.Run("a checkout without an address is acknowledged", func(t *testing.T) {
		rig := newStripeHookRig(t)
		body := `{"id":"evt_c1","type":"checkout.session.completed","created":1,"data":{"object":{"mode":"subscription","customer":"cus_x","subscription":"sub_x","customer_email":"nope","metadata":{"hm_tier":"pro"}}}}`
		status, out := postHook(t, signedHook(body))
		if status != 200 || out != `{"status":"ignored"}` || rig.seen["evt_c1"] {
			t.Fatalf("%d %s", status, out)
		}
	})
}

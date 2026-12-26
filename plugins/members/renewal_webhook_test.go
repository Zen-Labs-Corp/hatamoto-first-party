package main

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

const cancelURL = "POST " + stripeAPI + "/v1/subscriptions/sub_new1"

// instalmentBody is a paid checkout session for a monthly plan with the given metadata extras.
func instalmentBody(extra string) string {
	body := strings.Replace(shipCheckoutBody, "%s", "", 1)
	return strings.Replace(body, `"hm_interval":"month"`, `"hm_interval":"month"`+extra, 1)
}

func cancelCalls(f *stripeFake) []fetched {
	var out []fetched
	for _, c := range f.calls {
		if c.method+" "+c.url == cancelURL {
			out = append(out, c)
		}
	}
	return out
}

func TestInstalments(t *testing.T) {
	end := int64(1830297600)
	withEnd := `,"hm_cancel_at":"` + strconv.FormatInt(end, 10) + `"`
	setup := func(t *testing.T) (*stripeHookRig, *stripeFake) {
		r := newStripeHookRig(t)
		useClock(t, time.Unix(1800000100, 0))
		deliveryWrites(r)
		f := useStripe(t)
		f.answers[cancelURL] = [2]string{"200", `{"id":"sub_new1"}`}
		return r, f
	}
	t.Run("one cancel_at call, then the event is recorded", func(t *testing.T) {
		r, f := setup(t)
		if status, out := postHook(t, signedHook(instalmentBody(withEnd))); status != 200 {
			t.Fatalf("%d %s", status, out)
		}
		calls := cancelCalls(f)
		if len(calls) != 1 {
			t.Fatalf("%d cancel calls", len(calls))
		}
		checkKeys(t, calls[0].form(), map[string]string{"cancel_at": strconv.FormatInt(end, 10), "proration_behavior": "none"})
		if calls[0].headers["Idempotency-Key"] == "" {
			t.Error("no idempotency key")
		}
		if !r.seen["evt_s1"] {
			t.Error("event not recorded")
		}
	})
	t.Run("a failing call answers 503 and records nothing", func(t *testing.T) {
		r, f := setup(t)
		f.answers[cancelURL] = [2]string{"500", `{"error":{"message":"boom"}}`}
		if status, _ := postHook(t, signedHook(instalmentBody(withEnd))); status != 503 {
			t.Fatalf("status %d", status)
		}
		if r.seen["evt_s1"] {
			t.Error("event recorded")
		}
	})
	for _, status := range []string{"400", "403", "404"} {
		t.Run("a permanent "+status+" is recorded and answers 200", func(t *testing.T) {
			r, f := setup(t)
			f.answers[cancelURL] = [2]string{status, `{"error":{"message":"no"}}`}
			if got, out := postHook(t, signedHook(instalmentBody(withEnd))); got != 200 {
				t.Fatalf("status %d %s", got, out)
			}
			if !r.seen["evt_s1"] {
				t.Error("event not recorded")
			}
		})
	}
	t.Run("no metadata, no call", func(t *testing.T) {
		_, f := setup(t)
		if status, _ := postHook(t, signedHook(instalmentBody(""))); status != 200 {
			t.Fatalf("status %d", status)
		}
		if len(f.calls) != 0 {
			t.Errorf("%d calls", len(f.calls))
		}
	})
	t.Run("a past value makes no call", func(t *testing.T) {
		_, f := setup(t)
		if status, _ := postHook(t, signedHook(instalmentBody(`,"hm_cancel_at":"1700000000"`))); status != 200 {
			t.Fatalf("status %d", status)
		}
		if len(f.calls) != 0 {
			t.Errorf("%d calls", len(f.calls))
		}
	})
	t.Run("a delivery tier still makes the call", func(t *testing.T) {
		_, f := setup(t)
		if status, _ := postHook(t, signedHook(instalmentBody(withEnd))); status != 200 {
			t.Fatalf("status %d", status)
		}
		if !strings.Contains(instalmentBody(withEnd), `"hm_fulfil":"delivery"`) || len(cancelCalls(f)) != 1 {
			t.Errorf("%d cancel calls", len(cancelCalls(f)))
		}
	})
}

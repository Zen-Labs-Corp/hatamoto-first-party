package main

import (
	"strings"
	"testing"
)

// A burst of holds on one time stops at the share: with a capacity of 8, others'
// holds of 4 places refuse the next cart (slotCheck, as holdSlot decides).
func TestBurstHoldsStopAtTheShare(t *testing.T) {
	for held := 0; held < 8; held++ {
		sale := slotSale{Open: true, Left: 8 - held, Capacity: 8, Taken: held, Held: held, MinParty: 1, MaxParty: 10}
		got := slotCheck(sale, 1, 1)
		full := got != nil && strings.Contains(got.Body, `"slot_full"`)
		if want := held >= holdShare(8); full != want {
			t.Errorf("held %d of 8: slot_full %v, want %v (%+v)", held, full, want, got)
		}
	}
}

// Open holds of other addresses do not use up the hourly cap of a buyer: the
// count the database gives for that buyer reaches the hold, and only the
// event's real orders of the hour produce the busy refusal.
func TestBurstDoesNotBusyAnotherBuyer(t *testing.T) {
	h := slotPayHost(t)
	h.counts = `{"by_email":0,"hour":0,"waiting":0,"pending_by_email":0}`
	if code, m := h.checkout(t, slotCheckoutFields(nil)); code != 200 {
		t.Errorf("a buyer beside 179 holds of others: %d %v", code, m)
	}
	if len(h.with("INSERT INTO orders")) != 1 {
		t.Error("the buyer's cart was not held")
	}

	h = slotPayHost(t)
	h.counts = `{"by_email":0,"hour":200,"waiting":0,"pending_by_email":0}`
	if code, m := h.checkout(t, slotCheckoutFields(nil)); code != 429 || m["error"] != "busy" {
		t.Errorf("200 orders in the hour: %d %v", code, m)
	}
}

// A refused hold opens no payment session.
func TestRefusedHoldOpensNoStripeSession(t *testing.T) {
	for _, c := range []struct{ name, counts, sale, want string }{
		{"holds", `{"by_email":0,"hour":0,"waiting":0,"pending_by_email":2}`, openSale, "holds"},
		{"busy", `{"by_email":0,"hour":200,"waiting":0,"pending_by_email":0}`, openSale, "busy"},
		{"slot_full", `{"by_email":0,"hour":0,"waiting":0,"pending_by_email":0}`,
			`{"open":true,"left":4,"capacity":8,"taken":4,"held":4,"min_party":1,"max_party":6,"types":[]}`, "slot_full"},
		{"party", `{"by_email":0,"hour":0,"waiting":0,"pending_by_email":0}`,
			`{"open":true,"left":8,"capacity":8,"taken":0,"held":0,"min_party":3,"max_party":6,"types":[]}`, "party"},
	} {
		h := slotPayHost(t)
		h.counts, h.sale = c.counts, c.sale
		code, m := h.checkout(t, slotCheckoutFields(nil))
		if code < 400 || m["error"] != c.want {
			t.Errorf("%s: %d %v", c.name, code, m)
		}
		for _, f := range h.fetches {
			if strings.Contains(f.url, "api.stripe.com") {
				t.Errorf("%s: a Stripe call was made: %s", c.name, f.url)
			}
		}
		if len(h.with("INSERT INTO orders")) != 0 {
			t.Errorf("%s: places were held", c.name)
		}
	}
}

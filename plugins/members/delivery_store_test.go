package main

import (
	"strings"
	"testing"
	"time"
)

func shippingOf(line1, country string) *shipping {
	sh := &shipping{Name: "Ada"}
	sh.Address.Line1, sh.Address.Country = line1, country
	return sh
}

func TestToDelivery(t *testing.T) {
	t.Run("an overlong line is cut and control characters removed", func(t *testing.T) {
		p := toDelivery("delivery", shippingOf(strings.Repeat("é", 300)+"\n", "gb"))
		if p == nil || p.Address == nil || len([]rune(p.Address.Line1)) != 200 || p.Address.Country != "GB" {
			t.Fatalf("%+v", p)
		}
		p = toDelivery("delivery", shippingOf("1 Road\r\nFlat\x00 2", "GB"))
		if p.Address.Line1 != "1 Road  Flat  2" {
			t.Fatalf("line1 %q", p.Address.Line1)
		}
	})
	t.Run("a bad country is dropped", func(t *testing.T) {
		for _, c := range []string{"", "G", "GBR", "1B", "G\x00"} {
			if p := toDelivery("delivery", shippingOf("1 Road", c)); p.Address == nil || p.Address.Country != "" {
				t.Errorf("country %q: %+v", c, p)
			}
		}
	})
	t.Run("a pickup keeps no address", func(t *testing.T) {
		if p := toDelivery("pickup", shippingOf("1 Road", "GB")); p == nil || p.Fulfilment != "pickup" || p.Address != nil {
			t.Fatalf("%+v", p)
		}
	})
	t.Run("an empty delivery address is none", func(t *testing.T) {
		if p := toDelivery("delivery", &shipping{}); p == nil || p.Address != nil {
			t.Fatalf("%+v", p)
		}
	})
	t.Run("other values make no patch", func(t *testing.T) {
		for _, v := range []string{"", "ship", "Delivery"} {
			if toDelivery(v, shippingOf("1 Road", "GB")) != nil {
				t.Errorf("%q gives a patch", v)
			}
		}
	})
}

func TestDeliverySQLPassesGuard(t *testing.T) {
	for _, q := range []string{sqlSaveMemberDelivery, sqlSaveClaimDelivery, sqlAttachClaim} {
		assertGuardWords(t, q)
	}
	for _, want := range []string{"fulfilment = coalesce(c.fulfilment, members.fulfilment)",
		"delivery_address = CASE WHEN c.fulfilment IS NULL THEN members.delivery_address ELSE c.delivery_address END"} {
		if !strings.Contains(sqlAttachClaim, want) {
			t.Errorf("sqlAttachClaim lacks %q", want)
		}
	}
}

// The return page reads the session too, but only the signed webhook stores an
// address: an unregistered delivery statement fails the test.
func TestWelcomeReturnWritesNoDelivery(t *testing.T) {
	r := newReturnRig(t)
	body := strings.Replace(sessionJSON(t0.Add(-time.Minute), "complete", "subscription", "ada@example.com"),
		`"hm_interval":"month"`, `"hm_interval":"month","hm_fulfil":"delivery"`, 1)
	body = strings.TrimSuffix(body, "}") + `,"shipping_details":{"name":"Ada","address":{"line1":"1 Example Road","country":"GB"}}}`
	r.st.answers["GET "+stripeAPI+"/v1/checkout/sessions/"+returnID] = [2]string{"200", body}
	if _, c := r.back(returnID, nil); c["state"] != "member" {
		t.Fatalf("content %v", c)
	}
	if len(r.plan) != 1 {
		t.Fatalf("plan writes %v", r.plan)
	}
}

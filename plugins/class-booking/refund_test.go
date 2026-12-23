package main

import (
	"strings"
	"testing"
)

func TestRefundMetaPurchase(t *testing.T) {
	cases := []struct {
		m    cbMeta
		want int64
	}{
		{cbMeta{Purchase: "63", Site: testSite}, 63},
		{cbMeta{Purchase: "63"}, 0},
		{cbMeta{Purchase: "63", Site: "deadbeef0000"}, 0},
		{cbMeta{Purchase: "x", Site: testSite}, 0},
	}
	for _, c := range cases {
		if got := refundMetaPurchase(c.m); got != c.want {
			t.Errorf("%+v: %d, want %d", c.m, got, c.want)
		}
	}
	old := siteMarker
	siteMarker = func() string { return "" }
	t.Cleanup(func() { siteMarker = old })
	if got := refundMetaPurchase(cbMeta{Purchase: "63", Site: testSite}); got != 0 {
		t.Errorf("unknown install marker: %d, want 0", got)
	}
}

func TestRefundSQLFallbackNeedsNoIntent(t *testing.T) {
	if !strings.Contains(refundSQL, "COALESCE(x.stripe_payment_intent_id, '') = ''") {
		t.Error("the metadata fallback is not limited to purchases without a stored intent")
	}
}

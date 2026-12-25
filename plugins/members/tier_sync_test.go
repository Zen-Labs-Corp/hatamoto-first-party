package main

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

func i64(n int64) *int64 { return &n }

// syncRig fakes the tier statements of a sync and Stripe. writes records every
// stored value by SQL; products and prices count the ids Stripe handed out.
type syncRig struct {
	h      *fakeHost
	st     *stripeFake
	writes map[string][][]any
}

func newSyncRig(t *testing.T) *syncRig {
	t.Helper()
	r := &syncRig{h: newFakeHost(t), writes: map[string][][]any{}}
	r.st = useStripe(t)
	useClock(t, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	for _, sql := range []string{sqlSetProduct, sqlSetMonthly, sqlSetQuarterly, sqlSetAnnual, sqlClearMonthly, sqlClearQuarterly, sqlClearAnnual, sqlClearCurrency, sqlMarkTierSynced} {
		r.h.db[sql] = func(a []any) (string, int64, error) {
			r.writes[sql] = append(r.writes[sql], a)
			return "", 1, nil
		}
	}
	n := 0
	r.st.answer = func(c fetched) ([2]string, bool) {
		if c.method != "POST" || !strings.HasSuffix(c.url, "/v1/products") && !strings.HasSuffix(c.url, "/v1/prices") {
			return [2]string{}, false
		}
		n++
		kind := "price"
		if strings.HasSuffix(c.url, "/v1/products") {
			kind = "prod"
		}
		return [2]string{"200", `{"id":"` + kind + "_" + strconv.Itoa(n) + `"}`}, true
	}
	r.st.answers["POST "+stripeAPI+"/v1/prices/price_old"] = [2]string{"200", `{"id":"price_old"}`}
	r.st.answers["POST "+stripeAPI+"/v1/prices/price_oldy"] = [2]string{"200", `{"id":"price_oldy"}`}
	return r
}

// posts counts the POSTs to a path prefix.
func (r *syncRig) posts(prefix string) int {
	n := 0
	for _, c := range r.st.calls {
		if c.method == "POST" && strings.HasPrefix(strings.TrimPrefix(c.url, stripeAPI), prefix) {
			n++
		}
	}
	return n
}

func TestTierSync(t *testing.T) {
	t.Run("new tier with monthly and annual and a trial", func(t *testing.T) {
		r := newSyncRig(t)
		tr := tier{ID: 3, Slug: "pro", Name: "Pro", Benefits: "Everything\nand more", Currency: "EUR", Monthly: i64(900), Annual: i64(9000), TrialDays: 14}
		res, err := syncTier(withStripe(), tr, deadline{})
		if err != nil || !res.Synced || res.Reason != "" {
			t.Fatalf("%+v %v", res, err)
		}
		if r.posts("/v1/products") != 1 || r.posts("/v1/prices") != 2 || len(r.st.calls) != 3 {
			t.Fatalf("calls %+v", r.st.calls)
		}
		prod := r.st.calls[0].form()
		if prod.Get("name") != "Pro" || prod.Get("description") != "Everything" || prod.Get("metadata[hm_tier]") != "pro" {
			t.Errorf("product form %v", prod)
		}
		keys := map[string]bool{}
		for _, c := range r.st.calls {
			k := c.headers["Idempotency-Key"]
			if !strings.HasPrefix(k, "hm-members-tier-pro-") || keys[k] {
				t.Errorf("idempotency key %q missing or reused", k)
			}
			keys[k] = true
		}
		month, year := r.st.calls[1].form(), r.st.calls[2].form()
		if month.Get("recurring[interval]") != "month" || month.Get("unit_amount") != "900" || month.Get("currency") != "eur" || month.Get("product") != "prod_1" ||
			year.Get("recurring[interval]") != "year" || year.Get("unit_amount") != "9000" {
			t.Errorf("price forms %v %v", month, year)
		}
		for _, f := range []map[string][]string{month, year} {
			for k := range f {
				if strings.Contains(k, "trial") {
					t.Errorf("a price carries %q", k)
				}
			}
		}
		if got := r.writes[sqlSetProduct]; len(got) != 1 || got[0][1] != "prod_1" {
			t.Errorf("product write %v", got)
		}
		if m, y := r.writes[sqlSetMonthly], r.writes[sqlSetAnnual]; len(m) != 1 || m[0][1] != "price_2" || m[0][2] != float64(900) || m[0][3] != "EUR" || len(y) != 1 || y[0][1] != "price_3" {
			t.Errorf("price writes %v %v", m, y)
		}
		if len(r.writes[sqlMarkTierSynced]) != 1 {
			t.Error("synced_at not stored")
		}
	})

	t.Run("quarter price", func(t *testing.T) {
		r := newSyncRig(t)
		tr := tier{ID: 5, Slug: "box", Name: "Box", Currency: "EUR", Quarterly: i64(9900)}
		if res, err := syncTier(withStripe(), tr, deadline{}); err != nil || !res.Synced {
			t.Fatalf("%+v %v", res, err)
		}
		if r.posts("/v1/products") != 1 || r.posts("/v1/prices") != 1 {
			t.Fatalf("calls %+v", r.st.calls)
		}
		price := r.st.calls[1].form()
		if price.Get("recurring[interval]") != "month" || price.Get("recurring[interval_count]") != "3" || price.Get("unit_amount") != "9900" {
			t.Errorf("price form %v", price)
		}
		if q := r.writes[sqlSetQuarterly]; len(q) != 1 || q[0][1] != "price_2" || q[0][2] != float64(9900) {
			t.Errorf("quarterly write %v", q)
		}
	})

	t.Run("founding tier, annual only", func(t *testing.T) {
		r := newSyncRig(t)
		cap := 100
		tr := tier{ID: 4, Slug: "founding", Name: "Founding", Currency: "EUR", Annual: i64(20000), Founding: true, FoundingCap: &cap}
		if res, err := syncTier(withStripe(), tr, deadline{}); err != nil || !res.Synced {
			t.Fatalf("%+v %v", res, err)
		}
		if r.posts("/v1/products") != 1 || r.posts("/v1/prices") != 1 {
			t.Fatalf("calls %+v", r.st.calls)
		}
		price := r.st.calls[1].form()
		if price.Get("metadata[hm_founding]") != "1" || price.Get("recurring[interval]") != "year" {
			t.Errorf("price form %v", price)
		}
		if r.st.calls[0].form().Has("description") {
			t.Error("empty benefits sent a description")
		}
	})

	t.Run("unchanged tier makes no create call", func(t *testing.T) {
		r := newSyncRig(t)
		tr := tier{ID: 3, Slug: "pro", Name: "Pro", Currency: "EUR", Monthly: i64(900), Annual: i64(9000),
			ProductID: "prod_1", MonthlyPriceID: "price_2", MonthlyPriceAmount: i64(900), AnnualPriceID: "price_3", AnnualPriceAmount: i64(9000), PriceCurrency: "EUR"}
		res, err := syncTier(withStripe(), tr, deadline{})
		if err != nil || !res.Synced || len(res.Created) != 0 {
			t.Fatalf("%+v %v", res, err)
		}
		if len(r.st.calls) != 0 {
			t.Fatalf("calls %+v", r.st.calls)
		}
	})

	t.Run("amount change makes one price and archives the old one", func(t *testing.T) {
		r := newSyncRig(t)
		tr := tier{ID: 3, Slug: "pro", Name: "Pro", Currency: "EUR", Monthly: i64(1000), Annual: i64(9000),
			ProductID: "prod_1", MonthlyPriceID: "price_old", MonthlyPriceAmount: i64(900), AnnualPriceID: "price_3", AnnualPriceAmount: i64(9000), PriceCurrency: "EUR"}
		if res, err := syncTier(withStripe(), tr, deadline{}); err != nil || !res.Synced {
			t.Fatalf("%+v %v", res, err)
		}
		if r.posts("/v1/prices") != 2 || len(r.st.calls) != 2 {
			t.Fatalf("calls %+v", r.st.calls)
		}
		if r.st.calls[0].form().Get("unit_amount") != "1000" || r.st.calls[1].url != stripeAPI+"/v1/prices/price_old" || r.st.calls[1].form().Get("active") != "false" {
			t.Errorf("calls %+v", r.st.calls)
		}
		if got := r.writes[sqlSetMonthly]; len(got) != 1 || got[0][2] != float64(1000) {
			t.Errorf("monthly write %v", got)
		}
	})

	t.Run("a removed interval archives its price and forgets it", func(t *testing.T) {
		r := newSyncRig(t)
		tr := tier{ID: 3, Slug: "pro", Name: "Pro", Currency: "EUR", Monthly: i64(900),
			ProductID: "prod_1", MonthlyPriceID: "price_2", MonthlyPriceAmount: i64(900), AnnualPriceID: "price_old", AnnualPriceAmount: i64(9000), PriceCurrency: "EUR"}
		if res, err := syncTier(withStripe(), tr, deadline{}); err != nil || !res.Synced {
			t.Fatalf("%+v %v", res, err)
		}
		if len(r.st.calls) != 1 || r.st.calls[0].url != stripeAPI+"/v1/prices/price_old" || len(r.writes[sqlClearAnnual]) != 1 || len(r.writes[sqlClearMonthly]) != 0 {
			t.Errorf("calls %+v writes %v", r.st.calls, r.writes)
		}
	})

	t.Run("a currency change replaces both prices", func(t *testing.T) {
		r := newSyncRig(t)
		tr := tier{ID: 3, Slug: "pro", Name: "Pro", Currency: "USD", Monthly: i64(900), Annual: i64(9000),
			ProductID: "prod_1", MonthlyPriceID: "price_old", MonthlyPriceAmount: i64(900), AnnualPriceID: "price_oldy", AnnualPriceAmount: i64(9000), PriceCurrency: "EUR"}
		if res, err := syncTier(withStripe(), tr, deadline{}); err != nil || !res.Synced {
			t.Fatalf("%+v %v", res, err)
		}
		if r.posts("/v1/prices/") != 2 || r.posts("/v1/prices") != 4 {
			t.Fatalf("calls %+v", r.st.calls)
		}
		if len(r.writes[sqlClearCurrency]) != 1 || len(r.writes[sqlSetMonthly]) != 1 || r.writes[sqlSetMonthly][0][3] != "USD" || r.writes[sqlSetAnnual][0][3] != "USD" {
			t.Errorf("writes %v", r.writes)
		}
	})

	t.Run("Stripe failure stores nothing", func(t *testing.T) {
		r := newSyncRig(t)
		r.st.answer = func(fetched) ([2]string, bool) { return [2]string{"500", `{}`}, true }
		tr := tier{ID: 3, Slug: "pro", Name: "Pro", Currency: "EUR", Monthly: i64(900)}
		res, err := syncTier(withStripe(), tr, deadline{})
		if !errors.Is(err, errProviderDown) || res.Synced {
			t.Fatalf("%+v %v", res, err)
		}
		if len(r.writes) != 0 {
			t.Errorf("writes %v", r.writes)
		}
	})

	t.Run("a bad id from Stripe is refused", func(t *testing.T) {
		r := newSyncRig(t)
		r.st.answer = func(fetched) ([2]string, bool) { return [2]string{"200", `{"id":"../x"}`}, true }
		tr := tier{ID: 3, Slug: "pro", Name: "Pro", Currency: "EUR", Monthly: i64(900)}
		if _, err := syncTier(withStripe(), tr, deadline{}); !errors.Is(err, errProviderBadAnswer) || len(r.writes) != 0 {
			t.Fatalf("%v %v", err, r.writes)
		}
	})

	t.Run("a short deadline stops with again", func(t *testing.T) {
		r := newSyncRig(t)
		tr := tier{ID: 3, Slug: "pro", Name: "Pro", Currency: "EUR", Monthly: i64(900), ProductID: "prod_1"}
		res, err := syncTier(withStripe(), tr, newDeadline(time.Second))
		if err != nil || res.Synced || res.Reason != "again" || len(r.st.calls) != 0 || len(r.writes[sqlMarkTierSynced]) != 0 {
			t.Fatalf("%+v %v calls %d", res, err, len(r.st.calls))
		}
	})
}

func TestTierSlugRule(t *testing.T) {
	for _, s := range []string{"pro", "founding-2026", "a", "a1", "a-b"} {
		if !tierSlugRe.MatchString(s) {
			t.Errorf("%q refused", s)
		}
	}
	for _, s := range []string{"a-", "a--b", "-a", "A", "1a", "", strings.Repeat("a", 41)} {
		if tierSlugRe.MatchString(s) {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestIdemKeyIsCapped(t *testing.T) {
	short := idemKey("tier", "pro", "month")
	if short != "hm-members-tier-pro-month" {
		t.Errorf("short key %q", short)
	}
	a, b := idemKey(strings.Repeat("x", 300), "a"), idemKey(strings.Repeat("x", 300), "b")
	if len(a) > 255 || a == b {
		t.Errorf("long keys %d %v", len(a), a == b)
	}
}

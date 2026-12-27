package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// tierModel is the tiers table behind the fake host, enough for the Tiers
// routes and the sync statements.
type tierModel struct {
	rows    []*tier
	synced  map[int64]bool
	waiting []waitingClaim // pending claims the owner sees
}

func (m *tierModel) byID(id int64) *tier {
	for _, t := range m.rows {
		if t.ID == id {
			return t
		}
	}
	return nil
}

func cellOf(v any) string { return mustJSON(v) }

func (h *fakeHost) useTiers() *tierModel {
	m := &tierModel{synced: map[int64]bool{}}
	view := func(t *tier) tier { c := *t; c.Synced = m.synced[t.ID]; return c }
	h.db[sqlListTiers] = func(a []any) (string, int64, error) {
		out := []tier{}
		for _, t := range m.rows {
			if a[0] == true || !t.Archived {
				out = append(out, view(t))
			}
		}
		return cellOf(out), 0, nil
	}
	h.db[sqlWaitingClaims] = func(a []any) (string, int64, error) {
		return mustJSON(map[string]any{"total": len(m.waiting), "rows": m.waiting}), 0, nil
	}
	h.db[sqlTierByID] = func(a []any) (string, int64, error) {
		out := []tier{}
		if t := m.byID(int64(a[0].(float64))); t != nil {
			out = append(out, view(t))
		}
		return cellOf(out), 0, nil
	}
	h.db[sqlInsertTier] = func(a []any) (string, int64, error) {
		for _, t := range m.rows {
			if t.Slug == a[0] {
				return "[]", 0, nil
			}
		}
		t := &tier{ID: int64(len(m.rows) + 1), Slug: a[0].(string)}
		m.rows = append(m.rows, t)
		m.fill(t, a[1:])
		m.fillRenewal(t, a[19:])
		m.fillHousehold(t, a[22:])
		return fmt.Sprintf(`[{"id":%d}]`, t.ID), 0, nil
	}
	h.db[sqlUpdateTier] = func(a []any) (string, int64, error) {
		t := m.byID(int64(a[0].(float64)))
		m.fill(t, a[1:])
		m.fillRenewal(t, a[20:])
		m.fillHousehold(t, a[23:])
		m.synced[t.ID] = false
		return "", 1, nil
	}
	h.db[sqlArchiveTier] = func(a []any) (string, int64, error) {
		m.byID(int64(a[0].(float64))).Archived = true
		return "", 1, nil
	}
	h.db[sqlSetProduct] = func(a []any) (string, int64, error) {
		m.byID(int64(a[0].(float64))).ProductID = a[1].(string)
		return "", 1, nil
	}
	h.db[sqlSetMonthly] = func(a []any) (string, int64, error) {
		t := m.byID(int64(a[0].(float64)))
		t.MonthlyPriceID, t.MonthlyPriceAmount, t.PriceCurrency = a[1].(string), numPtr(a[2]), a[3].(string)
		return "", 1, nil
	}
	h.db[sqlSetQuarterly] = func(a []any) (string, int64, error) {
		t := m.byID(int64(a[0].(float64)))
		t.QuarterlyPriceID, t.QuarterlyPriceAmount, t.PriceCurrency = a[1].(string), numPtr(a[2]), a[3].(string)
		return "", 1, nil
	}
	h.db[sqlSetAnnual] = func(a []any) (string, int64, error) {
		t := m.byID(int64(a[0].(float64)))
		t.AnnualPriceID, t.AnnualPriceAmount, t.PriceCurrency = a[1].(string), numPtr(a[2]), a[3].(string)
		return "", 1, nil
	}
	h.db[sqlMarkTierSynced] = func(a []any) (string, int64, error) {
		m.synced[int64(a[0].(float64))] = true
		return "", 1, nil
	}
	return m
}

// fill stores the editable columns of an insert or update (args $2..$19 minus the time, or $1..$18 of an insert after the slug).
func (m *tierModel) fill(t *tier, a []any) {
	t.Name, t.Benefits, t.Currency = a[0].(string), a[1].(string), a[2].(string)
	t.Monthly, t.Annual = numPtr(a[3]), numPtr(a[4])
	t.Founding = a[5].(bool)
	if n := numPtr(a[6]); n != nil {
		c := int(*n)
		t.FoundingCap = &c
	} else {
		t.FoundingCap = nil
	}
	t.TrialDays, t.SortOrder = int(a[7].(float64)), int(a[8].(float64))
	t.InvoiceAllowed = a[9].(bool)
	t.Quarterly, t.IncludesDelivery, t.PickupAllowed = numPtr(a[10]), a[11].(bool), a[12].(bool)
	t.DeliveryCountries = nil
	if c := a[13].(string); c != "" {
		t.DeliveryCountries = strings.Split(c, ",")
	}
	t.PickupText, t.PerksText, t.PerksCode, t.ConfirmText = a[14].(string), a[15].(string), a[16].(string), a[17].(string)
}

// fillRenewal stores the renewal date columns: month, day, flag.
func (m *tierModel) fillRenewal(t *tier, a []any) {
	t.RenewsMonth, t.RenewsDay = nil, nil
	if n := numPtr(a[0]); n != nil {
		v := int(*n)
		t.RenewsMonth = &v
	}
	if n := numPtr(a[1]); n != nil {
		v := int(*n)
		t.RenewsDay = &v
	}
	t.InstalmentsEndAtRenewal = a[2].(bool)
}

// fillHousehold stores the price shape and age limit columns: pricing, max adults, min age, max age.
func (m *tierModel) fillHousehold(t *tier, a []any) {
	t.Pricing = a[0].(string)
	t.MaxAdults, t.MinAge, t.MaxAge = intPtr(a[1]), intPtr(a[2]), intPtr(a[3])
}

func intPtr(v any) *int {
	n := numPtr(v)
	if n == nil {
		return nil
	}
	i := int(*n)
	return &i
}

func numPtr(v any) *int64 {
	f, ok := v.(float64)
	if !ok {
		return nil
	}
	n := int64(f)
	return &n
}

// tiersRig is a fake site with Stripe set up (or not) and the tier tables.
func tiersRig(t *testing.T, key bool) (*fakeHost, *tierModel, *stripeFake) {
	t.Helper()
	h := newFakeHost(t)
	m := h.useTiers()
	st := useStripe(t)
	useClock(t, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	if key {
		h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	}
	n := 0
	st.answer = func(c fetched) ([2]string, bool) {
		if c.method == "POST" && (strings.HasSuffix(c.url, "/v1/products") || strings.HasSuffix(c.url, "/v1/prices")) {
			n++
			return [2]string{"200", fmt.Sprintf(`{"id":"obj_%d"}`, n)}, true
		}
		return [2]string{}, false
	}
	return h, m, st
}

func TestAdminRolesPaid(t *testing.T) {
	h, m, st := tiersRig(t, true)
	m.rows = append(m.rows, &tier{ID: 1, Slug: "pro", Name: "Pro", Currency: "EUR", Monthly: i64(900)})
	routes := []struct {
		method, pattern string
	}{
		{"GET", "/admin/tiers"}, {"POST", "/admin/tiers"}, {"POST", "/admin/tiers/{id}/sync"},
		{"POST", "/admin/tiers/{id}/archive"}, {"POST", "/admin/stripe/test"},
	}
	for _, u := range []*sdk.HTTPUser{asEditor, asViewer, nil} {
		for _, r := range routes {
			code, _ := adminCall(t, r.method, r.pattern, map[string]string{"id": "1"}, u, nil, `{"slug":"x"}`)
			if code != 403 {
				t.Errorf("%s %s as %v: %d", r.method, r.pattern, u, code)
			}
		}
	}
	if len(h.calls) != 0 || len(st.calls) != 0 {
		t.Fatalf("a refused request reached the host: %d calls, %d fetches", len(h.calls), len(st.calls))
	}
	for _, r := range routes {
		code, _ := adminCall(t, r.method, r.pattern, map[string]string{"id": "1"}, asOwner, nil, `{"slug":"pro2","name":"Pro 2","monthly":"5"}`)
		if code != 200 {
			t.Errorf("%s %s as owner: %d", r.method, r.pattern, code)
		}
	}
}

func saveBody(t *testing.T, in map[string]any) string {
	t.Helper()
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAdminTiers(t *testing.T) {
	t.Run("slug rule", func(t *testing.T) {
		_, m, _ := tiersRig(t, true)
		for _, slug := range []string{"a-", "a--b", "-a", "A", "", "1a", strings.Repeat("a", 41), "a b"} {
			code, body := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, map[string]any{"slug": slug, "name": "X", "monthly": "5"}))
			if code != 400 || body["error"] != "bad slug" {
				t.Errorf("slug %q: %d %v", slug, code, body)
			}
		}
		for _, slug := range []string{"enrolled", "course-art"} {
			code, body := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, map[string]any{"slug": slug, "name": "X", "monthly": "5"}))
			if code != 400 || body["error"] != "reserved slug" {
				t.Errorf("slug %q: %d %v", slug, code, body)
			}
		}
		for _, slug := range []string{"pro", "founding-2026"} {
			code, body := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, map[string]any{"slug": slug, "name": "X", "monthly": "5"}))
			if code != 200 {
				t.Errorf("slug %q: %d %v", slug, code, body)
			}
		}
		if len(m.rows) != 2 {
			t.Errorf("%d tiers stored", len(m.rows))
		}
	})

	t.Run("create saves and syncs", func(t *testing.T) {
		_, m, st := tiersRig(t, true)
		code, body := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, map[string]any{
			"slug": "pro", "name": " Pro ", "benefits": "All posts", "currency": "eur", "monthly": "9", "annual": "90.50",
			"trial_days": 7, "sort_order": 2,
		}))
		if code != 200 || body["ok"] != true {
			t.Fatalf("%d %v", code, body)
		}
		got := m.rows[0]
		if got.Name != "Pro" || got.Currency != "EUR" || *got.Monthly != 900 || *got.Annual != 9050 || got.TrialDays != 7 || got.SortOrder != 2 || got.Founding {
			t.Errorf("stored %+v", got)
		}
		sync := body["sync"].(map[string]any)
		if sync["synced"] != true {
			t.Errorf("sync %v", sync)
		}
		if len(st.calls) != 3 {
			t.Errorf("%d Stripe calls", len(st.calls))
		}
		view := body["tier"].(map[string]any)
		if view["monthly"] != "9.00" || view["annual"] != "90.50" || view["synced"] != true {
			t.Errorf("tier %v", view)
		}
	})

	t.Run("without a key the tier is saved and not synced", func(t *testing.T) {
		_, m, st := tiersRig(t, false)
		code, body := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, map[string]any{"slug": "pro", "name": "Pro", "monthly": "9"}))
		sync, _ := body["sync"].(map[string]any)
		if code != 200 || len(m.rows) != 1 || sync["reason"] != "not_configured" || len(st.calls) != 0 {
			t.Fatalf("%d %v rows %d calls %d", code, body, len(m.rows), len(st.calls))
		}
	})

	t.Run("refusals", func(t *testing.T) {
		_, m, _ := tiersRig(t, true)
		for name, in := range map[string]map[string]any{
			"no name":          {"slug": "pro", "monthly": "9"},
			"no price":         {"slug": "pro", "name": "Pro"},
			"bad price":        {"slug": "pro", "name": "Pro", "monthly": "-1"},
			"zero price":       {"slug": "pro", "name": "Pro", "monthly": "0"},
			"too many places":  {"slug": "pro", "name": "Pro", "monthly": "9.999"},
			"bad currency":     {"slug": "pro", "name": "Pro", "monthly": "9", "currency": "euro"},
			"trial too long":   {"slug": "pro", "name": "Pro", "monthly": "9", "trial_days": 731},
			"cap without flag": {"slug": "pro", "name": "Pro", "monthly": "9", "founding_cap": 10},
			"long name":        {"slug": "pro", "name": strings.Repeat("n", 81), "monthly": "9"},
		} {
			if code, body := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, in)); code != 400 {
				t.Errorf("%s: %d %v", name, code, body)
			}
		}
		if code, _ := adminPost(t, "/admin/tiers", nil, asOwner, `{"slug":"pro","name":"Pro","monthly":"9","surprise":1}`); code != 400 {
			t.Errorf("unknown key: %d", code)
		}
		if len(m.rows) != 0 {
			t.Errorf("%d tiers stored after refusals", len(m.rows))
		}
	})

	t.Run("duplicate slug", func(t *testing.T) {
		_, _, _ = tiersRig(t, true)
		body := saveBody(t, map[string]any{"slug": "pro", "name": "Pro", "monthly": "9"})
		if code, _ := adminPost(t, "/admin/tiers", nil, asOwner, body); code != 200 {
			t.Fatal(code)
		}
		if code, _ := adminPost(t, "/admin/tiers", nil, asOwner, body); code != 409 {
			t.Errorf("second create: %d", code)
		}
	})

	t.Run("update keeps the slug, renames the product, resyncs", func(t *testing.T) {
		_, m, st := tiersRig(t, true)
		adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, map[string]any{"slug": "pro", "name": "Pro", "monthly": "9"}))
		before := len(st.calls)
		st.answers["POST "+stripeAPI+"/v1/products/obj_1"] = [2]string{"200", `{}`}
		code, body := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, map[string]any{"id": 1, "slug": "pro", "name": "Pro Plus", "monthly": "9"}))
		if code != 200 || m.rows[0].Name != "Pro Plus" || m.rows[0].Slug != "pro" {
			t.Fatalf("%d %v %+v", code, body, m.rows[0])
		}
		if len(st.calls) != before+1 || st.calls[before].url != stripeAPI+"/v1/products/obj_1" || st.calls[before].form().Get("name") != "Pro Plus" {
			t.Errorf("calls %+v", st.calls[before:])
		}
		if code, body := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, map[string]any{"id": 1, "slug": "other", "name": "X", "monthly": "9"})); code != 400 {
			t.Errorf("slug change: %d %v", code, body)
		}
		if code, _ := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, map[string]any{"id": 9, "name": "X", "monthly": "9"})); code != 404 {
			t.Errorf("unknown id: %d", code)
		}
	})

	t.Run("list shows archived tiers and the Stripe state only", func(t *testing.T) {
		h, m, _ := tiersRig(t, true)
		m.rows = append(m.rows, &tier{ID: 1, Slug: "pro", Name: "Pro", Currency: "EUR", Monthly: i64(900)}, &tier{ID: 2, Slug: "old", Name: "Old", Currency: "EUR", Annual: i64(5000), Archived: true})
		code, body := adminGet(t, "/admin/tiers", asOwner, nil)
		if code != 200 || len(body["tiers"].([]any)) != 2 {
			t.Fatalf("%d %v", code, body)
		}
		st := body["stripe"].(map[string]any)
		if st["ready"] != true || st["mode"] != "test" || st["hook_ready"] != true {
			t.Errorf("stripe %v", st)
		}
		raw := mustJSON(body)
		if strings.Contains(raw, testStripeKey) || strings.Contains(raw, testStripeSecret) {
			t.Error("the answer holds a secret")
		}
		assertNoSecrets(t, h.logs, testStripeKey, testStripeSecret)
	})

	t.Run("owner sees the payments waiting for a sign-in, masked", func(t *testing.T) {
		h, m, _ := tiersRig(t, true)
		m.waiting = []waitingClaim{{ID: 3, Email: "ada@example.com", Tier: "pro", Status: "active", Created: "2027-01-01", CustomerID: "cus_1"}}
		code, body := adminGet(t, "/admin/tiers", asOwner, nil)
		claims, _ := body["claims"].(map[string]any)
		if code != 200 || claims == nil || claims["total"] != float64(1) {
			t.Fatalf("%d %v", code, body)
		}
		row := claims["rows"].([]any)[0].(map[string]any)
		want := map[string]any{"id": float64(3), "email": "a***@example.com", "tier": "pro", "status": "active", "created": "2027-01-01", "customer_id": "cus_1"}
		if !reflect.DeepEqual(row, want) {
			t.Fatalf("row %v", row)
		}
		if strings.Contains(mustJSON(body), "ada@") {
			t.Error("the answer holds the full address")
		}
		assertNoSecrets(t, h.logs)
	})

	t.Run("sync route and Stripe failure", func(t *testing.T) {
		h, m, st := tiersRig(t, true)
		m.rows = append(m.rows, &tier{ID: 1, Slug: "pro", Name: "Pro", Currency: "EUR", Monthly: i64(900)})
		code, body := adminPost(t, "/admin/tiers/{id}/sync", map[string]string{"id": "1"}, asOwner, "")
		if sync := body["sync"].(map[string]any); code != 200 || sync["synced"] != true {
			t.Fatalf("%d %v", code, body)
		}
		st.answer = func(fetched) ([2]string, bool) { return [2]string{"500", `{"error":"` + testStripeKey + `"}`}, true }
		m.rows[0].ProductID, m.rows[0].MonthlyPriceID = "", ""
		code, body = adminPost(t, "/admin/tiers/{id}/sync", map[string]string{"id": "1"}, asOwner, "")
		if sync := body["sync"].(map[string]any); code != 200 || sync["synced"] != false || sync["reason"] != "down" {
			t.Fatalf("%d %v", code, body)
		}
		if strings.Contains(mustJSON(body), testStripeKey) {
			t.Error("the answer holds the key")
		}
		assertNoSecrets(t, h.logs, testStripeKey, testStripeSecret)
		if code, _ := adminPost(t, "/admin/tiers/{id}/sync", map[string]string{"id": "7"}, asOwner, ""); code != 404 {
			t.Errorf("unknown tier: %d", code)
		}
		if code, _ := adminPost(t, "/admin/tiers/{id}/sync", map[string]string{"id": "x"}, asOwner, ""); code != 400 {
			t.Errorf("bad id: %d", code)
		}
	})

	t.Run("archive", func(t *testing.T) {
		_, m, st := tiersRig(t, true)
		m.rows = append(m.rows, &tier{ID: 1, Slug: "pro", Name: "Pro", Currency: "EUR", Monthly: i64(900), ProductID: "prod_9"})
		st.answers["POST "+stripeAPI+"/v1/products/prod_9"] = [2]string{"200", `{}`}
		code, _ := adminPost(t, "/admin/tiers/{id}/archive", map[string]string{"id": "1"}, asOwner, "")
		if code != 200 || !m.rows[0].Archived || len(st.calls) != 1 || st.calls[0].form().Get("active") != "false" {
			t.Fatalf("%d %+v calls %+v", code, m.rows[0], st.calls)
		}
		if code, _ := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, map[string]any{"id": 1, "name": "Pro", "monthly": "9"})); code != 400 {
			t.Errorf("update of an archived tier: %d", code)
		}
	})

	t.Run("stripe test", func(t *testing.T) {
		_, _, st := tiersRig(t, true)
		st.answers["GET "+stripeAPI+"/v1/products?limit=1"] = [2]string{"200", `{"data":[]}`}
		if _, body := adminPost(t, "/admin/stripe/test", nil, asOwner, ""); body["ok"] != true || body["mode"] != "test" {
			t.Errorf("ok: %v", body)
		}
		st.answers["GET "+stripeAPI+"/v1/products?limit=1"] = [2]string{"401", `{}`}
		if _, body := adminPost(t, "/admin/stripe/test", nil, asOwner, ""); body["ok"] != false || body["reason"] != "refused" {
			t.Errorf("refused: %v", body)
		}
		st.answers["GET "+stripeAPI+"/v1/products?limit=1"] = [2]string{"503", `{}`}
		if _, body := adminPost(t, "/admin/stripe/test", nil, asOwner, ""); body["reason"] != "down" {
			t.Errorf("down: %v", body)
		}
		_, _, st2 := tiersRig(t, false)
		if _, body := adminPost(t, "/admin/stripe/test", nil, asOwner, ""); body["reason"] != "not_configured" || len(st2.calls) != 0 {
			t.Errorf("not configured: %v", body)
		}
	})
}

func TestAdminTiersInvoiceFlag(t *testing.T) {
	_, m, _ := tiersRig(t, true)
	code, body := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, map[string]any{
		"slug": "pro", "name": "Pro", "monthly": "9", "annual": "90", "invoice_allowed": true,
	}))
	if code != 200 || !m.rows[0].InvoiceAllowed {
		t.Fatalf("%d %v stored %+v", code, body, m.rows[0])
	}
	if view := body["tier"].(map[string]any); view["invoice_allowed"] != true {
		t.Errorf("tier %v", view)
	}
	code, _ = adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, map[string]any{
		"id": 1, "slug": "pro", "name": "Pro", "monthly": "9", "annual": "90",
	}))
	if code != 200 || m.rows[0].InvoiceAllowed {
		t.Errorf("flag not cleared on update: %d %+v", code, m.rows[0])
	}
	code, body = adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, map[string]any{
		"slug": "solo", "name": "Solo", "monthly": "9", "invoice_allowed": true,
	}))
	if code != 400 || body["error"] != "Invoices need an annual price." || len(m.rows) != 1 {
		t.Errorf("monthly-only tier with the flag: %d %v rows %d", code, body, len(m.rows))
	}
}

func TestAdminTierDeliveryFields(t *testing.T) {
	save := func(m map[string]any) map[string]any {
		base := map[string]any{"slug": "box", "name": "Box", "quarterly_amount": "99"}
		for k, v := range m {
			base[k] = v
		}
		return base
	}
	t.Run("saved and read back", func(t *testing.T) {
		_, m, _ := tiersRig(t, true)
		code, body := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, save(map[string]any{
			"includes_delivery": true, "delivery_countries": []string{"gb", " ie", "GB"}, "pickup_allowed": true,
			"pickup_text": " Ask at the desk ", "perks_text": "Free shipping", "perks_code": "SPRING-10", "confirm_text": "I am 18\nor older",
		})))
		if code != 200 || body["ok"] != true {
			t.Fatalf("%d %v", code, body)
		}
		got := m.rows[0]
		if got.Quarterly == nil || *got.Quarterly != 9900 || !got.IncludesDelivery || !got.PickupAllowed || strings.Join(got.DeliveryCountries, ",") != "GB,IE" ||
			got.PickupText != "Ask at the desk" || got.PerksText != "Free shipping" || got.PerksCode != "SPRING-10" || got.ConfirmText != "I am 18 or older" {
			t.Errorf("stored %+v", got)
		}
		view := body["tier"].(map[string]any)
		if view["quarterly_amount"] != "99.00" || view["includes_delivery"] != true || view["perks_code"] != "SPRING-10" || len(view["delivery_countries"].([]any)) != 2 {
			t.Errorf("view %v", view)
		}
	})
	t.Run("countries are cleared without a delivery", func(t *testing.T) {
		_, m, _ := tiersRig(t, true)
		code, _ := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, save(map[string]any{"pickup_allowed": true, "delivery_countries": []string{"GB"}})))
		if code != 200 || len(m.rows[0].DeliveryCountries) != 0 {
			t.Errorf("%d %+v", code, m.rows[0])
		}
	})
	t.Run("refusals", func(t *testing.T) {
		_, m, _ := tiersRig(t, true)
		for name, in := range map[string]map[string]any{
			"delivery without countries": {"includes_delivery": true},
			"unknown country":            {"includes_delivery": true, "delivery_countries": []string{"ZZ"}},
			"bad perks code":             {"perks_code": "no spaces"},
			"long pickup text":           {"pickup_text": strings.Repeat("p", 501)},
			"long perks":                 {"perks_text": strings.Repeat("p", 2001)},
			"long statement":             {"confirm_text": strings.Repeat("p", 501)},
			"invoice with delivery":      {"annual": "90", "invoice_allowed": true, "includes_delivery": true, "delivery_countries": []string{"GB"}},
			"invoice with pickup":        {"annual": "90", "invoice_allowed": true, "pickup_allowed": true},
			"invoice with statement":     {"annual": "90", "invoice_allowed": true, "confirm_text": "I agree"},
			"no price":                   {"quarterly_amount": ""},
		} {
			if code, body := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, save(in))); code != 400 {
				t.Errorf("%s: %d %v", name, code, body)
			}
		}
		if len(m.rows) != 0 {
			t.Errorf("%d tiers stored after refusals", len(m.rows))
		}
	})
	t.Run("an old-shape body still saves", func(t *testing.T) {
		_, m, _ := tiersRig(t, true)
		code, _ := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, map[string]any{"slug": "pro", "name": "Pro", "monthly": "9"}))
		if code != 200 || m.rows[0].IncludesDelivery || m.rows[0].Quarterly != nil {
			t.Errorf("%d %+v", code, m.rows[0])
		}
	})
}

func TestAdminTierRenewalDate(t *testing.T) {
	save := func(m map[string]any) map[string]any {
		base := map[string]any{"slug": "club", "name": "Club", "monthly": "9", "annual": "90"}
		for k, v := range m {
			base[k] = v
		}
		return base
	}
	t.Run("saved, read back and cleared", func(t *testing.T) {
		_, m, _ := tiersRig(t, true)
		code, body := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, save(map[string]any{
			"renews_month": 9, "renews_day": 1, "instalments_end_at_renewal": true,
		})))
		if code != 200 {
			t.Fatalf("%d %v", code, body)
		}
		got := m.rows[0]
		if mo, d, ok := got.renewal(); !ok || mo != 9 || d != 1 || !got.InstalmentsEndAtRenewal {
			t.Errorf("stored %+v", got)
		}
		view := body["tier"].(map[string]any)
		if view["renews_month"] != float64(9) || view["renews_day"] != float64(1) || view["instalments_end_at_renewal"] != true {
			t.Errorf("view %v", view)
		}
		code, body = adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, save(map[string]any{"id": 1, "renews_month": 10, "renews_day": 15})))
		if code != 200 {
			t.Fatalf("update %d %v", code, body)
		}
		if mo, d, ok := m.rows[0].renewal(); !ok || mo != 10 || d != 15 || m.rows[0].InstalmentsEndAtRenewal {
			t.Errorf("updated %+v", m.rows[0])
		}
		code, _ = adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, save(map[string]any{"id": 1})))
		if _, _, ok := m.rows[0].renewal(); code != 200 || ok || m.rows[0].RenewsMonth != nil || m.rows[0].RenewsDay != nil {
			t.Errorf("not cleared: %d %+v", code, m.rows[0])
		}
	})
	t.Run("an undated save keeps the columns empty", func(t *testing.T) {
		_, m, _ := tiersRig(t, true)
		code, _ := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, save(nil)))
		got := m.rows[0]
		if code != 200 || got.RenewsMonth != nil || got.RenewsDay != nil || got.InstalmentsEndAtRenewal {
			t.Errorf("%d %+v", code, got)
		}
	})
	t.Run("refusals", func(t *testing.T) {
		_, m, _ := tiersRig(t, true)
		for name, c := range map[string]struct {
			in   map[string]any
			want string
		}{
			"day only":           {map[string]any{"renews_day": 1}, "Set both the day and the month, or neither."},
			"month only":         {map[string]any{"renews_month": 9}, "Set both the day and the month, or neither."},
			"day 29":             {map[string]any{"renews_month": 9, "renews_day": 29}, "Pick a renewal day from 1 to 28."},
			"month 13":           {map[string]any{"renews_month": 13, "renews_day": 1}, "Pick a renewal day from 1 to 28."},
			"negative day":       {map[string]any{"renews_month": 9, "renews_day": -1}, "Pick a renewal day from 1 to 28."},
			"with a trial":       {map[string]any{"renews_month": 9, "renews_day": 1, "trial_days": 7}, "A tier with a renewal date cannot have a free trial."},
			"flag without date":  {map[string]any{"instalments_end_at_renewal": true}, "Monthly instalments need a renewal date and a monthly price."},
			"flag without month": {map[string]any{"renews_month": 9, "renews_day": 1, "monthly": "", "instalments_end_at_renewal": true}, "Monthly instalments need a renewal date and a monthly price."},
		} {
			if code, body := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, save(c.in))); code != 400 || body["error"] != c.want {
				t.Errorf("%s: %d %v", name, code, body)
			}
		}
		if len(m.rows) != 0 {
			t.Errorf("%d tiers stored after refusals", len(m.rows))
		}
	})
}

func TestAdminTierHousehold(t *testing.T) {
	save := func(m map[string]any) map[string]any {
		base := map[string]any{"slug": "club", "name": "Club", "monthly": "9", "annual": "90"}
		for k, v := range m {
			base[k] = v
		}
		return base
	}
	t.Run("saved, read back and reset", func(t *testing.T) {
		_, m, _ := tiersRig(t, true)
		code, body := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, save(map[string]any{
			"pricing": "family", "max_adults": 2, "min_age": 0, "max_age": 17,
		})))
		if code != 200 {
			t.Fatalf("%d %v", code, body)
		}
		got := m.rows[0]
		if got.Pricing != "family" || !got.household() || got.MaxAdults == nil || *got.MaxAdults != 2 || *got.MinAge != 0 || *got.MaxAge != 17 {
			t.Errorf("stored %+v", got)
		}
		view := body["tier"].(map[string]any)
		if view["pricing"] != "family" || view["max_adults"] != float64(2) || view["min_age"] != float64(0) || view["max_age"] != float64(17) {
			t.Errorf("view %v", view)
		}
		code, _ = adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, save(map[string]any{"id": 1, "pricing": "person"})))
		if got := m.rows[0]; code != 200 || got.Pricing != "person" || got.MaxAdults != nil || got.MinAge != nil || got.MaxAge != nil {
			t.Errorf("updated %d %+v", code, got)
		}
		code, body = adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, save(map[string]any{"id": 1})))
		if got := m.rows[0]; code != 200 || got.Pricing != "single" || got.household() || body["tier"].(map[string]any)["pricing"] != "single" {
			t.Errorf("reset %d %+v", code, got)
		}
	})
	t.Run("refusals", func(t *testing.T) {
		_, m, _ := tiersRig(t, true)
		for name, c := range map[string]struct {
			in   map[string]any
			want string
		}{
			"unknown pricing":      {map[string]any{"pricing": "group"}, "Pick one person, per person or one family."},
			"adults on per person": {map[string]any{"pricing": "person", "max_adults": 2}, "Adults at most applies to a family price."},
			"adults on single":     {map[string]any{"max_adults": 2}, "Adults at most applies to a family price."},
			"zero adults":          {map[string]any{"pricing": "family", "max_adults": 0}, "Adults at most is from 1 to 20."},
			"too many adults":      {map[string]any{"pricing": "family", "max_adults": 21}, "Adults at most is from 1 to 20."},
			"negative age":         {map[string]any{"min_age": -1}, "Ages are from 0 to 120."},
			"age over 120":         {map[string]any{"max_age": 121}, "Ages are from 0 to 120."},
			"min above max":        {map[string]any{"min_age": 12, "max_age": 11}, "Age from cannot be above age to."},
		} {
			if code, body := adminPost(t, "/admin/tiers", nil, asOwner, saveBody(t, save(c.in))); code != 400 || body["error"] != c.want {
				t.Errorf("%s: %d %v", name, code, body)
			}
		}
		if len(m.rows) != 0 {
			t.Errorf("%d tiers stored after refusals", len(m.rows))
		}
	})
}

func TestAdminMeTiersTab(t *testing.T) {
	site(t)
	_, body := adminGet(t, "/admin/me", asOwner, nil)
	if !slices.Equal(toStrings(body["tabs"]), []string{"dashboard", "members", "people", "directory", "deliveries", "emails", "podcast", "tiers", "renewals", "import"}) {
		t.Errorf("owner tabs %v", body["tabs"])
	}
	_, body = adminGet(t, "/admin/me", asEditor, nil)
	if !slices.Equal(toStrings(body["tabs"]), []string{"members", "people", "directory", "deliveries", "emails", "podcast"}) {
		t.Errorf("editor tabs %v", body["tabs"])
	}
}

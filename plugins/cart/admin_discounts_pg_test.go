package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The admin statements against a real Postgres (skipped without
// CART_TEST_DATABASE_URL): save, token, duplicate code, list counts, delete.
func TestAdminDiscountsPostgres(t *testing.T) {
	e := openPG(t)
	e.settings = `{"currency":"GBP"}`
	seed(t, e, `INSERT INTO collections (slug, title, kind, match, sort, published, created_at, updated_at)
VALUES ('knit', 'Knitwear', 'manual', 'all', 'new', true, now(), now())`)
	cid := count(t, e, `SELECT id FROM collections WHERE slug = 'knit'`)

	save := func(d map[string]any, token string) (int, map[string]any) {
		resp, err := discountsPostAs("owner", saveDiscountBody(d, token))
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		_ = json.Unmarshal([]byte(resp.Body), &got)
		return resp.Status, got
	}
	status, got := save(with(newDiscount(), "scope", "collections", "scope_ids", []string{strconv.FormatInt(cid, 10)}), "")
	if status != 200 {
		t.Fatalf("create = %d %v", status, got)
	}
	id, token := int64(got["id"].(float64)), got["updated_at"].(string)
	if status, got = save(with(newDiscount(), "code", "spring10"), ""); status != 409 {
		t.Errorf("duplicate code (case folded) = %d %v", status, got)
	}
	if status, got = save(with(newDiscount(), "scope", "collections", "scope_ids", []string{strconv.FormatInt(cid+99, 10)}), ""); status != 400 {
		t.Errorf("missing collection = %d %v", status, got)
	}
	later := now().Add(time.Minute)
	restore := now
	now = func() time.Time { return later }
	t.Cleanup(func() { now = restore })
	edit := with(newDiscount(), "id", id, "value", 500, "max_uses", 7, "starts_at", "2026-12-20T09:00:00Z")
	if status, got = save(edit, token); status != 200 {
		t.Fatalf("edit = %d %v", status, got)
	}
	if status, _ = save(edit, token); status != 409 {
		t.Errorf("stale token = %d", status)
	}
	if n := count(t, e, `SELECT value FROM discounts WHERE id = $1 AND max_uses = 7 AND uses = 0`, id); n != 500 {
		t.Errorf("edit not stored: %d", n)
	}

	resp, _ := serve(adminRequest("GET", routeAdminDiscounts, "owner"))
	var list struct {
		Discounts []map[string]any `json:"discounts"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &list); err != nil || len(list.Discounts) != 1 || list.Discounts[0]["used"] != float64(0) {
		t.Fatalf("list = %d %s %v", resp.Status, resp.Body, err)
	}

	// An order that holds it makes it undeletable.
	seedStock(t, e, "p1", "", 10)
	if _, err := reserveOrder(discountOrder(t, id, "")); err != nil {
		t.Fatal(err)
	}
	del := map[string]any{"action": "delete", "discount": map[string]any{"id": id}}
	if resp, _ := discountsPostAs("owner", del); resp.Status != 409 || !strings.Contains(resp.Body, "Used by orders") {
		t.Errorf("delete used = %d %s", resp.Status, resp.Body)
	}
	resp, _ = serve(adminRequest("GET", routeAdminDiscounts, "owner"))
	if !strings.Contains(resp.Body, `"held": 1`) && !strings.Contains(resp.Body, `"held":1`) {
		t.Errorf("held not counted: %s", resp.Body)
	}
	seed(t, e, `DELETE FROM discount_uses`)
	seed(t, e, `UPDATE orders SET discount_id = NULL`)
	if resp, _ := discountsPostAs("owner", del); resp.Status != 200 {
		t.Errorf("delete = %d %s", resp.Status, resp.Body)
	}
	if n := count(t, e, `SELECT count(*) FROM discounts`); n != 0 {
		t.Errorf("%d discounts left", n)
	}
}

func TestAdminDiscountsAccessPostgres(t *testing.T) {
	e := openPG(t)
	e.settings = `{"currency":"GBP"}`
	d := with(newDiscount(), "access_level", "members", "access_tiers", []string{"friends"})
	resp, err := discountsPostAs("owner", saveDiscountBody(d, ""))
	if err != nil || resp.Status != 200 {
		t.Fatalf("save = %d %v %s", resp.Status, err, resp.Body)
	}
	if n := count(t, e, `SELECT count(*) FROM discounts WHERE access_level = 'members' AND access_tiers = '["friends"]'::jsonb`); n != 1 {
		t.Errorf("member scope not stored: %d", n)
	}
	resp, _ = serve(adminRequest("GET", routeAdminDiscounts, "owner"))
	if !strings.Contains(resp.Body, `"access_level":"members"`) && !strings.Contains(resp.Body, `"access_level": "members"`) {
		t.Errorf("list lacks the member scope: %s", resp.Body)
	}
}

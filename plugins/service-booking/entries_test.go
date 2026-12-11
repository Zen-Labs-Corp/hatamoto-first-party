package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func TestListEntriesPagesByCursor(t *testing.T) {
	h := newFakeHost(t)
	var cursors []any
	h.entities = func(fn string, a map[string]any) (string, error) {
		if a["schema_slug"] != serviceSchema || a["limit"] != listLimit {
			t.Errorf("args = %v", a)
		}
		cursors = append(cursors, a["cursor"])
		switch a["cursor"] {
		case nil:
			return `{"items":[{"id":"a"},{"id":"b"}],"next_cursor":"c1"}`, nil
		case "c1": // short page that still has a cursor
			return `{"items":[{"id":"c"}],"next_cursor":"c2"}`, nil
		}
		return `{"items":[{"id":"d"}],"next_cursor":null}`, nil
	}
	got, err := listEntries(serviceSchema)
	if err != nil || len(got) != 4 || got[3].ID != "d" || len(cursors) != 3 {
		t.Fatalf("got %+v, %v, cursors %v", got, err, cursors)
	}
}

func TestListEntriesCapsPages(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) {
		return `{"items":[],"next_cursor":"more"}`, nil
	}
	if _, err := listEntries(staffSchema); err == nil {
		t.Error("endless cursors must end in an error")
	}
	if len(h.entityCalls) != maxListPages {
		t.Errorf("%d pages, want %d", len(h.entityCalls), maxListPages)
	}
}

func TestServiceRow(t *testing.T) {
	cases := []struct {
		name     string
		e        entry
		duration int
		price    any
		sort     int
		active   bool
	}{
		{"string duration, number price", entry{Status: "published", Attributes: map[string]any{"duration_minutes": "90", "price_from": 68.0, "order": 3.0}}, 90, int64(6800), 3, true},
		{"rounded up to 5", entry{Status: "published", Attributes: map[string]any{"duration_minutes": 47.0}}, 50, nil, 0, true},
		{"missing duration", entry{Status: "draft"}, 60, nil, 0, false},
		{"decimal string price", entry{Status: "published", Attributes: map[string]any{"price_from": "68.50"}}, 60, int64(6850), 0, true},
		{"clamped", entry{Status: "published", Attributes: map[string]any{"duration_minutes": 9999.0, "price_from": -1.0}}, 600, nil, 0, true},
		{"junk", entry{Status: "published", Attributes: map[string]any{"duration_minutes": "x", "price_from": true}}, 60, nil, 0, true},
	}
	for _, c := range cases {
		r := serviceRow(c.e, "EUR")
		if r["duration_minutes"] != c.duration || r["price_from_cents"] != c.price || r["sort"] != c.sort || r["active"] != c.active {
			t.Errorf("%s: %v", c.name, r)
		}
	}
}

func TestStaffRow(t *testing.T) {
	r := staffRow(entry{ID: "t1", Slug: "priya", Name: "Priya", Status: "published",
		Attributes: map[string]any{"role": " Stylist ", "order": 2.0}})
	if r["entry_id"] != "t1" || r["name"] != "Priya" || r["role"] != "Stylist" || r["sort"] != 2 || r["active"] != true {
		t.Errorf("row = %v", r)
	}
	if r := staffRow(entry{ID: "t2", Slug: "x"}); r["name"] != "x" || r["active"] != false {
		t.Errorf("fallback name: %v", r)
	}
	if r := staffRow(entry{ID: "t3", Name: strings.Repeat("é", 200)}); len([]rune(r["name"].(string))) != 120 {
		t.Errorf("name not clipped to 120 runes")
	}
}

func TestUpsertSQLKeepsOwnerColumns(t *testing.T) {
	h := newFakeHost(t)
	if err := upsertServices([]map[string]any{{"service_id": "a"}}, true); err != nil {
		t.Fatal(err)
	}
	if err := upsertStaff([]map[string]any{{"entry_id": "a"}}, true); err != nil {
		t.Fatal(err)
	}
	c := h.dbCalls()
	if len(c) != 2 || c[0].args[1] != true || c[1].args[1] != true {
		t.Fatalf("calls = %+v", c)
	}
	for _, owner := range []string{"buffer_after_minutes", "payment_mode", "bookable_online", "deposit", "requires_", "noshow"} {
		if strings.Contains(c[0].sql, owner) {
			t.Errorf("service upsert touches the owner column %q", owner)
		}
	}
	for _, owner := range []string{"email", "bookable"} {
		if strings.Contains(c[1].sql, owner) {
			t.Errorf("staff upsert touches the owner column %q", owner)
		}
	}
	for _, want := range []string{"ON CONFLICT (service_id) DO UPDATE", "active = false"} {
		if !strings.Contains(c[0].sql, want) {
			t.Errorf("service SQL lacks %q", want)
		}
	}
	for _, want := range []string{"ON CONFLICT (entry_id) DO UPDATE", "entry_id IS NOT NULL", "active = false"} {
		if !strings.Contains(c[1].sql, want) {
			t.Errorf("staff SQL lacks %q", want)
		}
	}
	for _, s := range []string{c[0].sql, c[1].sql} {
		if strings.Contains(strings.ToUpper(s), "DELETE") {
			t.Error("entries are never deleted")
		}
		assertGuardWords(t, s)
	}
}

func TestSyncEntriesWritesBothAndReportsFirstError(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(fn string, a map[string]any) (string, error) {
		if a["schema_slug"] == serviceSchema {
			return `{"items":[{"id":"s1","name":"Cut","status":"published"},{"id":"bad id!","status":"published"}],"next_cursor":null}`, nil
		}
		return `{"items":[{"id":"t1","name":"Priya","status":"published"},{"status":"published"}],"next_cursor":null}`, nil
	}
	if err := syncEntries(); err != nil {
		t.Fatal(err)
	}
	c := h.dbCalls()
	if len(c) != 2 {
		t.Fatalf("calls = %+v", c)
	}
	for i, want := range []int{1, 1} {
		var rows []map[string]any
		if err := json.Unmarshal([]byte(c[i].args[0].(string)), &rows); err != nil || len(rows) != want {
			t.Errorf("call %d rows = %v, %v", i, rows, err)
		}
	}
	// A failing service list does not skip the team.
	h2 := newFakeHost(t)
	h2.entities = func(fn string, a map[string]any) (string, error) {
		if a["schema_slug"] == serviceSchema {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return `{"items":[],"next_cursor":null}`, nil
	}
	if err := syncEntries(); err == nil {
		t.Error("the first error must be returned")
	}
	if len(h2.dbCalls()) != 1 {
		t.Errorf("team not synced: %+v", h2.dbCalls())
	}
}

// fire runs an entity hook the way the host does.
func fire(t *testing.T, hook sdk.Action[sdk.EntityEvent], schema, id string) {
	t.Helper()
	in, _ := json.Marshal(sdk.EntityEvent{SchemaSlug: schema, ID: id})
	if _, err := guest.Handle(hook.Export(), in); err != nil {
		t.Fatalf("hook returned an error: %v", err)
	}
}

func TestEntryHooksIgnoreOtherSchemas(t *testing.T) {
	h := newFakeHost(t)
	for _, hook := range []sdk.Action[sdk.EntityEvent]{sdk.EntityCreated, sdk.EntityPublished, sdk.EntityUpdated} {
		fire(t, hook, "page", "x")
		fire(t, hook, serviceSchema, "")
	}
	fire(t, sdk.EntityDeleted, "page", "x")
	if len(h.calls) != 0 || len(h.entityCalls) != 0 {
		t.Errorf("calls %+v entities %+v", h.calls, h.entityCalls)
	}
}

func TestEntryCreatedUpsertsOneRow(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn != sdk.FnEntitiesGet {
			t.Errorf("fn = %s", fn)
		}
		if a["id"] == "s1" {
			return `{"id":"s1","slug":"cut","name":"Cut","status":"published","attributes":{"duration_minutes":"90","price_from":68}}`, nil
		}
		return `{"id":"t1","slug":"priya","name":"Priya","status":"published","attributes":{"role":"Stylist"}}`, nil
	}
	fire(t, sdk.EntityCreated, serviceSchema, "s1")
	fire(t, sdk.EntityPublished, staffSchema, "t1")
	c := h.dbCalls()
	if len(c) != 2 || c[0].args[1] != false || c[1].args[1] != false {
		t.Fatalf("calls = %+v", c)
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(c[0].args[0].(string)), &rows); err != nil || len(rows) != 1 ||
		rows[0]["duration_minutes"] != 90.0 || rows[0]["price_from_cents"] != 6800.0 {
		t.Errorf("service rows = %v, %v", rows, err)
	}
	if !strings.Contains(c[1].sql, "sbk_staff") {
		t.Errorf("second call = %.60q", c[1].sql)
	}
}

func TestEntryHookFailsOpenWithoutContent(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret detail"}
	}
	fire(t, sdk.EntityUpdated, serviceSchema, "s1")
	if len(h.calls) != 0 || len(h.logs) != 1 || strings.Contains(h.logs[0], "secret") || !strings.Contains(h.logs[0], "s1") {
		t.Errorf("calls %+v logs %v", h.calls, h.logs)
	}
	// A failing write is logged and swallowed too.
	h2 := newFakeHost(t)
	h2.entities = func(string, map[string]any) (string, error) { return `{"id":"t1","status":"published"}`, nil }
	h2.answer = func(call) (string, error) { return "", errors.New("db down") }
	fire(t, sdk.EntityUpdated, staffSchema, "t1")
	if len(h2.logs) != 1 {
		t.Errorf("logs = %v", h2.logs)
	}
}

func TestEntryDeletedDeactivates(t *testing.T) {
	h := newFakeHost(t)
	fire(t, sdk.EntityDeleted, serviceSchema, "s1")
	fire(t, sdk.EntityDeleted, staffSchema, "t1")
	c := h.dbCalls()
	if len(c) != 2 || !strings.Contains(c[0].sql, "UPDATE sbk_services SET active = false") ||
		!strings.Contains(c[1].sql, "UPDATE sbk_staff SET active = false") || !strings.Contains(c[1].sql, "WHERE entry_id = $1") {
		t.Fatalf("calls = %+v", c)
	}
	for i, id := range []string{"s1", "t1"} {
		if strings.Contains(strings.ToUpper(c[i].sql), "DELETE") || c[i].args[0] != id {
			t.Errorf("call = %+v", c[i])
		}
	}
}

func TestSyncEntriesIfDueNeedsTheClaim(t *testing.T) {
	h := newFakeHost(t)
	due := false
	h.answer = func(c call) (string, error) { return map[bool]string{true: "true", false: "false"}[due], nil }
	h.entities = func(string, map[string]any) (string, error) { return `{"items":[],"next_cursor":null}`, nil }
	syncEntriesIfDue()
	if len(h.claimCalls) != 1 || len(h.entityCalls) != 0 {
		t.Fatalf("claims %d entity calls %d", len(h.claimCalls), len(h.entityCalls))
	}
	due = true
	syncEntriesIfDue()
	if len(h.claimCalls) != 2 || len(h.entityCalls) != 2 || len(h.calls) != 2 {
		t.Errorf("claims %d entity calls %d writes %d", len(h.claimCalls), len(h.entityCalls), len(h.calls))
	}
	assertGuardWords(t, claimEntriesSyncSQL)
}

func TestPGEntrySync(t *testing.T) {
	e := openPG(t)
	svc := []map[string]any{{"service_id": "s1", "slug": "cut", "name": "Cut", "duration_minutes": 60, "price_from_cents": 5000, "sort": 1, "active": true}}
	if err := upsertServices(svc, true); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE sbk_services SET buffer_after_minutes = 15, payment_mode = 'deposit', bookable_online = false WHERE service_id = 's1'`)
	svc[0]["name"], svc[0]["duration_minutes"] = "Cut and dry", 90
	if err := upsertServices(svc, true); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_services WHERE service_id = 's1' AND name = 'Cut and dry' AND duration_minutes = 90
      AND buffer_after_minutes = 15 AND payment_mode = 'deposit' AND NOT bookable_online`); n != 1 {
		t.Error("a resync lost the owner's rules or missed the entry's change")
	}

	staff := []map[string]any{{"entry_id": "t1", "slug": "priya", "name": "Priya", "role": "", "sort": 1, "active": true}}
	if err := upsertStaff(staff, true); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE sbk_staff SET email = 'priya@example.test', bookable = false WHERE entry_id = 't1'`)
	seed(t, e, `INSERT INTO sbk_staff (name) VALUES ('Walk-in helper')`)
	staff[0]["role"] = "Stylist"
	if err := upsertStaff(staff, true); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_staff WHERE entry_id = 't1' AND role = 'Stylist' AND email = 'priya@example.test' AND NOT bookable`); n != 1 {
		t.Error("a resync lost the owner's email or bookable flag")
	}
	// The page goes away: the linked person is deactivated, the one without a page is not.
	if err := upsertStaff(nil, true); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_staff WHERE active`); n != 1 {
		t.Errorf("%d active people after a full sync without entries, want only the one without a page", n)
	}
	if err := upsertServices(nil, true); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_services WHERE active`); n != 0 {
		t.Errorf("%d active services, want 0", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_services`); n != 1 {
		t.Error("a service row was deleted")
	}
}

// A price typed in whole units must print as the same number on the menu and
// in the JSON-LD, whatever the currency's minor unit is.
func TestPriceUnitsRoundTrip(t *testing.T) {
	for _, c := range []struct {
		cur    string
		price  any
		stored int64
		menu   string
		ld     string
	}{
		{"JPY", 5000.0, 5000, "5000", "5000"},
		{"EUR", 68.0, 6800, "68", "68.00"},
		{"EUR", "38.50", 3850, "38.50", "38.50"},
		{"GBP", 12.5, 1250, "12.50", "12.50"},
		{"KWD", 12.5, 12500, "12.500", "12.500"},
	} {
		e := entry{ID: "s1", Status: "published", Attributes: map[string]any{"price_from": c.price}}
		stored, _ := serviceRow(e, c.cur)["price_from_cents"].(int64)
		if stored != c.stored {
			t.Errorf("%s %v: stored %d, want %d", c.cur, c.price, stored, c.stored)
		}
		if got := menuItemOf(e, "", nil, nil, c.cur).Price; got != c.menu {
			t.Errorf("%s %v: menu %q, want %q", c.cur, c.price, got, c.menu)
		}
		if got := priceText(priceFacts{From: &stored}, 0, false, c.cur); got != c.menu {
			t.Errorf("%s %v: priceText from stored %q, want %q", c.cur, c.price, got, c.menu)
		}
		if got := decimalAmount(stored, c.cur); got != c.ld {
			t.Errorf("%s %v: json-ld %q, want %q", c.cur, c.price, got, c.ld)
		}
	}
}

// failSettings makes settings.get fail on top of the fake host.
func failSettings() {
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSettingsGet {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return inner(fn, args, out)
	}
}

func TestSettingsFailureSkipsServicePriceWrites(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			return `{"id":"s1","name":"Cut","status":"published"}`, nil
		}
		return `{"items":[{"id":"s1","name":"Cut","status":"published"}],"next_cursor":null}`, nil
	}
	failSettings()
	if err := syncServices(); err == nil {
		t.Error("syncServices must report the settings failure")
	}
	fire(t, sdk.EntityUpdated, serviceSchema, "s1")
	if len(h.dbCalls()) != 0 {
		t.Errorf("prices written at a guessed scale: %+v", h.dbCalls())
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "s1") {
		t.Errorf("logs = %v", h.logs)
	}
	// The team does not depend on the currency.
	fire(t, sdk.EntityUpdated, staffSchema, "t1")
	if len(h.dbCalls()) != 1 {
		t.Errorf("team write skipped: %+v", h.dbCalls())
	}
}

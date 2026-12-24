package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const savedCollection = `{"id":3,"slug":"knitwear","title":"Knitwear","description":"","kind":"rules","match":"all",
  "rules":[{"field":"in_stock"}],"entry_ids":[],"sort":"new","published":true,"updated_at":"2027-01-01T10:00:00+00:00"}`

// collectionsHost answers the collection statements: reads from list and
// counts, writes with the given answers.
func collectionsHost(t *testing.T, insert, update string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"currency":"GBP"}`
	h.list = pagedList(productFixtures(4), 100)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlCollectionsAll:
			return `[` + savedCollection + `]`, nil
		case sqlMemberCounts:
			return `{"knitwear":14}`, nil
		case sqlCollectionInsert:
			return insert, nil
		case sqlCollectionUpdate:
			return update, nil
		case sqlCollectionDelete:
			return `{"done":true}`, nil
		}
		return "null", nil
	}
	return h
}

func collectionsPostAs(role string, body any) (sdk.HTTPResponse, error) {
	r := adminRequest("POST", "/admin/collections", role)
	if s, ok := body.(string); ok {
		r.Body = s
	} else {
		b, _ := json.Marshal(body)
		r.Body = string(b)
	}
	return serve(r)
}

func saveBody(c map[string]any, was string) map[string]any {
	return map[string]any{"op": "save", "was": was, "collection": c}
}

func newRulesCollection() map[string]any {
	return map[string]any{"slug": "gifts", "title": "Gifts", "kind": "rules", "match": "any",
		"rules": []any{map[string]any{"field": "price", "min": 0}}, "sort": "new", "published": true}
}

func statementsRun(h *fakeHost, sql string) (n int) {
	for _, c := range h.calls {
		if c.sql == sql {
			n++
		}
	}
	return
}

func TestAdminCollectionsList(t *testing.T) {
	collectionsHost(t, "null", "null")
	for _, role := range []string{"owner", "editor"} {
		resp, err := serve(adminRequest("GET", "/admin/collections", role))
		if err != nil || resp.Status != 200 {
			t.Fatalf("%s = %d %v %s", role, resp.Status, err, resp.Body)
		}
		var got struct {
			Collections []map[string]any `json:"collections"`
			Limits      map[string]int   `json:"limits"`
		}
		if err := json.Unmarshal([]byte(resp.Body), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Collections) != 2 || got.Collections[0]["slug"] != "all" || got.Collections[0]["builtin"] != true ||
			got.Collections[0]["count"] != nil || got.Collections[1]["count"] != nil {
			t.Errorf("%s collections = %v", role, got.Collections)
		}
		// knitwear has an in_stock rule, applied live: a cached size would be wrong.
		if got.Limits["rules"] != 12 || got.Limits["entries"] != 500 || got.Limits["collections"] != 100 {
			t.Errorf("limits = %v", got.Limits)
		}
	}
}

func TestAdminCollectionsSaveCreate(t *testing.T) {
	h := collectionsHost(t, `{"id":7,"full":false}`, "null")
	resp, err := collectionsPostAs("owner", saveBody(newRulesCollection(), ""))
	if err != nil || resp.Status != 200 {
		t.Fatalf("create = %d %v %s", resp.Status, err, resp.Body)
	}
	var got map[string]any
	_ = json.Unmarshal([]byte(resp.Body), &got)
	if got["id"] != float64(7) || got["count"] != nil || got["updated_at"] == "" {
		t.Errorf("answer = %v", got)
	}
	var ins call
	for _, c := range h.calls {
		if c.sql == sqlCollectionInsert {
			ins = c
		}
	}
	if ins.args[0] != "gifts" || ins.args[4] != "any" || ins.args[5] != `[{"field":"price"}]` || ins.args[6] != `[]` {
		t.Errorf("insert args = %v", ins.args)
	}
	if n, _ := upserts(h); n != 0 || h.listCalls != 0 {
		t.Errorf("the save built the cache: %d writes, %d list calls", n, h.listCalls)
	}
}

func TestAdminCollectionsSaveUpdates(t *testing.T) {
	h := collectionsHost(t, "null", `{"done":true,"dup":false}`)
	c := newRulesCollection()
	c["id"] = 3
	resp, _ := collectionsPostAs("owner", saveBody(c, "2027-01-01T10:00:00+00:00"))
	if resp.Status != 200 {
		t.Fatalf("update = %d %s", resp.Status, resp.Body)
	}
	for _, call := range h.calls {
		if call.sql == sqlCollectionUpdate && (call.args[0] != int64(3) && call.args[0] != 3 || call.args[11] != "2027-01-01T10:00:00+00:00") {
			t.Errorf("update args = %v", call.args)
		}
	}
	if statementsRun(h, sqlCollectionUpdate) != 1 {
		t.Errorf("update not run")
	}
	if !countIsNull(t, resp) || h.listCalls != 0 {
		t.Errorf("answer = %s, list calls %d", resp.Body, h.listCalls)
	}
}

// countIsNull reports whether the save answer carries the key count as null.
func countIsNull(t *testing.T, resp sdk.HTTPResponse) bool {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal([]byte(resp.Body), &got); err != nil {
		t.Fatal(err)
	}
	v, ok := got["count"]
	return ok && v == nil
}

// Saving a collection does not read the catalogue, whatever its size: the
// refresh cron builds the cache.
func TestAdminCollectionsSave1005DoesNotWalk(t *testing.T) {
	h := collectionsHost(t, `{"id":7,"full":false}`, `{"done":true,"dup":false}`)
	h.list = pagedList(productFixtures(1005), 100)
	c := newRulesCollection()
	for _, was := range []string{"", "2027-01-01T10:00:00+00:00"} {
		if was != "" {
			c["id"] = 3
		}
		resp, err := collectionsPostAs("owner", saveBody(c, was))
		if err != nil || resp.Status != 200 {
			t.Fatalf("save = %d %v %s", resp.Status, err, resp.Body)
		}
		if !countIsNull(t, resp) {
			t.Errorf("answer = %s", resp.Body)
		}
	}
	if h.listCalls != 0 || statementsRun(h, sqlMembersUpsert) != 0 || statementsRun(h, sqlMembersBegin) != 0 {
		t.Errorf("a save walked: %d list calls", h.listCalls)
	}
}

func TestAdminCollectionsSaveStale409(t *testing.T) {
	h := collectionsHost(t, "null", `{"done":false,"dup":false}`)
	c := newRulesCollection()
	c["id"] = 3
	resp, _ := collectionsPostAs("owner", saveBody(c, "2027-01-01T09:00:00+00:00"))
	if resp.Status != 409 || !strings.Contains(resp.Body, `"changed"`) {
		t.Errorf("stale = %d %s", resp.Status, resp.Body)
	}
	if n, _ := upserts(h); n != 0 {
		t.Errorf("a refused save wrote the cache")
	}
}

func TestAdminCollectionsDuplicateSlug409(t *testing.T) {
	collectionsHost(t, `{"id":null,"full":false}`, `{"done":false,"dup":true}`)
	resp, _ := collectionsPostAs("owner", saveBody(newRulesCollection(), ""))
	if resp.Status != 409 || !strings.Contains(resp.Body, "already has that slug") {
		t.Errorf("create dup = %d %s", resp.Status, resp.Body)
	}
	c := newRulesCollection()
	c["id"] = 3
	resp, _ = collectionsPostAs("owner", saveBody(c, "2027-01-01T10:00:00+00:00"))
	if resp.Status != 409 || !strings.Contains(resp.Body, "already has that slug") {
		t.Errorf("update dup = %d %s", resp.Status, resp.Body)
	}
}

func TestAdminCollectionsBuiltinAll409(t *testing.T) {
	h := collectionsHost(t, "null", "null")
	c := newRulesCollection()
	c["slug"] = "all"
	for name, body := range map[string]any{
		"save":   saveBody(c, ""),
		"delete": map[string]any{"op": "delete", "slug": "all"},
	} {
		resp, _ := collectionsPostAs("owner", body)
		if resp.Status != 409 || !strings.Contains(resp.Body, "built-in") {
			t.Errorf("%s all = %d %s", name, resp.Status, resp.Body)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("host calls: %v", h.calls)
	}
}

func TestAdminCollectionsDelete(t *testing.T) {
	h := collectionsHost(t, "null", "null")
	resp, _ := collectionsPostAs("owner", map[string]any{"op": "delete", "slug": "knitwear"})
	if resp.Status != 200 || statementsRun(h, sqlCollectionDelete) != 1 {
		t.Errorf("delete = %d %s", resp.Status, resp.Body)
	}
	h.answer = func(call) (string, error) { return `{"done":false}`, nil }
	if resp, _ := collectionsPostAs("owner", map[string]any{"op": "delete", "slug": "knitwear"}); resp.Status != 409 {
		t.Errorf("delete of a missing collection = %d", resp.Status)
	}
}

func TestAdminCollectionsLimits400(t *testing.T) {
	h := collectionsHost(t, `{"id":null,"full":true}`, "null")
	many := newRulesCollection()
	many["rules"] = make([]any, 13)
	for i := range many["rules"].([]any) {
		many["rules"].([]any)[i] = map[string]any{"field": "on_sale"}
	}
	ids := make([]string, 501)
	for i := range ids {
		ids[i] = fmt.Sprintf("p%d", i)
	}
	tooMany := map[string]any{"slug": "picked", "title": "Picked", "kind": "manual", "match": "all", "sort": "manual", "entry_ids": ids}
	for name, c := range map[string]map[string]any{"13 rules": many, "501 entries": tooMany} {
		if resp, _ := collectionsPostAs("owner", saveBody(c, "")); resp.Status != 400 {
			t.Errorf("%s = %d %s", name, resp.Status, resp.Body)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("host calls before validation: %v", h.calls)
	}
	// The 101st collection: the statement reports it.
	resp, _ := collectionsPostAs("owner", saveBody(newRulesCollection(), ""))
	if resp.Status != 400 || !strings.Contains(resp.Body, "100 collections") {
		t.Errorf("101st = %d %s", resp.Status, resp.Body)
	}
}

func TestAdminCollections500EntriesFit(t *testing.T) {
	collectionsHost(t, `{"id":9,"full":false}`, "null")
	ids := make([]string, 500)
	for i := range ids {
		ids[i] = fmt.Sprintf("%063d", i) + "x"
	}
	body := saveBody(map[string]any{"slug": "picked", "title": "Picked", "kind": "manual", "match": "all",
		"sort": "manual", "entry_ids": ids}, "")
	b, _ := json.Marshal(body)
	if len(b) <= maxBodyBytes || len(b) > maxCollectionBodyBytes {
		t.Fatalf("body is %d bytes, want between the two caps", len(b))
	}
	if resp, _ := collectionsPostAs("owner", string(b)); resp.Status != 200 {
		t.Errorf("500 entries = %d %s", resp.Status, resp.Body)
	}
	// The shared cap is unchanged for the other routes.
	r := adminRequest("POST", "/admin/products/{id}", "owner")
	r.PathValues = map[string]string{"id": "p1"}
	r.Body = string(b)
	if resp, _ := serve(r); resp.Status != 400 {
		t.Errorf("a product post of %d bytes = %d, want 400", len(b), resp.Status)
	}
}

func TestAdminCollectionsRefusalsNoHostCalls(t *testing.T) {
	h := collectionsHost(t, "null", "null")
	ok := saveBody(newRulesCollection(), "")
	for name, c := range map[string]struct {
		role string
		body any
		want int
	}{
		"editor":        {"editor", ok, 403},
		"viewer":        {"viewer", ok, 403},
		"no user":       {"", ok, 403},
		"bad json":      {"owner", "{", 400},
		"unknown key":   {"owner", `{"op":"save","extra":1}`, 400},
		"unknown op":    {"owner", map[string]any{"op": "move"}, 400},
		"bad slug":      {"owner", saveBody(map[string]any{"slug": "Bad Slug", "title": "T", "kind": "rules", "match": "all", "sort": "new"}, ""), 400},
		"update no was": {"owner", saveBody(map[string]any{"id": 3, "slug": "a", "title": "T", "kind": "rules", "match": "all", "sort": "new"}, ""), 400},
		"delete bad":    {"owner", map[string]any{"op": "delete", "slug": "Bad Slug"}, 400},
		"bad was":       {"owner", saveBody(map[string]any{"id": 3, "slug": "a", "title": "T", "kind": "rules", "match": "all", "sort": "new"}, "yesterday"), 400},
		"NUL title":     {"owner", saveBody(map[string]any{"slug": "a", "title": "T\u0000", "kind": "rules", "match": "all", "sort": "new"}, ""), 400},
		"NUL desc":      {"owner", saveBody(map[string]any{"slug": "a", "title": "T", "description": "\u0000", "kind": "rules", "match": "all", "sort": "new"}, ""), 400},
		"NUL brand": {"owner", saveBody(map[string]any{"slug": "a", "title": "T", "kind": "rules", "match": "all", "sort": "new",
			"rules": []map[string]any{{"field": "brand", "value": "a\u0000b"}}}, ""), 400},
	} {
		resp, _ := collectionsPostAs(c.role, c.body)
		if resp.Status != c.want {
			t.Errorf("%s = %d %s, want %d", name, resp.Status, resp.Body, c.want)
		}
	}
	if len(h.calls) != 0 || h.listCalls != 0 {
		t.Errorf("refusals made host calls: %v", h.calls)
	}
}

func TestAdminCollectionsHostError503(t *testing.T) {
	h := collectionsHost(t, "null", "null")
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
	if resp, _ := serve(adminRequest("GET", "/admin/collections", "owner")); resp.Status != 503 {
		t.Errorf("list = %d", resp.Status)
	}
	if resp, _ := collectionsPostAs("owner", saveBody(newRulesCollection(), "")); resp.Status != 503 {
		t.Errorf("save = %d", resp.Status)
	}
	if resp, _ := collectionsPostAs("owner", map[string]any{"op": "delete", "slug": "gifts"}); resp.Status != 503 {
		t.Errorf("delete = %d", resp.Status)
	}
	// A failed cache refresh does not undo a save.
	h = collectionsHost(t, `{"id":7,"full":false}`, "null")
	h.list = nil
	resp, _ := collectionsPostAs("owner", saveBody(newRulesCollection(), ""))
	if resp.Status != 200 || !strings.Contains(resp.Body, `"count":null`) {
		t.Errorf("save with a failed walk = %d %s", resp.Status, resp.Body)
	}
}

func TestAdminCollectionStatementsAreGuarded(t *testing.T) {
	for _, s := range []string{sqlCollectionInsert, sqlCollectionUpdate, sqlCollectionDelete} {
		assertGuardWords(t, s)
	}
}

func TestPGAdminCollectionsWrites(t *testing.T) {
	openPG(t)
	// The Postgres host has no entities.list: answer it here.
	inner, entities := callHost, pagedList(productFixtures(3), 100)
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnEntitiesList {
			return inner(fn, args, out)
		}
		cell, err := entities(args.(map[string]any))
		if err != nil {
			return err
		}
		return jsonInto(cell, out)
	}
	body := func(c map[string]any, was string) sdk.HTTPResponse {
		resp, _ := collectionsPostAs("owner", saveBody(c, was))
		return resp
	}
	resp := body(newRulesCollection(), "")
	var made struct {
		ID        int64  `json:"id"`
		UpdatedAt string `json:"updated_at"`
		Count     *int   `json:"count"`
	}
	if resp.Status != 200 || json.Unmarshal([]byte(resp.Body), &made) != nil || made.ID == 0 || made.Count != nil {
		t.Fatalf("create = %d %s", resp.Status, resp.Body)
	}
	if resp = body(newRulesCollection(), ""); resp.Status != 409 {
		t.Errorf("duplicate slug = %d %s", resp.Status, resp.Body)
	}

	list, _ := serve(adminRequest("GET", "/admin/collections", "owner"))
	var got struct {
		Collections []struct {
			Slug      string `json:"slug"`
			UpdatedAt string `json:"updated_at"`
			Count     *int   `json:"count"`
		} `json:"collections"`
	}
	if err := json.Unmarshal([]byte(list.Body), &got); err != nil || len(got.Collections) != 2 ||
		got.Collections[1].Count != nil {
		t.Fatalf("list = %s %v", list.Body, err)
	}

	// The pinned clock moves on, as time does between two saves.
	clock := now
	t.Cleanup(func() { now = clock })
	now = func() time.Time { return clock().Add(time.Minute) }
	// Rename with the was the list gave: saved, and the old cache row goes.
	c := newRulesCollection()
	c["id"], c["slug"], c["title"] = made.ID, "presents", "Presents"
	if resp = body(c, got.Collections[1].UpdatedAt); resp.Status != 200 {
		t.Fatalf("rename = %d %s", resp.Status, resp.Body)
	}
	if _, ok, _ := readMembers("gifts"); ok {
		t.Errorf("cache row of the old slug is still there")
	}
	if _, ok, _ := readMembers("presents"); ok {
		t.Errorf("the save built a cache row")
	}
	if err := refreshStale(never); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := readMembers("presents"); !ok {
		t.Errorf("the refresh built no cache row for the new slug")
	}
	// The old was is stale now.
	if resp = body(c, got.Collections[1].UpdatedAt); resp.Status != 409 || !strings.Contains(resp.Body, `"changed"`) {
		t.Errorf("stale save = %d %s", resp.Status, resp.Body)
	}

	del, _ := collectionsPostAs("owner", map[string]any{"op": "delete", "slug": "presents"})
	if del.Status != 200 {
		t.Fatalf("delete = %d %s", del.Status, del.Body)
	}
	if _, ok, _ := readMembers("presents"); ok {
		t.Errorf("cache row survived the delete")
	}
	if del, _ = collectionsPostAs("owner", map[string]any{"op": "delete", "slug": "presents"}); del.Status != 409 {
		t.Errorf("second delete = %d", del.Status)
	}
}

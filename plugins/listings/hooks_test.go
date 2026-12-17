package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// fire runs a registered entity hook through the guest dispatcher.
func fire(t *testing.T, hook sdk.Action[sdk.EntityEvent], ev sdk.EntityEvent) {
	t.Helper()
	in, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guest.Handle(hook.Export(), in); err != nil {
		t.Fatalf("%s returned an error: %v", hook.Name, err)
	}
}

// hostWith returns a fake host whose entities.get answers from entities.
func hostWith(t *testing.T, entities map[string]string) *fakeHost {
	h := newFakeHost(t)
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn != sdk.FnEntitiesGet {
			t.Errorf("hook called %s", fn)
		}
		id, _ := a["id"].(string)
		body, ok := entities[id]
		if !ok {
			return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "no such entity"}
		}
		return body, nil
	}
	return h
}

const publishedEntry = `{"id":"e1","schema_slug":"listing","name":"Orchard Row","status":"published","attributes":{"price":425000,"status":"for_sale"}}`

func event(id, slug, status string) sdk.EntityEvent {
	return sdk.EntityEvent{ID: id, SchemaSlug: slug, Status: status}
}

// assertDrop checks that the calls delete the row and its queue entry of e1.
func assertDrop(t *testing.T, calls []call) {
	t.Helper()
	if len(calls) != 2 || !strings.HasPrefix(calls[0].sql, "DELETE FROM lst_entries") || calls[0].args[0] != "e1" ||
		calls[1].sql != unqueueSQL || calls[1].args[0] != "e1" {
		t.Fatalf("calls = %+v", calls)
	}
}

const addressEntry = `{"id":"e1","schema_slug":"listing","name":"Orchard Row","status":"published","url":"https://example.test/p/e1","attributes":{"town":"Bath"}}`

func TestHookPublishedQueuesGeocode(t *testing.T) {
	h := hostWith(t, map[string]string{"e1": addressEntry})
	fire(t, sdk.EntityPublished, event("e1", "listing", "published"))
	if len(hookCalls(h)) != 3 || hookCalls(h)[0].sql != upsertSQL || hookCalls(h)[1].sql != syncRatingSQL || hookCalls(h)[2].sql != enqueueSQL || hookCalls(h)[2].args[0] != "e1" {
		t.Fatalf("calls = %+v", hookCalls(h))
	}
}

func TestHookFailedUpsertDoesNotQueue(t *testing.T) {
	h := hostWith(t, map[string]string{"e1": addressEntry})
	h.answer = func(call) (string, error) { return "", errTest }
	fire(t, sdk.EntityPublished, event("e1", "listing", "published"))
	if len(hookCalls(h)) != 1 {
		t.Fatalf("calls = %+v", hookCalls(h))
	}
}

func TestMaintainDoesNotQueueGeocode(t *testing.T) {
	h := listHost(t, map[string][][]string{"listing": {{"e1", "e2"}}})
	delete(h.kv, keySweep)
	inner := h.entities
	h.entities = func(fn string, a map[string]any) (string, error) {
		cell, err := inner(fn, a)
		return strings.ReplaceAll(cell, `"price":100`, `"price":100,"town":"Bath"`), err
	}
	if err := onMaintain(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	upserts := 0
	for _, c := range h.calls {
		if c.sql == upsertSQL {
			upserts++
		}
		if strings.Contains(c.sql, "lst_geocode_queue") {
			t.Errorf("maintain touched the queue: %.60s", c.sql)
		}
	}
	if upserts == 0 {
		t.Error("maintain did not upsert; the test proves nothing")
	}
}

func TestHookPublishedUpserts(t *testing.T) {
	for _, hook := range []sdk.Action[sdk.EntityEvent]{sdk.EntityCreated, sdk.EntityPublished, sdk.EntityUpdated} {
		h := hostWith(t, map[string]string{"e1": publishedEntry})
		fire(t, hook, event("e1", "listing", "published"))
		if len(hookCalls(h)) != 2 || hookCalls(h)[0].sql != upsertSQL || hookCalls(h)[1].sql != syncRatingSQL || hookCalls(h)[1].args[0] != "e1" {
			t.Fatalf("%s: calls = %+v", hook.Name, hookCalls(h))
		}
		var rows []entryRow
		if err := json.Unmarshal([]byte(hookCalls(h)[0].args[0].(string)), &rows); err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].EntityID != "e1" || rows[0].PriceMinor == nil || *rows[0].PriceMinor != 42500000 || rows[0].Status != "for_sale" {
			t.Fatalf("%s: rows = %+v", hook.Name, rows)
		}
	}
}

func TestHookUnpublishDeletesWithoutRead(t *testing.T) {
	h := hostWith(t, map[string]string{"e1": publishedEntry})
	fire(t, sdk.EntityUpdated, event("e1", "listing", "draft"))
	assertDrop(t, h.calls)
	if len(h.entityCalls) != 0 {
		t.Errorf("entities.get called %d times for an unpublish", len(h.entityCalls))
	}
}

func TestHookReadSaysNotPublishedOrGone(t *testing.T) {
	cases := map[string]map[string]string{
		"draft on read": {"e1": `{"id":"e1","schema_slug":"listing","status":"draft"}`},
		"not found":     {},
	}
	for _, entities := range cases {
		h := hostWith(t, entities)
		fire(t, sdk.EntityPublished, event("e1", "listing", "published"))
		assertDrop(t, h.calls)
	}
}

func TestHookDeleted(t *testing.T) {
	h := hostWith(t, nil)
	fire(t, sdk.EntityDeleted, event("e1", "listing", "published"))
	calls := hookCalls(h)
	if len(calls) != 5 || calls[0].sql != deleteReviewsSQL || calls[0].args[0] != "e1" || calls[1].sql != deleteClicksSQL || calls[2].sql != dropMapPageSQL {
		t.Fatalf("calls = %+v", calls)
	}
	assertDrop(t, calls[3:])
	if n := sqlCalls(h, dropExpirySQL); n != 1 {
		t.Errorf("expiry drops = %d", n)
	}
	if len(h.entityCalls) != 0 {
		t.Error("entities.get called on delete")
	}
}

const referencedSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM lst_entries WHERE refs @> ARRAY[$1::text] OR ancestors @> ARRAY[$1::text]))`

// notReferenced answers the reference check with false.
func notReferenced(c call) (string, error) { return "false", nil }

const deleteReviewsSQL = "DELETE FROM lst_reviews WHERE entity_id = $1"

const deleteClicksSQL = "DELETE FROM lst_out_clicks WHERE entity_id = $1"

const dropMapPageSQL = "DELETE FROM lst_map_pages WHERE entity_id = $1"

// TestHookOtherTypesOnlyForgetTheMapPage: an entry of another type costs the
// settings read, one lst_map_pages delete and one reference check, never an entity read.
func TestHookOtherTypesOnlyForgetTheMapPage(t *testing.T) {
	for _, hook := range []sdk.Action[sdk.EntityEvent]{sdk.EntityCreated, sdk.EntityPublished, sdk.EntityUpdated, sdk.EntityDeleted} {
		h := hostWith(t, map[string]string{"e1": publishedEntry})
		h.answer = notReferenced
		fire(t, hook, event("e1", "article", "published"))
		calls := hookCalls(h)
		wantCalls := 2
		if hook == sdk.EntityDeleted {
			// a delete drops the reviews and the clicks and forgets the map page
			if len(calls) < 2 || calls[0].sql != deleteReviewsSQL || calls[1].sql != deleteClicksSQL {
				t.Fatalf("%s: calls = %+v", hook.Name, calls)
			}
			calls, wantCalls = calls[2:], 1
		}
		if len(calls) != wantCalls || calls[0].sql != dropMapPageSQL || calls[0].args[0] != "e1" {
			t.Errorf("%s: calls = %+v", hook.Name, h.calls)
		}
		if len(h.entityCalls) != 0 || len(h.logs) != 0 || len(h.kvCalls) != 0 {
			t.Errorf("%s: entities %d logs %d kv %d", hook.Name, len(h.entityCalls), len(h.logs), len(h.kvCalls))
		}
	}
}

func TestHookEmptyIDDoesNothing(t *testing.T) {
	h := hostWith(t, nil)
	fire(t, sdk.EntityCreated, event("", "listing", "published"))
	fire(t, sdk.EntityDeleted, event("", "listing", "published"))
	if len(h.calls) != 0 || len(h.entityCalls) != 0 {
		t.Fatalf("calls %+v entities %d", h.calls, len(h.entityCalls))
	}
}

func TestHookConfiguredTypes(t *testing.T) {
	h := hostWith(t, map[string]string{"e1": `{"id":"e1","schema_slug":"offer","status":"published"}`})
	h.settings = `{"schema_slugs":"offer"}`
	h.answer = notReferenced
	fire(t, sdk.EntityCreated, event("e1", "offer", "published"))
	fire(t, sdk.EntityCreated, event("e2", "listing", "published"))
	// e1 is upserted and its rating re-derived; e2 is of a type that is not indexed: it loses its map page and is checked for references
	if len(hookCalls(h)) != 4 || hookCalls(h)[0].sql != upsertSQL || hookCalls(h)[1].sql != syncRatingSQL || hookCalls(h)[2].sql != dropMapPageSQL || hookCalls(h)[2].args[0] != "e2" ||
		hookCalls(h)[3].sql != referencedSQL {
		t.Fatalf("calls = %+v", hookCalls(h))
	}
}

func TestHookReadErrorFailsOpen(t *testing.T) {
	h := newFakeHost(t) // entities nil: every read is unavailable
	fire(t, sdk.EntityPublished, event("e1", "listing", "published"))
	if len(h.calls) != 0 {
		t.Errorf("db called after a read error: %+v", h.calls)
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "e1") {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestHookDBErrorFailsOpen(t *testing.T) {
	h := hostWith(t, map[string]string{"e1": publishedEntry})
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: secret table detail"}
	}
	for _, hook := range []sdk.Action[sdk.EntityEvent]{sdk.EntityCreated, sdk.EntityPublished, sdk.EntityUpdated, sdk.EntityDeleted} {
		h.logs = nil
		fire(t, hook, event("e1", "listing", "published"))
		fire(t, hook, event("e1", "listing", "draft"))
		if len(h.logs) == 0 {
			t.Errorf("%s: db failure not logged", hook.Name)
		}
		for _, l := range h.logs {
			if strings.Contains(l, "secret") || strings.Contains(l, "Orchard") {
				t.Errorf("log leaks detail: %q", l)
			}
		}
	}
}

func TestHookSettingsErrorFailsOpen(t *testing.T) {
	h := hostWith(t, map[string]string{"e1": publishedEntry})
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSettingsGet {
			return errors.New("settings down")
		}
		return orig(fn, args, out)
	}
	fire(t, sdk.EntityCreated, event("e1", "listing", "published"))
	if len(hookCalls(h)) != 2 { // defaults apply: the type listing is indexed (upsert and rating)
		t.Fatalf("calls = %+v", hookCalls(h))
	}
}

func TestHookWritesTheEntityVersion(t *testing.T) {
	h := hostWith(t, map[string]string{"e1": strings.Replace(publishedEntry, `{`, `{"version":7,`, 1)})
	fire(t, sdk.EntityUpdated, event("e1", "listing", "published"))
	if len(hookCalls(h)) != 2 || !strings.Contains(hookCalls(h)[0].args[0].(string), `"version":7`) {
		t.Fatalf("calls = %+v", hookCalls(h))
	}
	if !strings.Contains(upsertSQL, "EXCLUDED.version >= le.version") {
		t.Fatal("the upsert does not guard on the version")
	}
}

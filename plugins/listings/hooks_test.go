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

func TestHookPublishedUpserts(t *testing.T) {
	for _, hook := range []sdk.Action[sdk.EntityEvent]{sdk.EntityCreated, sdk.EntityPublished, sdk.EntityUpdated} {
		h := hostWith(t, map[string]string{"e1": publishedEntry})
		fire(t, hook, event("e1", "listing", "published"))
		if len(h.calls) != 1 || h.calls[0].sql != upsertSQL {
			t.Fatalf("%s: calls = %+v", hook.Name, h.calls)
		}
		var rows []entryRow
		if err := json.Unmarshal([]byte(h.calls[0].args[0].(string)), &rows); err != nil {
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
	if len(h.calls) != 1 || !strings.HasPrefix(h.calls[0].sql, "DELETE FROM lst_entries") || h.calls[0].args[0] != "e1" {
		t.Fatalf("calls = %+v", h.calls)
	}
	if len(h.entityCalls) != 0 {
		t.Errorf("entities.get called %d times for an unpublish", len(h.entityCalls))
	}
}

func TestHookReadSaysNotPublishedOrGone(t *testing.T) {
	cases := map[string]map[string]string{
		"draft on read": {"e1": `{"id":"e1","schema_slug":"listing","status":"draft"}`},
		"not found":     {},
	}
	for name, entities := range cases {
		h := hostWith(t, entities)
		fire(t, sdk.EntityPublished, event("e1", "listing", "published"))
		if len(h.calls) != 1 || !strings.HasPrefix(h.calls[0].sql, "DELETE FROM lst_entries") {
			t.Errorf("%s: calls = %+v", name, h.calls)
		}
	}
}

func TestHookDeleted(t *testing.T) {
	h := hostWith(t, nil)
	fire(t, sdk.EntityDeleted, event("e1", "listing", "published"))
	if len(h.calls) != 1 || !strings.HasPrefix(h.calls[0].sql, "DELETE FROM lst_entries") || h.calls[0].args[0] != "e1" {
		t.Fatalf("calls = %+v", h.calls)
	}
	if len(h.entityCalls) != 0 {
		t.Error("entities.get called on delete")
	}
}

func TestHookOtherTypesCostOnlySettings(t *testing.T) {
	for _, hook := range []sdk.Action[sdk.EntityEvent]{sdk.EntityCreated, sdk.EntityPublished, sdk.EntityUpdated, sdk.EntityDeleted} {
		h := hostWith(t, map[string]string{"e1": publishedEntry})
		fire(t, hook, event("e1", "article", "published"))
		if len(h.calls) != 0 || len(h.entityCalls) != 0 || len(h.logs) != 0 || len(h.kvCalls) != 0 {
			t.Errorf("%s: db %d entities %d logs %d kv %d", hook.Name, len(h.calls), len(h.entityCalls), len(h.logs), len(h.kvCalls))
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
	fire(t, sdk.EntityCreated, event("e1", "offer", "published"))
	fire(t, sdk.EntityCreated, event("e2", "listing", "published"))
	if len(h.calls) != 1 {
		t.Fatalf("calls = %+v", h.calls)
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
	if len(h.calls) != 1 { // defaults apply: the type listing is indexed
		t.Fatalf("calls = %+v", h.calls)
	}
}

func TestHookWritesTheEntityVersion(t *testing.T) {
	h := hostWith(t, map[string]string{"e1": strings.Replace(publishedEntry, `{`, `{"version":7,`, 1)})
	fire(t, sdk.EntityUpdated, event("e1", "listing", "published"))
	if len(h.calls) != 1 || !strings.Contains(h.calls[0].args[0].(string), `"version":7`) {
		t.Fatalf("calls = %+v", h.calls)
	}
	if !strings.Contains(upsertSQL, "EXCLUDED.version >= le.version") {
		t.Fatal("the upsert does not guard on the version")
	}
}

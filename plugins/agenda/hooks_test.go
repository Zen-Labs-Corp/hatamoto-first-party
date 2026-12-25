package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// hookHost fakes the host for the hooks: settings, entities.list/get and db.
type hookHost struct {
	settings     string
	docs         map[string]string   // entities.get by id
	listing      map[string][]string // entities.list by schema slug: docs
	more         bool                // the listing never ends
	missing      map[string]bool     // entities.list of these types is not_found
	indexed      map[string]string   // db.query answer per table: JSON object
	failAll      bool
	failSettings bool // only settings.get fails
	calls        []string
	execs        []dbCall
}

func (h *hookHost) install(t *testing.T) {
	t.Helper()
	callHost = func(fn string, args, out any) error {
		h.calls = append(h.calls, fn)
		if h.failAll {
			return errors.New("down")
		}
		a, _ := args.(map[string]any)
		switch fn {
		case "settings.get":
			if h.failSettings {
				return errors.New("down")
			}
			return json.Unmarshal([]byte(h.settings), out)
		case "entities.list":
			slug := a["schema_slug"].(string)
			if h.missing[slug] {
				return &sdk.HostError{Code: sdk.ErrNotFound}
			}
			next := ""
			if h.more {
				next = "more"
			}
			return json.Unmarshal([]byte(fmt.Sprintf(`{"items":[%s],"next_cursor":%q}`, strings.Join(h.listing[slug], ","), next)), out)
		case "entities.get":
			doc, ok := h.docs[a["id"].(string)]
			if !ok {
				return &sdk.HostError{Code: sdk.ErrNotFound}
			}
			return json.Unmarshal([]byte(doc), out)
		case "db.exec":
			h.execs = append(h.execs, dbCall{fn, a["sql"].(string), a["args"].([]any)})
			return nil
		case "db.query":
			q := a["sql"].(string)
			cell := "{}"
			if strings.Contains(q, "FROM idx_sessions") {
				cell = orEmpty(h.indexed["idx_sessions"])
			} else if strings.Contains(q, "FROM idx_speakers") {
				cell = orEmpty(h.indexed["idx_speakers"])
			}
			return json.Unmarshal([]byte(`{"rows":[[`+cell+`]]}`), out)
		}
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
}

func orEmpty(s string) string {
	if s == "" {
		return "{}"
	}
	return s
}

func (h *hookHost) reset() { h.calls, h.execs = nil, nil }

func (h *hookHost) with(prefix string) (out []dbCall) {
	for _, c := range h.execs {
		if strings.HasPrefix(c.sql, prefix) {
			out = append(out, c)
		}
	}
	return out
}

func doc(id, slug, status, attrs string) string {
	return `{"id":"` + id + `","schema_slug":"` + slug + `","slug":"` + id + `","name":"` + id + `","status":"` + status + `","attributes":` + attrs + `}`
}

func entityEv(id, slug string) sdk.EntityEvent {
	return sdk.EntityEvent{ID: id, SchemaSlug: slug, Slug: id, Name: id}
}

func TestHooksUpsertOnUpdateAndPublish(t *testing.T) {
	h := &hookHost{settings: `{}`, docs: map[string]string{"s1": doc("s1", "session", "published", `{"day":"2026-06-03","start":"10:00","end":"11:00"}`)}}
	h.install(t)
	for _, a := range []sdk.Action[sdk.EntityEvent]{sdk.EntityUpdated, sdk.EntityPublished} {
		h.reset()
		fire(t, a.Export(), entityEv("s1", "session"))
		if got := h.with("INSERT INTO idx_sessions"); len(got) != 1 || len(h.execs) != 1 {
			t.Errorf("%s: execs = %+v", a.Name, h.execs)
		}
	}
}

func TestHookUpdateToDraftDeletes(t *testing.T) {
	h := &hookHost{settings: `{}`, docs: map[string]string{"s1": doc("s1", "session", "draft", `{}`)}}
	h.install(t)
	fire(t, sdk.EntityUpdated.Export(), entityEv("s1", "session"))
	if got := h.with("DELETE FROM idx_sessions"); len(got) != 1 || got[0].args[0] != "s1" {
		t.Errorf("execs = %+v", h.execs)
	}
	h.reset()
	fire(t, sdk.EntityUpdated.Export(), entityEv("gone", "session")) // not found
	if got := h.with("DELETE FROM idx_sessions"); len(got) != 1 {
		t.Errorf("not found: execs = %+v", h.execs)
	}
}

func TestHookDeletedDeletes(t *testing.T) {
	h := &hookHost{settings: `{}`}
	h.install(t)
	fire(t, sdk.EntityDeleted.Export(), entityEv("p1", "speaker"))
	fire(t, sdk.EntityDeleted.Export(), entityEv("s1", "session"))
	if len(h.with("DELETE FROM idx_speakers")) != 1 || len(h.with("DELETE FROM idx_sessions")) != 1 {
		t.Errorf("execs = %+v", h.execs)
	}
}

func TestHookIgnoresOtherTypes(t *testing.T) {
	h := &hookHost{settings: `{}`}
	h.install(t)
	for _, a := range []sdk.Action[sdk.EntityEvent]{sdk.EntityUpdated, sdk.EntityPublished, sdk.EntityDeleted} {
		h.reset()
		fire(t, a.Export(), entityEv("x", "post"))
		if len(h.calls) != 1 || h.calls[0] != "settings.get" {
			t.Errorf("%s: calls = %v", a.Name, h.calls)
		}
	}
}

func TestHookLinksSpeaker(t *testing.T) {
	h := &hookHost{settings: `{}`, docs: map[string]string{"p1": doc("p1", "speaker", "published", `{"source_uid":"speaker-7"}`)}}
	h.install(t)
	fire(t, sdk.EntityPublished.Export(), entityEv("p1", "speaker"))
	got := h.with("UPDATE speakers_map")
	if len(got) != 1 || got[0].args[0] != "p1" || got[0].args[1] != int64(7) || len(h.with("INSERT INTO idx_speakers")) != 1 {
		t.Errorf("execs = %+v", h.execs)
	}
}

func TestHooksSurviveHostFailure(t *testing.T) {
	h := &hookHost{failAll: true}
	h.install(t)
	fire(t, sdk.EntityPublished.Export(), entityEv("s1", "session"))
	fire(t, sdk.EntityDeleted.Export(), entityEv("s1", "session"))
	fire(t, guest.CronExport("index"), sdk.CronEvent{})
	fire(t, sdk.ImportCompleted.Export(), sdk.ImportEvent{Source: "changeset", Created: 1})

	h = &hookHost{settings: `{}`, docs: map[string]string{"s1": doc("s1", "session", "published", `{}`)}}
	h.install(t)
	base := callHost
	callHost = func(fn string, args, out any) error {
		if fn == "db.exec" || fn == "db.query" {
			return errors.New("db down")
		}
		return base(fn, args, out)
	}
	fire(t, sdk.EntityPublished.Export(), entityEv("s1", "session"))
	fire(t, guest.CronExport("index"), sdk.CronEvent{})
}

// A published changeset fires import.completed, not entity.published: the
// speakers and sessions it made reach the index at once.
func TestImportCompletedIndexes(t *testing.T) {
	h := &hookHost{settings: `{}`, listing: map[string][]string{"session": sessionDocs("s1"), "speaker": {doc("p1", "speaker", "published", `{"source_uid":"speaker-7"}`)}}}
	h.install(t)
	fire(t, sdk.ImportCompleted.Export(), sdk.ImportEvent{Source: "changeset", Created: 2})
	if len(h.with("INSERT INTO idx_speakers")) != 1 || len(h.with("INSERT INTO idx_sessions")) != 1 {
		t.Errorf("execs = %+v", h.execs)
	}
	// A change set that only deletes reconciles too.
	h.reset()
	fire(t, sdk.ImportCompleted.Export(), sdk.ImportEvent{Source: "changeset"})
	if !h.listed() {
		t.Error("a delete-only change set did not reconcile")
	}
	// Other import sources are left to the hourly job.
	h.reset()
	fire(t, sdk.ImportCompleted.Export(), sdk.ImportEvent{Source: "wordpress", Created: 1000})
	if h.listed() {
		t.Error("a bulk import reconciled")
	}
}

func (h *hookHost) listed() bool {
	for _, c := range h.calls {
		if c == "entities.list" {
			return true
		}
	}
	return false
}

func sessionDocs(ids ...string) []string {
	var out []string
	for _, id := range ids {
		out = append(out, doc(id, "session", "published", `{}`))
	}
	return out
}

func TestReconcileAddsMissingAndRemovesStale(t *testing.T) {
	h := &hookHost{
		settings: `{}`,
		listing:  map[string][]string{"session": sessionDocs("s1", "s2"), "speaker": {doc("p1", "speaker", "published", `{"source_uid":"speaker-7"}`)}},
		indexed: map[string]string{
			"idx_sessions": `{"s1":"2020-01-01T00:00:00Z","stale":"2020-01-01T00:00:00Z"}`,
			"idx_speakers": `{"p1":"2020-01-01T00:00:00Z","old":"2020-01-01T00:00:00Z"}`,
		},
	}
	h.install(t)
	if err := reconcileOnce(loadSettings(), clock().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	ups := h.with("INSERT INTO idx_sessions")
	if len(ups) != 1 || !strings.Contains(ups[0].args[0].(string), `"s2"`) {
		t.Errorf("session upserts = %+v", ups)
	}
	if d := h.with("DELETE FROM idx_sessions"); len(d) != 1 || d[0].args[0] != "stale" {
		t.Errorf("session deletes = %+v", d)
	}
	if d := h.with("DELETE FROM idx_speakers"); len(d) != 1 || d[0].args[0] != "old" {
		t.Errorf("speaker deletes = %+v", d)
	}
	if l := h.with("UPDATE speakers_map SET entry_id = $1"); len(l) != 1 || l[0].args[1] != int64(7) {
		t.Errorf("links = %+v", l)
	}
}

func TestReconcilePartialListingDeletesNothing(t *testing.T) {
	stale := map[string]string{"idx_sessions": `{"stale":"2020-01-01T00:00:00Z"}`, "idx_speakers": `{"stale":"2020-01-01T00:00:00Z"}`}

	h := &hookHost{settings: `{}`, more: true, listing: map[string][]string{"session": sessionDocs("s1")}, indexed: stale}
	h.install(t)
	_ = reconcileOnce(loadSettings(), clock().Add(time.Minute))
	if len(h.with("DELETE")) != 0 {
		t.Errorf("page cap: deleted %+v", h.with("DELETE"))
	}
	if n := strings.Count(strings.Join(h.calls, ","), "entities.list"); n != 2*reconcilePages {
		t.Errorf("list calls = %d, want %d", n, 2*reconcilePages)
	}

	h = &hookHost{settings: `{}`, listing: map[string][]string{"session": sessionDocs("s1")}, indexed: stale}
	h.install(t)
	_ = reconcileOnce(loadSettings(), clock().Add(-time.Second)) // budget already spent
	if len(h.with("DELETE")) != 0 || len(h.with("INSERT")) != 0 {
		t.Errorf("budget: execs = %+v", h.execs)
	}
}

func TestReconcileKeepsRowWrittenAfterStart(t *testing.T) {
	future := clock().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	h := &hookHost{settings: `{}`, listing: map[string][]string{"session": sessionDocs("s1")},
		indexed: map[string]string{"idx_sessions": `{"fresh":"` + future + `","stale":"2020-01-01T00:00:00Z"}`}}
	h.install(t)
	_ = reconcileOnce(loadSettings(), clock().Add(time.Minute))
	if d := h.with("DELETE FROM idx_sessions"); len(d) != 1 || d[0].args[0] != "stale" {
		t.Errorf("deletes = %+v", d)
	}
}

func TestReconcileMissingTypePurgesTable(t *testing.T) {
	h := &hookHost{settings: `{}`, missing: map[string]bool{"speaker": true},
		listing: map[string][]string{"session": sessionDocs("s1")},
		indexed: map[string]string{"idx_speakers": `{"p1":"2020-01-01T00:00:00Z"}`}}
	h.install(t)
	if err := reconcileOnce(loadSettings(), clock().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if d := h.with("DELETE FROM idx_speakers"); len(d) != 1 || d[0].args[0] != "p1" {
		t.Errorf("deletes = %+v", d)
	}
}

func TestSessionIndexKeepsLocale(t *testing.T) {
	h := &hookHost{settings: `{}`, docs: map[string]string{
		"s1": `{"id":"s1","schema_slug":"session","status":"published","locale":"de","attributes":{}}`}}
	h.install(t)
	_ = onEntity(entityEv("s1", "session"))
	ups := h.with("INSERT INTO idx_sessions")
	if len(ups) != 1 || !strings.Contains(ups[0].args[0].(string), `"locale":"de"`) || !strings.Contains(ups[0].sql, "locale") {
		t.Errorf("upserts = %+v", ups)
	}
}

func TestReconcileUnreadSettingsDeletesNothing(t *testing.T) {
	h := &hookHost{settings: `{"session_type":"talk"}`, failSettings: true, missing: map[string]bool{"session": true, "speaker": true},
		indexed: map[string]string{
			"idx_sessions": `{"t1":"2020-01-01T00:00:00Z"}`,
			"idx_speakers": `{"p1":"2020-01-01T00:00:00Z"}`,
		}}
	h.install(t)
	if err := reconcileOnce(loadSettings(), clock().Add(time.Minute)); err == nil {
		t.Error("reconcile ran without settings")
	}
	if len(h.execs) != 0 {
		t.Errorf("writes = %+v", h.execs)
	}
}

func TestHookLinkKeepsLiveLink(t *testing.T) {
	h := &hookHost{settings: `{}`, docs: map[string]string{"p1": doc("p1", "speaker", "published", `{"source_uid":"speaker-7"}`)}}
	h.install(t)
	_ = onEntity(entityEv("p1", "speaker"))
	got := h.with("UPDATE speakers_map")
	if len(got) != 1 || !strings.Contains(got[0].sql, "entry_id IS NULL OR NOT EXISTS (SELECT 1 FROM idx_speakers") {
		t.Errorf("the link is not guarded: %+v", got)
	}
}

func TestHookSpeakerDeletedClearsLink(t *testing.T) {
	h := &hookHost{settings: `{}`}
	h.install(t)
	_ = onEntityDeleted(entityEv("p1", "speaker"))
	if got := h.with("UPDATE speakers_map SET entry_id = NULL"); len(got) != 1 || got[0].args[0] != "p1" {
		t.Errorf("execs = %+v", h.execs)
	}
}

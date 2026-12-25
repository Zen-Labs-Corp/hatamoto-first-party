package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// linkHost answers entities.list per type and status and records the updates.
type linkHost struct {
	lists   map[string]string // "slug/status" -> JSON items array
	listErr error
	listed  []string
	updates []dbCall
}

func (h *linkHost) install(t *testing.T) {
	t.Helper()
	old := callHost
	t.Cleanup(func() { callHost = old })
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		switch fn {
		case sdk.FnEntitiesList:
			if h.listErr != nil {
				return h.listErr
			}
			key := a["schema_slug"].(string) + "/" + a["status"].(string)
			h.listed = append(h.listed, key)
			return json.Unmarshal([]byte(`{"items":[`+h.lists[key]+`],"next_cursor":""}`), out)
		case "db.exec":
			h.updates = append(h.updates, dbCall{fn, a["sql"].(string), a["args"].([]any)})
		}
		return nil
	}
}

func TestLinkSessionIgnoresOtherUIDs(t *testing.T) {
	calls := recordHost(t, "", nil)
	if err := linkSession("s1", "session-7"); err != nil || len(*calls) != 1 ||
		!strings.HasPrefix((*calls)[0].sql, "UPDATE proposals SET session_entry_id") ||
		(*calls)[0].args[0] != "s1" || (*calls)[0].args[1] != int64(7) {
		t.Fatalf("calls = %+v", *calls)
	}
	for _, uid := range []string{"speaker-3", "session-", "", "x session-3", "session-3x"} {
		_ = linkSession("s1", uid)
	}
	if len(*calls) != 1 {
		t.Errorf("linked a foreign source_uid: %+v", *calls)
	}
}

func TestLinkSessionBadID(t *testing.T) {
	calls := recordHost(t, "", nil)
	_ = linkSession("s1", "session-1234567890123456789")
	_ = linkSession("", "session-5")
	if len(*calls) != 0 {
		t.Errorf("calls = %+v", *calls)
	}
}

func TestOnEntityLinksDraftSession(t *testing.T) {
	h := &hookHost{settings: `{}`, docs: map[string]string{"s1": doc("s1", "session", "draft", `{"source_uid":"session-9"}`)}}
	h.install(t)
	_ = onEntity(entityEv("s1", "session"))
	if got := h.with("UPDATE proposals SET session_entry_id = $1"); len(got) != 1 || got[0].args[0] != "s1" || got[0].args[1] != int64(9) {
		t.Errorf("execs = %+v", h.execs)
	}
	if len(h.with("INSERT INTO idx_sessions")) != 0 {
		t.Error("a draft session was indexed")
	}
}

func TestOnEntityDeletedClearsSessionLink(t *testing.T) {
	h := &hookHost{settings: `{}`}
	h.install(t)
	_ = onEntityDeleted(entityEv("s1", "session"))
	if got := h.with("UPDATE proposals SET session_entry_id = NULL"); len(got) != 1 || got[0].args[0] != "s1" {
		t.Errorf("execs = %+v", h.execs)
	}
}

func TestLinkStagedStopsAtDeadline(t *testing.T) {
	h := &linkHost{lists: map[string]string{}}
	h.install(t)
	now := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	fixedClock(t, now)
	linkStaged(defaultSettings(), now)
	if len(h.listed) != 0 {
		t.Errorf("listed after the deadline: %v", h.listed)
	}
}

func TestLinkStagedListsDraftSessionsAndPublishedSpeakers(t *testing.T) {
	h := &linkHost{lists: map[string]string{
		"speaker/published": doc("p1", "speaker", "published", `{"source_uid":"speaker-4"}`),
		"session/draft":     doc("s1", "session", "draft", `{"source_uid":"session-8"}`),
		"session/published": doc("s2", "session", "published", `{"source_uid":"session-9"}`),
	}}
	h.install(t)
	fixedClock(t, time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC))
	linkStaged(defaultSettings(), clock().Add(time.Hour))
	if strings.Join(h.listed, ",") != "speaker/published,session/draft,session/published" {
		t.Errorf("lists = %v", h.listed)
	}
	if len(h.updates) != 3 || h.updates[0].args[1] != int64(4) || h.updates[1].args[1] != int64(8) || h.updates[2].args[1] != int64(9) {
		t.Errorf("updates = %+v", h.updates)
	}
}

func TestLinkStagedSurvivesHostError(t *testing.T) {
	h := &linkHost{listErr: errors.New("down")}
	h.install(t)
	fixedClock(t, time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC))
	linkStaged(defaultSettings(), clock().Add(time.Hour))
	if len(h.updates) != 0 {
		t.Errorf("updates = %+v", h.updates)
	}
	s := defaultSettings()
	s.unread = true
	linkStaged(s, clock().Add(time.Hour))
}

package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// publishHost fakes a publish_entries step: the ready rows, the live entries,
// the taken slugs and every run and changeset call. Any db.exec, kv.set or
// kv.delete fails the test (the run only reads).
type publishHost struct {
	*fakeHost
	ready    string
	readErr  error
	live     map[string]string // entity id -> entities.get answer
	taken    map[string]bool
	upserts  []map[string]any
	notOwned map[string]bool // source keys core refuses
	finished []string
	failed   []string
}

func newPublishHost(t *testing.T, ready string) *publishHost {
	h := &publishHost{fakeHost: newFakeHost(t), ready: ready, live: map[string]string{}, taken: map[string]bool{}, notOwned: map[string]bool{}}
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM lst_pending") {
			return h.ready, h.readErr
		}
		return "null", nil
	}
	inner := callHost
	callHost = func(fn string, args, out any) error {
		raw, _ := json.Marshal(args)
		var a map[string]any
		_ = json.Unmarshal(raw, &a)
		switch fn {
		case sdk.FnDBExec, sdk.FnKVSet, sdk.FnKVDelete:
			t.Errorf("the publish run made a write: %s", fn)
			return &sdk.HostError{Code: sdk.ErrBlocked, Message: "write"}
		case sdk.FnRunInfo:
			return jsonInto(`{"run_id":"r1","name":"publish_entries","phase":"transform"}`, out)
		case sdk.FnRunFinish:
			h.finished = append(h.finished, string(raw))
			return nil
		case sdk.FnRunFail:
			h.failed = append(h.failed, string(raw))
			return nil
		case sdk.FnEntitiesSlugTaken:
			return jsonInto(`{"taken":`+boolStr(h.taken[a["slug"].(string)])+`}`, out)
		case sdk.FnEntitiesGet:
			cell, ok := h.live[a["id"].(string)]
			if !ok {
				return &sdk.HostError{Code: sdk.ErrNotFound, Message: "gone"}
			}
			return jsonInto(cell, out)
		case sdk.FnChangesetEntityUpsert:
			if h.notOwned[a["source_key"].(string)] {
				return &sdk.HostError{Code: sdk.ErrNotOwned, Message: "x"}
			}
			h.upserts = append(h.upserts, a)
			return jsonInto(`{}`, out)
		}
		return inner(fn, args, out)
	}
	return h
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func (h *publishHost) step(t *testing.T) {
	t.Helper()
	if _, err := onStageStep(sdk.RunStep{Phase: sdk.RunPhaseTransform}); err != nil {
		t.Fatal(err)
	}
}

const liveJSON = `{"id":"e1","schema_slug":"listing","slug":"baker-3","name":"Baker","attributes":{"status":"open","valid_through":"2030-01-01","summary":"Hi"}}`

func TestPublishRunStagesACreate(t *testing.T) {
	h := newPublishHost(t, `[{"id":7,"kind":"create","entity_id":"","schema_slug":"listing","name":"Night Baker","attrs":{"status":"open","apply_url":"https://jobs.example.org/a"},"create_pending":null}]`)
	h.step(t)
	if len(h.upserts) != 1 {
		t.Fatalf("upserts = %v", h.upserts)
	}
	u := h.upserts[0]
	attrs, _ := u["attributes"].(map[string]any)
	if u["source_key"] != "pending:7" || u["slug"] != "night-baker-7" || u["status"] != "published" || u["schema"] != "listing" || u["name"] != "Night Baker" || attrs["apply_url"] != "https://jobs.example.org/a" {
		t.Errorf("upsert = %v", u)
	}
	if len(h.finished) != 1 || !strings.Contains(h.finished[0], `"staged":1`) || len(h.failed) != 0 {
		t.Errorf("finished %v failed %v", h.finished, h.failed)
	}
}

func TestPublishRunSkipsATakenSlug(t *testing.T) {
	h := newPublishHost(t, `[{"id":7,"kind":"create","entity_id":"","schema_slug":"listing","name":"Night Baker","attrs":{},"create_pending":null}]`)
	h.taken["night-baker-7"] = true
	h.step(t)
	if len(h.upserts) != 0 || len(h.finished) != 0 || len(h.failed) != 1 {
		t.Errorf("upserts %v finished %v failed %v", h.upserts, h.finished, h.failed)
	}
}

func TestPublishRunEmptyQueueFailsInsteadOfStagingNothing(t *testing.T) {
	h := newPublishHost(t, "[]")
	h.step(t)
	if len(h.upserts) != 0 || len(h.finished) != 0 || len(h.failed) != 1 || !strings.Contains(h.failed[0], "Nothing to publish") {
		t.Errorf("upserts %v finished %v failed %v", h.upserts, h.finished, h.failed)
	}
}

func TestPublishRunUpdateMergesTheLiveEntry(t *testing.T) {
	h := newPublishHost(t, `[{"id":9,"kind":"update","entity_id":"e1","schema_slug":"listing","name":"-","attrs":{"status":"closed"},"create_pending":3},
{"id":10,"kind":"update","entity_id":"e2","schema_slug":"listing","name":"-","attrs":{"status":"open"},"create_pending":4}]`)
	h.live["e1"] = liveJSON
	h.live["e2"] = `{"id":"e2","schema_slug":"listing","slug":"x-4","name":"X","attributes":{"status":"open"}}`
	h.step(t)
	if len(h.upserts) != 1 {
		t.Fatalf("upserts = %v (an equal value must not be staged)", h.upserts)
	}
	u := h.upserts[0]
	attrs, _ := u["attributes"].(map[string]any)
	if u["source_key"] != "pending:3" || u["slug"] != "baker-3" || u["name"] != "Baker" || u["schema"] != "listing" || u["status"] != nil ||
		attrs["status"] != "closed" || attrs["summary"] != "Hi" || attrs["valid_through"] != "2030-01-01" {
		t.Errorf("upsert = %v", u)
	}
}

func TestPublishRunReadDenied(t *testing.T) {
	h := newPublishHost(t, "[]")
	h.readErr = &sdk.HostError{Code: sdk.ErrPhaseDenied, Message: "no"}
	h.step(t)
	if len(h.upserts) != 0 || len(h.finished) != 0 || len(h.failed) != 1 || !strings.Contains(h.failed[0], "could not be read") {
		t.Errorf("upserts %v finished %v failed %v", h.upserts, h.finished, h.failed)
	}
	h.readErr = &sdk.HostError{Code: sdk.ErrBlocked, Message: "no"}
	h.failed = nil
	h.step(t)
	if len(h.finished) != 0 || len(h.failed) != 1 {
		t.Errorf("blocked: finished %v failed %v", h.finished, h.failed)
	}
}

func TestPublishRunBatchWithUpdateIgnoresTheCreate(t *testing.T) {
	h := newPublishHost(t, `[{"id":7,"kind":"create","entity_id":"","schema_slug":"listing","name":"Night Baker","attrs":{},"create_pending":null},
{"id":9,"kind":"update","entity_id":"e1","schema_slug":"listing","name":"-","attrs":{"status":"closed"},"create_pending":3}]`)
	h.live["e1"] = liveJSON
	h.step(t)
	if len(h.upserts) != 1 || h.upserts[0]["source_key"] != "pending:3" {
		t.Errorf("upserts = %v", h.upserts)
	}
}

func TestPublishRunOneRefusedItemDoesNotStopTheOthers(t *testing.T) {
	h := newPublishHost(t, `[{"id":9,"kind":"update","entity_id":"e1","schema_slug":"listing","name":"-","attrs":{"status":"closed"},"create_pending":3},
{"id":10,"kind":"update","entity_id":"e2","schema_slug":"listing","name":"-","attrs":{"status":"closed"},"create_pending":4}]`)
	h.live["e1"] = liveJSON
	h.live["e2"] = `{"id":"e2","schema_slug":"listing","slug":"x-4","name":"X","attributes":{"status":"open"}}`
	h.notOwned["pending:3"] = true
	h.step(t)
	if len(h.upserts) != 1 || h.upserts[0]["source_key"] != "pending:4" || len(h.failed) != 0 || !strings.Contains(h.finished[0], `"staged":1`) {
		t.Errorf("upserts %v finished %v failed %v", h.upserts, h.finished, h.failed)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "X") && !strings.Contains(l, "listings publish skipped") {
			t.Errorf("log %q", l)
		}
	}
}

// The end date of a create is today plus the post's days at the time it is
// staged, not the date of the save.
func TestPublishRunEndDateCountsFromStaging(t *testing.T) {
	h := newPublishHost(t, `[{"id":7,"kind":"create","entity_id":"","schema_slug":"listing","name":"Night Baker","attrs":{"status":"open","valid_through":"2026-01-31"},"days":30,"create_pending":null}]`)
	h.step(t)
	if len(h.upserts) != 1 {
		t.Fatalf("upserts = %v", h.upserts)
	}
	attrs, _ := h.upserts[0]["attributes"].(map[string]any)
	if attrs["valid_through"] != "2027-01-31" { // the test clock is 2027-01-01
		t.Errorf("valid_through = %v", attrs["valid_through"])
	}
}

package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// runHost fakes the run host calls and records them as "fn" or "fn:detail".
type runHost struct {
	t        *testing.T
	params   map[string]string
	name     string
	upserts  []sdk.EntityUpsert
	calls    []string
	finish   map[string]any
	failed   string
	cursor   string
	progress []sdk.RunProgressArgs
	upsert   func(sdk.EntityUpsert) error
}

func newRunHost(t *testing.T, p importPayload) *runHost {
	h := &runHost{t: t, name: runImportProducts}
	parts, ok := encodePayloadParts(p)
	if !ok {
		t.Fatal("payload does not fit")
	}
	h.params = parts
	h.params["status"] = "published"
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, args, out any) error {
		h.calls = append(h.calls, fn)
		switch fn {
		case sdk.FnRunInfo:
			raw, _ := json.Marshal(h.params)
			return json.Unmarshal([]byte(`{"run_id":"r1","name":"`+h.name+`","phase":"transform","params":`+string(raw)+`}`), out)
		case sdk.FnChangesetEntityUpsert:
			up := args.(sdk.EntityUpsert)
			if h.upsert != nil {
				if err := h.upsert(up); err != nil {
					return err
				}
			}
			h.upserts = append(h.upserts, up)
			return json.Unmarshal([]byte(`{"pending_id":1}`), out)
		case sdk.FnRunCheckpoint:
			h.cursor = args.(sdk.RunCheckpointArgs).Cursor
		case sdk.FnRunProgress:
			h.progress = append(h.progress, args.(sdk.RunProgressArgs))
		case sdk.FnRunFinish:
			raw := args.(sdk.RunFinishArgs).Summary
			h.finish = map[string]any{}
			_ = json.Unmarshal(raw, &h.finish)
		case sdk.FnRunFail:
			h.failed = args.(sdk.RunFailArgs).Reason
		default:
			t.Errorf("unexpected host call %q", fn)
		}
		return nil
	}
	return h
}

func testBatch(n int) importPayload {
	p := importPayload{I: testImportID, B: 2, N: 3}
	for i := 0; i < n; i++ {
		s := "item-" + strconv.Itoa(i+1)
		p.E = append(p.E, payloadEntry{S: s, N: "Item " + strconv.Itoa(i+1), A: map[string]any{"price": 4.5, "details": "<p>x</p>"}})
	}
	return p
}

func TestImportRunStagesEntries(t *testing.T) {
	h := newRunHost(t, testBatch(3))
	if _, err := onImportStep(sdk.RunStep{Phase: sdk.RunPhaseTransform}); err != nil {
		t.Fatal(err)
	}
	if len(h.upserts) != 3 || h.failed != "" || h.finish == nil {
		t.Fatalf("upserts %d failed %q finish %v", len(h.upserts), h.failed, h.finish)
	}
	u := h.upserts[1]
	if u.SourceKey != "product:item-2" || u.Schema != "product" || u.Slug != "item-2" || u.Name != "Item 2" || u.Status != "published" ||
		!strings.Contains(string(u.Attributes), `"price":4.5`) || strings.Contains(string(u.Attributes), "variants") {
		t.Errorf("upsert = %+v %s", u, u.Attributes)
	}
	if h.finish["message"] != "Batch 2 of 3: 3 products staged. Variants and stock follow once the changes are published." {
		t.Errorf("summary = %v", h.finish["message"])
	}
	for _, c := range h.calls {
		if strings.HasPrefix(c, "db.") || strings.HasPrefix(c, "kv.") || c == sdk.FnHTTPFetch {
			t.Errorf("a run called %s", c)
		}
	}
}

func TestImportRunDraftStatus(t *testing.T) {
	h := newRunHost(t, testBatch(1))
	h.params["status"] = "draft"
	_, _ = onImportStep(sdk.RunStep{Phase: sdk.RunPhaseTransform})
	if len(h.upserts) != 1 || h.upserts[0].Status != "draft" {
		t.Fatalf("%+v", h.upserts)
	}
	h = newRunHost(t, testBatch(1))
	h.params["status"] = "weird"
	_, _ = onImportStep(sdk.RunStep{Phase: sdk.RunPhaseTransform})
	if h.upserts[0].Status != "published" {
		t.Fatalf("status %q", h.upserts[0].Status)
	}
}

func TestImportRunResumesFromTheCursor(t *testing.T) {
	h := newRunHost(t, testBatch(3))
	if _, err := onImportStep(sdk.RunStep{Phase: sdk.RunPhaseTransform, Cursor: "1"}); err != nil {
		t.Fatal(err)
	}
	if len(h.upserts) != 2 || h.upserts[0].Slug != "item-2" || h.finish == nil {
		t.Fatalf("upserts %+v", h.upserts)
	}
	h = newRunHost(t, testBatch(3))
	_, _ = onImportStep(sdk.RunStep{Phase: sdk.RunPhaseTransform, Cursor: "9"})
	if h.failed == "" || len(h.upserts) != 0 {
		t.Errorf("a cursor past the end must fail, got %q", h.failed)
	}
	h = newRunHost(t, testBatch(3))
	_, _ = onImportStep(sdk.RunStep{Phase: sdk.RunPhaseTransform, Cursor: "x"})
	if h.failed == "" {
		t.Error("a bad cursor must fail")
	}
}

func TestImportRunCheckpointsEvery25(t *testing.T) {
	h := newRunHost(t, testBatch(60))
	_, _ = onImportStep(sdk.RunStep{Phase: sdk.RunPhaseTransform})
	cps := 0
	for _, c := range h.calls {
		if c == sdk.FnRunCheckpoint {
			cps++
		}
	}
	if cps != 2 || h.cursor != "50" || len(h.upserts) != 60 || len(h.progress) != 2 || h.progress[1].Done != 50 || h.progress[1].Total != 60 || h.progress[1].Message != "Batch 2 of 3" {
		t.Fatalf("checkpoints %d cursor %q upserts %d progress %+v", cps, h.cursor, len(h.upserts), h.progress)
	}
}

func TestImportRunStopsAtTheStepBudget(t *testing.T) {
	h := newRunHost(t, testBatch(10))
	orig := now
	t.Cleanup(func() { now = orig })
	clock := orig()
	now = func() time.Time { clock = clock.Add(2 * time.Second); return clock }
	_, _ = onImportStep(sdk.RunStep{Phase: sdk.RunPhaseTransform})
	if h.finish != nil || h.failed != "" || h.cursor == "" || len(h.upserts) >= 10 {
		t.Fatalf("finish %v failed %q cursor %q upserts %d: the step must checkpoint and return", h.finish, h.failed, h.cursor, len(h.upserts))
	}
	if n, ok := parseRunCursor(h.cursor); !ok || n.next != len(h.upserts) {
		t.Errorf("cursor %q after %d upserts", h.cursor, len(h.upserts))
	}
}

func TestImportRunCountsNotOwnedAsSkipped(t *testing.T) {
	h := newRunHost(t, testBatch(4))
	h.upsert = func(u sdk.EntityUpsert) error {
		switch u.Slug {
		case "item-2":
			return &sdk.HostError{Code: sdk.ErrNotOwned, Message: "secret detail"}
		case "item-4":
			return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "secret detail"}
		}
		return nil
	}
	_, _ = onImportStep(sdk.RunStep{Phase: sdk.RunPhaseTransform})
	if len(h.upserts) != 2 || h.failed != "" {
		t.Fatalf("upserts %d failed %q", len(h.upserts), h.failed)
	}
	want := "Batch 2 of 3: 2 products staged, 2 skipped (not yours: item-2, item-4). Variants and stock follow once the changes are published."
	if h.finish["message"] != want || h.finish["skipped"] != float64(2) {
		t.Errorf("summary = %v", h.finish)
	}
}

func TestImportRunSkipsSurviveACheckpoint(t *testing.T) {
	c, ok := parseRunCursor("30|2|a,b")
	if !ok || c.next != 30 || c.skipped != 2 || len(c.slugs) != 2 || c.String() != "30|2|a,b" {
		t.Fatalf("%+v %v", c, ok)
	}
	if c, ok := parseRunCursor(""); !ok || c.next != 0 {
		t.Errorf("empty cursor %+v %v", c, ok)
	}
	if _, ok := parseRunCursor("3|x|"); ok {
		t.Error("accepted a bad skip count")
	}
}

func TestImportRunOtherFailureFailsTheRun(t *testing.T) {
	h := newRunHost(t, testBatch(2))
	h.upsert = func(sdk.EntityUpsert) error {
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "db password leaked"}
	}
	_, _ = onImportStep(sdk.RunStep{Phase: sdk.RunPhaseTransform})
	if h.failed != "Core could not stage the product pages. Try again." || h.finish != nil {
		t.Errorf("failed %q finish %v", h.failed, h.finish)
	}
}

func TestImportRunRefusesBadInput(t *testing.T) {
	h := newRunHost(t, testBatch(1))
	h.params = map[string]string{"payload": `{"i":"nope"}`}
	_, _ = onImportStep(sdk.RunStep{Phase: sdk.RunPhaseTransform})
	if h.failed == "" || len(h.upserts) != 0 {
		t.Errorf("failed %q", h.failed)
	}
	h = newRunHost(t, testBatch(1))
	h.name = "something_else"
	_, _ = onImportStep(sdk.RunStep{Phase: sdk.RunPhaseTransform})
	if h.failed == "" {
		t.Error("an unknown run name must fail")
	}
}

func TestImportRunFetchFinishesAtOnce(t *testing.T) {
	h := newRunHost(t, testBatch(1))
	if _, err := onImportStep(sdk.RunStep{Phase: sdk.RunPhaseFetch}); err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != 1 || h.calls[0] != sdk.FnRunFinish {
		t.Errorf("calls = %v, want only run.finish", h.calls)
	}
}

func TestImportRunPanicFailsTheRun(t *testing.T) {
	h := newRunHost(t, testBatch(1))
	h.upsert = func(sdk.EntityUpsert) error { panic("boom") }
	if _, err := onImportStep(sdk.RunStep{Phase: sdk.RunPhaseTransform}); err != nil {
		t.Fatal(err)
	}
	if h.failed == "" {
		t.Error("a panic must fail the run with a reason")
	}
}

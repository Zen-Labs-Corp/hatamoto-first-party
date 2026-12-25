package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const entryA = "11111111-1111-1111-1111-111111111111"

// runHost fakes the host side of the run: settings, run.info, the staged
// upserts and run.fail / run.finish.
type runHost struct {
	params   map[string]any
	settings string // "" = {}
	failSet  bool
	created  bool            // upserts report a new object
	mapped   map[string]bool // keys already mapped: the upsert is not a create
	notOwned map[string]bool
	upErr    error
	panics   bool
	upserts  []sdk.EntityUpsert
	failed   string
	finished map[string]any
	calls    []string
}

func (h *runHost) install(t *testing.T) {
	t.Helper()
	callHost = func(fn string, args, out any) error {
		h.calls = append(h.calls, fn)
		switch fn {
		case "settings.get":
			if h.failSet {
				return errors.New("down")
			}
			if h.settings == "" {
				return jsonInto(`{}`, out)
			}
			return jsonInto(h.settings, out)
		case "run.info":
			if h.panics {
				panic("boom")
			}
			p, _ := json.Marshal(h.params)
			b, _ := json.Marshal(sdk.RunInfo{Name: runCreatePages, Phase: "transform", Params: p})
			return jsonInto(string(b), out)
		case "changeset.entity.upsert":
			b, _ := json.Marshal(args)
			var up sdk.EntityUpsert
			_ = json.Unmarshal(b, &up)
			h.upserts = append(h.upserts, up)
			if h.notOwned[up.SourceKey] {
				return &sdk.HostError{Code: sdk.ErrNotOwned}
			}
			if h.upErr != nil {
				return h.upErr
			}
			return jsonInto(`{"source_key":"`+up.SourceKey+`","created":`+map[bool]string{true: "true", false: "false"}[h.created && !h.mapped[up.SourceKey]]+`}`, out)
		case "run.fail":
			h.failed = args.(sdk.RunFailArgs).Reason
			return nil
		case "run.finish":
			b, _ := json.Marshal(args.(sdk.RunFinishArgs).Summary)
			h.finished = map[string]any{}
			_ = json.Unmarshal(b, &h.finished)
			return nil
		}
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
}

func (h *runHost) run(t *testing.T) {
	t.Helper()
	if _, err := onStep(sdk.RunStep{Phase: sdk.RunPhaseTransform}); err != nil {
		t.Fatalf("step error: %v", err)
	}
}

const (
	speakersBatch = `[{"id":3,"name":"Ada","role":"Engineer","bio":"Bio","links":["https://a.example/x"]},{"id":4,"name":"Bob"}]`
	sessionsBatch = `[{"id":8,"title":"Talk","abstract":"A","format":"Talk","speakers":["` + entryA + `"]}]`
)

func TestRunStagesSpeakersPublished(t *testing.T) {
	h := &runHost{created: true, params: map[string]any{"step": "speakers", "batch_1": speakersBatch}}
	h.install(t)
	h.run(t)
	if h.failed != "" || len(h.upserts) != 2 {
		t.Fatalf("failed %q, upserts %+v", h.failed, h.upserts)
	}
	u := h.upserts[0]
	if u.SourceKey != "speaker-3" || u.Schema != "speaker" || u.Name != "Ada" || u.Status != "published" ||
		!strings.Contains(string(u.Attributes), `"source_uid":"speaker-3"`) || !strings.Contains(string(u.Attributes), `"links":["https://a.example/x"]`) {
		t.Errorf("upsert = %+v %s", u, u.Attributes)
	}
	if h.finished["staged"] != float64(2) || h.finished["already"] != float64(0) {
		t.Errorf("summary = %v", h.finished)
	}
}

func TestRunStagesSessionsDraft(t *testing.T) {
	h := &runHost{created: true, params: map[string]any{"step": "sessions", "batch_2": sessionsBatch}}
	h.install(t)
	h.run(t)
	if len(h.upserts) != 1 {
		t.Fatalf("failed %q, upserts %+v", h.failed, h.upserts)
	}
	u := h.upserts[0]
	if u.SourceKey != "session-8" || u.Schema != "session" || u.Name != "Talk" || u.Status != "draft" {
		t.Errorf("upsert = %+v", u)
	}
	for _, want := range []string{`"speakers":["` + entryA + `"]`, `"kind":"session"`, `"source_uid":"session-8"`} {
		if !strings.Contains(string(u.Attributes), want) {
			t.Errorf("attributes %s lack %s", u.Attributes, want)
		}
	}
}

func TestRunSecondRunCountsAlready(t *testing.T) {
	h := &runHost{created: false, params: map[string]any{"step": "speakers", "batch_1": speakersBatch}}
	h.install(t)
	h.run(t)
	if h.finished["already"] != float64(2) || h.finished["staged"] != float64(0) || h.failed != "" {
		t.Errorf("summary = %v failed %q", h.finished, h.failed)
	}
}

func TestRunNotOwnedCounted(t *testing.T) {
	h := &runHost{created: true, notOwned: map[string]bool{"speaker-3": true}, params: map[string]any{"step": "speakers", "batch_1": speakersBatch}}
	h.install(t)
	h.run(t)
	if h.finished["owned"] != float64(1) || h.finished["staged"] != float64(1) || h.failed != "" {
		t.Errorf("summary = %v failed %q", h.finished, h.failed)
	}
}

func TestRunOtherUpsertErrorFails(t *testing.T) {
	h := &runHost{upErr: errors.New("secret host text"), params: map[string]any{"step": "speakers", "batch_1": speakersBatch}}
	h.install(t)
	h.run(t)
	if h.failed != "Some pages could not be staged. Try again." || strings.Contains(h.failed, "secret") {
		t.Errorf("failed = %q", h.failed)
	}
}

func TestRunUnknownKeyFails(t *testing.T) {
	for _, b := range []string{
		`[{"id":3,"name":"Ada","email":"ada@example.org"}]`,
		`[{"id":3,"name":"Ada","photo":"x"}]`,
		`[{"id":3,"name":"Ada"},{"id":3,"name":"Dup"}]`,
		`[{"id":0,"name":"Ada"}]`,
		`[{"id":3,"name":""}]`,
		`[{"id":3,"name":"Ada","links":["ftp://x.example"]}]`,
		`not json`,
		`{"id":3,"name":"Ada"}`,
	} {
		h := &runHost{created: true, params: map[string]any{"step": "speakers", "batch_1": b}}
		h.install(t)
		h.run(t)
		if h.failed != badInputs || len(h.upserts) != 0 {
			t.Errorf("%s: failed %q, upserts %d", b, h.failed, len(h.upserts))
		}
	}
	for _, b := range []string{
		`[{"id":8,"title":"T","speakers":[]}]`,
		`[{"id":8,"title":"T","speakers":["x"]}]`,
		`[{"id":8,"title":"T","speakers":["` + entryA + `"],"day":"2026-01-01"}]`,
		`[{"id":8,"title":"T","speakers":["` + entryA + `"],"room":"A"}]`,
	} {
		h := &runHost{created: true, params: map[string]any{"step": "sessions", "batch_1": b}}
		h.install(t)
		h.run(t)
		if h.failed != badInputs || len(h.upserts) != 0 {
			t.Errorf("%s: failed %q, upserts %d", b, h.failed, len(h.upserts))
		}
	}
}

func TestRunOversizeBatchFails(t *testing.T) {
	big := `[{"id":3,"name":"` + strings.Repeat("a", maxBatchBytes) + `"}]`
	h := &runHost{params: map[string]any{"step": "speakers", "batch_1": big}}
	h.install(t)
	h.run(t)
	if h.failed != badInputs || len(h.upserts) != 0 {
		t.Errorf("failed %q", h.failed)
	}
}

func TestRunBadStepFails(t *testing.T) {
	for _, step := range []any{"", "publish", nil, 3} {
		h := &runHost{params: map[string]any{"step": step, "batch_1": speakersBatch}}
		h.install(t)
		h.run(t)
		if h.failed == "" || len(h.upserts) != 0 {
			t.Errorf("step %v: failed %q", step, h.failed)
		}
	}
}

func TestRunPanicRecovered(t *testing.T) {
	h := &runHost{panics: true}
	h.install(t)
	h.run(t)
	if h.failed != "The run stopped unexpectedly. Nothing was staged." {
		t.Errorf("failed = %q", h.failed)
	}
}

func TestRunUnreadSettingsFails(t *testing.T) {
	h := &runHost{failSet: true, params: map[string]any{"step": "speakers", "batch_1": speakersBatch}}
	h.install(t)
	h.run(t)
	if h.failed != "The settings could not be read. Nothing was staged." || len(h.upserts) != 0 {
		t.Errorf("failed = %q", h.failed)
	}
}

func TestRunFetchPhaseFinishes(t *testing.T) {
	h := &runHost{}
	h.install(t)
	if _, err := onStep(sdk.RunStep{Phase: sdk.RunPhaseFetch}); err != nil || len(h.calls) != 1 || h.calls[0] != "run.finish" {
		t.Errorf("calls = %v, err %v", h.calls, err)
	}
}

func TestRunUpsertsCarryNoEmail(t *testing.T) {
	h := &runHost{created: true, params: map[string]any{"step": "speakers", "batch_1": speakersBatch}}
	h.install(t)
	h.run(t)
	h2 := &runHost{created: true, params: map[string]any{"step": "sessions", "batch_1": sessionsBatch}}
	h2.install(t)
	h2.run(t)
	for _, u := range append(h.upserts, h2.upserts...) {
		b, _ := json.Marshal(u)
		for _, bad := range []string{"@", "email", `"photo"`, `"day"`, `"start"`, `"end"`, `"room"`} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s carries %s", b, bad)
			}
		}
	}
	for _, u := range h2.upserts {
		if u.Status == "published" {
			t.Error("a session was staged published")
		}
	}
}

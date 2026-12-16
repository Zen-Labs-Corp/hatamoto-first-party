package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// runHost wraps the fake host with the run.* and changeset.* functions and
// records them. params is the run.info answer; suggestErr and upsertErr fail
// the staging calls.
type runHost struct {
	*fakeHost
	params                string
	suggestErr, upsertErr error
	staged                []call
	finished, failed      []string
}

func newRunHost(t *testing.T, params string) *runHost {
	h := &runHost{fakeHost: newFakeHost(t), params: params}
	inner := callHost
	callHost = func(fn string, args, out any) error {
		raw, _ := json.Marshal(args)
		var a map[string]any
		_ = json.Unmarshal(raw, &a)
		switch fn {
		case sdk.FnRunInfo:
			return jsonInto(`{"run_id":"r1","name":"stage_suggestion","phase":"transform","params":`+h.params+`}`, out)
		case sdk.FnRunFinish:
			h.finished = append(h.finished, string(raw))
			return nil
		case sdk.FnRunFail:
			h.failed = append(h.failed, a["reason"].(string))
			return nil
		case sdk.FnChangesetEntitySuggest:
			h.staged = append(h.staged, call{fn: fn, args: []any{a}})
			if h.suggestErr != nil {
				return h.suggestErr
			}
			return jsonInto(`{}`, out)
		case sdk.FnChangesetEntityUpsert:
			h.staged = append(h.staged, call{fn: fn, args: []any{a}})
			if h.upsertErr != nil {
				return h.upsertErr
			}
			return jsonInto(`{}`, out)
		}
		return inner(fn, args, out)
	}
	return h
}

func payloadParams(t *testing.T, p stagePayload) string {
	raw, ok := encodePayload(p)
	if !ok {
		t.Fatal("payload too long")
	}
	b, _ := json.Marshal(map[string]string{"payload": raw})
	return string(b)
}

func TestStageRunFetchFinishes(t *testing.T) {
	h := newRunHost(t, `{}`)
	if _, err := onStageStep(sdk.RunStep{Phase: sdk.RunPhaseFetch}); err != nil {
		t.Fatal(err)
	}
	if len(h.finished) != 1 || len(h.staged) != 0 || len(h.failed) != 0 || len(h.calls) != 0 {
		t.Errorf("finished %v staged %v failed %v db %v", h.finished, h.staged, h.failed, h.calls)
	}
}

func TestStageRunSuggestsEdit(t *testing.T) {
	h := newRunHost(t, "")
	h.settings = `{"suggest_fields":"phone,website,summary"}`
	h.params = payloadParams(t, stagePayload{K: "edit", ID: 4, E: probeEntity, F: map[string]any{
		"phone": "01234 567890", "name": "Hijack", "address_line": "9 Low St", "body": "not allowed here", "website": "https://example.com",
	}})
	if _, err := onStageStep(sdk.RunStep{Phase: sdk.RunPhaseTransform}); err != nil {
		t.Fatal(err)
	}
	if len(h.staged) != 1 || h.staged[0].fn != sdk.FnChangesetEntitySuggest {
		t.Fatalf("staged = %+v", h.staged)
	}
	a := h.staged[0].args[0].(map[string]any)
	fields, _ := a["fields"].(map[string]any)
	if a["entity_id"] != probeEntity || len(fields) != 2 || fields["phone"] == nil || fields["website"] == nil {
		t.Errorf("suggest args = %v", a)
	}
	if len(h.finished) != 1 || len(h.failed) != 0 {
		t.Errorf("finished %v failed %v", h.finished, h.failed)
	}
}

func TestStageRunUpsertsDraft(t *testing.T) {
	h := newRunHost(t, "")
	h.params = payloadParams(t, stagePayload{K: "new", ID: 7, N: "Corran & Daughters", F: map[string]any{
		"postcode": "AB1 2CD", "phone": "01234 567890", "status": "published", "slug": "x",
	}})
	if _, err := onStageStep(sdk.RunStep{Phase: sdk.RunPhaseTransform}); err != nil {
		t.Fatal(err)
	}
	if len(h.staged) != 1 || h.staged[0].fn != sdk.FnChangesetEntityUpsert {
		t.Fatalf("staged = %+v", h.staged)
	}
	a := h.staged[0].args[0].(map[string]any)
	if _, has := a["status"]; has {
		t.Error("the draft upsert carries a status")
	}
	attrs, _ := a["attributes"].(map[string]any)
	if a["source_key"] != "submission:7" || a["schema"] != "listing" || a["name"] != "Corran & Daughters" ||
		len(attrs) != 2 || attrs["postcode"] == nil || attrs["phone"] == nil {
		t.Errorf("upsert args = %v", a)
	}
	if len(h.finished) != 1 {
		t.Errorf("finished = %v", h.finished)
	}
}

func TestStageRunFailsReadably(t *testing.T) {
	edit := stagePayload{K: "edit", ID: 1, E: probeEntity, F: map[string]any{"phone": "secret-value-1"}}
	fresh := stagePayload{K: "new", ID: 1, N: "x", F: map[string]any{"phone": "secret-value-1"}}
	for name, tc := range map[string]struct {
		params string
		sErr   error
		uErr   error
		want   string
	}{
		"not_owned":       {payloadParams(t, edit), &sdk.HostError{Code: sdk.ErrNotOwned, Message: "host detail"}, nil, "not of the type listing"},
		"invalid":         {payloadParams(t, edit), &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "host detail"}, nil, "Open in editor"},
		"other":           {payloadParams(t, edit), &sdk.HostError{Code: sdk.ErrInternal, Message: "host detail"}, nil, "Try again"},
		"upsert":          {payloadParams(t, fresh), nil, &sdk.HostError{Code: sdk.ErrInternal, Message: "host detail"}, "Try again"},
		"bad payload":     {`{"payload":"nope"}`, nil, nil, "not valid"},
		"missing payload": {`{}`, nil, nil, "not valid"},
	} {
		h := newRunHost(t, tc.params)
		h.suggestErr, h.upsertErr = tc.sErr, tc.uErr
		if _, err := onStageStep(sdk.RunStep{Phase: sdk.RunPhaseTransform}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(h.failed) != 1 || !strings.Contains(h.failed[0], tc.want) || len(h.finished) != 0 {
			t.Errorf("%s: failed %v finished %v, want reason with %q", name, h.failed, h.finished, tc.want)
		}
		if len(h.failed) == 1 && (strings.Contains(h.failed[0], "host detail") || strings.Contains(h.failed[0], "secret-value")) {
			t.Errorf("%s: the reason leaks text: %s", name, h.failed[0])
		}
	}
}

func TestStageRunDropsEveryField(t *testing.T) {
	h := newRunHost(t, "")
	h.settings = `{"suggest_fields":"website"}`
	h.params = payloadParams(t, stagePayload{K: "edit", ID: 1, E: probeEntity, F: map[string]any{"phone": "1"}})
	_, _ = onStageStep(sdk.RunStep{Phase: sdk.RunPhaseTransform})
	if len(h.staged) != 0 || len(h.failed) != 1 {
		t.Errorf("staged %v failed %v", h.staged, h.failed)
	}
}

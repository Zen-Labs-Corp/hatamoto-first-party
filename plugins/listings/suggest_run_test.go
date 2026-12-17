package main

import (
	"encoding/json"
	"net/url"
	"reflect"
	"strconv"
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

func TestStageRunNormalisesStoredShapes(t *testing.T) {
	const area = "11111111-1111-4111-8111-111111111111"
	old := map[string]any{"area": area, "hours": []any{map[string]any{"day": "Monday", "opens": "09:00", "closes": "17:00"}}}

	h := newRunHost(t, "")
	h.params = payloadParams(t, stagePayload{K: "new", ID: 7, N: "Corran", F: old})
	if _, err := onStageStep(sdk.RunStep{Phase: sdk.RunPhaseTransform}); err != nil {
		t.Fatal(err)
	}
	a := h.staged[0].args[0].(map[string]any)
	attrs, _ := a["attributes"].(map[string]any)
	hours, _ := attrs["hours"].([]any)
	if got, _ := attrs["area"].([]any); len(got) != 1 || got[0] != area || len(hours) != 1 || hours[0].(map[string]any)["day"] != "mon" {
		t.Errorf("attributes = %v", attrs)
	}

	h = newRunHost(t, "")
	h.settings = `{"suggest_fields":"hours"}`
	h.params = payloadParams(t, stagePayload{K: "edit", ID: 4, E: probeEntity, F: old})
	if _, err := onStageStep(sdk.RunStep{Phase: sdk.RunPhaseTransform}); err != nil {
		t.Fatal(err)
	}
	fields, _ := h.staged[0].args[0].(map[string]any)["fields"].(map[string]any)
	if hours, _ := fields["hours"].([]any); len(hours) != 1 || hours[0].(map[string]any)["day"] != "mon" {
		t.Errorf("suggest fields = %v", fields)
	}
}

func TestNormalStoredAttrs(t *testing.T) {
	s := defaultSettings()
	in := map[string]any{"area": "a1", "hours": []any{
		map[string]any{"day": "Sunday", "closed": true}, "odd", map[string]any{"day": "Mon"},
	}}
	once := normalStoredAttrs(s, in)
	if !reflect.DeepEqual(once, normalStoredAttrs(s, once)) {
		t.Errorf("not idempotent: %v", once)
	}
	if in["area"] != "a1" || in["hours"].([]any)[0].(map[string]any)["day"] != "Sunday" {
		t.Errorf("input changed: %v", in)
	}
	rows := once["hours"].([]any)
	if rows[0].(map[string]any)["day"] != "sun" || rows[1] != "odd" || rows[2].(map[string]any)["day"] != "Mon" {
		t.Errorf("hours = %v", rows)
	}
}

func TestNormalStoredAttrsCapsAddress(t *testing.T) {
	s := defaultSettings()
	long := strings.Repeat("é", 150)
	got := normalStoredAttrs(s, map[string]any{"address_line": long})["address_line"].(string)
	if n := len([]rune(got)); n != maxSubmitAddress {
		t.Errorf("address has %d runes, want %d", n, maxSubmitAddress)
	}
}

func TestReadSuggestHoursRefuses2400(t *testing.T) {
	form := func(closes string) url.Values {
		return url.Values{"hours_0_opens": {"09:00"}, "hours_0_closes": {closes}}
	}
	if _, ok := readSuggestHours(form("24:00"), nil); ok {
		t.Error("24:00 closing accepted")
	}
	if _, ok := readSuggestHours(form("00:00"), nil); !ok {
		t.Error("00:00 closing refused")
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

// partsParams is the run input of a payload that is split over payload..payload_4.
func partsParams(t *testing.T, p stagePayload) string {
	t.Helper()
	parts, ok := encodePayloadParts(p)
	if !ok {
		t.Fatal("payload too long")
	}
	m := map[string]string{}
	for i, part := range parts {
		name := "payload"
		if i > 0 {
			name += "_" + strconv.Itoa(i+1)
		}
		m[name] = part
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func TestStageRunUpsertsAPost(t *testing.T) {
	h := newRunHost(t, "")
	desc := strings.Repeat("Café 日本語 ", 900) // spans two inputs
	h.params = partsParams(t, stagePayload{K: "post", ID: 12, N: "Night Baker", F: map[string]any{
		"body": desc, "status": "open", "valid_through": "2030-06-01", "featured": true, "hero_image": "x",
	}})
	if _, err := onStageStep(sdk.RunStep{Phase: sdk.RunPhaseTransform}); err != nil {
		t.Fatal(err)
	}
	if len(h.staged) != 1 || len(h.failed) != 0 || len(h.finished) != 1 {
		t.Fatalf("staged %v failed %v finished %v", h.staged, h.failed, h.finished)
	}
	a := h.staged[0].args[0].(map[string]any)
	attrs, _ := a["attributes"].(map[string]any)
	if a["source_key"] != "pending:12" || a["slug"] != "night-baker-12" || a["status"] != "published" || a["name"] != "Night Baker" || a["schema"] != "listing" {
		t.Errorf("upsert = %v", a)
	}
	if attrs["body"] != desc || attrs["valid_through"] != "2030-06-01" || attrs["featured"] != nil || attrs["hero_image"] != nil {
		t.Errorf("attributes = %v", attrs)
	}
}

func TestStageRunPostEditUsesTheCreatesKey(t *testing.T) {
	h := newRunHost(t, "")
	h.entities = func(fn string, args map[string]any) (string, error) {
		return `{"id":"` + probeEntity + `","schema_slug":"listing","slug":"baker-3","name":"Baker","attributes":{"status":"open","summary":"Hi"}}`, nil
	}
	h.params = partsParams(t, stagePayload{K: "post_edit", ID: 20, E: probeEntity, O: 3, F: map[string]any{"summary": "New", "featured": true}})
	if _, err := onStageStep(sdk.RunStep{Phase: sdk.RunPhaseTransform}); err != nil {
		t.Fatal(err)
	}
	if len(h.staged) != 1 || len(h.failed) != 0 {
		t.Fatalf("staged %v failed %v", h.staged, h.failed)
	}
	a := h.staged[0].args[0].(map[string]any)
	attrs, _ := a["attributes"].(map[string]any)
	if a["source_key"] != "pending:3" || a["slug"] != "baker-3" || a["name"] != "Baker" || a["status"] != nil ||
		attrs["summary"] != "New" || attrs["status"] != "open" || attrs["featured"] != nil {
		t.Errorf("upsert = %v", a)
	}
}

func TestStageRunPostEndDateCountsFromStaging(t *testing.T) {
	h := newRunHost(t, "")
	h.params = payloadParams(t, stagePayload{K: "post", ID: 12, N: "Night Baker", D: 14, F: map[string]any{"status": "open", "valid_through": "2026-01-31"}})
	if _, err := onStageStep(sdk.RunStep{Phase: sdk.RunPhaseTransform}); err != nil {
		t.Fatal(err)
	}
	if len(h.staged) != 1 {
		t.Fatalf("staged %v failed %v", h.staged, h.failed)
	}
	attrs, _ := h.staged[0].args[0].(map[string]any)["attributes"].(map[string]any)
	if attrs["valid_through"] != "2027-01-15" {
		t.Errorf("valid_through = %v", attrs["valid_through"])
	}
}

func TestStageRunPostUsesThePostsSchema(t *testing.T) {
	h := newRunHost(t, "")
	h.params = payloadParams(t, stagePayload{K: "post", ID: 12, N: "Night Baker", S: "offer", F: map[string]any{"body": "x"}})
	if _, err := onStageStep(sdk.RunStep{Phase: sdk.RunPhaseTransform}); err != nil {
		t.Fatal(err)
	}
	if len(h.staged) != 1 || h.staged[0].args[0].(map[string]any)["schema"] != "offer" {
		t.Errorf("staged %v failed %v", h.staged, h.failed)
	}
}

func TestStageRunPostEditCarriesTheName(t *testing.T) {
	h := newRunHost(t, "")
	h.entities = func(fn string, args map[string]any) (string, error) {
		return `{"id":"` + probeEntity + `","schema_slug":"listing","slug":"baker-3","name":"Baker","attributes":{"summary":"Hi"}}`, nil
	}
	h.params = payloadParams(t, stagePayload{K: "post_edit", ID: 20, E: probeEntity, O: 3, N: "Bakery", F: map[string]any{"summary": "Hi"}})
	if _, err := onStageStep(sdk.RunStep{Phase: sdk.RunPhaseTransform}); err != nil {
		t.Fatal(err)
	}
	if len(h.staged) != 1 || h.staged[0].args[0].(map[string]any)["name"] != "Bakery" {
		t.Errorf("staged %v failed %v", h.staged, h.failed)
	}
}

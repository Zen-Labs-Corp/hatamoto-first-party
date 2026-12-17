package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// The stage_suggestion run turns one stored payload into one staged item the
// owner reviews in core: a suggested edit of an entry the owner made, or a
// draft entry for a new business. Nothing goes live until the owner publishes.

const (
	runStageSuggestion = "stage_suggestion"
	maxFailReason      = 500
)

func init() { guest.OnRunStep(onStageStep) }

// onStageStep routes a run step. Both phases end with run.finish or run.fail;
// a failure carries an owner-readable reason, never host text or field values.
func onStageStep(st sdk.RunStep) (res sdk.RunStepResult, err error) {
	defer func() {
		if recover() != nil {
			res, err = failRun("The run stopped unexpectedly. Nothing was staged.")
		}
	}()
	switch st.Phase {
	case sdk.RunPhaseFetch:
		return sdk.RunStepResult{}, guest.RunFinish(callHost, nil)
	case sdk.RunPhaseTransform:
		info, err := guest.RunInfo(callHost)
		if err != nil {
			return failRun("The run inputs could not be read.")
		}
		switch info.Name {
		case runPublishEntries:
			return publishTransform()
		case runStageSuggestion:
			return stageTransform(info)
		}
		return failRun("This run is not known to the plugin.")
	}
	return sdk.RunStepResult{}, nil
}

// failRun fails the run with a one-line reason. The step itself then ends
// normally: an error returned from a step carries no reason the owner can read.
func failRun(reason string) (sdk.RunStepResult, error) {
	reason = strings.Join(strings.Fields(reason), " ")
	if len(reason) > maxFailReason {
		reason = capBytes(reason, maxFailReason)
	}
	return sdk.RunStepResult{}, guest.RunFail(callHost, reason)
}

func stageTransform(info sdk.RunInfo) (sdk.RunStepResult, error) {
	var params map[string]string
	if json.Unmarshal(info.Params, &params) != nil {
		return failRun("The run inputs could not be read.")
	}
	p, err := decodePayload(joinPayload(params))
	if err != nil {
		return failRun("The prepared change is not valid. Start it again from the Listings admin page.")
	}
	s := loadSettings()
	switch p.K {
	case "edit":
		f := filterSuggest(s, p.F)
		if len(f) == 0 {
			return failRun("Nothing left to suggest: the fields are not allowed on this site.")
		}
		if _, err := guest.SuggestEdit(callHost, p.E, f); err != nil {
			switch {
			case guest.NotOwned(err):
				return failRun("This entry is not of the type listing, or the plugin made it itself. Use Open in editor.")
			case isInvalid(err):
				return failRun("Core refused this change (the entry came from a submission, or a field is not part of the entry type). Use Open in editor.")
			}
			return failRun("Core could not stage this change. Try again, or use Open in editor.")
		}
	case "post", "post_edit":
		if reason := stagePost(s, p); reason != "" {
			return failRun(reason)
		}
	case "new":
		attrs := filterSubmit(s, p.F)
		if len(attrs) == 0 {
			return failRun("Nothing left to stage: the fields are not allowed on this site.")
		}
		raw, err := json.Marshal(attrs)
		if err != nil {
			return failRun("The prepared entry is not valid.")
		}
		up := sdk.EntityUpsert{
			SourceKey:  fmt.Sprintf("submission:%d", p.ID),
			Schema:     submitSchema(s),
			Name:       plainText(p.N, false),
			Attributes: raw,
		} // no Status: the entry stays a draft until the owner publishes it
		if _, err := guest.EntityUpsert(callHost, up); err != nil {
			return failRun("Core could not stage this entry. Try again.")
		}
	}
	return sdk.RunStepResult{}, guest.RunFinish(callHost, map[string]any{"staged": 1, "kind": p.K, "id": p.ID})
}

// joinPayload joins the inputs payload, payload_2 .. payload_4 in order.
func joinPayload(params map[string]string) string {
	out := params["payload"]
	for i := 2; i <= maxPayloadParts; i++ {
		out += params["payload_"+strconv.Itoa(i)]
	}
	return out
}

// stagePost stages an owner-started post: a published create under the post's
// source key, or the merge of a managed entry's live values. The owner
// publishes the changeset in core; onEntity then links the entry. It returns
// the reason a failure shows the owner, "" when staged.
func stagePost(s settings, p stagePayload) string {
	attrs := filterPostAttrs(p.F)
	if len(attrs) == 0 {
		return "Nothing left to stage: the fields are not allowed."
	}
	if p.K == "post" {
		name := plainText(p.N, false)
		raw, err := json.Marshal(endFromToday(attrs, p.D))
		if err != nil || name == "" {
			return "The prepared entry is not valid."
		}
		schema := p.S
		if schema == "" {
			schema = submitSchema(s)
		}
		_, err = guest.EntityUpsert(callHost, sdk.EntityUpsert{
			SourceKey: pendingKey(p.ID), Schema: schema, Slug: entrySlug(name, p.ID), Name: name, Attributes: raw, Status: "published",
		})
		if err != nil {
			return "Core could not stage this entry. Try again."
		}
		return ""
	}
	var e liveEntity
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": p.E}, &e); err != nil || e.ID == "" {
		return "The entry is not available. Use Open in editor."
	}
	name := plainText(p.N, false) // a renamed edit carries the new name
	if name == "" {
		name = e.Name
	}
	merged := maps.Clone(e.Attributes)
	if merged == nil {
		merged = map[string]any{}
	}
	maps.Copy(merged, attrs)
	raw, err := json.Marshal(merged)
	if err != nil {
		return "The prepared change is not valid."
	}
	if _, err := guest.EntityUpsert(callHost, sdk.EntityUpsert{
		SourceKey: pendingKey(p.O), Schema: e.SchemaSlug, Slug: e.Slug, Name: name, Attributes: raw,
	}); err != nil {
		return "Core could not stage this change. Use Open in editor."
	}
	return ""
}

// endFromToday sets the end date of a create that carries one to today plus
// days when it is staged, so a post the owner reviews late keeps its full
// period. It returns attrs unchanged when there is no end date or no days.
func endFromToday(attrs map[string]any, days int) map[string]any {
	if _, ok := attrs[validThroughAttr]; !ok || days <= 0 {
		return attrs
	}
	out := maps.Clone(attrs)
	out[validThroughAttr] = renewDate(now(), "", days)
	return out
}

// filterPostAttrs drops what a post may never carry: image attributes, and the
// rule fields other than status and valid_through (a post sets no feature).
func filterPostAttrs(f map[string]any) map[string]any {
	out := make(map[string]any, len(f))
	for k, v := range f {
		if slices.Contains(imageAttrs, k) || slices.Contains(ruleFields, k) && k != "status" && k != validThroughAttr {
			continue
		}
		out[k] = v
	}
	return out
}

// submitKeys are the entry attributes a new-business submission may carry
// (name travels separately), mapped through the *_attr settings.
func submitKeys(s settings) []string {
	return []string{
		s.attr("category_attr"), s.attr("area_attr"), s.attr("address_line_attr"),
		s.attr("postcode_attr"), attrPhone, attrWebsite, s.attr("hours_attr"),
	}
}

// normalStoredAttrs rewrites shapes older versions stored: the area id as a
// one-element list, hours days as mon..sun and an address cut to its limit. Pure, idempotent, never
// changes f.
func normalStoredAttrs(s settings, f map[string]any) map[string]any {
	out := maps.Clone(f)
	if out == nil {
		return out
	}
	if a, ok := out[s.attr("area_attr")].(string); ok {
		out[s.attr("area_attr")] = []any{a}
	}
	if a, ok := out[s.attr("address_line_attr")].(string); ok {
		out[s.attr("address_line_attr")] = capRunes(a, maxSubmitAddress)
	}
	if list, ok := out[s.attr("hours_attr")].([]any); ok {
		rows := make([]any, len(list))
		for i, it := range list {
			rows[i] = it // anything that is not a row with a known day stays as it was
			m, ok := it.(map[string]any)
			if !ok {
				continue
			}
			d, _ := m["day"].(string)
			if k, ok := dayKey(d); ok && k != d {
				m = maps.Clone(m)
				m["day"] = k
				rows[i] = m
			}
		}
		out[s.attr("hours_attr")] = rows
	}
	return out
}

// filterSubmit keeps only the attributes submitKeys allows, in the current shapes.
func filterSubmit(s settings, f map[string]any) map[string]any {
	keys := submitKeys(s)
	out := make(map[string]any, len(f))
	for k, v := range normalStoredAttrs(s, f) {
		if slices.Contains(keys, k) {
			out[k] = v
		}
	}
	return out
}

// submitSchema is the content type a new entry gets: listing when it is
// indexed, else the first configured type.
func submitSchema(s settings) string {
	if s.accepts(suggestSchema) {
		return suggestSchema
	}
	return s.SchemaSlugs[0]
}

package main

import (
	"encoding/json"
	"fmt"
	"slices"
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
	var params struct {
		Payload string `json:"payload"`
	}
	if json.Unmarshal(info.Params, &params) != nil {
		return failRun("The run inputs could not be read.")
	}
	p, err := decodePayload(params.Payload)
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

// submitKeys are the entry attributes a new-business submission may carry
// (name travels separately), mapped through the *_attr settings.
func submitKeys(s settings) []string {
	return []string{
		s.attr("category_attr"), s.attr("area_attr"), s.attr("address_line_attr"),
		s.attr("postcode_attr"), attrPhone, attrWebsite, s.attr("hours_attr"),
	}
}

// filterSubmit keeps only the attributes submitKeys allows.
func filterSubmit(s settings, f map[string]any) map[string]any {
	keys := submitKeys(s)
	out := make(map[string]any, len(f))
	for k, v := range f {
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

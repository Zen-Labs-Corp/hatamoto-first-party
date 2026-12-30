package main

import (
	"encoding/json"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// formSubmissionPurged is core's form.submission.purged action. The pinned SDK
// has no type for it, so the hook and its event are declared here. Hosts older
// than Hatamoto 1.5.12 never call the export; the enquiry sweep covers them.
var formSubmissionPurged = sdk.Action[purgedEvent]{Name: "form.submission.purged"}

// purgedEvent is the payload: ids only, one event per form per bulk removal.
type purgedEvent struct {
	FormID        string   `json:"form_id"`
	FormSlug      string   `json:"form_slug"`
	SubmissionIDs []string `json:"submission_ids"`
	Reason        string   `json:"reason"`
}

// maxPurgeIDs caps the ids read from one event; a longer list is cut.
const maxPurgeIDs = 5000

func init() { guest.OnAction(formSubmissionPurged, onSubmissionsPurged) }

// onSubmissionsPurged deletes the enquiry rows of purged submissions; their
// responses go with them. It is idempotent and fails open: a problem is logged
// with the form slug only and the hook returns nil.
func onSubmissionsPurged(ev purgedEvent) error {
	ids := purgeIDs(ev.SubmissionIDs)
	if ev.FormSlug == "" || len(ev.FormSlug) > maxRefID || len(ids) == 0 {
		return nil
	}
	raw, _ := json.Marshal(ids)
	if _, err := dbExecN(`DELETE FROM lst_enquiries WHERE form_slug = $1 AND submission_id IN (SELECT jsonb_array_elements_text($2::jsonb))`, ev.FormSlug, string(raw)); err != nil {
		logID("listings: purge cleanup failed", ev.FormSlug)
	}
	return nil
}

// purgeIDs keeps the non-empty ids of a sane length, without repeats, up to
// maxPurgeIDs.
func purgeIDs(in []string) []string {
	seen := make(map[string]bool, min(len(in), maxPurgeIDs))
	out := make([]string, 0, min(len(in), maxPurgeIDs))
	for _, id := range in {
		if id == "" || len(id) > maxRefID || seen[id] {
			continue
		}
		seen[id] = true
		if out = append(out, id); len(out) == maxPurgeIDs {
			break
		}
	}
	return out
}

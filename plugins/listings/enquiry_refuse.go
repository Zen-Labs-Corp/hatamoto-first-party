package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// formSubmitBefore is core's form.submit.before filter. The pinned SDK has no
// type for it, so the hook and its value are declared here. Hosts older than
// Hatamoto 1.5.12 never call the export.
var formSubmitBefore = sdk.Filter[submitBeforeEvent]{Name: "form.submit.before"}

// submitBeforeEvent is the value core hands the filter before it stores a
// public submission.
type submitBeforeEvent struct {
	FormID     string         `json:"form_id"`
	FormSlug   string         `json:"form_slug"`
	Fields     map[string]any `json:"fields"`
	SourcePath string         `json:"source_path"`
}

const refusedLinkMode = "This listing takes applications on another site."

func init() { guest.OnFilter(formSubmitBefore, onSubmitBefore) }

// onSubmitBefore refuses an enquiry posted straight to core for an entry that
// takes its responses elsewhere (a link-mode job). The page offers a link to
// the other site instead of the form, so a post to the form is a direct one. Reports about an
// entry stay open. Anything unreadable accepts the submission.
func onSubmitBefore(ev submitBeforeEvent) (submitBeforeEvent, error) {
	s, ok := readSettings()
	if !ok || !isEnquiryForm(s, ev.FormSlug) || kindFor(s, ev.FormSlug, ev.Fields) == reportKind {
		return ev, nil
	}
	if e := resolveEntry(s, ev.SourcePath); e != nil && appliesElsewhere(e) {
		return ev, guest.Reject(refusedLinkMode)
	}
	return ev, nil
}

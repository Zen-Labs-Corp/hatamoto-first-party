package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const linkEntry = `{"id":"j1","schema_slug":"listing","name":"Barista","status":"published",` +
	`"attributes":{"apply_mode":"external"}}`

func beforeSubmit(t *testing.T, ev submitBeforeEvent) error {
	t.Helper()
	in, _ := json.Marshal(ev)
	_, err := guest.Handle(formSubmitBefore.Export(), in)
	return err
}

func refuseHost(t *testing.T, entry string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"owner_email":"owner@example.com"}`
	h.entities = func(fn string, a map[string]any) (string, error) {
		if a["path"] == "/entries/barista" && entry != "" {
			return entry, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound}
	}
	return h
}

func TestRefuseExportName(t *testing.T) {
	if got := formSubmitBefore.Export(); got != "filter_form_submit_before" {
		t.Fatalf("export = %q", got)
	}
}

func TestRefuseLinkModeEnquiry(t *testing.T) {
	refuseHost(t, linkEntry)
	err := beforeSubmit(t, submitBeforeEvent{FormSlug: "listing-enquiry", SourcePath: "/entries/barista", Fields: map[string]any{"kind": "info"}})
	if err == nil || !strings.HasPrefix(err.Error(), sdk.RejectPrefix+refusedLinkMode) {
		t.Fatalf("error = %v", err)
	}
}

func TestRefuseLeavesOtherSubmissionsAlone(t *testing.T) {
	onSite := strings.Replace(linkEntry, `"external"`, `"on_site"`, 1)
	plain := strings.Replace(linkEntry, `"apply_mode":"external"`, `"x":1`, 1)
	cases := map[string]struct {
		entry string
		ev    submitBeforeEvent
	}{
		"on-site entry":  {onSite, submitBeforeEvent{FormSlug: "listing-enquiry", SourcePath: "/entries/barista"}},
		"no apply mode":  {plain, submitBeforeEvent{FormSlug: "listing-enquiry", SourcePath: "/entries/barista"}},
		"other form":     {linkEntry, submitBeforeEvent{FormSlug: "contact", SourcePath: "/entries/barista"}},
		"report":         {linkEntry, submitBeforeEvent{FormSlug: "listing-enquiry", SourcePath: "/entries/barista", Fields: map[string]any{"kind": "report"}}},
		"unknown entry":  {"", submitBeforeEvent{FormSlug: "listing-enquiry", SourcePath: "/entries/barista"}},
		"no source path": {linkEntry, submitBeforeEvent{FormSlug: "listing-enquiry"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			refuseHost(t, c.entry)
			if err := beforeSubmit(t, c.ev); err != nil {
				t.Fatalf("refused: %v", err)
			}
		})
	}
}

func TestRefuseFailsOpenOnHostErrors(t *testing.T) {
	h := refuseHost(t, linkEntry)
	ev := submitBeforeEvent{FormSlug: "listing-enquiry", SourcePath: "/entries/barista"}
	good := h.entities
	h.entities = nil // entity lookup unavailable
	if err := beforeSubmit(t, ev); err != nil {
		t.Fatalf("entity error refused: %v", err)
	}
	h.entities = good
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable}
	if err := beforeSubmit(t, ev); err != nil {
		t.Fatalf("settings error refused: %v", err)
	}
}

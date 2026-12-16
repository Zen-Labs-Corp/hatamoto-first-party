package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func insertCall(h *mailHost) (call, bool) {
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH ins AS") {
			return c, true
		}
	}
	return call{}, false
}

func prefixEvent(slug, path string, fields map[string]any) sdk.FormSubmittedEvent {
	return sdk.FormSubmittedEvent{FormSlug: slug, SubmissionID: "sub-p", SourcePath: path, Fields: fields}
}

func TestListingFormKindFromSlug(t *testing.T) {
	h, _ := enquiryHost(t, `{"owner_email":"owner@example.com"}`)
	submit(t, prefixEvent("listing-finance", "/entries/orchard-row", map[string]any{
		"name": "Ann Example", "email": "ann@example.com", "deposit": 1500, "term": "48",
	}))
	c, ok := insertCall(h)
	if !ok {
		t.Fatal("no row stored")
	}
	if c.args[1] != "listing-finance" || c.args[2] != "e1" || c.args[3] != "c1" || c.args[4] != "finance" || c.args[5] != "contact" {
		t.Errorf("insert args = %v", c.args)
	}
	if len(h.sent) == 0 || h.sent[0].To != "jo@example.com" {
		t.Errorf("staff mail = %v", recipients(h))
	}
}

func TestListingFormKindFromField(t *testing.T) {
	h, _ := enquiryHost(t, `{"owner_email":"owner@example.com"}`)
	submit(t, prefixEvent("listing-enquiry", "/entries/orchard-row", map[string]any{"email": "ann@example.com", "kind": "test_drive"}))
	if c, _ := insertCall(h); c.args[4] != "test_drive" {
		t.Errorf("insert args = %v", c.args)
	}
}

func TestListingFormWithoutEntryGoesToOwner(t *testing.T) {
	h, _ := enquiryHost(t, `{"owner_email":"owner@example.com"}`)
	submit(t, prefixEvent("listing-part-exchange", "/sell", map[string]any{"name": "Ann", "email": "ann@example.com"}))
	c, ok := insertCall(h)
	if !ok {
		t.Fatal("no row stored")
	}
	if c.args[2] != "" || c.args[4] != "part_exchange" || c.args[5] != "owner" {
		t.Errorf("insert args = %v", c.args)
	}
	for _, to := range recipients(h) {
		if to != "owner@example.com" && to != "ann@example.com" {
			t.Errorf("mail went to %s", to)
		}
	}
	if len(h.sent) == 0 || h.sent[0].To != "owner@example.com" {
		t.Errorf("staff mail = %v", recipients(h))
	}
}

func TestListingFormNeverRoutesFromFields(t *testing.T) {
	paths := []string{"/not-an-entry", "/entries/draft-x", "/entries/../orchard-row", "https://evil.example/entries/orchard-row", ""}
	for _, p := range paths {
		h, _ := enquiryHost(t, `{"owner_email":"owner@example.com"}`)
		submit(t, prefixEvent("listing-finance", p, map[string]any{
			"to": "evil@example.com", "contact": "evil@example.com", "email": "ann@example.com",
		}))
		// A host-qualified path is reduced to its path by normPath, so it
		// may resolve to the real entry's contact; no field ever routes.
		staff := "owner@example.com"
		if strings.HasPrefix(p, "https://") {
			staff = "jo@example.com"
		}
		for _, to := range recipients(h) {
			if to != staff && to != "owner@example.com" && to != "ann@example.com" {
				t.Errorf("path %q: mail went to %s", p, to)
			}
		}
		if len(h.sent) == 0 || h.sent[0].To != staff {
			t.Errorf("path %q: staff mail = %v", p, recipients(h))
		}
	}
}

func TestOtherFormsAreIgnored(t *testing.T) {
	for _, slug := range []string{"listing-", "contact", ""} {
		h, _ := enquiryHost(t, `{"owner_email":"owner@example.com"}`)
		submit(t, prefixEvent(slug, "/entries/orchard-row", map[string]any{"email": "ann@example.com"}))
		if _, ok := insertCall(h); ok || len(h.sent) != 0 {
			t.Errorf("slug %q was handled", slug)
		}
	}
}

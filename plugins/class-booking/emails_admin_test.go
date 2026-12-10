package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestEmailsOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{}`, nil }
	for name, user := range map[string]*sdk.HTTPUser{"editor": asEditor, "viewer": asViewer} {
		if code, _ := adminGet(t, "/admin/emails", nil, user, nil); code != http.StatusForbidden {
			t.Errorf("%s GET: %d, want 403", name, code)
		}
		if code, _ := adminPost(t, "/admin/emails", nil, user, `{"kind":"booked","subject":"x","intro":""}`); code != http.StatusForbidden {
			t.Errorf("%s POST: %d, want 403", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls for refused users", len(h.calls))
	}
	if code, _ := adminGet(t, "/admin/emails", nil, asOwner, nil); code != http.StatusOK {
		t.Errorf("owner GET: %d", code)
	}
}

func TestEmailsList(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		assertGuardWords(t, c.sql)
		return `{"booked":{"subject":"Welcome {name}","intro":""}}`, nil
	}
	code, body := adminGet(t, "/admin/emails", nil, asOwner, nil)
	kinds, _ := body["kinds"].([]any)
	if code != http.StatusOK || len(kinds) != len(mailKinds) {
		t.Fatalf("%d %v", code, body)
	}
	for i, k := range kinds {
		row := k.(map[string]any)
		if row["kind"] != mailKinds[i] || row["default_subject"] != mailDefaults[mailKinds[i]].Subject || row["default_intro"] != mailDefaults[mailKinds[i]].Intro {
			t.Errorf("row %d: %v", i, row)
		}
		if row["kind"] == "booked" && (row["subject"] != "Welcome {name}" || row["intro"] != "") {
			t.Errorf("override not merged: %v", row)
		}
		if row["kind"] == "reminder" && (row["subject"] != "" || row["intro"] != "") {
			t.Errorf("an untouched kind has an override: %v", row)
		}
	}
	if ph, _ := body["placeholders"].([]any); len(ph) != len(emailPlaceholders) {
		t.Errorf("placeholders %v", body["placeholders"])
	}
}

func TestEmailSaveValidation(t *testing.T) {
	h := newFakeHost(t)
	for name, body := range map[string]string{
		"unknown kind":    `{"kind":"no_such_kind","subject":"x","intro":""}`,
		"no kind":         `{"subject":"x","intro":""}`,
		"unknown key":     `{"kind":"booked","subject":"x","intro":"","links":"x"}`,
		"long subject":    `{"kind":"booked","subject":"` + strings.Repeat("a", 201) + `","intro":""}`,
		"subject newline": `{"kind":"booked","subject":"a\nb","intro":""}`,
		"subject control": `{"kind":"booked","subject":"a\u0007","intro":""}`,
		"long intro":      `{"kind":"booked","subject":"","intro":"` + strings.Repeat("a", 2001) + `"}`,
		"intro control":   `{"kind":"booked","subject":"","intro":"a\u0007b"}`,
		"intro return":    `{"kind":"booked","subject":"","intro":"a\rb"}`,
		"not json":        `nope`,
	} {
		if code, _ := adminPost(t, "/admin/emails", nil, asOwner, body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls for refused bodies", len(h.calls))
	}
	code, _ := adminPost(t, "/admin/emails", nil, asOwner, `{"kind":"booked","subject":"Hi {name}","intro":"Line one.\nLine two."}`)
	if code != http.StatusOK || len(h.calls) != 1 || h.calls[0].sql != emailSaveSQL {
		t.Fatalf("%d, calls %+v", code, h.calls)
	}
	assertGuardWords(t, emailSaveSQL)
	if a := h.calls[0].args; a[0] != "booked" || a[1] != "Hi {name}" || a[2] != "Line one.\nLine two." {
		t.Errorf("args %v", a)
	}
}

func TestEmailSaveReset(t *testing.T) {
	h := newFakeHost(t)
	if code, _ := adminPost(t, "/admin/emails", nil, asOwner, `{"kind":"reminder","subject":"","intro":""}`); code != http.StatusOK {
		t.Fatalf("%d", code)
	}
	if len(h.calls) != 1 || !strings.HasPrefix(h.calls[0].sql, "DELETE FROM cb_mail_templates") || h.calls[0].args[0] != "reminder" {
		t.Errorf("calls %+v", h.calls)
	}
}

func TestStatusSigninPaused(t *testing.T) {
	for cell, want := range map[string]bool{"100": true, "99": false, "null": false} {
		h := newFakeHost(t)
		h.answer = func(c call) (string, error) { return cell, nil }
		_, body := adminGet(t, "/admin/status", nil, asEditor, nil)
		if body["signin_paused"] != want {
			t.Errorf("counter %s: signin_paused = %v, want %v", cell, body["signin_paused"], want)
		}
	}
}

func TestStatusSiteURLKnown(t *testing.T) {
	h := newFakeHost(t)
	_, body := adminGet(t, "/admin/status", nil, asEditor, nil)
	if body["site_url_known"] != false {
		t.Errorf("no entries host: site_url_known = %v", body["site_url_known"])
	}
	h.entities = func(fn string, a map[string]any) (string, error) {
		return `{"url":"https://studio.example.test/book"}`, nil
	}
	_, body = adminGet(t, "/admin/status", nil, asEditor, nil)
	if body["site_url_known"] != true {
		t.Errorf("site_url_known = %v, want true", body["site_url_known"])
	}
	h.entities = func(fn string, a map[string]any) (string, error) { return `{"url":"javascript:x"}`, nil }
	if _, body = adminGet(t, "/admin/status", nil, asEditor, nil); body["site_url_known"] != false {
		t.Errorf("an unusable url counted as known")
	}
}

func TestEmailsAdminPayKinds(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{}`, nil }
	for _, kind := range []string{"session_cancelled", "purchase_receipt", "membership_failed"} {
		body := `{"kind":"` + kind + `","subject":"Hi {product}","intro":"Thanks {name}."}`
		if code, out := adminPost(t, "/admin/emails", nil, asOwner, body); code != http.StatusOK {
			t.Errorf("%s: %d %v", kind, code, out)
		}
	}
	found := false
	for _, p := range emailPlaceholders {
		found = found || p == "{product}"
	}
	if !found {
		t.Error("{product} is not an offered placeholder")
	}
}

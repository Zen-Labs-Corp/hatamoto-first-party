package main

import (
	"net/http"
	"testing"

	"hatamoto.dev/sdk"
)

func TestOptinText(t *testing.T) {
	got := optinText([]optin{{Name: "Ann", Email: "ann@example.test"}, {Name: "Bo"}})
	if got != "Ann <ann@example.test>\nBo\n" {
		t.Errorf("optinText = %q", got)
	}
	if optinText(nil) != "" {
		t.Error("an empty list must give no text")
	}
}

func TestNewsOptinsRefusesNonOwnerBeforeAnyHostCall(t *testing.T) {
	h := newFakeHost(t)
	for _, u := range []*sdk.HTTPUser{asEditor, nil} {
		if res, _ := serve(responseRequest(http.MethodGet, "/admin/news-optins", u)); res.Status != http.StatusForbidden {
			t.Errorf("news-optins as %v = %d, want 403", u, res.Status)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d host calls, want 0", len(h.calls))
	}
}

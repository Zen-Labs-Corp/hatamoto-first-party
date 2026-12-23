package main

import (
	"hatamoto.dev/sdk"
	"net/http"
	"strings"
	"testing"
)

func TestExportTextHoldsEveryLabel(t *testing.T) {
	d := exportDoc{
		Person: map[string]any{"name": "Ann Reader", "email": "ann@example.test", "created_at": "2027-01-01T00:00:00Z", "last_seen_at": "2027-01-02T00:00:00Z", "email_key": "ek", "birth_key": "bk"},
		Responses: []exportResponse{{Row: map[string]any{"id": float64(7), "status": "done", "keep_until": "2035-01-01T00:00:00Z"}, Form: "Intake form",
			Steps: []stepView{{Title: "About you", Answers: []answerLine{{Label: "City", Value: "Springfield"}}}}}},
		Consents:  []map[string]any{{"text_key": "privacy", "version": float64(1), "typed_name": "Sam", "signer": "self", "signed_at": "2027-01-01T00:00:00Z", "marketing": true}},
		Links:     []map[string]any{{"kind": "site", "response": float64(7), "token_hash": "abc", "expires_at": "2027-02-01T00:00:00Z"}},
		Mail:      []map[string]any{{"kind": "receipt", "subject": "Your form is with Site", "created_at": "2027-01-01T00:00:00Z"}},
		AccessLog: []map[string]any{{"user_id": "u-owner", "action": "open", "response_id": float64(7), "at": "2027-01-03T00:00:00Z"}},
	}
	text := exportText(d)
	for _, want := range []string{"Name: Ann Reader", "Email: ann@example.test", "Kept since: 2027-01-01", "Email key: ek", "Birth key: bk",
		"Form Intake form (response 7)", "Status: done", "Keep until: 2035", "About you", "  City: Springfield", "privacy v1", `typed "Sam"`,
		"hash abc", "receipt: Your form is with Site", "u-owner open response 7"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

func TestExportRefusesNonOwnerBeforeAnyHostCall(t *testing.T) {
	h := newFakeHost(t)
	for _, u := range []*sdk.HTTPUser{asEditor, nil} {
		res, _ := serve(responseRequest(http.MethodGet, "/admin/people/{id}/export", u))
		if res.Status != http.StatusForbidden {
			t.Errorf("export as %v = %d, want 403", u, res.Status)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d host calls, want 0", len(h.calls))
	}
}

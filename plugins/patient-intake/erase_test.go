package main

import (
	"hatamoto.dev/sdk"
	"net/http"
	"testing"
)

func TestEraseRefusals(t *testing.T) {
	h := newFakeHost(t)
	erase := func(u *sdk.HTTPUser, body string) int {
		req := responseRequest(http.MethodPost, "/admin/people/{id}/erase", u)
		req.Body = body
		res, _ := serve(req)
		return res.Status
	}
	for _, u := range []*sdk.HTTPUser{asEditor, nil} {
		if code := erase(u, `{"duty_checked":true}`); code != http.StatusForbidden {
			t.Errorf("erase as %v = %d, want 403", u, code)
		}
	}
	for _, body := range []string{`{}`, `{"duty_checked":false}`, `{"duty_checked":true,"extra":1}`, ``, `{"duty_checked":true} x`} {
		if code := erase(asOwner, body); code != http.StatusBadRequest {
			t.Errorf("erase with %q = %d, want 400", body, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d host calls, want 0", len(h.calls))
	}
}

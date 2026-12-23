package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func responseRequest(method, pattern string, u *sdk.HTTPUser) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: method, Path: pattern, Pattern: pattern, PathValues: map[string]string{"id": "5"}, User: u}
}

func TestResponseRoutesRefuseNobodyBeforeAnyHostCall(t *testing.T) {
	h := newFakeHost(t)
	for _, req := range []sdk.HTTPRequest{
		responseRequest(http.MethodGet, "/admin/responses/{id}", nil),
		responseRequest(http.MethodPost, "/admin/responses/{id}/reviewed", nil),
	} {
		res, _ := serve(req)
		if res.Status != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", req.Pattern, res.Status)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d host calls, want 0", len(h.calls))
	}
}

func TestResponseOpenAsNonReaderOpensNothing(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == sqlIsReader {
			return "false", nil
		}
		return "null", nil
	}
	res, _ := serve(responseRequest(http.MethodGet, "/admin/responses/{id}", asEditor))
	if res.Status != http.StatusForbidden || !strings.Contains(res.Body, `"ask":true`) {
		t.Fatalf("open = %d %s", res.Status, res.Body)
	}
	if h.seal.openCalls() != 0 {
		t.Error("an answer was opened for a non-reader")
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "INSERT") {
			t.Error("a log row was written for a refused open")
		}
	}
}

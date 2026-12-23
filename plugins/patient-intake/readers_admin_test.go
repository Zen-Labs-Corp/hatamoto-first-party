package main

import (
	"net/http"
	"testing"

	"hatamoto.dev/sdk"
)

func TestReaderOwnerRoutesRefuseEditorAndNobody(t *testing.T) {
	h := newFakeHost(t)
	for _, u := range []*sdk.HTTPUser{asEditor, nil} {
		for _, req := range []sdk.HTTPRequest{
			responseRequest(http.MethodGet, "/admin/readers", u),
			responseRequest(http.MethodPost, "/admin/readers", u),
			responseRequest(http.MethodDelete, "/admin/readers/{user}", u),
		} {
			req.Body = `{"user_id":"u-x"}`
			req.PathValues = map[string]string{"user": "u-x"}
			if res, _ := serve(req); res.Status != http.StatusForbidden {
				t.Errorf("%s %s as %v = %d, want 403", req.Method, req.Pattern, u, res.Status)
			}
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d host calls, want 0", len(h.calls))
	}
}

func TestReaderAddAndRemoveValidateTheUserId(t *testing.T) {
	h := newFakeHost(t)
	for _, body := range []string{`{"user_id":"a b"}`, `{"user_id":""}`, `{}`, `{"user_id":"u-x","extra":1}`} {
		req := responseRequest(http.MethodPost, "/admin/readers", asOwner)
		req.Body = body
		if res, _ := serve(req); res.Status != http.StatusBadRequest {
			t.Errorf("add %s = %d, want 400", body, res.Status)
		}
	}
	req := responseRequest(http.MethodDelete, "/admin/readers/{user}", asOwner)
	req.PathValues = map[string]string{"user": "a b"}
	if res, _ := serve(req); res.Status != http.StatusNotFound {
		t.Errorf("remove of a bad id = %d, want 404", res.Status)
	}
	if len(h.calls) != 0 {
		t.Errorf("%d DB calls, want 0", len(h.calls))
	}
}

func TestAccessRequestAsOwnerStoresNothing(t *testing.T) {
	h := newFakeHost(t)
	res, _ := serve(responseRequest(http.MethodPost, "/admin/access-request", asOwner))
	if res.Status != http.StatusOK || len(h.calls) != 0 {
		t.Errorf("owner request = %d with %d host calls", res.Status, len(h.calls))
	}
	if res, _ := serve(responseRequest(http.MethodPost, "/admin/access-request", nil)); res.Status != http.StatusForbidden {
		t.Errorf("nobody = %d, want 403", res.Status)
	}
}

package main

import (
	"net/http"
	"testing"

	"hatamoto.dev/sdk"
)

func TestDeleteSQLGuardWords(t *testing.T) {
	assertGuardWords(t, sqlDeleteVisitor)
	assertGuardWords(t, sqlDeleteData)
}

func deleteReq(user *sdk.HTTPUser, pattern string, values map[string]string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: http.MethodPost, Path: pattern, Pattern: pattern, PathValues: values, User: user}
}

var deleteRoutes = []struct {
	pattern string
	values  map[string]string
}{
	{"/admin/galleries/{id}/visitors/{visitor}/delete", map[string]string{"id": "3", "visitor": "9"}},
	{"/admin/galleries/{id}/data/delete", map[string]string{"id": "3"}},
}

// TestDeleteOwnerOnly checks no user and an editor get 403 before any host call.
func TestDeleteOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	for _, rt := range deleteRoutes {
		for _, u := range []*sdk.HTTPUser{nil, asEditor} {
			if res, _ := serve(deleteReq(u, rt.pattern, rt.values)); res.Status != http.StatusForbidden {
				t.Errorf("%s user %v = %d, want 403", rt.pattern, u, res.Status)
			}
		}
	}
	h.noCalls()
}

// TestDeleteStatuses checks the owner gets 200 when a row went, 404 when none did or an id is bad.
func TestDeleteStatuses(t *testing.T) {
	h := newFakeHost(t)
	for _, rt := range deleteRoutes {
		h.execRows = 1
		if res, _ := serve(deleteReq(asOwner, rt.pattern, rt.values)); res.Status != http.StatusOK {
			t.Errorf("%s owner = %d, want 200", rt.pattern, res.Status)
		}
		h.execRows = 0
		if res, _ := serve(deleteReq(asOwner, rt.pattern, rt.values)); res.Status != http.StatusNotFound {
			t.Errorf("%s no row = %d, want 404", rt.pattern, res.Status)
		}
	}
	h.calls = nil
	for _, vals := range []map[string]string{{"id": "x", "visitor": "9"}, {"id": "3", "visitor": "0"}, {"id": "3"}} {
		if res, _ := serve(deleteReq(asOwner, deleteRoutes[0].pattern, vals)); res.Status != http.StatusNotFound {
			t.Errorf("%v = %d, want 404", vals, res.Status)
		}
	}
	h.noCalls()
}

// TestDeleteVisitorArgs checks the statement is scoped to the gallery of the path.
func TestDeleteVisitorArgs(t *testing.T) {
	h := newFakeHost(t)
	serve(deleteReq(asOwner, deleteRoutes[0].pattern, deleteRoutes[0].values))
	c := h.fnCalls(sdk.FnDBExec)
	if len(c) != 1 || c[0].sql != sqlDeleteVisitor || c[0].args[0] != 3.0 || c[0].args[1] != 9.0 {
		t.Errorf("calls = %+v", c)
	}
}

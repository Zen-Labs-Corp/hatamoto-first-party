package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var importRouteList = []struct{ method, pattern string }{
	{"POST", "/admin/import/chunk"}, {"POST", "/admin/import/dry-run"}, {"GET", "/admin/import/dry-run.csv"},
	{"POST", "/admin/import/commit"}, {"GET", "/admin/import/runs"}, {"GET", "/admin/insights"},
	{"GET", "/admin/insights/posts"}, {"GET", "/admin/insights/sources"},
}

func TestAdminRolesImport(t *testing.T) {
	h, _ := site(t)
	m := loadManifest(t)
	for _, r := range importRouteList {
		found := false
		for _, mr := range m.Routes {
			if mr.Method == r.method && mr.Path == r.pattern {
				found = true
				if len(mr.Roles) != 0 {
					t.Errorf("%s %s declares roles %v", r.method, r.pattern, mr.Roles)
				}
			}
		}
		if !found {
			t.Errorf("%s %s is not in the manifest", r.method, r.pattern)
		}
	}
	for _, u := range []*sdk.HTTPUser{asEditor, asViewer, nil} {
		for _, r := range importRouteList {
			code, _ := adminCall(t, r.method, r.pattern, nil, u, nil, `{"run":"x"}`)
			if code != 403 {
				t.Errorf("%s %s as %v: %d", r.method, r.pattern, u, code)
			}
		}
	}
	if len(h.calls) != 0 {
		t.Fatalf("a refused request reached the host: %d calls", len(h.calls))
	}
	h.db[sqlRuns] = func([]any) (string, int64, error) { return `[]`, 0, nil }
	h.useInsights()
	for _, r := range importRouteList {
		if code, _ := adminCall(t, r.method, r.pattern, nil, asOwner, nil, `{"run":"x"}`); code == 403 {
			t.Errorf("%s %s as owner: %d", r.method, r.pattern, code)
		}
	}
}

func TestDecodeImportCap(t *testing.T) {
	type body struct {
		A string `json:"a"`
	}
	req := func(contentType, payload string) sdk.HTTPRequest {
		return sdk.HTTPRequest{Body: payload, Headers: map[string]string{"content-type": contentType}}
	}
	atCap := `{"a":"` + strings.Repeat("x", maxImportBody-len(`{"a":""}`)) + `"}`
	overCap := atCap[:len(atCap)-2] + `xx"}`
	cases := []struct {
		name string
		r    sdk.HTTPRequest
		want int
	}{
		{"at the cap", req("application/json", atCap), 0},
		{"over the cap", req("application/json", overCap), http.StatusRequestEntityTooLarge},
		{"base64 body", sdk.HTTPRequest{BodyB64: "e30=", Headers: map[string]string{"content-type": "application/json"}}, http.StatusBadRequest},
		{"unknown field", req("application/json", `{"a":"x","b":1}`), http.StatusBadRequest},
		{"trailing data", req("application/json", `{"a":"x"} {}`), http.StatusBadRequest},
		{"not json", req("text/plain", `{"a":"x"}`), http.StatusUnsupportedMediaType},
	}
	for _, c := range cases {
		var v body
		res := decodeImport(c.r, &v)
		switch {
		case c.want == 0 && res != nil:
			t.Errorf("%s: refused with %d", c.name, res.Status)
		case c.want != 0 && (res == nil || res.Status != c.want):
			t.Errorf("%s: got %v, want %d", c.name, res, c.want)
		}
	}
}

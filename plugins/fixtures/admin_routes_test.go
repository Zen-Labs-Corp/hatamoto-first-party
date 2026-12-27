package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func adminReq(method, pattern, role string) sdk.HTTPRequest {
	r := sdk.HTTPRequest{Method: method, Pattern: pattern, PathValues: map[string]string{"id": "1"}}
	if role != "" {
		r.User = &sdk.HTTPUser{ID: "u1", Role: role}
	}
	return r
}

// noHostCalls fails the test on any host call, except the tables cache bump
// that serve adds after a write that went through.
func noHostCalls(t *testing.T) {
	t.Helper()
	callHost = func(fn string, args, _ any) error {
		if m, ok := args.(map[string]any); ok && fn == sdk.FnDBExec && m["sql"] == sqlCacheBump {
			return nil
		}
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
}

func TestOwnerRoutesRefuseEditors(t *testing.T) {
	var owner []string
	for _, key := range p1Routes {
		if isOwnerOnly(key) {
			owner = append(owner, key)
		}
	}
	if len(owner) != 5 {
		t.Fatalf("%d owner routes", len(owner))
	}
	hits := 0
	saved := map[string]route{}
	for _, key := range owner {
		if rt, ok := routeTable[key]; ok {
			saved[key] = rt
		}
		handle(key, true, func(sdk.HTTPRequest) sdk.HTTPResponse { hits++; return jsonReply(200, nil) })
	}
	defer func() {
		for _, key := range owner {
			delete(routeTable, key)
			if rt, ok := saved[key]; ok {
				routeTable[key] = rt
			}
		}
	}()
	noHostCalls(t)
	for _, key := range owner {
		method, path, _ := strings.Cut(key, " ")
		for _, role := range []string{"editor", "viewer", ""} {
			resp, err := serve(adminReq(method, path, role))
			if err != nil || resp.Status != http.StatusForbidden {
				t.Fatalf("%s as %q: %d, %v", key, role, resp.Status, err)
			}
		}
		if resp, _ := serve(adminReq(method, path, "owner")); resp.Status != 200 {
			t.Fatalf("%s as owner: %d", key, resp.Status)
		}
	}
	if hits != 5 {
		t.Fatalf("handler ran %d times", hits)
	}
}

func TestServeRefusals(t *testing.T) {
	noHostCalls(t)
	if resp, _ := serve(adminReq("GET", "/admin/status", "")); resp.Status != http.StatusForbidden {
		t.Fatalf("no user: %d", resp.Status)
	}
	if resp, _ := serve(adminReq("GET", "/admin/status", "viewer")); resp.Status != http.StatusForbidden {
		t.Fatalf("viewer: %d", resp.Status)
	}
	if resp, _ := serve(adminReq("GET", "/admin/nope", "owner")); resp.Status != http.StatusNotFound {
		t.Fatalf("unknown pattern: %d", resp.Status)
	}
}

func fakeStatusHost(t *testing.T) {
	t.Helper()
	callHost = func(fn string, _, out any) error {
		switch fn {
		case sdk.FnDBQuery:
			return json.Unmarshal([]byte(`{"rows":[["{\"pending\":3,\"errors\":1,\"running_jobs\":[{\"id\":7,\"kind\":\"generate\"}]}"]]}`), out)
		case sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{"timezone":"Europe/Paris"}`), out)
		}
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
}

func TestStatusReplyAndHead(t *testing.T) {
	fakeStatusHost(t)
	for _, method := range []string{"GET", "HEAD"} {
		resp, err := serve(adminReq(method, "/admin/status", "editor"))
		if err != nil || resp.Status != 200 {
			t.Fatalf("%s: %d, %v", method, resp.Status, err)
		}
		var got struct {
			Role        string           `json:"role"`
			Timezone    string           `json:"timezone"`
			Pending     int              `json:"pending"`
			Errors      int              `json:"errors"`
			RunningJobs []map[string]any `json:"running_jobs"`
		}
		if err := json.Unmarshal([]byte(resp.Body), &got); err != nil {
			t.Fatal(err)
		}
		if got.Role != "editor" || got.Timezone != "Europe/Paris" || got.Pending != 3 || got.Errors != 1 || len(got.RunningJobs) != 1 {
			t.Fatalf("status %+v", got)
		}
	}
}

func TestStatusDatabaseErrorIsUnavailable(t *testing.T) {
	callHost = func(fn string, _, _ any) error {
		if fn == sdk.FnDBQuery {
			return &sdk.HostError{Code: "db_error", Message: "secret detail"}
		}
		return nil
	}
	resp, _ := serve(adminReq("GET", "/admin/status", "owner"))
	if resp.Status != http.StatusServiceUnavailable || strings.Contains(resp.Body, "secret") {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
}

// TestEveryDeclaredRouteIsServed: the route table and plugin.json name the
// same 21 admin routes plus the public calendar route, and the table's owner
// flag is set exactly where the manifest declares no roles (the host default
// is the owner).
func TestEveryDeclaredRouteIsServed(t *testing.T) {
	m := loadManifest(t)
	admin := 0
	for _, r := range m.Routes {
		if !r.Public {
			admin++
		}
	}
	if admin != len(routeTable) || len(m.Routes)-admin != len(publicTable) {
		t.Fatalf("%d manifest admin and %d public routes, %d and %d served", admin, len(m.Routes)-admin, len(routeTable), len(publicTable))
	}
	for _, r := range m.Routes {
		key := r.Method + " " + r.Path
		if r.Public {
			if _, ok := publicTable[key]; !ok {
				t.Errorf("%s is declared public but not served", key)
			}
			continue
		}
		rt, ok := routeTable[key]
		switch {
		case !ok:
			t.Errorf("%s is declared but not served", key)
		case rt.owner != (len(r.Roles) == 0):
			t.Errorf("%s: owner flag %v, manifest roles %v", key, rt.owner, r.Roles)
		}
	}
}

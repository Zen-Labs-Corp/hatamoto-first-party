package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// TestManifestRoutesAreHandled: every route of the manifest has a handler and
// every handler a manifest route. A route nobody handles would answer 404; a
// handler nobody declares is dead code (core never forwards the request). Admin
// routes are handled by adminRoutes, public ones by publicRoutes, and no
// handler sits in both.
func TestManifestRoutesAreHandled(t *testing.T) {
	m := loadManifest(t)
	declared := map[string]bool{}
	for _, r := range m.Routes {
		key := r.Method + " " + r.Path
		declared[key] = true
		_, isAdmin := adminRoutes[key]
		_, isPublic := publicRoutes[key]
		switch {
		case r.Public && !isPublic:
			t.Errorf("public manifest route %s has no public handler", key)
		case !r.Public && !isAdmin:
			t.Errorf("admin manifest route %s has no admin handler", key)
		}
		if isAdmin && isPublic {
			t.Errorf("%s has both an admin and a public handler", key)
		}
		if !r.Public && strings.HasSuffix(r.Path, "/cancel") {
			t.Errorf("%s: cancelling a session is the pay lane's route", key)
		}
	}
	for key := range adminRoutes {
		if !declared[key] {
			t.Errorf("admin handler %s is not in the manifest", key)
		}
	}
	for key := range publicRoutes {
		if !declared[key] {
			t.Errorf("public handler %s is not in the manifest", key)
		}
	}
	if len(adminRoutes) != len(routeRoles) {
		t.Errorf("%d admin handlers, %d routes in routeRoles", len(adminRoutes), len(routeRoles))
	}
	if len(publicRoutes) != len(publicRouteRows) {
		t.Errorf("%d public handlers, %d routes in publicRouteRows", len(publicRoutes), len(publicRouteRows))
	}
}

// TestPublicPostsCheckOrigin: every public POST answers 403 to a form post
// from another origin, before it reads or writes anything of the customer.
func TestPublicPostsCheckOrigin(t *testing.T) {
	newFakeHost(t)
	withBookHost(t)
	posts := 0
	for key, h := range publicRoutes {
		if !strings.HasPrefix(key, "POST ") || key == "POST /stripe/webhook" {
			// the webhook is a server-to-server post authenticated by its
			// signature: Stripe sends no Origin
			continue
		}
		posts++
		r := publicReq(http.MethodPost, strings.TrimPrefix(key, "POST "), nil, url.Values{"session": {"1"}, "csrf": {"x"}, "ft": {"1.x"}}, nil)
		r.Headers["origin"] = "https://elsewhere.example.test"
		if res := h(r); res.Status != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", key, res.Status)
		}
	}
	if posts != 10 {
		t.Errorf("%d public POST routes checked, want 10", posts)
	}
}

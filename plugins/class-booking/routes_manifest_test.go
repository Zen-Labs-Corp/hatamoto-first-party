package main

import (
	"strings"
	"testing"
)

// TestManifestRoutesAreHandled: every route of the manifest has a handler and
// every handler a manifest route. A route nobody handles would answer 404; a
// handler nobody declares is dead code (core never forwards the request).
func TestManifestRoutesAreHandled(t *testing.T) {
	m := loadManifest(t)
	declared := map[string]bool{}
	for _, r := range m.Routes {
		key := r.Method + " " + r.Path
		declared[key] = true
		if _, ok := adminRoutes[key]; !ok {
			t.Errorf("manifest route %s has no handler", key)
		}
		if strings.HasSuffix(r.Path, "/cancel") {
			t.Errorf("%s: cancelling a session is the pay lane's route", key)
		}
	}
	for key := range adminRoutes {
		if !declared[key] {
			t.Errorf("handler %s is not in the manifest", key)
		}
	}
	if len(adminRoutes) != len(routeRoles) {
		t.Errorf("%d handlers, %d routes in routeRoles", len(adminRoutes), len(routeRoles))
	}
}

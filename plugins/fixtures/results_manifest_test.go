package main

import (
	"slices"
	"testing"
)

// p3Routes are the routes the results work adds; the P1 route list stays as it was.
var p3Routes = []string{"GET /r/{token}", "POST /r/{token}"}

func p3Route(key string) bool { return slices.Contains(p3Routes, key) }

func TestResultsManifestPublicRoutes(t *testing.T) {
	m := loadManifest(t)
	var public []string
	for _, r := range m.Routes {
		key := r.Method + " " + r.Path
		if r.Public && key != "GET /calendar/{file}" {
			public = append(public, key)
			if len(r.Roles) != 0 {
				t.Errorf("%s is public and carries roles %v", key, r.Roles)
			}
			if _, ok := publicTable[key]; !ok {
				t.Errorf("%s is declared public but not in publicTable", key)
			}
			if _, ok := routeTable[key]; ok {
				t.Errorf("%s is public and in routeTable", key)
			}
		}
	}
	if !slices.Equal(public, p3Routes) {
		t.Fatalf("public routes %v, want %v", public, p3Routes)
	}
}

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// insertHost answers a db.query with an id row, or with no rows when empty.
func insertHost(empty bool) *[]hostCall {
	return fakeHost(func(fn, _ string, out any) error {
		if fn == sdk.FnDBQuery {
			if empty {
				return json.Unmarshal([]byte(`{"rows":[]}`), out)
			}
			return json.Unmarshal([]byte(`{"rows":[[{"id":4}]]}`), out)
		}
		return nil
	})
}

func TestCompetitionDefaultsApplied(t *testing.T) {
	calls := insertHost(false)
	resp, _ := serve(jsonBodyReq("POST", "/admin/competitions", `{"season_id":2,"name":"League"}`))
	if resp.Status != 200 || resp.Body != `{"id":4}` {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	db := dbCalls(*calls)
	sql := db[0].args["sql"].(string)
	for _, want := range []string{"coalesce($3::int, 3)", "coalesce($4::int, 1)", "coalesce($5::int, 0)", "coalesce($6::int, 0)", "false", "'difference','scored','head_to_head','wins'"} {
		if !strings.Contains(sql, want) {
			t.Errorf("default %q missing from SQL", want)
		}
	}
	args := db[0].args["args"].([]any)
	if args[0] != float64(2) || args[1] != "League" {
		t.Fatalf("args %v", args)
	}
	for _, a := range args[2:] {
		if a != nil {
			t.Fatalf("absent value sent: %v", args)
		}
	}
}

func TestCompetitionTieBreakersParametrised(t *testing.T) {
	calls := insertHost(false)
	body := `{"season_id":2,"name":"Cup'; --","points":{"win":2},"bonus_enabled":true,"tie_breakers":["wins","scored"]}`
	if resp, _ := serve(jsonBodyReq("POST", "/admin/competitions", body)); resp.Status != 200 {
		t.Fatalf("%d", resp.Status)
	}
	db := dbCalls(*calls)
	if strings.Contains(db[0].args["sql"].(string), "Cup") {
		t.Fatal("name in SQL text")
	}
	args := db[0].args["args"].([]any)
	if args[1] != "Cup'; --" || args[2] != float64(2) || args[6] != true || args[7] != `["wins","scored"]` {
		t.Fatalf("args %v", args)
	}
}

func TestCompetitionValidation(t *testing.T) {
	for name, body := range map[string]string{
		"unknown tie-breaker": `{"season_id":1,"name":"A","tie_breakers":["goals"]}`,
		"duplicate":           `{"season_id":1,"name":"A","tie_breakers":["wins","wins"]}`,
		"empty list":          `{"season_id":1,"name":"A","tie_breakers":[]}`,
		"five":                `{"season_id":1,"name":"A","tie_breakers":["wins","scored","difference","head_to_head","wins"]}`,
		"points 100":          `{"season_id":1,"name":"A","points":{"win":100}}`,
		"points -100":         `{"season_id":1,"name":"A","points":{"loss":-100}}`,
		"no name":             `{"season_id":1,"name":""}`,
		"no season":           `{"name":"A"}`,
	} {
		noHostCalls(t)
		if resp, _ := serve(jsonBodyReq("POST", "/admin/competitions", body)); resp.Status != http.StatusBadRequest {
			t.Errorf("%s: %d", name, resp.Status)
		}
	}
}

func TestCompetitionSeasonDeletingIs404(t *testing.T) {
	insertHost(true)
	if resp, _ := serve(jsonBodyReq("POST", "/admin/competitions", `{"season_id":2,"name":"A"}`)); resp.Status != http.StatusNotFound {
		t.Fatalf("create: %d", resp.Status)
	}
	fakeHost(func(fn, _ string, out any) error {
		if fn == sdk.FnDBExec {
			return json.Unmarshal([]byte(`{"rows_affected":0}`), out)
		}
		return nil
	})
	if resp, _ := serve(jsonBodyReq("POST", "/admin/competitions", `{"id":3,"name":"A"}`)); resp.Status != http.StatusNotFound {
		t.Fatalf("update: %d", resp.Status)
	}
}

func TestCompetitionList(t *testing.T) {
	noHostCalls(t)
	if resp, _ := serve(adminReq("GET", "/admin/competitions", "editor")); resp.Status != http.StatusBadRequest {
		t.Fatalf("no season: %d", resp.Status)
	}
	calls := fakeHost(func(fn, _ string, out any) error {
		return json.Unmarshal([]byte(`{"rows":[[{"competitions":[]}]]}`), out)
	})
	r := adminReq("GET", "/admin/competitions", "editor")
	r.Query = map[string][]string{"season": {"5"}}
	if resp, _ := serve(r); resp.Status != 200 || resp.Body != `{"competitions":[]}` {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	if a := dbCalls(*calls)[0].args["args"].([]any); a[0] != float64(5) {
		t.Fatalf("args %v", a)
	}
}

func TestDivisionValidationAndArgs(t *testing.T) {
	for name, body := range map[string]string{
		"empty name": `{"competition_id":1,"name":" "}`,
		"sort 1000":  `{"competition_id":1,"name":"A","sort":1000}`,
		"sort -1":    `{"competition_id":1,"name":"A","sort":-1}`,
	} {
		noHostCalls(t)
		if resp, _ := serve(jsonBodyReq("POST", "/admin/divisions", body)); resp.Status != http.StatusBadRequest {
			t.Errorf("%s: %d", name, resp.Status)
		}
	}
	calls := insertHost(false)
	if resp, _ := serve(jsonBodyReq("POST", "/admin/divisions", `{"competition_id":3,"name":"North'; --","sort":2}`)); resp.Status != 200 {
		t.Fatalf("%d", resp.Status)
	}
	db := dbCalls(*calls)
	if strings.Contains(db[0].args["sql"].(string), "North") {
		t.Fatal("name in SQL text")
	}
	if a := db[0].args["args"].([]any); a[0] != float64(3) || a[1] != "North'; --" || a[2] != float64(2) {
		t.Fatalf("args %v", a)
	}
	insertHost(true)
	if resp, _ := serve(jsonBodyReq("POST", "/admin/divisions", `{"competition_id":3,"name":"A"}`)); resp.Status != http.StatusNotFound {
		t.Fatalf("missing parent: %d", resp.Status)
	}
}

func TestDivisionList(t *testing.T) {
	noHostCalls(t)
	if resp, _ := serve(adminReq("GET", "/admin/divisions", "editor")); resp.Status != http.StatusBadRequest {
		t.Fatalf("no competition: %d", resp.Status)
	}
	fakeHost(func(fn, _ string, out any) error {
		return json.Unmarshal([]byte(`{"rows":[[{"divisions":[]}]]}`), out)
	})
	r := adminReq("GET", "/admin/divisions", "owner")
	r.Query = map[string][]string{"competition": {"2"}}
	if resp, _ := serve(r); resp.Status != 200 || resp.Body != `{"divisions":[]}` {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
}

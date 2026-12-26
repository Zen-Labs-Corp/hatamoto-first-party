package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var deleteRoutes = []string{
	"POST /admin/matches/{id}/delete", "POST /admin/seasons/{id}/delete", "POST /admin/competitions/{id}/delete",
	"POST /admin/divisions/{id}/delete", "POST /admin/sides/{id}/delete",
}

func TestDeleteRoutesRefuseEditors(t *testing.T) {
	noHostCalls(t)
	for _, key := range deleteRoutes {
		method, path, _ := strings.Cut(key, " ")
		if _, ok := routeTable[key]; !ok || !routeTable[key].owner {
			t.Fatalf("%s is not an owner route", key)
		}
		for _, role := range []string{"editor", "viewer", ""} {
			if resp, _ := serve(adminReq(method, path, role)); resp.Status != http.StatusForbidden {
				t.Fatalf("%s as %q: %d", key, role, resp.Status)
			}
		}
	}
}

// deleteHost answers the delete statements; unwrittenRows is what the direct
// delete of a never-written match removes.
func deleteHost(unwrittenRows int, claim string) *[]hostCall {
	return fakeHost(func(fn, sql string, out any) error {
		switch {
		case fn == sdk.FnDBExec && strings.HasPrefix(sql, "DELETE FROM fx_matches WHERE id = $1 AND entity_id IS NULL"):
			return json.Unmarshal([]byte(`{"rows_affected":`+string(rune('0'+unwrittenRows))+`}`), out)
		case fn == sdk.FnDBExec && strings.HasPrefix(sql, "UPDATE fx_matches SET sync = 'delete'"):
			return json.Unmarshal([]byte(`{"rows_affected":1}`), out)
		case strings.HasPrefix(sql, "WITH c AS"):
			return queryCells(claim)(fn, sql, out)
		case strings.HasPrefix(sql, "WITH s AS"):
			return queryCells(`{"job_id":12}`)(fn, sql, out)
		case strings.HasPrefix(sql, "WITH x AS"):
			return queryCells(`{"found":true,"used":true}`)(fn, sql, out)
		case strings.Contains(sql, "count(*)"):
			return queryCells(`0`)(fn, sql, out)
		}
		return nil
	})
}

func ownerPost(key string) sdk.HTTPRequest {
	return adminReq("POST", strings.TrimPrefix(key, "POST "), "owner")
}

func TestDeleteNeverWrittenMatchMakesNoEntityCall(t *testing.T) {
	calls := deleteHost(1, `[]`)
	resp, _ := serve(ownerPost(deleteRoutes[0]))
	if resp.Status != 200 {
		t.Fatalf("status %d %s", resp.Status, resp.Body)
	}
	for _, c := range *calls {
		if strings.HasPrefix(c.fn, "entities.") {
			t.Fatalf("entity call %s", c.fn)
		}
	}
}

func TestDeleteWrittenMatchDeletesEntryThenRow(t *testing.T) {
	calls := deleteHost(0, `[{"id":1,"op":"delete","entity_id":"e5","slug":"s","version":1}]`)
	resp, _ := serve(ownerPost(deleteRoutes[0]))
	if resp.Status != 200 {
		t.Fatalf("status %d %s", resp.Status, resp.Body)
	}
	entity, row := -1, -1
	for i, c := range *calls {
		sql, _ := c.args["sql"].(string)
		switch {
		case c.fn == sdk.FnEntitiesDelete && c.args["id"] == "e5":
			entity = i
		case strings.HasPrefix(sql, "DELETE FROM fx_matches WHERE id = $1 AND sync = 'delete'"):
			row = i
		}
	}
	if entity < 0 || row < entity {
		t.Fatalf("entity delete at %d, row delete at %d", entity, row)
	}
}

func TestDeleteSeasonMarksAndCreatesJob(t *testing.T) {
	calls := deleteHost(0, `[]`)
	resp, _ := serve(ownerPost(deleteRoutes[1]))
	if resp.Status != 200 || !strings.Contains(resp.Body, `"job_id":12`) {
		t.Fatalf("resp %d %s", resp.Status, resp.Body)
	}
	var marked, dropped bool
	for _, c := range *calls {
		sql, _ := c.args["sql"].(string)
		if strings.HasPrefix(sql, "WITH s AS") {
			marked = strings.Contains(sql, "SET deleting = true") && strings.Contains(sql, "'delete_season'")
			if a := c.args["args"].([]any); a[1] != "u1" {
				t.Fatalf("created_by %v", a[1])
			}
		}
		dropped = dropped || strings.HasPrefix(sql, "DELETE FROM fx_matches WHERE season_id = $1")
		if strings.HasPrefix(sql, "DELETE FROM fx_seasons") {
			t.Fatal("the season row must stay until its entries are gone")
		}
	}
	if !marked || !dropped {
		t.Fatalf("marked %v dropped %v", marked, dropped)
	}
}

func TestDeleteWithFixturesIs409(t *testing.T) {
	for _, key := range deleteRoutes[2:] {
		deleteHost(0, `[]`)
		resp, _ := serve(ownerPost(key))
		if resp.Status != http.StatusConflict || !strings.Contains(resp.Body, "fixtures first") {
			t.Fatalf("%s: %d %s", key, resp.Status, resp.Body)
		}
	}
}

func TestDeleteUnknownIsNotFound(t *testing.T) {
	fakeHost(func(fn, sql string, out any) error {
		return queryCells(`{"found":false,"used":false}`)(fn, sql, out)
	})
	if resp, _ := serve(ownerPost(deleteRoutes[4])); resp.Status != http.StatusNotFound {
		t.Fatalf("status %d", resp.Status)
	}
}

func TestDeleteStatementsRespectClaimsAndMarkEveryRow(t *testing.T) {
	for _, q := range []string{sqlMatchDropUnwritten, sqlSeasonDropUnwritten} {
		if !strings.Contains(q, "claimed_until IS NULL OR claimed_until < now()") {
			t.Fatalf("drop ignores claims: %s", q)
		}
	}
	if strings.Contains(sqlSeasonMarkDelete, "create_tried_at IS NOT NULL") {
		t.Fatal("season delete must mark unwritten rows too")
	}
}

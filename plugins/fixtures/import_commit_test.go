package main

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const importLookupReply = `{"found":true,` +
	`"sides":[{"id":1,"name":"Red"},{"id":2,"name":"Blue"},{"id":3,"name":"Green"}],` +
	`"competitions":[{"id":20,"name":"League"}],` +
	`"divisions":[{"id":10,"name":"First","competition_id":20}]}`

// importHost scripts the host for the import routes.
func importHost() *[]hostCall {
	return fakeHost(func(fn, sql string, out any) error {
		cell := func(v string) error { return queryCells(v)(fn, sql, out) }
		switch {
		case fn == sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{"timezone":"Europe/Paris"}`), out)
		case fn == sdk.FnEntitiesList:
			return json.Unmarshal([]byte(`{"items":[{"id":"v1","slug":"north-ground","name":"North Ground"},{"id":"t1","slug":"red-team","name":"Red Team"}],"next_cursor":null}`), out)
		case strings.HasPrefix(sql, "SELECT jsonb_build_object('found'"):
			return cell(importLookupReply)
		case strings.HasPrefix(sql, "WITH ins AS (INSERT INTO fx_sides"):
			return cell(`{"created":2}`)
		case strings.HasPrefix(sql, "WITH x AS (SELECT DISTINCT ON"):
			return cell(`{"job_id":8,"total":3,"created":3}`)
		case strings.HasPrefix(sql, "WITH c AS"):
			return cell(`[]`)
		}
		return nil
	})
}

func importReq(kind, csv string) sdk.HTTPRequest {
	body, _ := json.Marshal(map[string]any{"kind": kind, "season_id": 1, "competition_id": 20, "csv": csv})
	return jsonBodyReq("POST", "/admin/import/commit", string(body))
}

const fixturesFile = "date,time,home,away,round,venue\n" +
	"2026-08-15,14:00,Red,Blue,1,north-ground\n" +
	"2026-08-15,14:00,Green,Red,1,\n" +
	"2026-08-22,14:00,Blue,Green,2,Town Park\n" +
	"2026-08-22,14:00,Nobody,Red,2,\n" +
	"2026-08-29,25:00,Red,Blue,3,\n"

func TestImportCommitWritesOnlyValidFixtures(t *testing.T) {
	calls := importHost()
	resp, _ := serve(importReq("fixtures", fixturesFile))
	if resp.Status != 200 {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	var got struct {
		JobID   int64      `json:"job_id"`
		Created int        `json:"created"`
		Errors  []errorRow `json:"errors"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &got); err != nil {
		t.Fatal(err)
	}
	if got.JobID != 8 || got.Created != 3 || len(got.Errors) != 2 || got.Errors[0].Line != 5 || got.Errors[1].Line != 6 {
		t.Fatalf("reply %+v", got)
	}
	inserts := 0
	for _, c := range *calls {
		sql, _ := c.args["sql"].(string)
		if !strings.HasPrefix(sql, "WITH x AS (SELECT DISTINCT ON") {
			continue
		}
		inserts++
		args := c.args["args"].([]any)
		var records []map[string]any
		if err := json.Unmarshal([]byte(args[1].(string)), &records); err != nil {
			t.Fatal(err)
		}
		if len(records) != 3 || args[2] != "u1" {
			t.Fatalf("%d records, user %v", len(records), args[2])
		}
		if records[0]["venue_id"] != "v1" || records[0]["competition_id"].(float64) != 20 ||
			records[0]["kickoff"] != "2026-08-15T12:00:00Z" || records[0]["slug"] != "red-v-blue-2026-08-15" {
			t.Fatalf("first record %v", records[0])
		}
		if records[2]["venue_id"] != nil || records[2]["venue_text"] != "Town Park" {
			t.Fatalf("text venue %v", records[2])
		}
	}
	if inserts != 1 {
		t.Fatalf("%d insert statements", inserts)
	}
}

func TestImportCommitSides(t *testing.T) {
	calls := importHost()
	resp, _ := serve(importReq("sides", "name,division,team\nSilver,First,red-team\nRed,,\nCopper,,\nBad,Nowhere,\n"))
	if resp.Status != 200 {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	var got struct {
		Created int        `json:"created"`
		Skipped int        `json:"skipped"`
		Errors  []errorRow `json:"errors"`
	}
	_ = json.Unmarshal([]byte(resp.Body), &got)
	if got.Created != 2 || got.Skipped != 1 || len(got.Errors) != 1 {
		t.Fatalf("reply %+v", got)
	}
	for _, c := range *calls {
		if sql, _ := c.args["sql"].(string); strings.HasPrefix(sql, "WITH ins AS (INSERT INTO fx_sides") {
			var records []map[string]any
			_ = json.Unmarshal([]byte(c.args["args"].([]any)[1].(string)), &records)
			// "Red" exists already and is left out of the statement.
			if len(records) != 2 || records[0]["team_id"] != "t1" || records[0]["division_id"].(float64) != 10 {
				t.Fatalf("records %v", records)
			}
		}
	}
}

func TestImportDryRunWritesNothing(t *testing.T) {
	calls := importHost()
	req := importReq("fixtures", fixturesFile)
	req.Pattern = "/admin/import/dry-run"
	resp, _ := serve(req)
	if resp.Status != 200 {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	var got struct {
		Rows, Valid int
		Errors      []errorRow
	}
	_ = json.Unmarshal([]byte(resp.Body), &got)
	if got.Rows != 5 || got.Valid != 3 || len(got.Errors) != 2 {
		t.Fatalf("reply %+v", got)
	}
	for _, c := range *calls {
		sql, _ := c.args["sql"].(string)
		if (c.fn == sdk.FnDBExec && sql != sqlCacheBump) || strings.HasPrefix(sql, "WITH") ||
			c.fn == sdk.FnEntitiesCreate || c.fn == sdk.FnEntitiesUpdate || c.fn == sdk.FnEntitiesDelete {
			t.Fatalf("dry run called %s %s", c.fn, sql)
		}
	}
}

func TestImportRefusals(t *testing.T) {
	noHostCalls(t)
	big := importReq("sides", "name\n"+strings.Repeat("x", maxImportBody))
	if resp, _ := serve(big); resp.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("large body: %d", resp.Status)
	}
	csv := importReq("sides", "name\nA\n")
	csv.Headers["content-type"] = "text/csv"
	if resp, _ := serve(csv); resp.Status != http.StatusUnsupportedMediaType {
		t.Fatalf("text/csv: %d", resp.Status)
	}
	for name, body := range map[string]string{
		"unknown kind": `{"kind":"teams","season_id":1,"csv":"name\nA"}`,
		"no season":    `{"kind":"sides","csv":"name\nA"}`,
		"empty file":   `{"kind":"sides","season_id":1,"csv":"  "}`,
		"unknown key":  `{"kind":"sides","season_id":1,"csv":"name\nA","stage":1}`,
	} {
		if resp, _ := serve(jsonBodyReq("POST", "/admin/import/commit", body)); resp.Status != http.StatusBadRequest {
			t.Errorf("%s: %d", name, resp.Status)
		}
	}
}

func TestImportHeaderErrorIsBadRequest(t *testing.T) {
	importHost()
	resp, _ := serve(importReq("sides", "name,colour\nA,red\n"))
	if resp.Status != http.StatusBadRequest || !strings.Contains(resp.Body, "Unknown column: colour.") {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
}

// Committing the same file twice must not write its fixtures twice: the
// statement skips rows already in the season and repeats inside the file.
func TestImportCommitSkipsKnownFixtures(t *testing.T) {
	for _, want := range []string{"SELECT DISTINCT ON (r.competition_id, r.home, r.away, r.kickoff)", "WHERE NOT EXISTS (SELECT 1 FROM fx_matches m WHERE m.season_id"} {
		if !strings.Contains(sqlImportFixtures, want) {
			t.Fatalf("import statement lacks %q", want)
		}
	}
	calls := fakeHost(func(fn, sql string, out any) error {
		switch {
		case fn == sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{"timezone":"Europe/Paris"}`), out)
		case fn == sdk.FnEntitiesList:
			return json.Unmarshal([]byte(`{"items":[],"next_cursor":null}`), out)
		case strings.HasPrefix(sql, "SELECT jsonb_build_object('found'"):
			return queryCells(importLookupReply)(fn, sql, out)
		case strings.HasPrefix(sql, "WITH x AS (SELECT DISTINCT ON"):
			return queryCells(`{"job_id":null,"created":0}`)(fn, sql, out)
		}
		return nil
	})
	resp, _ := serve(importReq("fixtures", fixturesFile))
	if resp.Status != 200 || !strings.Contains(resp.Body, `"created":0`) || !strings.Contains(resp.Body, `"skipped":3`) ||
		!strings.Contains(resp.Body, `"job_id":null`) {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	for _, c := range *calls {
		if strings.HasPrefix(c.fn, "entities.") && c.fn != sdk.FnEntitiesList {
			t.Fatalf("entity write %s for a repeat commit", c.fn)
		}
	}
}

func TestMigrationKeepsFixturesUnique(t *testing.T) {
	b, err := os.ReadFile("migrations/001_core.sql")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "CREATE UNIQUE INDEX fx_matches_fixture ON fx_matches (season_id, competition_id, home_side_id, away_side_id, kickoff)") {
		t.Fatal("fx_matches needs its unique fixture index")
	}
}

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func sidesJSON(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = fmt.Sprintf(`{"id":%d,"name":"Side %02d","venue_id":"","venue_slug":"","venue_name":""}`, i+1, i+1)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// generateHost scripts the host for the generate and job routes: a division
// of n sides, a claim that honours its limit over `pending` rows, and a job.
func generateHost(n int, hasMatches bool, pending int, claimed *int) *[]hostCall {
	return fakeHost(func(fn, sql string, out any) error {
		cell := func(v string) error { return queryCells(v)(fn, sql, out) }
		switch {
		case fn == sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{"timezone":"Europe/Paris"}`), out)
		case fn == sdk.FnDBExec && (strings.HasPrefix(sql, "UPDATE fx_matches SET create_tried_at") ||
			strings.HasPrefix(sql, "UPDATE fx_matches SET entity_id")):
			return json.Unmarshal([]byte(`{"rows_affected":1}`), out)
		case fn == sdk.FnEntitiesCreate:
			return json.Unmarshal([]byte(`{"id":"e1","slug":"s"}`), out)
		case strings.HasPrefix(sql, "SELECT jsonb_build_object('found'"):
			return cell(fmt.Sprintf(`{"found":true,"has_matches":%v,"sides":%s}`, hasMatches, sidesJSON(n)))
		case strings.HasPrefix(sql, "WITH x AS (SELECT r.* FROM jsonb_to_recordset"):
			if hasMatches {
				return cell(`{"job_id":null,"matches":0}`)
			}
			return cell(`{"job_id":5,"total":132,"matches":132}`)
		case strings.HasPrefix(sql, "WITH c AS"):
			take := min(pending, 15)
			rows := make([]string, take)
			for i := range rows {
				rows[i] = fmt.Sprintf(`{"id":%d,"op":"create","slug":"s%d","version":1,"kickoff":"2026-12-13T14:00:00Z","home_name":"H","away_name":"A","state":"scheduled"}`, i+1, i+1)
			}
			if claimed != nil {
				*claimed = take
			}
			return cell("[" + strings.Join(rows, ",") + "]")
		case strings.HasPrefix(sql, "SELECT jsonb_build_object('id', j.id"):
			return cell(`{"id":5,"kind":"generate","status":"running","total":132,"done":15,"failed":0,"pending":117}`)
		}
		return nil
	})
}

const generateBodyOK = `{"season_id":1,"competition_id":2,"division_id":3,"format":"double","first_date":"2026-08-15","time":"14:00"}`

func countCalls(calls []hostCall, fn string) int {
	n := 0
	for _, c := range calls {
		if c.fn == fn {
			n++
		}
	}
	return n
}

func TestGeneratePreviewWritesNothing(t *testing.T) {
	calls := generateHost(12, false, 0, nil)
	resp, err := serve(jsonBodyReq("POST", "/admin/generate/preview", generateBodyOK))
	if err != nil || resp.Status != 200 {
		t.Fatalf("%d %s %v", resp.Status, resp.Body, err)
	}
	var got struct {
		Sides   int `json:"sides"`
		Matches int `json:"matches"`
		Rounds  []struct {
			Round   int    `json:"round"`
			Date    string `json:"date"`
			Bye     string `json:"bye"`
			Matches []struct {
				Kickoff string `json:"kickoff"`
				Home    string `json:"home"`
			} `json:"matches"`
		} `json:"rounds"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &got); err != nil {
		t.Fatal(err)
	}
	if got.Sides != 12 || got.Matches != 132 || len(got.Rounds) != 22 || got.Rounds[0].Matches[0].Kickoff != "2026-08-15T14:00:00+02:00" {
		t.Fatalf("preview %d sides, %d matches, %d rounds", got.Sides, got.Matches, len(got.Rounds))
	}
	for _, c := range *calls {
		if (c.fn == sdk.FnDBExec && c.args["sql"] != sqlCacheBump) || c.fn == sdk.FnEntitiesCreate || c.fn == sdk.FnEntitiesGet ||
			strings.HasPrefix(fmt.Sprint(c.args["sql"]), "WITH") {
			t.Fatalf("preview called %s %v", c.fn, c.args["sql"])
		}
	}
}

func TestGenerateSendsOneStatementWithEveryMatch(t *testing.T) {
	var claimed int
	calls := generateHost(12, false, 132, &claimed)
	resp, _ := serve(jsonBodyReq("POST", "/admin/generate", generateBodyOK))
	if resp.Status != 200 || !strings.Contains(resp.Body, `"job_id":5`) || !strings.Contains(resp.Body, `"matches":132`) {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	inserts := 0
	for _, c := range *calls {
		sql, _ := c.args["sql"].(string)
		if !strings.HasPrefix(sql, "WITH x AS (SELECT r.* FROM jsonb_to_recordset") {
			continue
		}
		inserts++
		args := c.args["args"].([]any)
		var records []map[string]any
		if err := json.Unmarshal([]byte(args[3].(string)), &records); err != nil {
			t.Fatal(err)
		}
		if len(records) != 132 || len(args) != 5 || args[4] != "u1" {
			t.Fatalf("%d records, args %v", len(records), args)
		}
		if records[0]["kickoff"] != "2026-08-15T12:00:00Z" || records[0]["venue_id"] != nil || records[0]["slug"] == "" {
			t.Fatalf("record %v", records[0])
		}
	}
	if inserts != 1 {
		t.Fatalf("%d insert statements", inserts)
	}
	if n := countCalls(*calls, sdk.FnEntitiesCreate); n != 15 || claimed != 15 {
		t.Fatalf("%d entry writes inline, claimed %d; the limit is 15", n, claimed)
	}
}

func TestGenerateRefusesADivisionWithFixtures(t *testing.T) {
	calls := generateHost(12, true, 0, nil)
	resp, _ := serve(jsonBodyReq("POST", "/admin/generate", generateBodyOK))
	if resp.Status != http.StatusConflict || !strings.Contains(resp.Body, "This division already has fixtures.") {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	for _, c := range *calls {
		if strings.HasPrefix(fmt.Sprint(c.args["sql"]), "WITH x AS") || c.fn == sdk.FnEntitiesCreate {
			t.Fatalf("wrote after a refusal: %s", c.fn)
		}
	}
}

func TestGenerateValidation(t *testing.T) {
	for name, body := range map[string]string{
		"no division": `{"season_id":1,"competition_id":2,"format":"double","first_date":"2026-08-15","time":"14:00"}`,
		"bad format":  strings.Replace(generateBodyOK, `"double"`, `"triple"`, 1),
		"bad time":    strings.Replace(generateBodyOK, `14:00`, `25:00`, 1),
		"bad date":    strings.Replace(generateBodyOK, `2026-08-15`, `15/08/2026`, 1),
		"every 90":    strings.TrimSuffix(generateBodyOK, "}") + `,"every_days":90}`,
		"unknown key": strings.TrimSuffix(generateBodyOK, "}") + `,"sides":3}`,
	} {
		generateHost(12, false, 0, nil)
		if resp, _ := serve(jsonBodyReq("POST", "/admin/generate", body)); resp.Status != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, resp.Status, resp.Body)
		}
	}
	generateHost(1, false, 0, nil)
	if resp, _ := serve(jsonBodyReq("POST", "/admin/generate", generateBodyOK)); resp.Status != http.StatusBadRequest {
		t.Errorf("one side: %d", resp.Status)
	}
}

func TestJobPollWritesAtMostFifteenAndReportsProgress(t *testing.T) {
	var claimed int
	calls := generateHost(12, false, 117, &claimed)
	req := adminReq("GET", "/admin/jobs/{id}", "editor")
	req.PathValues = map[string]string{"id": "5"}
	resp, _ := serve(req)
	if resp.Status != 200 {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	var got map[string]any
	_ = json.Unmarshal([]byte(resp.Body), &got)
	if got["done"] != 15.0 || got["pending"] != 117.0 || got["total"] != 132.0 || got["failed"] != 0.0 || got["limited"] != false {
		t.Fatalf("job %v", got)
	}
	if n := countCalls(*calls, sdk.FnEntitiesCreate); n != 15 {
		t.Fatalf("%d entry writes", n)
	}
}

func TestJobPollUnknownIDIsNotFound(t *testing.T) {
	fakeHost(func(fn, sql string, out any) error {
		switch {
		case strings.HasPrefix(sql, "WITH c AS"):
			return queryCells(`[]`)(fn, sql, out)
		case strings.HasPrefix(sql, "SELECT jsonb_build_object('id', j.id"):
			return queryCells()(fn, sql, out)
		}
		return nil
	})
	req := adminReq("GET", "/admin/jobs/{id}", "owner")
	req.PathValues = map[string]string{"id": "99"}
	if resp, _ := serve(req); resp.Status != http.StatusNotFound {
		t.Fatalf("%d", resp.Status)
	}
	req.PathValues = map[string]string{"id": "x"}
	noHostCalls(t)
	if resp, _ := serve(req); resp.Status != http.StatusNotFound {
		t.Fatalf("bad id: %d", resp.Status)
	}
}

func TestGenerateRoutesAllowEditors(t *testing.T) {
	for _, key := range []string{"POST /admin/generate/preview", "POST /admin/generate", "GET /admin/jobs/{id}"} {
		rt, ok := routeTable[key]
		if !ok || rt.owner {
			t.Errorf("%s: registered %v, owner-only %v", key, ok, rt.owner)
		}
	}
}

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// resultsHost scripts the host for the results routes: affected is the row
// count every write reports, info the answer to the resend lookup.
func resultsHost(affected int, info string) *[]hostCall {
	return fakeHost(func(fn, sql string, out any) error {
		switch {
		case fn == sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{"timezone":"UTC"}`), out)
		case fn == sdk.FnDBExec:
			return json.Unmarshal([]byte(`{"rows_affected":`+string(rune('0'+affected))+`}`), out)
		case strings.HasPrefix(sql, "SELECT jsonb_build_object('has_result'"):
			return queryCells(info)(fn, sql, out)
		case strings.HasPrefix(sql, "SELECT jsonb_build_object('count'"):
			return queryCells(`{"count":1,"rows":[{"id":4,"home":"Home FC","away":"Away Town","home_email":true,"away_email":false}]}`)(fn, sql, out)
		case strings.HasPrefix(sql, "SELECT jsonb_build_object('sync'"):
			return queryCells(`{"sync":"update","pending":1}`)(fn, sql, out)
		}
		return nil
	})
}

func execSQL(calls []hostCall) []string {
	var out []string
	for _, c := range dbCalls(calls) {
		if c.fn == sdk.FnDBExec {
			out = append(out, c.args["sql"].(string))
		}
	}
	return out
}

func TestResultsList(t *testing.T) {
	calls := resultsHost(1, "")
	resp, _ := serve(adminReq("GET", "/admin/results", "editor"))
	if resp.Status != http.StatusOK || strings.Contains(resp.Body, "@") || !strings.Contains(resp.Body, `"count":1`) {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	for _, c := range dbCalls(*calls) {
		sql, _ := c.args["sql"].(string)
		if sql == "" {
			continue
		}
		assertGuard(t, sql)
		if strings.Contains(sql, "'manager_email'") {
			t.Error("the list selects the manager email")
		}
	}
}

func TestSaveResultValidation(t *testing.T) {
	long := strings.Repeat("x", 201)
	for name, body := range map[string]string{
		"no state":        `{}`,
		"bad state":       `{"state":"deleted"}`,
		"unknown key":     `{"state":"played","home_score":1,"away_score":0,"x":1}`,
		"no score":        `{"state":"played"}`,
		"one score":       `{"state":"played","home_score":1}`,
		"score too high":  `{"state":"played","home_score":1000,"away_score":0}`,
		"text no outcome": `{"state":"played","score_text":"3-1 aet"}`,
		"bonus too high":  `{"state":"played","home_score":1,"away_score":0,"home_bonus":100}`,
		"bad forfeit":     `{"state":"played","forfeit":"both"}`,
		"report too long": `{"state":"played","home_score":1,"away_score":0,"report_line":"` + strings.Repeat("y", 121) + `"}`,
		"postponed bare":  `{"state":"postponed"}`,
		"reason too long": `{"state":"cancelled","reason":"` + long + `"}`,
		"bad kickoff":     `{"state":"postponed","reason":"rain","kickoff":"tomorrow"}`,
		"scheduled bare":  `{"state":"scheduled"}`,
	} {
		noHostCalls(t)
		resp := saveResult(jsonBodyReq("POST", "/admin/matches/{id}/result", body))
		if resp.Status != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, resp.Status, resp.Body)
		}
	}
}

func TestSaveResultOfficeWritesHistoryAndBumps(t *testing.T) {
	calls := resultsHost(1, "")
	resp := saveResult(jsonBodyReq("POST", "/admin/matches/{id}/result", `{"state":"played","home_score":2,"away_score":1}`))
	if resp.Status != http.StatusOK || !strings.Contains(resp.Body, `"sync":"update"`) {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	sql := execSQL(*calls)
	if len(sql) == 0 {
		t.Fatal("no write")
	}
	for _, want := range []string{"INSERT INTO fx_results", "'office'", "UPDATE fx_matches SET result_id", "version = version + 1"} {
		if !strings.Contains(sql[0], want) {
			t.Errorf("office statement lacks %q", want)
		}
	}
	assertGuard(t, sql[0])
}

func TestSaveResultNotFound(t *testing.T) {
	resultsHost(0, "")
	resp := saveResult(jsonBodyReq("POST", "/admin/matches/{id}/result", `{"state":"played","home_score":2,"away_score":1}`))
	if resp.Status != http.StatusNotFound {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
}

func TestSaveResultStates(t *testing.T) {
	calls := resultsHost(1, "")
	resp := saveResult(jsonBodyReq("POST", "/admin/matches/{id}/result", `{"state":"postponed","reason":"waterlogged"}`))
	if resp.Status != http.StatusOK {
		t.Fatalf("postponed: %d %s", resp.Status, resp.Body)
	}
	resp = saveResult(jsonBodyReq("POST", "/admin/matches/{id}/result", `{"state":"scheduled","kickoff":"2026-12-20T14:00:00Z"}`))
	if resp.Status != http.StatusOK {
		t.Fatalf("scheduled: %d %s", resp.Status, resp.Body)
	}
	sql := execSQL(*calls)
	if len(sql) != 2 || !strings.HasPrefix(sql[0], "UPDATE fx_matches SET state") || !strings.Contains(sql[0], "result_id = NULL") {
		t.Fatalf("state statements %v", sql)
	}
}

func TestResendQueuesOrRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		info   string
		status int
	}{
		"has result": {`{"has_result":true,"emails":2}`, http.StatusConflict},
		"no email":   {`{"has_result":false,"emails":0}`, http.StatusBadRequest},
		"ok":         {`{"has_result":false,"emails":1}`, http.StatusOK},
	} {
		calls := resultsHost(1, c.info)
		resp := resendLink(adminReq("POST", "/admin/matches/{id}/resend", "editor"))
		if resp.Status != c.status {
			t.Errorf("%s: %d %s", name, resp.Status, resp.Body)
		}
		sql := execSQL(*calls)
		if (c.status == http.StatusOK) != (len(sql) == 1) {
			t.Errorf("%s: %d writes", name, len(sql))
		}
		if len(sql) == 1 {
			assertGuard(t, sql[0])
			if !strings.Contains(sql[0], "'resend'") || !strings.Contains(sql[0], "ON CONFLICT (match_id, side_id, kind) DO UPDATE") ||
				!strings.Contains(resp.Body, `"queued":1`) {
				t.Errorf("resend statement %s -> %s", sql[0], resp.Body)
			}
		}
	}
}

func TestResultsAdminRoutesRoles(t *testing.T) {
	noHostCalls(t)
	for _, key := range p3AdminRoutes {
		method, path, _ := strings.Cut(key, " ")
		for _, role := range []string{"", "member", "viewer"} {
			resp, err := serve(adminReq(method, path, role))
			if err != nil || resp.Status != http.StatusForbidden {
				t.Errorf("%s as %q: %d %v", key, role, resp.Status, err)
			}
		}
	}
}

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const matchCheckOK = `{"season":true,"home":"Home","away":"Away","competition":true,"division":true}`

// matchesHost scripts the host for the matches routes. claimRows is the
// number of pending rows the claim returns; createErr fails entities.create.
func matchesHost(tz string, claimRows int, createErr error) *[]hostCall {
	return matchesHostWith(tz, claimRows, createErr, false, nil)
}

// matchesHostWith also scripts the slot pre-check (taken) and an error for
// the INSERT or UPDATE (writeErr).
func matchesHostWith(tz string, claimRows int, createErr error, taken bool, writeErr error) *[]hostCall {
	return fakeHost(func(fn, sql string, out any) error {
		cell := func(v string) error {
			return queryCells(v)(fn, sql, out)
		}
		switch {
		case fn == sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{"timezone":"`+tz+`"}`), out)
		case fn == sdk.FnDBExec && (strings.HasPrefix(sql, "UPDATE fx_matches SET create_tried_at") ||
			strings.HasPrefix(sql, "UPDATE fx_matches SET entity_id")):
			return json.Unmarshal([]byte(`{"rows_affected":1}`), out)
		case fn == sdk.FnEntitiesCreate:
			if createErr != nil {
				return createErr
			}
			return json.Unmarshal([]byte(`{"id":"e1","slug":"s"}`), out)
		case strings.HasPrefix(sql, "SELECT jsonb_build_object('taken'"):
			return cell(fmt.Sprintf(`{"taken":%v}`, taken))
		case writeErr != nil && (strings.HasPrefix(sql, "INSERT INTO fx_matches") || strings.HasPrefix(sql, "UPDATE fx_matches SET competition_id")):
			return writeErr
		case fn == sdk.FnDBExec && strings.HasPrefix(sql, "UPDATE fx_matches SET competition_id"):
			return json.Unmarshal([]byte(`{"rows_affected":1}`), out)
		case strings.HasPrefix(sql, "SELECT jsonb_build_object('season'"):
			return cell(matchCheckOK)
		case strings.HasPrefix(sql, "INSERT INTO fx_matches"):
			return cell(`{"id":9}`)
		case strings.HasPrefix(sql, "WITH c AS"):
			rows := []string{}
			for i := 1; i <= claimRows; i++ {
				rows = append(rows, fmt.Sprintf(`{"id":%d,"op":"create","slug":"s%d","version":1,"kickoff":"2026-12-13T14:00:00Z","home_name":"H","away_name":"A","state":"scheduled"}`, i, i))
			}
			return cell("[" + strings.Join(rows, ",") + "]")
		case strings.HasPrefix(sql, "SELECT jsonb_build_object('sync'"):
			return cell(`{"sync":"create","pending":3}`)
		}
		return nil
	})
}

const matchBodyOK = `{"season_id":1,"home_side_id":2,"away_side_id":3,"date":"2026-12-13","time":"14:00"`

func TestMatchValidation(t *testing.T) {
	for name, body := range map[string]string{
		"same side":      `{"season_id":1,"home_side_id":2,"away_side_id":2,"date":"2026-12-13","time":"14:00"}`,
		"bad time":       matchBodyOK[:len(matchBodyOK)-7] + `"25:00"}`,
		"bad date":       `{"season_id":1,"home_side_id":2,"away_side_id":3,"date":"13/12/2026","time":"14:00"}`,
		"cancelled":      matchBodyOK + `,"state":"cancelled"}`,
		"played":         matchBodyOK + `,"state":"played"}`,
		"round too high": matchBodyOK + `,"round":1000}`,
		"long reason":    matchBodyOK + `,"state_reason":"` + strings.Repeat("x", 201) + `"}`,
		"no season":      `{"home_side_id":2,"away_side_id":3,"date":"2026-12-13","time":"14:00"}`,
		"unknown key":    matchBodyOK + `,"home_score":1}`,
	} {
		noHostCalls(t)
		if name == "bad time" || name == "bad date" {
			callHost = func(fn string, _, out any) error { return nil } // settings and site lookups
		}
		resp := saveMatch(jsonBodyReq("POST", "/admin/matches", body))
		if resp.Status != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, resp.Status)
		}
	}
}

func TestMatchInsertSendsSlugAndUTCKickoff(t *testing.T) {
	calls := matchesHost("Europe/Paris", 0, nil)
	resp := saveMatch(jsonBodyReq("POST", "/admin/matches", matchBodyOK+`,"round":4,"state":"postponed","state_reason":"Pitch"}`))
	if resp.Status != 200 || !strings.Contains(resp.Body, `"sync":"create"`) {
		t.Fatalf("resp %d %s", resp.Status, resp.Body)
	}
	for _, c := range *calls {
		sql, _ := c.args["sql"].(string)
		if !strings.HasPrefix(sql, "INSERT INTO fx_matches") {
			continue
		}
		a := c.args["args"].([]any)
		if a[6] != "2026-12-13T13:00:00Z" || a[12] != "home-v-away-2026-12-13" || a[3] != float64(4) || a[10] != "postponed" || a[11] != "Pitch" {
			t.Fatalf("insert args %v", a)
		}
		if strings.Contains(sql, "home-v-away") || strings.Contains(sql, "Pitch") {
			t.Fatal("data in SQL text")
		}
		return
	}
	t.Fatal("no insert")
}

func TestMatchUpdateKeepsSlugAndBumpsVersion(t *testing.T) {
	calls := matchesHost("UTC", 0, nil)
	body := strings.Replace(matchBodyOK, `{"season_id"`, `{"id":9,"season_id"`, 1) + `}`
	if resp := saveMatch(jsonBodyReq("POST", "/admin/matches", body)); resp.Status != 200 {
		t.Fatalf("status %d %s", resp.Status, resp.Body)
	}
	for _, c := range *calls {
		sql, _ := c.args["sql"].(string)
		if strings.HasPrefix(sql, "UPDATE fx_matches SET competition_id") {
			if strings.Contains(sql, ", slug =") || !strings.Contains(sql, "version = version + 1") {
				t.Fatalf("update sql %s", sql)
			}
			return
		}
	}
	t.Fatal("no update")
}

func TestMatchUpdateKeepsPlayed(t *testing.T) {
	for _, want := range []string{
		"state = CASE WHEN result_id IS NOT NULL THEN 'played' ELSE $12 END",
		"state_reason = CASE WHEN result_id IS NOT NULL THEN NULL ELSE $13 END",
	} {
		if !strings.Contains(sqlMatchUpdate, want) {
			t.Fatalf("sqlMatchUpdate lacks %q", want)
		}
	}
}

func TestMatchInlineBatchWritesAtMostFifteen(t *testing.T) {
	calls := matchesHost("UTC", 15, nil)
	if resp := saveMatch(jsonBodyReq("POST", "/admin/matches", matchBodyOK+`}`)); resp.Status != 200 {
		t.Fatalf("status %d", resp.Status)
	}
	n := 0
	for _, c := range *calls {
		if c.fn == sdk.FnEntitiesCreate {
			n++
			if c.args["status"] != "published" {
				t.Fatalf("create args %v", c.args)
			}
		}
	}
	if n != 15 {
		t.Fatalf("%d creates, want 15", n)
	}
}

func TestMatchRateLimitedCreateStillAnswers200(t *testing.T) {
	calls := matchesHost("UTC", 3, &sdk.HostError{Code: sdk.ErrRateLimited})
	resp := saveMatch(jsonBodyReq("POST", "/admin/matches", matchBodyOK+`}`))
	if resp.Status != 200 || !strings.Contains(resp.Body, `"sync":"create"`) {
		t.Fatalf("resp %d %s", resp.Status, resp.Body)
	}
	creates := 0
	for _, c := range *calls {
		if c.fn == sdk.FnEntitiesCreate {
			creates++
		}
	}
	if creates != 1 {
		t.Fatalf("%d creates after rate_limited, want the batch to stop at 1", creates)
	}
}

func TestMatchListPagesAndZone(t *testing.T) {
	rows := []string{}
	for i := 1; i <= 51; i++ {
		rows = append(rows, fmt.Sprintf(`{"id":%d,"kickoff":"2026-12-13T13:00:00Z","home":{"id":2,"name":"H"},"away":{"id":3,"name":"A"},"state":"scheduled","sync":"none"}`, i))
	}
	fakeHost(func(fn, sql string, out any) error {
		if fn == sdk.FnSettingsGet {
			return json.Unmarshal([]byte(`{"timezone":"Europe/Paris"}`), out)
		}
		return queryCells(`{"matches":[`+strings.Join(rows, ",")+`],"pending":2}`)(fn, sql, out)
	})
	r := adminReq("GET", "/admin/matches", "editor")
	r.Query = map[string][]string{"season": {"1"}}
	resp := serveMatches(r)
	var got struct {
		Matches  []matchRow `json:"matches"`
		NextPage int        `json:"next_page"`
		Pending  int        `json:"pending"`
		Timezone string     `json:"timezone"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &got); err != nil || resp.Status != 200 {
		t.Fatalf("%d %s %v", resp.Status, resp.Body, err)
	}
	if len(got.Matches) != 50 || got.NextPage != 2 || got.Pending != 2 || got.Timezone != "Europe/Paris" {
		t.Fatalf("len %d next %d pending %d tz %s", len(got.Matches), got.NextPage, got.Pending, got.Timezone)
	}
	if !strings.Contains(resp.Body, `"kickoff":"2026-12-13T14:00:00+01:00"`) {
		t.Fatalf("kickoff not in the plugin zone: %.200s", resp.Body)
	}
	r.Query = map[string][]string{}
	if serveMatches(r).Status != http.StatusBadRequest {
		t.Fatal("no season must be 400")
	}
}

func TestMatchOnTakenSlotIs409(t *testing.T) {
	edit := strings.Replace(matchBodyOK, `{"season_id"`, `{"id":9,"season_id"`, 1) + `}`
	for name, body := range map[string]string{"create": matchBodyOK + `}`, "edit": edit} {
		calls := matchesHostWith("UTC", 0, nil, true, nil)
		resp := saveMatch(jsonBodyReq("POST", "/admin/matches", body))
		if resp.Status != http.StatusConflict || !strings.Contains(resp.Body, "already exists") {
			t.Errorf("%s: %d %s, want 409 with a sentence", name, resp.Status, resp.Body)
		}
		for _, c := range *calls {
			if sql, _ := c.args["sql"].(string); strings.HasPrefix(sql, "INSERT INTO fx_matches") ||
				strings.HasPrefix(sql, "UPDATE fx_matches SET competition_id") {
				t.Errorf("%s: wrote despite a taken slot", name)
			}
		}
	}
}

func TestMatchUniqueViolationFromWriteIs409(t *testing.T) {
	dup := &sdk.HostError{Code: "db_error", Message: `duplicate key value violates unique constraint "fx_matches_fixture" (SQLSTATE 23505)`}
	edit := strings.Replace(matchBodyOK, `{"season_id"`, `{"id":9,"season_id"`, 1) + `}`
	for name, body := range map[string]string{"create": matchBodyOK + `}`, "edit": edit} {
		matchesHostWith("UTC", 0, nil, false, dup)
		if resp := saveMatch(jsonBodyReq("POST", "/admin/matches", body)); resp.Status != http.StatusConflict {
			t.Errorf("%s: %d %s, want 409", name, resp.Status, resp.Body)
		}
	}
	matchesHostWith("UTC", 0, nil, false, &sdk.HostError{Code: "db_error", Message: "boom"})
	if resp := saveMatch(jsonBodyReq("POST", "/admin/matches", matchBodyOK+`}`)); resp.Status != http.StatusServiceUnavailable {
		t.Errorf("other error: %d, want 503", resp.Status)
	}
}

func TestSlotQueriesAndBulkInsertsAvoidClashes(t *testing.T) {
	const target = "ON CONFLICT (season_id, competition_id, home_side_id, away_side_id, kickoff) DO NOTHING"
	for name, sql := range map[string]string{"generate": sqlGenerate, "import": sqlImportFixtures} {
		if !strings.Contains(sql, target) {
			t.Errorf("%s: INSERT lacks %s", name, target)
		}
		if !strings.Contains(sql, "(SELECT count(*) FROM ins)") {
			t.Errorf("%s: reply must count the inserted rows", name)
		}
	}
	if !strings.Contains(sqlMatchTaken, "competition_id IS NOT DISTINCT FROM") || !strings.Contains(sqlMatchTaken, "id <> $6") {
		t.Error("slot pre-check must cover a NULL competition and skip the row itself")
	}
	if !strings.Contains(sqlImportFixtures, "m.competition_id IS NOT DISTINCT FROM r.competition_id") {
		t.Error("import filter must compare competitions")
	}
}

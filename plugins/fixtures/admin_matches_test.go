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

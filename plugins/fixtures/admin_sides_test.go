package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const checkOK = `{"rows":[[{"season":true,"division":true,"dup":false}]]}`

// sidesHost answers entities.get with get, entities.list with list, the side
// check with check and the insert with id 9.
func sidesHost(get, list, check string, listErr error) *[]hostCall {
	return fakeHost(func(fn, sql string, out any) error {
		switch fn {
		case sdk.FnEntitiesGet:
			return json.Unmarshal([]byte(get), out)
		case sdk.FnEntitiesList:
			if listErr != nil {
				return listErr
			}
			return json.Unmarshal([]byte(list), out)
		case sdk.FnDBQuery:
			if strings.Contains(sql, "INSERT") {
				return json.Unmarshal([]byte(`{"rows":[[{"id":9}]]}`), out)
			}
			if strings.Contains(sql, "'sides'") {
				return json.Unmarshal([]byte(`{"rows":[[{"sides":[]}]]}`), out)
			}
			return json.Unmarshal([]byte(check), out)
		case sdk.FnDBExec:
			return json.Unmarshal([]byte(`{"rows_affected":1}`), out)
		}
		return nil
	})
}

func TestSideValidation(t *testing.T) {
	for name, body := range map[string]string{
		"no name":      `{"season_id":1,"name":""}`,
		"bad email":    `{"season_id":1,"name":"A","manager_email":"nobody"}`,
		"display name": `{"season_id":1,"name":"A","manager_email":"Bob <bob@example.com>"}`,
		"long manager": `{"season_id":1,"name":"A","manager_name":"` + strings.Repeat("x", 121) + `"}`,
		"no season":    `{"name":"A"}`,
	} {
		noHostCalls(t)
		if resp, _ := serve(jsonBodyReq("POST", "/admin/sides", body)); resp.Status != http.StatusBadRequest {
			t.Errorf("%s: %d", name, resp.Status)
		}
	}
}

func TestSideTeamMustBeTeam(t *testing.T) {
	sidesHost(`{"id":"e1","slug":"v","name":"Ground","schema_slug":"venue"}`, ``, checkOK, nil)
	resp, _ := serve(jsonBodyReq("POST", "/admin/sides", `{"season_id":1,"name":"A","team_id":"e1"}`))
	if resp.Status != http.StatusBadRequest || !strings.Contains(resp.Body, "Pick a team entry.") {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
}

func TestSideSaveStoresTeamAndManager(t *testing.T) {
	calls := sidesHost(`{"id":"e1","slug":"reds","name":"Reds","schema_slug":"team"}`, ``, checkOK, nil)
	resp, _ := serve(jsonBodyReq("POST", "/admin/sides", `{"season_id":1,"name":"Reds A","team_id":"e1","manager_name":"Pat","manager_email":"pat@example.com"}`))
	if resp.Status != 200 || resp.Body != `{"id":9}` {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	var ins []any
	for _, c := range *calls {
		if sql, _ := c.args["sql"].(string); strings.Contains(sql, "INSERT") {
			if strings.Contains(sql, "pat@") || strings.Contains(sql, "Reds") {
				t.Fatal("value in SQL text")
			}
			ins = c.args["args"].([]any)
		}
	}
	want := []any{float64(1), nil, "Reds A", "e1", "reds", "Reds", nil, nil, nil, "Pat", "pat@example.com"}
	if len(ins) != len(want) {
		t.Fatalf("args %v", ins)
	}
	for i := range want {
		if ins[i] != want[i] {
			t.Fatalf("arg %d: %v, want %v", i, ins[i], want[i])
		}
	}
}

func TestSideClearsManagerOnUpdate(t *testing.T) {
	calls := sidesHost(``, ``, checkOK, nil)
	resp, _ := serve(jsonBodyReq("POST", "/admin/sides", `{"id":4,"season_id":1,"name":"A"}`))
	if resp.Status != 200 {
		t.Fatalf("%d", resp.Status)
	}
	db := dbCalls(*calls)
	last := db[len(db)-1]
	args := last.args["args"].([]any)
	if args[9] != nil || args[10] != nil || args[0] != float64(4) {
		t.Fatalf("args %v", args)
	}
}

func TestSideDuplicateNameIs409(t *testing.T) {
	sidesHost(``, ``, `{"rows":[[{"season":true,"division":true,"dup":true}]]}`, nil)
	resp, _ := serve(jsonBodyReq("POST", "/admin/sides", `{"season_id":1,"name":"A"}`))
	if resp.Status != http.StatusConflict {
		t.Fatalf("%d", resp.Status)
	}
}

func TestSideDivisionOfOtherSeason(t *testing.T) {
	sidesHost(``, ``, `{"rows":[[{"season":true,"division":false,"dup":false}]]}`, nil)
	resp, _ := serve(jsonBodyReq("POST", "/admin/sides", `{"season_id":1,"division_id":5,"name":"A"}`))
	if resp.Status != http.StatusBadRequest {
		t.Fatalf("%d", resp.Status)
	}
}

func TestSideListFailsOpenWhenKitMissing(t *testing.T) {
	sidesHost(``, ``, checkOK, &sdk.HostError{Code: "not_found"})
	r := adminReq("GET", "/admin/sides", "editor")
	r.Query = map[string][]string{"season": {"1"}}
	resp, _ := serve(r)
	if resp.Status != 200 {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	var out map[string]json.RawMessage
	_ = json.Unmarshal([]byte(resp.Body), &out)
	if string(out["teams"]) != "[]" || string(out["venues"]) != "[]" || string(out["sides"]) != "[]" {
		t.Fatalf("body %s", resp.Body)
	}
}

func TestSideListFollowsCursor(t *testing.T) {
	pages := 0
	fakeHost(func(fn, _ string, out any) error {
		switch fn {
		case sdk.FnDBQuery:
			return json.Unmarshal([]byte(`{"rows":[[{"sides":[]}]]}`), out)
		case sdk.FnEntitiesList:
			pages++
			return json.Unmarshal([]byte(`{"items":[{"id":"t","slug":"s","name":"N"}],"next_cursor":"more"}`), out)
		}
		return nil
	})
	r := adminReq("GET", "/admin/sides", "editor")
	r.Query = map[string][]string{"season": {"1"}}
	serve(r)
	if pages != 2*entityListPages {
		t.Fatalf("%d list calls, want %d (5 pages per kind)", pages, 2*entityListPages)
	}
}

func TestSideNeverLogsEmail(t *testing.T) {
	calls := sidesHost(``, ``, `{"rows":[[{"season":true,"division":true,"dup":false}]]}`, nil)
	callHostBase := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDBQuery && strings.Contains(args.(map[string]any)["sql"].(string), "INSERT") {
			return errors.New("fail with pat@example.com")
		}
		return callHostBase(fn, args, out)
	}
	resp, _ := serve(jsonBodyReq("POST", "/admin/sides", `{"season_id":1,"name":"A","manager_email":"pat@example.com"}`))
	if resp.Status != http.StatusServiceUnavailable || strings.Contains(resp.Body, "@") {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	logs := 0
	for _, c := range *calls {
		if c.fn == sdk.FnLog {
			logs++
			if strings.Contains(c.args["message"].(string), "@") {
				t.Fatalf("log carries an address: %v", c.args)
			}
		}
	}
	if logs == 0 {
		t.Fatal("expected a warning to be logged")
	}
}

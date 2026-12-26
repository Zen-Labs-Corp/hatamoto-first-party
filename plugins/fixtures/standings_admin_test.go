package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func manualRows(n int) string {
	var rows []string
	for i := 1; i <= n; i++ {
		rows = append(rows, fmt.Sprintf(`{"position":%d,"team":"Side %d","played":1,"won":1,"points":3}`, i, i))
	}
	return strings.Join(rows, ",")
}

func TestTablesManualValidation(t *testing.T) {
	for name, body := range map[string]string{
		"no division":        `{"rows":[]}`,
		"duplicate position": `{"division_id":1,"updated_on":"2026-12-12","rows":[{"position":1,"team":"A"},{"position":1,"team":"B"}]}`,
		"41 rows":            `{"division_id":1,"updated_on":"2026-12-12","rows":[` + manualRows(41) + `]}`,
		"bad date":           `{"division_id":1,"updated_on":"12/12/2026","rows":[` + manualRows(1) + `]}`,
		"no date":            `{"division_id":1,"rows":[` + manualRows(1) + `]}`,
		"empty team":         `{"division_id":1,"updated_on":"2026-12-12","rows":[{"position":1,"team":" "}]}`,
		"long team":          `{"division_id":1,"updated_on":"2026-12-12","rows":[{"position":1,"team":"` + strings.Repeat("x", 81) + `"}]}`,
		"position 0":         `{"division_id":1,"updated_on":"2026-12-12","rows":[{"position":0,"team":"A"}]}`,
		"negative played":    `{"division_id":1,"updated_on":"2026-12-12","rows":[{"position":1,"team":"A","played":-1}]}`,
		"unknown key":        `{"division_id":1,"rows":[],"x":1}`,
	} {
		noHostCalls(t)
		if resp := saveManualTable(jsonBodyReq("POST", "/admin/tables", body)); resp.Status != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, resp.Status, resp.Body)
		}
	}
}

func TestTablesManualSaves(t *testing.T) {
	calls := fakeHost(func(fn, sql string, out any) error {
		return queryCells(`{"found":true,"saved":2}`)(fn, sql, out)
	})
	resp := saveManualTable(jsonBodyReq("POST", "/admin/tables", `{"division_id":3,"updated_on":"2026-12-12","rows":[`+manualRows(40)+`]}`))
	if resp.Status != http.StatusOK || !strings.Contains(resp.Body, `"saved":2`) {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	if n := len(dbCalls(*calls)); n != 1 {
		t.Fatalf("%d host calls", n)
	}
	// empty rows go back to the computed table: no date needed
	resp = saveManualTable(jsonBodyReq("POST", "/admin/tables", `{"division_id":3,"rows":[]}`))
	if resp.Status != http.StatusOK {
		t.Fatalf("empty: %d %s", resp.Status, resp.Body)
	}
	fakeHost(func(fn, sql string, out any) error { return queryCells(`{"found":false,"saved":0}`)(fn, sql, out) })
	if resp := saveManualTable(jsonBodyReq("POST", "/admin/tables", `{"division_id":3,"rows":[]}`)); resp.Status != http.StatusNotFound {
		t.Fatalf("missing division: %d", resp.Status)
	}
}

func TestDeductionValidation(t *testing.T) {
	for name, body := range map[string]string{
		"no side":       `{"competition_id":1,"points":3}`,
		"no competion":  `{"side_id":1,"points":3}`,
		"zero points":   `{"competition_id":1,"side_id":1,"points":0}`,
		"1000 points":   `{"competition_id":1,"side_id":1,"points":1000}`,
		"long reason":   `{"competition_id":1,"side_id":1,"points":3,"reason":"` + strings.Repeat("x", 201) + `"}`,
		"remove no id":  `{"remove":true}`,
		"id without rm": `{"id":4,"competition_id":1,"side_id":1,"points":3}`,
		"unknown key":   `{"competition_id":1,"side_id":1,"points":3,"x":1}`,
	} {
		noHostCalls(t)
		if resp := saveDeduction(jsonBodyReq("POST", "/admin/deductions", body)); resp.Status != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, resp.Status, resp.Body)
		}
	}
}

func TestDeductionAddAndRemove(t *testing.T) {
	fakeHost(func(fn, sql string, out any) error {
		if fn == sdk.FnDBExec {
			return json.Unmarshal([]byte(`{"rows_affected":1}`), out)
		}
		return queryCells(`{"id":8}`)(fn, sql, out)
	})
	if resp := saveDeduction(jsonBodyReq("POST", "/admin/deductions", `{"competition_id":1,"side_id":2,"points":3,"reason":"late"}`)); resp.Status != 200 || !strings.Contains(resp.Body, `"id":8`) {
		t.Fatalf("add: %d %s", resp.Status, resp.Body)
	}
	if resp := saveDeduction(jsonBodyReq("POST", "/admin/deductions", `{"id":8,"remove":true}`)); resp.Status != 200 {
		t.Fatalf("remove: %d %s", resp.Status, resp.Body)
	}
	fakeHost(func(fn, sql string, out any) error { return queryCells()(fn, sql, out) })
	if resp := saveDeduction(jsonBodyReq("POST", "/admin/deductions", `{"competition_id":1,"side_id":2,"points":3}`)); resp.Status != http.StatusBadRequest {
		t.Fatalf("side of another season: %d", resp.Status)
	}
	fakeHost(func(fn, sql string, out any) error {
		if fn == sdk.FnDBExec {
			return json.Unmarshal([]byte(`{"rows_affected":0}`), out)
		}
		return nil
	})
	if resp := saveDeduction(jsonBodyReq("POST", "/admin/deductions", `{"id":9,"remove":true}`)); resp.Status != http.StatusNotFound {
		t.Fatalf("remove missing: %d", resp.Status)
	}
}

func TestTablesSQLGuard(t *testing.T) {
	for _, sql := range []string{sqlDivisionData, sqlListDivisions, sqlDivisionDeductions, sqlManualTable, sqlAddDeduction, sqlRemoveDeduction} {
		assertGuard(t, sql)
	}
}

func TestTablesGetLists(t *testing.T) {
	fakeHost(func(fn, sql string, out any) error {
		switch {
		case fn == sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{}`), out)
		case strings.Contains(sql, "'title', c.name || ' ' || d.name, 'rules'"):
			return queryCells(`{"title":"League Division 1","rules":{"win":3,"draw":1,"loss":0,"forfeit":0,"bonus":false,"tie_breakers":["difference"]},`+
				`"sides":[{"id":1,"name":"Home FC"},{"id":2,"name":"Away Town"}],`+
				`"results":[{"home":1,"away":2,"home_score":2,"away_score":0}],"deductions":[],"manual":[],"updated_on":null}`)(fn, sql, out)
		case strings.HasPrefix(sql, "SELECT coalesce(jsonb_agg(jsonb_build_object('id', x.id"):
			return queryCells(`[]`)(fn, sql, out)
		case strings.HasPrefix(sql, "SELECT coalesce(jsonb_agg(jsonb_build_object('id', d.id"):
			return queryCells(`[{"id":5,"title":"League Division 1"}]`)(fn, sql, out)
		}
		return nil
	})
	req := adminReq("GET", "/admin/tables", "editor")
	req.Query = map[string][]string{"division": {"5"}}
	resp := getTables(req)
	if resp.Status != 200 || !strings.Contains(resp.Body, `"team":"Home FC"`) || !strings.Contains(resp.Body, `"gd":"+2"`) {
		t.Fatalf("division: %d %s", resp.Status, resp.Body)
	}
	req.Query = map[string][]string{"season": {"1"}}
	resp = getTables(req)
	if resp.Status != 200 || !strings.Contains(resp.Body, `"divisions":[{"id":5`) {
		t.Fatalf("list: %d %s", resp.Status, resp.Body)
	}
}

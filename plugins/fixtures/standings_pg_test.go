package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func (e *pgEnv) seedPlayed(l league, home, away, hs, as int) {
	e.t.Helper()
	m := e.seedPastMatch(l, home, away)
	r := e.must(`INSERT INTO fx_results (match_id, home_score, away_score, outcome, source, entered_by) `+
		`VALUES ($1, $2::int, $3::int, CASE WHEN $2::int > $3::int THEN 'home' WHEN $2::int < $3::int THEN 'away' ELSE 'draw' END, 'office', 'user:u1') RETURNING id`, m, hs, as)
	e.must(`UPDATE fx_matches SET result_id = $2, state = 'played', sync = 'none' WHERE id = $1 RETURNING id`, m, r)
}

func teams(t divisionTable) []string {
	var out []string
	for _, r := range t.Rows {
		out = append(out, fmt.Sprintf("%d:%s:%d", r.Pos, r.Team, r.Pts))
	}
	return out
}

func TestStandingsLoadPG(t *testing.T) {
	e := openPG(t)
	l := e.seedLeague("2026/27", 4)
	e.seedPlayed(l, 0, 1, 3, 0)
	e.seedPlayed(l, 2, 3, 1, 1)
	e.seedPlayed(l, 0, 2, 2, 1)
	e.must(`INSERT INTO fx_deductions (competition_id, side_id, points, reason) VALUES ($1, $2, 5, 'late fees') RETURNING id`, l.comp, l.sides[0])

	tab, err := loadDivisionData(l.div, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	// Side 01 has 6 points less 5 deducted = 1, level with Side 03 and 04; goal difference splits them.
	if tab.Manual || len(tab.Rows) != 4 || tab.Title != "League Division 1" {
		t.Fatalf("table %+v", tab)
	}
	want := []string{"1:Side 01:1", "2:Side 04:1", "3:Side 03:1", "4:Side 02:0"}
	if got := teams(tab); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	if len(tab.Deductions) != 1 || tab.Deductions[0] != "Side 01: 5 points deducted, late fees ("+time.Now().Format("Jan")+")." {
		t.Fatalf("deductions %v", tab.Deductions)
	}

	req := adminReq("GET", "/admin/tables", "editor")
	req.Query = map[string][]string{"division": {fmt.Sprint(l.div)}}
	if resp := getTables(req); resp.Status != 200 || !strings.Contains(resp.Body, `"side":"Side 01"`) {
		t.Fatalf("admin table: %d %s", resp.Status, resp.Body)
	}

	// typed-in rows replace the computed table
	body := `{"division_id":` + fmt.Sprint(l.div) + `,"updated_on":"2026-12-12","rows":[` +
		`{"position":1,"team":"Home FC","played":10,"won":7,"drawn":2,"lost":1,"goals_for":21,"goals_against":7,"points":23},` +
		`{"position":2,"team":"Away Town","played":10,"won":5,"drawn":2,"lost":3,"goals_for":15,"goals_against":12,"points":17}]}`
	if resp := saveManualTable(jsonBodyReq("POST", "/admin/tables", body)); resp.Status != 200 {
		t.Fatalf("manual save: %d %s", resp.Status, resp.Body)
	}
	tab, err = loadDivisionData(l.div, time.UTC)
	if err != nil || !tab.Manual || tab.Updated != "2026-12-12" || len(tab.Rows) != 2 || tab.Rows[0].Team != "Home FC" || tab.Rows[0].GD != 14 {
		t.Fatalf("manual table %+v, %v", tab, err)
	}
	// saving again replaces the rows on the same positions
	if resp := saveManualTable(jsonBodyReq("POST", "/admin/tables", body)); resp.Status != 200 {
		t.Fatalf("manual re-save: %d %s", resp.Status, resp.Body)
	}
	if n := e.count(`SELECT count(*) FROM fx_manual_rows WHERE division_id = $1`, l.div); n != 2 {
		t.Fatalf("%d manual rows", n)
	}

	// an empty post goes back to the computed table
	if resp := saveManualTable(jsonBodyReq("POST", "/admin/tables", fmt.Sprintf(`{"division_id":%d,"rows":[]}`, l.div))); resp.Status != 200 {
		t.Fatalf("clear: %d %s", resp.Status, resp.Body)
	}
	tab, err = loadDivisionData(l.div, time.UTC)
	if err != nil || tab.Manual || len(tab.Rows) != 4 {
		t.Fatalf("back to computed %+v, %v", tab, err)
	}

	if resp := saveManualTable(jsonBodyReq("POST", "/admin/tables", `{"division_id":999999,"rows":[]}`)); resp.Status != 404 {
		t.Fatalf("missing division: %d", resp.Status)
	}
	list, err := listDivisions(l.season, 0)
	if err != nil || len(list) != 1 || list[0].ID != l.div {
		t.Fatalf("divisions %+v, %v", list, err)
	}
	list, err = listDivisions(0, 0)
	if err != nil || len(list) == 0 {
		t.Fatalf("default season divisions %+v, %v", list, err)
	}
}

func TestStandingsTablesDataPG(t *testing.T) {
	e := openPG(t)
	l := e.seedLeague("2026/27", 4)
	e.seedPlayed(l, 0, 1, 3, 0)
	e.seedPlayed(l, 2, 3, 1, 1)
	for i := 2; i <= 14; i++ {
		e.must(`INSERT INTO fx_divisions (competition_id, name, sort) VALUES ($1, $2, $3) RETURNING id`, l.comp, fmt.Sprintf("Division %d", i), i)
	}
	one, err := loadDivisionData(l.div, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	p1, err := loadTablesData(l.season, 0, 1)
	if err != nil || p1.Total != 14 || len(p1.Divisions) != maxSectionDivisions || p1.Gen < 1 || p1.Divisions[0].ID != l.div {
		t.Fatalf("page 1: total %d, %d divisions, %v", p1.Total, len(p1.Divisions), err)
	}
	first := buildDivisionTable(p1.Divisions[0].ID, p1.Divisions[0].divisionData, time.UTC)
	if strings.Join(teams(first), ",") != strings.Join(teams(one), ",") || first.Title != one.Title {
		t.Fatalf("one-statement table %v differs from %v", teams(first), teams(one))
	}
	p2, err := loadTablesData(l.season, 0, 2)
	if err != nil || len(p2.Divisions) != 2 || p2.Total != 14 {
		t.Fatalf("page 2: %+v, %v", p2, err)
	}
	if p3, err := loadTablesData(l.season, 0, 3); err != nil || len(p3.Divisions) != 0 || p3.Total != 14 {
		t.Fatalf("page 3: %+v, %v", p3, err)
	}
}

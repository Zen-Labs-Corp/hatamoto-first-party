package main

import (
	"slices"
	"testing"
)

func ip(n int) *int { return &n }

func sideNames(rows []standRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Team)
	}
	return out
}

var standRules = pointsRules{Win: 3, Draw: 1, Loss: 0, Forfeit: -1}

func standSides(names ...string) []standSide {
	var out []standSide
	for i, n := range names {
		out = append(out, standSide{ID: int64(i + 1), Name: n})
	}
	return out
}

func score(h, a int64, hs, as int) standResult {
	return standResult{Home: h, Away: a, HomeScore: ip(hs), AwayScore: ip(as)}
}

func TestStandingsTieBreakers(t *testing.T) {
	tests := []struct {
		name     string
		breakers []string
		sides    []standSide
		res      []standResult
		want     []string
	}{
		{"difference splits equal points", []string{"difference"}, standSides("Alpha", "Bravo", "Charlie", "Delta"),
			// Alpha and Bravo win once; Bravo by more goals. Charlie and Delta lose.
			[]standResult{score(1, 3, 1, 0), score(2, 4, 4, 0)}, []string{"Bravo", "Alpha", "Charlie", "Delta"}},
		{"scored splits equal difference", []string{"difference", "scored"}, standSides("Alpha", "Bravo", "Charlie", "Delta"),
			// Alpha and Bravo both +1; Bravo scored more. Charlie and Delta both -1; Delta scored more.
			[]standResult{score(1, 3, 1, 0), score(2, 4, 3, 2)}, []string{"Bravo", "Alpha", "Delta", "Charlie"}},
		{"wins splits equal difference", []string{"difference", "wins"}, standSides("Yankee", "Bravo", "Charlie"),
			// Yankee: one win, one loss (3 pts, GD 0). Bravo: three draws (3 pts, GD 0).
			// Charlie wins and loses against Yankee and draws Bravo three times: 6 pts.
			[]standResult{score(1, 3, 1, 0), score(3, 1, 1, 0), score(2, 3, 1, 1), score(2, 3, 1, 1), score(3, 2, 1, 1)},
			[]string{"Charlie", "Yankee", "Bravo"}},
		{"empty list is alphabetical", nil, standSides("Delta", "alpha", "Charlie", "Bravo"), nil,
			[]string{"alpha", "Bravo", "Charlie", "Delta"}},
		{"unknown breaker skipped", []string{"nonsense"}, standSides("Bravo", "Alpha"), nil, []string{"Alpha", "Bravo"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := standRules
			r.TieBreakers = tc.breakers
			rows := computeTable(r, tc.sides, tc.res, nil)
			if got := sideNames(rows); !slices.Equal(got, tc.want) {
				t.Fatalf("order %v, want %v", got, tc.want)
			}
			for i, row := range rows {
				if row.Pos != i+1 {
					t.Fatalf("pos %d at index %d", row.Pos, i)
				}
			}
		})
	}
}

func TestStandingsBreakerOrderMatters(t *testing.T) {
	sides := standSides("Alpha", "Bravo", "Charlie", "Delta")
	// Alpha: a 1-0 win and a 0-5 loss (3 pts, GD -4, 1 win).
	// Bravo: three draws (3 pts, GD 0, no win).
	res := []standResult{
		score(1, 3, 1, 0), score(4, 1, 5, 0),
		{Home: 2, Away: 3, Outcome: "draw"}, {Home: 3, Away: 2, Outcome: "draw"}, {Home: 2, Away: 4, Outcome: "draw"},
	}
	pos := func(rules pointsRules, team string) int {
		for _, row := range computeTable(rules, sides, res, nil) {
			if row.Team == team {
				return row.Pos
			}
		}
		return 0
	}
	byWins := standRules
	byWins.TieBreakers = []string{"wins", "difference"}
	byDiff := standRules
	byDiff.TieBreakers = []string{"difference", "wins"}
	if pos(byWins, "Alpha") >= pos(byWins, "Bravo") {
		t.Fatal("wins first: Alpha should be above Bravo")
	}
	if pos(byDiff, "Bravo") >= pos(byDiff, "Alpha") {
		t.Fatal("difference first: Bravo should be above Alpha")
	}
}

func TestStandingsHeadToHeadThreeWay(t *testing.T) {
	// Zed, Yak and Xan finish on 6 points each. Among themselves Zed beat both
	// others and Yak beat Xan, so the mini table is Zed 6, Yak 3, Xan 0, the
	// reverse of the alphabetical fallback. Games against Dee do not count.
	sides := standSides("Zed", "Yak", "Xan", "Dee")
	res := []standResult{
		score(1, 2, 1, 0), score(1, 3, 1, 0), score(2, 3, 1, 0), // the group
		score(4, 1, 1, 0), // Dee beats Zed
		score(2, 4, 1, 0), score(3, 4, 1, 0), score(3, 4, 1, 0),
	}
	r := standRules
	r.TieBreakers = []string{"head_to_head"}
	rows := computeTable(r, sides, res, nil)
	for _, row := range rows[:3] {
		if row.Pts != 6 {
			t.Fatalf("%s has %d points, want 6", row.Team, row.Pts)
		}
	}
	if got := sideNames(rows); !slices.Equal(got, []string{"Zed", "Yak", "Xan", "Dee"}) {
		t.Fatalf("order %v", got)
	}
	r.TieBreakers = nil
	if got := sideNames(computeTable(r, sides, res, nil)); !slices.Equal(got[:3], []string{"Xan", "Yak", "Zed"}) {
		t.Fatalf("without head to head %v", got)
	}
}

func TestStandingsDeduction(t *testing.T) {
	sides := standSides("Home FC", "Away Town")
	res := []standResult{score(2, 1, 1, 0)}
	ded := []standDeduction{{SideID: 2, Points: 4, Reason: "fielded an ineligible player", Month: "Oct"}}
	before := computeTable(standRules, sides, res, nil)
	after := computeTable(standRules, sides, res, ded)
	if before[0].Team != "Away Town" || before[0].Pts != 3 {
		t.Fatalf("before %+v", before)
	}
	if after[0].Team != "Home FC" || after[1].Pts != -1 || after[1].Deducted != 4 {
		t.Fatalf("after %+v", after)
	}
	got := deductionLines(sides, ded)
	want := []string{"Away Town: 4 points deducted, fielded an ineligible player (Oct)."}
	if !slices.Equal(got, want) {
		t.Fatalf("lines %v, want %v", got, want)
	}
	one := deductionLines(sides, []standDeduction{{SideID: 1, Points: 1, Reason: "late", Month: "Nov"}})
	if one[0] != "Home FC: 1 point deducted, late (Nov)." {
		t.Fatalf("line %q", one[0])
	}
}

func TestStandingsForfeitBonusAndFreeText(t *testing.T) {
	sides := standSides("Home FC", "Away Town")
	forfeit := standResult{Home: 1, Away: 2, ForfeitSide: "home", HomeScore: ip(0), AwayScore: ip(3)}
	rows := computeTable(standRules, sides, []standResult{forfeit}, nil)
	if rows[0].Team != "Away Town" || rows[0].Pts != 3 || rows[0].W != 1 {
		t.Fatalf("winner %+v", rows[0])
	}
	if rows[1].Pts != -1 || rows[1].L != 1 || rows[1].A != 3 {
		t.Fatalf("forfeiter %+v", rows[1])
	}

	bonus := standResult{Home: 1, Away: 2, HomeScore: ip(2), AwayScore: ip(2), HomeBonus: 1, AwayBonus: 2}
	off := computeTable(standRules, sides, []standResult{bonus}, nil)
	if off[0].Pts != 1 || off[1].Pts != 1 || off[0].Bonus != 0 {
		t.Fatalf("bonus off %+v", off)
	}
	on := standRules
	on.Bonus = true
	got := computeTable(on, sides, []standResult{bonus}, nil)
	if got[0].Team != "Away Town" || got[0].Pts != 3 || got[1].Pts != 2 || got[0].Bonus != 2 {
		t.Fatalf("bonus on %+v", got)
	}

	text := standResult{Home: 1, Away: 2, Outcome: "home"}
	rows = computeTable(standRules, sides, []standResult{text}, nil)
	if rows[0].Team != "Home FC" || rows[0].W != 1 || rows[0].F != 0 || rows[0].A != 0 || rows[0].P != 1 {
		t.Fatalf("free text %+v", rows[0])
	}

	none := computeTable(standRules, sides, []standResult{{Home: 1, Away: 2}, score(1, 7, 1, 0)}, nil)
	if none[0].P != 0 || none[1].P != 0 {
		t.Fatalf("unplayed or unknown side counted: %+v", none)
	}
}

package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func testLookup() importLookup {
	return importLookup{
		Sides:        map[string]int64{"red": 1, "blue": 2, "green": 3, "gold": 4},
		Divisions:    map[string]int64{"first": 10, "shared": 0},
		Competitions: map[string]int64{"league": 20},
		Teams:        map[string]string{"red-team": "t1"},
		TeamNames:    map[string]string{"red-team": "Red Team"},
		Venues:       map[string]string{"north-ground": "v1"},
		VenueNames:   map[string]string{"north-ground": "North Ground"},
	}
}

func rowErrors(rows []rowCheck) map[int][]string {
	out := map[int][]string{}
	for _, r := range rows {
		if len(r.Errors) > 0 {
			out[r.Line] = r.Errors
		}
	}
	return out
}

func TestImportCSV(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/London")

	t.Run("sides", func(t *testing.T) {
		rows, err := checkImport("sides", "name,division,team,manager_name,manager_email\n"+
			"Silver,First,red-team,Ann,ann@example.com\n"+ // 2 valid
			"Copper,,,,not-an-email\n"+ // 3 bad email
			"silver,,,,\n"+ // 4 duplicate
			"Bronze,Nowhere,,,\n"+ // 5 unknown division
			"Iron,Shared,,,\n"+ // 6 ambiguous division
			"Tin,,missing,,\n"+ // 7 unknown team
			",,,,\n"+ // blank, skipped
			"=SUM(1),,,,\n", // 9 formula text kept as is
			testLookup(), loc)
		if err != nil {
			t.Fatal(err)
		}
		got := rowErrors(rows)
		if len(rows) != 7 || len(got) != 5 {
			t.Fatalf("%d rows, errors %v", len(rows), got)
		}
		if got[3][0] != "Bad email." || got[4][0] != "Duplicate side name." ||
			got[5][0] != "Unknown division: Nowhere." || !strings.HasPrefix(got[6][0], "Division name is used twice") ||
			got[7][0] != "Unknown team entry: missing." {
			t.Fatalf("errors %v", got)
		}
		first := rows[0].Side
		if first == nil || first.DivisionID != 10 || first.TeamID != "t1" || first.TeamName != "Red Team" || first.ManagerEmail != "ann@example.com" {
			t.Fatalf("valid row %+v", first)
		}
		if last := rows[len(rows)-1]; last.Line != 9 || last.Side == nil || last.Side.Name != "=SUM(1)" {
			t.Fatalf("formula row %+v", last)
		}
	})

	t.Run("sides already in the season are marked", func(t *testing.T) {
		rows, _ := checkImport("sides", "name\nRED\nNew\n", testLookup(), loc)
		if !rows[0].Side.Exists || rows[1].Side.Exists {
			t.Fatalf("exists flags %+v %+v", rows[0].Side, rows[1].Side)
		}
	})

	t.Run("fixtures", func(t *testing.T) {
		rows, err := checkImport("fixtures", "Date,Time,Home,Away,Competition,Division,Round,Venue\n"+
			"2026-08-15,14:00,Red,Blue,League,First,1,north-ground\n"+ // 2 valid
			"15/08/2026,9:30,Green,Gold,,,2,Some Park\n"+ // 3 valid
			"2026-08-15,14:00,Nobody,Blue,,,,\n"+ // 4 unknown side
			"15 Aug,14:00,Red,Blue,,,,\n"+ // 5 bad date
			"2026-08-15,25:00,Red,Blue,,,,\n"+ // 6 bad time
			"2026-08-15,14:00,Red,Red,,,,\n"+ // 7 same side
			"2026-08-15,14:00,Red,Blue,Cup,,x,\n", // 8 unknown competition, bad round
			testLookup(), loc)
		if err != nil {
			t.Fatal(err)
		}
		got := rowErrors(rows)
		if len(rows) != 7 || len(got) != 5 {
			t.Fatalf("%d rows, errors %v", len(rows), got)
		}
		if got[4][0] != "Unknown side: Nobody." || got[5][0] != "Bad date: use YYYY-MM-DD." ||
			got[6][0] != "Bad time: use HH:MM." || got[7][0] != "Home and away are the same side." ||
			len(got[8]) != 2 || got[8][0] != "Unknown competition: Cup." {
			t.Fatalf("errors %v", got)
		}
		a := rows[0].Fixture
		if a == nil || a.HomeID != 1 || a.AwayID != 2 || a.CompetitionID != 20 || a.DivisionID != 10 || a.Round != 1 ||
			a.VenueEntityID != "v1" || a.VenueSlug != "north-ground" || a.VenueText != "North Ground" ||
			!a.Kickoff.Equal(time.Date(2026, 8, 15, 14, 0, 0, 0, loc)) {
			t.Fatalf("valid fixture %+v", a)
		}
		b := rows[1].Fixture
		if b == nil || !b.Kickoff.Equal(time.Date(2026, 8, 15, 9, 30, 0, 0, loc)) || b.VenueEntityID != "" || b.VenueText != "Some Park" {
			t.Fatalf("second fixture %+v", b)
		}
	})

	t.Run("too many rows", func(t *testing.T) {
		var sb strings.Builder
		sb.WriteString("name\n")
		for i := 0; i <= 2000; i++ {
			fmt.Fprintf(&sb, "Side %d\n", i)
		}
		if _, err := checkImport("sides", sb.String(), testLookup(), loc); err == nil || err.Error() != "At most 2000 rows." {
			t.Fatalf("2001 rows: %v", err)
		}
		if rows, err := checkImport("sides", sb.String()[:strings.LastIndex(sb.String(), "Side 2000")], testLookup(), loc); err != nil || len(rows) != 2000 {
			t.Fatalf("2000 rows: %d, %v", len(rows), err)
		}
	})

	t.Run("header errors", func(t *testing.T) {
		for text, want := range map[string]string{
			"name,colour\nA,red\n":    "Unknown column: colour.",
			"division\nFirst\n":       "Missing column: name.",
			"name,Name\nA,B\n":        "Duplicate column: name.",
			"":                        "The file is empty.",
			"date,time,home\n1,2,3\n": "Missing column: away.",
		} {
			kind := "sides"
			if strings.HasPrefix(text, "date") {
				kind = "fixtures"
			}
			_, err := checkImport(kind, text, testLookup(), loc)
			if err == nil || err.Error() != want {
				t.Errorf("%q: %v, want %q", text, err, want)
			}
		}
	})

	t.Run("semicolon, BOM and header spelling", func(t *testing.T) {
		rows, err := checkImport("fixtures", "\ufeffDate;Time;Home;Away\n2026-08-15;14:00;Red;Blue\n", testLookup(), loc)
		if err != nil || len(rows) != 1 || len(rows[0].Errors) != 0 {
			t.Fatalf("%v %+v", err, rows)
		}
		rows, err = checkImport("sides", "Manager Name,Name\n\"Ann; B\",\"Quoted, Side\"\n", testLookup(), loc)
		if err != nil || rows[0].Side == nil || rows[0].Side.Name != "Quoted, Side" || rows[0].Side.ManagerName != "Ann; B" {
			t.Fatalf("%v %+v", err, rows)
		}
		if got := normHeader("\ufeff Manager-Name "); got != "manager_name" {
			t.Fatalf("normHeader %q", got)
		}
	})

	t.Run("line numbers survive blank lines", func(t *testing.T) {
		rows, _ := checkImport("sides", "name,manager_email\n\nA,bad\n\n\nB,bad\n", testLookup(), loc)
		if got := rowErrors(rows); len(got) != 2 || got[3] == nil || got[6] == nil {
			t.Fatalf("%v", got)
		}
	})
}

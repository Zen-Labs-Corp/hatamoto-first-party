package main

import (
	"strings"
	"testing"
	"time"
)

func intp(n int) *int { return &n }

func TestResultValidate(t *testing.T) {
	long := strings.Repeat("x", 41)
	cases := []struct {
		name   string
		in     resultInput
		office bool
		want   string // "" = ok
		out    string // expected outcome when ok
	}{
		{"numeric home win", resultInput{HomeScore: intp(2), AwayScore: intp(1)}, false, "", "home"},
		{"numeric draw", resultInput{HomeScore: intp(0), AwayScore: intp(0)}, false, "", "draw"},
		{"numeric away win ignores sent outcome", resultInput{HomeScore: intp(0), AwayScore: intp(4), Outcome: "home"}, false, "", "away"},
		{"one score only", resultInput{HomeScore: intp(1)}, false, "Enter both scores, or neither.", ""},
		{"1000 refused", resultInput{HomeScore: intp(1000), AwayScore: intp(0)}, false, "Scores go from 0 to 999.", ""},
		{"negative refused", resultInput{HomeScore: intp(-1), AwayScore: intp(0)}, false, "Scores go from 0 to 999.", ""},
		{"nothing", resultInput{}, false, "Enter the score.", ""},
		{"free text without outcome", resultInput{ScoreText: "3-1 aet"}, false, "Say who won.", ""},
		{"free text with outcome", resultInput{ScoreText: "3-1 aet", Outcome: "home"}, false, "", "home"},
		{"free text too long", resultInput{ScoreText: long, Outcome: "draw"}, false, "The score text is too long.", ""},
		{"bad outcome", resultInput{ScoreText: "x", Outcome: "ours"}, false, "Choose who won.", ""},
		{"bonus refused for link", resultInput{HomeScore: intp(1), AwayScore: intp(0), HomeBonus: 1}, false, "Bad request.", ""},
		{"forfeit refused for link", resultInput{ForfeitSide: "home"}, false, "Bad request.", ""},
		{"bonus for office", resultInput{HomeScore: intp(1), AwayScore: intp(0), HomeBonus: 2}, true, "", "home"},
		{"bonus too high", resultInput{HomeScore: intp(1), AwayScore: intp(0), AwayBonus: 100}, true, "Bonus points go from 0 to 99.", ""},
		{"forfeit alone", resultInput{ForfeitSide: "home"}, true, "", "away"},
		{"bad forfeit side", resultInput{ForfeitSide: "both"}, true, "Bad request.", ""},
		{"report too long", resultInput{HomeScore: intp(1), AwayScore: intp(0), ReportLine: strings.Repeat("y", 121)}, false, "The line for the website is too long.", ""},
		{"report with control", resultInput{HomeScore: intp(1), AwayScore: intp(0), ReportLine: "a\nb"}, false, "The line for the website is too long.", ""},
	}
	for _, c := range cases {
		got, msg := validateResult(c.in, c.office)
		if msg != c.want {
			t.Errorf("%s: message %q, want %q", c.name, msg, c.want)
			continue
		}
		if msg == "" && got.Outcome != c.out {
			t.Errorf("%s: outcome %q, want %q", c.name, got.Outcome, c.out)
		}
	}
}

func TestResultStoreSQLShape(t *testing.T) {
	calls := fakeHost(func(fn, sql string, out any) error { return nil })
	claim := tokenClaim{MatchID: 4, SideID: 7}
	// the fake answers every query with no rows: only the SQL text matters here
	_, _ = storeLinkResult(claim, strings.Repeat("a", 64), resultInput{HomeScore: intp(1), AwayScore: intp(0), Outcome: "home"})
	_, _ = storeOffReport(claim, strings.Repeat("a", 64), "pitch flooded")
	_, _ = storeOfficeResult(4, "u1", resultInput{ScoreText: "3-1 aet", Outcome: "home"})
	ko := time.Date(2026, 12, 20, 14, 0, 0, 0, time.UTC)
	_, _ = storeMatchState(4, "postponed", "waterlogged", nil)
	_, _ = storeMatchState(4, "scheduled", "", &ko)
	_, _, _ = loadLinkMatch(strings.Repeat("a", 64), claim)
	got := dbCalls(*calls)
	if len(got) != 6 {
		t.Fatalf("%d host calls, want 6", len(got))
	}
	for _, c := range got {
		assertGuard(t, c.args["sql"].(string))
	}
	link := got[0].args["sql"].(string)
	for _, want := range []string{"result_id IS NULL", "state = 'scheduled'", "kickoff <= now()", "OVERRIDING SYSTEM VALUE", "'received'"} {
		if !strings.Contains(link, want) {
			t.Errorf("link statement lacks %q", want)
		}
	}
	if !strings.Contains(got[1].args["sql"].(string), "m.result_id IS NULL") {
		t.Error("off report must only apply to an open match")
	}
	for _, want := range []string{"SET off_at = now()", "off_at IS NULL", "used_at IS NULL"} {
		if !strings.Contains(got[1].args["sql"].(string), want) {
			t.Errorf("off report lacks %q", want)
		}
	}
	if strings.Contains(got[1].args["sql"].(string), "SET used_at") {
		t.Error("off report must not mark the link used")
	}
	if strings.Contains(got[1].args["sql"].(string), "result_id =") {
		t.Error("off report must not touch result_id")
	}
	office := got[2].args["sql"].(string)
	if !strings.Contains(office, "'office'") || !strings.Contains(office, "result_id = r.id") || !strings.Contains(office, "version = version + 1") {
		t.Errorf("office statement: %s", office)
	}
	if !strings.Contains(got[3].args["sql"].(string), "result_id = NULL") {
		t.Error("state write must drop the result pointer")
	}
}

func TestResultStateWriteRefusals(t *testing.T) {
	calls := fakeHost(func(fn, sql string, out any) error { return nil })
	for _, c := range []struct{ state, reason string }{
		{"postponed", ""}, {"cancelled", "  "}, {"abandoned", strings.Repeat("r", 201)}, {"scheduled", ""}, {"played", "x"},
	} {
		if _, err := storeMatchState(1, c.state, c.reason, nil); err == nil {
			t.Errorf("%s/%q accepted", c.state, c.reason)
		}
	}
	if n := len(dbCalls(*calls)); n != 0 {
		t.Fatalf("%d host calls for refused states", n)
	}
}

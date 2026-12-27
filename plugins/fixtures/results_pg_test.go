package main

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

// seedPastMatch adds a scheduled match that has kicked off, between two sides
// of the league.
func (e *pgEnv) seedPastMatch(l league, home, away int) int64 {
	e.t.Helper()
	return e.must(`INSERT INTO fx_matches (season_id, competition_id, division_id, home_side_id, away_side_id, kickoff, slug) `+
		`VALUES ($1, $2, $3, $4, $5, now() - interval '3 hours', $6) RETURNING id`,
		l.season, l.comp, l.div, l.sides[home], l.sides[away], fmt.Sprintf("past-%d-%d", home, away))
}

// seedToken adds a token row for the claim; expires is a Postgres interval
// from now, e.g. "1 day" or "-1 hour". It returns the hash.
func (e *pgEnv) seedToken(label string, match, side int64, expires string) string {
	e.t.Helper()
	hash := tokenHash(label)
	e.must(`INSERT INTO fx_result_tokens (token_hash, match_id, side_id, expires_at) VALUES ($1, $2, $3, now() + $4::interval)`,
		hash, match, side, expires)
	return hash
}

// holdMatch locks the match row in its own transaction until release is
// called, so racing writers queue on the row lock.
func (e *pgEnv) holdMatch(match int64) (release func()) {
	e.t.Helper()
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		e.t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT id FROM fx_matches WHERE id = $1 FOR UPDATE`, match); err != nil {
		e.t.Fatal(err)
	}
	return func() { _ = tx.Rollback(ctx) }
}

type linkRace struct {
	claim tokenClaim
	hash  string
	in    resultInput
}

// race runs every sender at once against a locked match and returns how many
// stored a result.
func (e *pgEnv) race(match int64, senders []linkRace) (stored int) {
	e.t.Helper()
	release := e.holdMatch(match)
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make([]bool, len(senders))
	errs := make([]error, len(senders))
	for i, s := range senders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results[i], errs[i] = storeLinkResult(s.claim, s.hash, s.in)
		}()
	}
	close(start)
	time.Sleep(100 * time.Millisecond)
	release()
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			e.t.Fatalf("sender %d: %v", i, err)
		}
		if results[i] {
			stored++
		}
	}
	return stored
}

func TestResultRaceSameLinkPG(t *testing.T) {
	e := openPG(t)
	l := e.seedLeague("2026/27", 2)
	m := e.seedPastMatch(l, 0, 1)
	hash := e.seedToken("home-link", m, l.sides[0], "1 day")
	claim := tokenClaim{MatchID: m, SideID: l.sides[0]}
	in := resultInput{HomeScore: intp(2), AwayScore: intp(1), Outcome: "home"}
	if n := e.race(m, []linkRace{{claim, hash, in}, {claim, hash, in}}); n != 1 {
		t.Fatalf("%d senders stored, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM fx_results WHERE match_id = $1`, m); n != 1 {
		t.Fatalf("%d result rows, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM fx_matches m JOIN fx_results r ON r.id = m.result_id WHERE m.id = $1 AND m.state = 'played' AND m.version = 2`, m); n != 1 {
		t.Fatal("match must point to the one result, be played and have version 2")
	}
	if s := e.text(`SELECT sync FROM fx_matches WHERE id = $1`, m); s != "update" && s != "create" {
		t.Fatalf("sync = %q", s)
	}
	if n := e.count(`SELECT count(*) FROM fx_mail_queue WHERE match_id = $1 AND kind = 'received'`, m); n != 1 {
		t.Fatalf("%d received mails, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM fx_result_tokens WHERE token_hash = $1 AND used_at IS NOT NULL`, hash); n != 1 {
		t.Fatal("token must be marked used")
	}
}

func TestResultRaceTwoSidesPG(t *testing.T) {
	e := openPG(t)
	l := e.seedLeague("2026/27", 2)
	m := e.seedPastMatch(l, 0, 1)
	home := tokenClaim{MatchID: m, SideID: l.sides[0]}
	away := tokenClaim{MatchID: m, SideID: l.sides[1]}
	hh := e.seedToken("home-link", m, home.SideID, "1 day")
	ah := e.seedToken("away-link", m, away.SideID, "1 day")
	n := e.race(m, []linkRace{
		{home, hh, resultInput{HomeScore: intp(2), AwayScore: intp(1), Outcome: "home"}},
		{away, ah, resultInput{HomeScore: intp(1), AwayScore: intp(2), Outcome: "away"}},
	})
	if n != 1 {
		t.Fatalf("%d senders stored, want 1", n)
	}
	if c := e.count(`SELECT count(*) FROM fx_results WHERE match_id = $1`, m); c != 1 {
		t.Fatalf("%d result rows, want 1", c)
	}
	// the loser can read what won
	lm, found, err := loadLinkMatch(ah, away)
	if err != nil || !found || !lm.HasResult || lm.Result == nil || lm.Result.HomeScore == nil {
		t.Fatalf("loser view = %+v, %v, %v", lm, found, err)
	}
}

func TestResultTokenRefusedWritesNothingPG(t *testing.T) {
	e := openPG(t)
	l := e.seedLeague("2026/27", 3)
	m := e.seedPastMatch(l, 0, 1)
	other := e.seedPastMatch(l, 1, 2)
	expired := e.seedToken("expired", m, l.sides[0], "-1 hour")
	wrongSide := e.seedToken("outsider", m, l.sides[2], "1 day")
	good := e.seedToken("good", m, l.sides[0], "1 day")
	before := e.count(`SELECT count(*) FROM fx_results`)
	for name, c := range map[string]struct {
		hash  string
		claim tokenClaim
	}{
		"expired":        {expired, tokenClaim{MatchID: m, SideID: l.sides[0]}},
		"other match":    {good, tokenClaim{MatchID: other, SideID: l.sides[0]}},
		"side not in it": {wrongSide, tokenClaim{MatchID: m, SideID: l.sides[2]}},
		"unknown hash":   {tokenHash("nobody"), tokenClaim{MatchID: m, SideID: l.sides[0]}},
	} {
		if _, found, err := loadLinkMatch(c.hash, c.claim); err != nil || found {
			t.Errorf("%s: found=%v err=%v, want not found", name, found, err)
		}
	}
	if _, found, err := loadLinkMatch(good, tokenClaim{MatchID: m, SideID: l.sides[0]}); err != nil || !found {
		t.Fatalf("valid link: found=%v err=%v", found, err)
	}
	if after := e.count(`SELECT count(*) FROM fx_results`); after != before {
		t.Fatalf("fx_results %d -> %d", before, after)
	}
}

func TestResultOfficeCorrectionPG(t *testing.T) {
	e := openPG(t)
	l := e.seedLeague("2026/27", 2)
	m := e.seedPastMatch(l, 0, 1)
	hash := e.seedToken("home-link", m, l.sides[0], "1 day")
	claim := tokenClaim{MatchID: m, SideID: l.sides[0]}
	if ok, err := storeLinkResult(claim, hash, resultInput{HomeScore: intp(2), AwayScore: intp(1), Outcome: "home"}); err != nil || !ok {
		t.Fatalf("link result: %v, %v", ok, err)
	}
	found, err := storeOfficeResult(m, "u1", resultInput{HomeScore: intp(2), AwayScore: intp(2), Outcome: "draw", ReportLine: "Late equaliser"})
	if err != nil || !found {
		t.Fatalf("office result: %v, %v", found, err)
	}
	if n := e.count(`SELECT count(*) FROM fx_results WHERE match_id = $1`, m); n != 2 {
		t.Fatalf("%d history rows, want 2", n)
	}
	if by := e.text(`SELECT r.entered_by FROM fx_matches m JOIN fx_results r ON r.id = m.result_id WHERE m.id = $1`, m); by != "user:u1" {
		t.Fatalf("entered_by = %q", by)
	}
	if n := e.count(`SELECT count(*) FROM fx_results WHERE match_id = $1 AND source = 'link' AND home_score = 2 AND away_score = 1`, m); n != 1 {
		t.Fatal("the link row must stay as history")
	}
	if found, err := storeOfficeResult(m+1000, "u1", resultInput{HomeScore: intp(1), AwayScore: intp(0), Outcome: "home"}); err != nil || found {
		t.Fatalf("unknown match: %v, %v", found, err)
	}
}

func TestResultStateWritePG(t *testing.T) {
	e := openPG(t)
	l := e.seedLeague("2026/27", 2)
	m := e.seedPastMatch(l, 0, 1)
	if found, err := storeOfficeResult(m, "u1", resultInput{HomeScore: intp(1), AwayScore: intp(0), Outcome: "home"}); err != nil || !found {
		t.Fatalf("office result: %v, %v", found, err)
	}
	v0 := e.count(`SELECT version FROM fx_matches WHERE id = $1`, m)
	if ok, err := storeMatchState(m, "postponed", "waterlogged", nil); err != nil || !ok {
		t.Fatalf("postponed: %v, %v", ok, err)
	}
	if n := e.count(`SELECT count(*) FROM fx_matches WHERE id = $1 AND state = 'postponed' AND state_reason = 'waterlogged' AND result_id IS NULL AND version = $2`, m, v0+1); n != 1 {
		t.Fatal("postponed must clear the result and bump the version")
	}
	if n := e.count(`SELECT count(*) FROM fx_results WHERE match_id = $1`, m); n != 1 {
		t.Fatal("the result row stays as history")
	}
	ko := time.Now().Add(7 * 24 * time.Hour).UTC().Truncate(time.Second)
	if ok, err := storeMatchState(m, "scheduled", "", &ko); err != nil || !ok {
		t.Fatalf("scheduled: %v, %v", ok, err)
	}
	if n := e.count(`SELECT count(*) FROM fx_matches WHERE id = $1 AND state = 'scheduled' AND state_reason IS NULL AND kickoff = $2::timestamptz AND version = $3`, m, ko.Format(time.RFC3339), v0+2); n != 1 {
		t.Fatal("rearranged match: state, kick-off and version")
	}
}

func TestMatchStateRearrangeClearsAutoMailsPG(t *testing.T) {
	e := openPG(t)
	l := e.seedLeague("2026/27", 2)
	m := e.seedPastMatch(l, 0, 1)
	for _, k := range []string{"morning", "after", "resend"} {
		e.must(`INSERT INTO fx_mail_queue (match_id, side_id, kind, due_at, status) VALUES ($1, $2, $3, now(), 'sent') RETURNING id`, m, l.sides[0], k)
	}
	if ok, err := storeMatchState(m, "postponed", "waterlogged", nil); err != nil || !ok {
		t.Fatalf("postponed: %v, %v", ok, err)
	}
	if n := e.count(`SELECT count(*) FROM fx_mail_queue WHERE match_id = $1`, m); n != 3 {
		t.Fatalf("postponing without a new date must keep the rows, have %d", n)
	}
	ko := time.Now().Add(7 * 24 * time.Hour).UTC().Truncate(time.Second)
	if ok, err := storeMatchState(m, "scheduled", "", &ko); err != nil || !ok {
		t.Fatalf("scheduled: %v, %v", ok, err)
	}
	if n := e.count(`SELECT count(*) FROM fx_mail_queue WHERE match_id = $1 AND kind IN ('morning', 'after')`, m); n != 0 {
		t.Fatalf("%d morning/after rows left after the kick-off changed", n)
	}
	if n := e.count(`SELECT count(*) FROM fx_mail_queue WHERE match_id = $1 AND kind = 'resend'`, m); n != 1 {
		t.Fatal("the resend row must stay")
	}
}

func TestResultKeyRacePG(t *testing.T) {
	e := openPG(t)
	cachedKey = nil
	t.Cleanup(func() { cachedKey = nil })
	// Two instances with different candidates: the first stored one wins.
	first, err := storeResultKey()
	if err != nil {
		t.Fatal(err)
	}
	second, err := storeResultKey()
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("second candidate replaced the stored key")
	}
	if n := e.count(`SELECT count(*) FROM fx_secrets WHERE name = $1`, resultKeyName); n != 1 {
		t.Fatalf("%d key rows, want 1", n)
	}
	key, err := resultKey()
	if err != nil || len(key) != 32 {
		t.Fatalf("resultKey: %d bytes, %v", len(key), err)
	}
}

func TestOffReportOncePG(t *testing.T) {
	e := openPG(t)
	l := e.seedLeague("2026/27", 2)
	m := e.seedPastMatch(l, 0, 1)
	hash := e.seedToken("off-link", m, l.sides[0], "1 day")
	claim := tokenClaim{MatchID: m, SideID: l.sides[0]}
	for i, want := range []bool{true, false} {
		got, err := storeOffReport(claim, hash, "pitch flooded")
		if err != nil || got != want {
			t.Fatalf("post %d: stored %v, err %v, want %v", i+1, got, err, want)
		}
	}
	if n := e.count(`SELECT count(*) FROM fx_results WHERE match_id = $1 AND off_reason IS NOT NULL`, m); n != 1 {
		t.Fatalf("%d off rows, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM fx_result_tokens WHERE token_hash = $1 AND off_at IS NOT NULL AND used_at IS NULL`, hash); n != 1 {
		t.Fatal("token must carry off_at and stay unused")
	}
	// the real result still goes through
	stored, err := storeLinkResult(claim, hash, resultInput{HomeScore: intp(1), AwayScore: intp(0), Outcome: "home"})
	if err != nil || !stored {
		t.Fatalf("result after off report: %v, %v", stored, err)
	}
}

func TestOffReportAfterResultPG(t *testing.T) {
	e := openPG(t)
	l := e.seedLeague("2026/27", 2)
	m := e.seedPastMatch(l, 0, 1)
	hash := e.seedToken("off-link", m, l.sides[0], "1 day")
	claim := tokenClaim{MatchID: m, SideID: l.sides[0]}
	if stored, err := storeLinkResult(claim, hash, resultInput{HomeScore: intp(1), AwayScore: intp(0), Outcome: "home"}); err != nil || !stored {
		t.Fatalf("result: %v, %v", stored, err)
	}
	if got, err := storeOffReport(claim, hash, "late"); err != nil || got {
		t.Fatalf("off report after a result: %v, %v", got, err)
	}
	if n := e.count(`SELECT count(*) FROM fx_results WHERE match_id = $1 AND off_reason IS NOT NULL`, m); n != 0 {
		t.Fatalf("%d off rows, want 0", n)
	}
}

func TestOffReportParallelPG(t *testing.T) {
	e := openPG(t)
	l := e.seedLeague("2026/27", 2)
	m := e.seedPastMatch(l, 0, 1)
	hash := e.seedToken("off-link", m, l.sides[0], "1 day")
	claim := tokenClaim{MatchID: m, SideID: l.sides[0]}
	var wg sync.WaitGroup
	start := make(chan struct{})
	var mu sync.Mutex
	stored := 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			got, err := storeOffReport(claim, hash, "pitch flooded")
			if err != nil {
				t.Error(err)
			}
			if got {
				mu.Lock()
				stored++
				mu.Unlock()
			}
		}()
	}
	close(start)
	wg.Wait()
	if n := e.count(`SELECT count(*) FROM fx_results WHERE match_id = $1 AND off_reason IS NOT NULL`, m); stored != 1 || n != 1 {
		t.Fatalf("stored %d, rows %d, want 1 and 1", stored, n)
	}
}

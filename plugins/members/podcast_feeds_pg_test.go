package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Real-Postgres run of the private feed statements. It skips when
// MEMBERS_TEST_DATABASE_URL is unset (newsletter_pg_test.go).

// seedFeedMember inserts an active member and returns the id.
func seedFeedMember(t *testing.T, e *pgEnv, email string) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO members (email, status, source, added_by) VALUES ($1, 'active', '', 'form')`, email)
	var rows []int64
	if err := dbJSON(`SELECT jsonb_build_array((SELECT id FROM members WHERE email = $1::text))`, &rows, email); err != nil || len(rows) != 1 {
		t.Fatalf("member id: %v %v", rows, err)
	}
	return rows[0]
}

// seedFeedToken inserts a token row for the member and returns its id.
func seedFeedToken(t *testing.T, e *pgEnv, member int64, tag string, created time.Time, revoked *time.Time) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO podcast_tokens (member_id, nonce, token_hash, created_at, revoked_at) VALUES ($1::bigint, $2, $3, $4::timestamptz, $5::timestamptz)`,
		member, strings.Repeat("a", 32), strings.Repeat(tag, 64), created, revoked)
	var rows []int64
	if err := dbJSON(`SELECT jsonb_build_array((SELECT id FROM podcast_tokens WHERE token_hash = $1::text))`, &rows, strings.Repeat(tag, 64)); err != nil || len(rows) != 1 {
		t.Fatalf("token id: %v %v", rows, err)
	}
	return rows[0]
}

// countFeedRows returns the number of rows of a table that match where.
func countFeedRows(t *testing.T, table, where string, args ...any) int {
	t.Helper()
	var n int
	if err := dbJSON(`SELECT to_jsonb(count(*)) FROM `+table+` WHERE `+where, &n, args...); err != nil {
		t.Fatal(err)
	}
	return n
}

// Erasing a member deletes their feed link and its counters through the
// foreign keys.
func TestPodcastFeedEraseCascadePG(t *testing.T) {
	e := openPG(t)
	clock := time.Date(2027, 4, 1, 12, 0, 0, 0, time.UTC)
	useClock(t, clock)
	m := seedFeedMember(t, e, "erase@example.com")
	tok := seedFeedToken(t, e, m, "b", clock, nil)
	for _, app := range []string{"aa", "bb", "cc"} {
		seed(t, e, `INSERT INTO podcast_fetches (token_id, day, app, n) VALUES ($1::bigint, '2027-03-30', $2, 1)`, tok, app)
	}
	if countFeedRows(t, "podcast_fetches", "token_id = $1::bigint", tok) != 3 {
		t.Fatal("fixture rows missing")
	}
	if err := dbExec(sqlEraseMember, m); err != nil {
		t.Fatal(err)
	}
	if n := countFeedRows(t, "podcast_tokens", "member_id = $1::bigint", m); n != 0 {
		t.Errorf("%d tokens left", n)
	}
	if n := countFeedRows(t, "podcast_fetches", "token_id = $1::bigint", tok); n != 0 {
		t.Errorf("%d fetch rows left", n)
	}
}

// A fetch counts per (day, app), stamps the link, stores nothing else and a
// link used by more than six apps in a week is flagged as shared.
func TestPodcastFeedFetchAndSharedPG(t *testing.T) {
	e := openPG(t)
	clock := time.Date(2027, 4, 1, 12, 0, 0, 0, time.UTC)
	useClock(t, clock)
	m := seedFeedMember(t, e, "fetch@example.com")
	tok := seedFeedToken(t, e, m, "c", clock.AddDate(0, 0, -10), nil)

	// Only one live link per member: the second insert is a no-op.
	n, err := dbExecN(sqlFeedTokenInsert, m, strings.Repeat("d", 32), strings.Repeat("d", 64), clock)
	if err != nil || n != 0 {
		t.Fatalf("second live insert: %d %v", n, err)
	}

	day := clock.Format(time.DateOnly)
	for i := 0; i < 2; i++ {
		if err := dbExec(sqlFeedFetch, tok, day, "abc123abc123", clock); err != nil {
			t.Fatal(err)
		}
	}
	var got []struct {
		N    int       `json:"n"`
		Last time.Time `json:"last"`
	}
	if err := dbJSON(`SELECT jsonb_build_array(jsonb_build_object('n', (SELECT n FROM podcast_fetches WHERE token_id = $1::bigint), `+
		`'last', (SELECT last_fetch_at FROM podcast_tokens WHERE id = $1::bigint)))`, &got, tok); err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	if got[0].N != 2 || !got[0].Last.Equal(clock) {
		t.Fatalf("fetch row: %+v", got[0])
	}

	var cols []string
	if err := dbJSON(`SELECT coalesce(jsonb_agg(column_name::text ORDER BY column_name), '[]'::jsonb) FROM information_schema.columns `+
		`WHERE table_schema = current_schema() AND table_name = 'podcast_fetches'`, &cols); err != nil {
		t.Fatal(err)
	}
	if strings.Join(cols, ",") != "app,day,n,token_id" {
		t.Fatalf("podcast_fetches columns: %v", cols)
	}

	list := func() (shared, active int) {
		var out struct {
			Active int `json:"active"`
			Shared int `json:"shared"`
		}
		since := clock.AddDate(0, 0, 1-feedSharedDays).Format(time.DateOnly)
		if err := dbJSON(sqlFeedOwnerList, &out, since, feedSharedApps); err != nil {
			t.Fatal(err)
		}
		return out.Shared, out.Active
	}
	if shared, active := list(); shared != 0 || active != 1 {
		t.Fatalf("before: shared %d active %d", shared, active)
	}
	for i := 0; i < 6; i++ { // seven apps in all
		if err := dbExec(sqlFeedFetch, tok, clock.AddDate(0, 0, -i).Format(time.DateOnly), fmt.Sprintf("app%d", i), clock); err != nil {
			t.Fatal(err)
		}
	}
	if shared, _ := list(); shared != 1 {
		t.Fatalf("seven apps: shared %d", shared)
	}
}

// The clean-up drops counters older than 90 days and revoked links older than
// 90 days with their counters, and keeps the rest.
func TestPodcastFeedPrunePG(t *testing.T) {
	e := openPG(t)
	clock := time.Date(2027, 4, 1, 12, 0, 0, 0, time.UTC)
	useClock(t, clock)
	live := seedFeedToken(t, e, seedFeedMember(t, e, "live@example.com"), "e", clock.AddDate(0, 0, -200), nil)
	for _, back := range []int{91, 89} {
		seed(t, e, `INSERT INTO podcast_fetches (token_id, day, app, n) VALUES ($1::bigint, $2::date, 'aa', 1)`, live, clock.AddDate(0, 0, -back).Format(time.DateOnly))
	}
	old := clock.AddDate(0, 0, -91)
	recent := clock.AddDate(0, 0, -89)
	gone := seedFeedToken(t, e, seedFeedMember(t, e, "gone@example.com"), "f", clock.AddDate(0, 0, -200), &old)
	kept := seedFeedToken(t, e, seedFeedMember(t, e, "kept@example.com"), "1", clock.AddDate(0, 0, -200), &recent)
	seed(t, e, `INSERT INTO podcast_fetches (token_id, day, app, n) VALUES ($1::bigint, $3::date, 'aa', 1), ($2::bigint, $3::date, 'aa', 1)`, gone, kept, clock.AddDate(0, 0, -89).Format(time.DateOnly))

	prunePodcastFeeds(2 * time.Second)

	if n := countFeedRows(t, "podcast_fetches", "token_id = $1::bigint", live); n != 1 {
		t.Errorf("live link has %d counters, want the 89-day one", n)
	}
	if n := countFeedRows(t, "podcast_tokens", "id = $1::bigint", gone); n != 0 {
		t.Error("revoked link older than 90 days kept")
	}
	if n := countFeedRows(t, "podcast_fetches", "token_id = $1::bigint", gone); n != 0 {
		t.Error("counters of the deleted link kept")
	}
	if countFeedRows(t, "podcast_tokens", "id = $1::bigint", kept) != 1 || countFeedRows(t, "podcast_fetches", "token_id = $1::bigint", kept) != 1 {
		t.Error("link revoked 89 days ago must stay")
	}
}

// The member's export holds the feed's dates and fetch days and nothing that
// would rebuild the link.
func TestPodcastFeedExportPG(t *testing.T) {
	e := openPG(t)
	clock := time.Date(2027, 4, 1, 12, 0, 0, 0, time.UTC)
	useClock(t, clock)
	m := seedFeedMember(t, e, "export@example.com")
	tok := seedFeedToken(t, e, m, "9", clock.AddDate(0, 0, -5), nil)
	seed(t, e, `INSERT INTO podcast_fetches (token_id, day, app, n) VALUES ($1::bigint, '2027-03-30', 'aa', 2), ($1::bigint, '2027-03-30', 'bb', 1), ($1::bigint, '2027-03-31', 'aa', 4)`, tok)

	var doc map[string]json.RawMessage
	if err := dbJSON(sqlExportMe, &doc, m); err != nil {
		t.Fatal(err)
	}
	var feed []struct {
		CreatedAt time.Time  `json:"created_at"`
		RevokedAt *time.Time `json:"revoked_at"`
		FetchDays []struct {
			Day     string `json:"day"`
			Fetches int    `json:"fetches"`
		} `json:"fetch_days"`
	}
	if err := json.Unmarshal(doc["podcast_feed"], &feed); err != nil || len(feed) != 1 {
		t.Fatalf("podcast_feed: %s %v", doc["podcast_feed"], err)
	}
	f := feed[0]
	if f.RevokedAt != nil || len(f.FetchDays) != 2 || f.FetchDays[0].Day != "2027-03-30" || f.FetchDays[0].Fetches != 3 || f.FetchDays[1].Fetches != 4 {
		t.Fatalf("podcast_feed: %+v", f)
	}
	raw, _ := json.Marshal(doc)
	for _, bad := range []string{"token_hash", "nonce", strings.Repeat("9", 64), strings.Repeat("a", 32)} {
		if strings.Contains(string(raw), bad) {
			t.Errorf("export contains %.12q", bad)
		}
	}
}

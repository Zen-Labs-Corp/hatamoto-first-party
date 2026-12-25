package main

import "testing"

// pgVersionStep runs a write and checks that the schedule version moved.
func pgVersionStep(t *testing.T, name, prev string, write func() error) string {
	t.Helper()
	if err := write(); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	v := scheduleVersion()
	if v == "" || v == prev {
		t.Fatalf("%s: version %q did not move from %q", name, v, prev)
	}
	if again := scheduleVersion(); again != v {
		t.Fatalf("%s: version changed without a write: %q then %q", name, v, again)
	}
	return v
}

// The schedule version moves on every write that changes the public schedule:
// a session upsert, a speaker rename, and both deletes. The cache follows it.
func TestPGScheduleVersionMoves(t *testing.T) {
	openPG(t)
	resetScheduleCache()
	t.Cleanup(resetScheduleCache)

	v0 := scheduleVersion()
	if v0 == "" {
		t.Fatal("empty tables give no version")
	}
	const sid, pid = "11111111-2222-3333-4444-555555555555", "66666666-7777-8888-9999-000000000000"
	day, start, end := "2026-06-03", 600, 660
	session := sessionRow{EntryID: sid, Slug: "talk", Title: "Talk", Day: &day, StartMin: &start, EndMin: &end, Kind: "session", SpeakerIDs: []string{pid}}

	v1 := pgVersionStep(t, "session upsert", v0, func() error { return upsertSessions([]sessionRow{session}) })
	v2 := pgVersionStep(t, "speaker insert", v1, func() error {
		return upsertSpeakers([]speakerRow{{EntryID: pid, Slug: "ann", Name: "Ann", URL: "https://example.org/ann"}})
	})
	rows, _, err := loadSchedule()
	if err != nil || len(rows) != 1 || len(rows[0].Speakers) != 1 || rows[0].Speakers[0].Name != "Ann" {
		t.Fatalf("first load: rows=%+v err=%v", rows, err)
	}
	// A rename keeps both counts; only the newest updated_at moves, and it
	// comes from a new statement, hence a new now().
	v3 := pgVersionStep(t, "speaker rename", v2, func() error {
		return upsertSpeakers([]speakerRow{{EntryID: pid, Slug: "ann", Name: "Anna", URL: "https://example.org/ann"}})
	})
	rows, _, err = loadSchedule()
	if err != nil || len(rows) != 1 || rows[0].Speakers[0].Name != "Anna" {
		t.Fatalf("after the rename the cache must reload: rows=%+v err=%v", rows, err)
	}
	session.Title = "Talk, revised"
	v4 := pgVersionStep(t, "session update", v3, func() error { return upsertSessions([]sessionRow{session}) })
	v5 := pgVersionStep(t, "speaker delete", v4, func() error { return deleteIndexed(tableSpeakers, pid) })
	pgVersionStep(t, "session delete", v5, func() error { return deleteIndexed(tableSessions, sid) })
	if rows, _, err = loadSchedule(); err != nil || len(rows) != 0 {
		t.Fatalf("after the delete: rows=%+v err=%v", rows, err)
	}
}

// A write that commits late carries an older updated_at than the newest row.
// The version must still move (a max() would not).
func TestPGScheduleVersionMovesOnOlderUpdatedAt(t *testing.T) {
	openPG(t)
	resetScheduleCache()
	t.Cleanup(resetScheduleCache)

	const a, b = "11111111-2222-3333-4444-555555555555", "66666666-7777-8888-9999-000000000000"
	day, start, end := "2026-06-03", 600, 660
	mk := func(id, slug string) sessionRow {
		return sessionRow{EntryID: id, Slug: slug, Title: slug, Day: &day, StartMin: &start, EndMin: &end, Kind: "session"}
	}
	if err := upsertSessions([]sessionRow{mk(a, "a"), mk(b, "b")}); err != nil {
		t.Fatal(err)
	}
	v0 := scheduleVersion()
	// Row a is rewritten with a time older than every other row, as a
	// statement that started early and committed last would.
	if err := dbExec(`UPDATE idx_sessions SET title = 'a late', updated_at = '2000-01-01T00:00:00Z' WHERE entry_id = $1`, a); err != nil {
		t.Fatal(err)
	}
	if v1 := scheduleVersion(); v1 == "" || v1 == v0 {
		t.Fatalf("version %q did not move from %q after a write with an older updated_at", v1, v0)
	}
}

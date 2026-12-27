package main

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"sort"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

// fakeRow is one fx_matches row of the fake store.
type fakeRow struct {
	syncRow
	sync     string // create, update, delete, none, error
	lease    time.Time
	attempts int
	errCode  string
}

type fakeStore struct {
	clk          *clock
	rows         map[int64]*fakeRow
	failRecord   int // recordCreated fails this many times
	claimedCalls int
}

func newFakeStore(clk *clock) *fakeStore { return &fakeStore{clk: clk, rows: map[int64]*fakeRow{}} }

func (s *fakeStore) add(id int64, op, home, away string) *fakeRow {
	v := matchView{HomeName: home, AwayName: away, Kickoff: time.Date(2026, 12, 13, 14, 0, 0, 0, time.UTC)}
	r := &fakeRow{syncRow: syncRow{ID: id, Op: op, Version: 1, View: v, Slug: matchSlug(v, time.UTC)}, sync: op}
	s.rows[id] = r
	return r
}

func (s *fakeStore) claim(max int) ([]syncRow, error) {
	ids := []int64{}
	for id, r := range s.rows {
		pending := r.sync == "create" || r.sync == "update" || r.sync == "delete"
		if pending && !r.lease.After(s.clk.now()) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	if len(ids) > max {
		ids = ids[:max]
	}
	out := []syncRow{}
	for _, id := range ids {
		r := s.rows[id]
		r.lease = s.clk.now().Add(2 * time.Minute)
		sr := r.syncRow
		sr.Op = r.sync
		out = append(out, sr)
	}
	return out, nil
}

func (s *fakeStore) markTrying(id int64) error {
	r, ok := s.rows[id]
	if !ok {
		return errRowGone
	}
	r.Tried = true
	return nil
}

// deleteMatch mirrors the delete route: an unwritten, unclaimed row goes, any
// other row is marked for the engine.
func (s *fakeStore) deleteMatch(id int64) {
	r := s.rows[id]
	if r.EntityID == "" && !r.Tried && !r.lease.After(s.clk.now()) {
		delete(s.rows, id)
		return
	}
	r.sync, r.attempts = "delete", 0
}

func (s *fakeStore) held(entityID string) (bool, error) {
	for _, r := range s.rows {
		if r.EntityID == entityID {
			return true, nil
		}
	}
	return false, nil
}

func (s *fakeStore) recordCreated(id int64, entityID string, version int) error {
	if s.failRecord > 0 {
		s.failRecord--
		return errors.New("db down")
	}
	r, ok := s.rows[id]
	if !ok {
		return errRowGone
	}
	r.EntityID, r.lease, r.attempts, r.errCode = entityID, time.Time{}, 0, ""
	if r.sync != "delete" {
		r.sync = "update"
		if r.Version == version {
			r.sync = "none"
		}
	}
	return nil
}

func (s *fakeStore) markSynced(id int64, version int) error {
	r := s.rows[id]
	r.lease = time.Time{}
	if r.Version == version && r.sync == "update" {
		r.sync, r.attempts, r.errCode = "none", 0, ""
	}
	return nil
}

func (s *fakeStore) removeRow(id int64) error {
	if s.rows[id].sync == "delete" {
		delete(s.rows, id)
	}
	return nil
}

func (s *fakeStore) release(ids []int64) error {
	for _, id := range ids {
		s.rows[id].lease = time.Time{}
	}
	return nil
}

func (s *fakeStore) failRow(id int64, code string) error {
	r := s.rows[id]
	r.attempts++
	r.errCode, r.lease = code, time.Time{}
	if r.attempts >= maxRetries {
		r.sync = "error"
	}
	return nil
}

// limiterHost is an entry host behind a token bucket: burst 20, 1 token a second.
type limiterHost struct {
	clk        *clock
	tokens     float64
	last       time.Time
	entries    map[string]string // id -> slug
	next       int
	writes     int // since the last reset
	failRemove int
	failWith   string // every create/update fails with this host code
	onUpdate   func()
	onCreate   func()
	calls      int
}

func newLimiterHost(clk *clock) *limiterHost {
	return &limiterHost{clk: clk, tokens: 20, last: clk.now(), entries: map[string]string{}}
}

func (h *limiterHost) take() error {
	h.calls++
	h.tokens = min(20, h.tokens+h.clk.now().Sub(h.last).Seconds())
	h.last = h.clk.now()
	if h.tokens < 1 {
		return &sdk.HostError{Code: sdk.ErrRateLimited}
	}
	h.tokens--
	h.writes++
	return nil
}

func (h *limiterHost) slugTaken(s string) bool {
	for _, v := range h.entries {
		if v == s {
			return true
		}
	}
	return false
}

func (h *limiterHost) create(name, slug string, attrs jsontext.Value) (entityRef, error) {
	if err := h.take(); err != nil {
		return entityRef{}, err
	}
	if h.failWith != "" {
		return entityRef{}, &sdk.HostError{Code: h.failWith}
	}
	if h.onCreate != nil {
		h.onCreate()
	}
	got := slug
	for n := 2; h.slugTaken(got); n++ {
		got = fmt.Sprintf("%s-%d", slug, n)
	}
	h.next++
	id := fmt.Sprintf("e%d", h.next)
	h.entries[id] = got
	return entityRef{id, got}, nil
}

func (h *limiterHost) update(id, name string, attrs jsontext.Value) error {
	if err := h.take(); err != nil {
		return err
	}
	if h.onUpdate != nil {
		h.onUpdate()
	}
	if h.failWith != "" {
		return &sdk.HostError{Code: h.failWith}
	}
	return nil
}

func (h *limiterHost) remove(id string) error {
	if err := h.take(); err != nil {
		return err
	}
	if h.failRemove > 0 {
		h.failRemove--
		return &sdk.HostError{Code: sdk.ErrInternal}
	}
	delete(h.entries, id) // an unknown id is not an error
	return nil
}

func (h *limiterHost) bySlug(slug string) (entityRef, bool, error) {
	ids := make([]string, 0, len(h.entries))
	for id := range h.entries {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if h.entries[id] == slug {
			return entityRef{id, slug}, true, nil
		}
	}
	return entityRef{}, false, nil
}

func countPending(s *fakeStore) int {
	n := 0
	for _, r := range s.rows {
		if r.sync == "create" || r.sync == "update" || r.sync == "delete" {
			n++
		}
	}
	return n
}

func TestSyncBatch132(t *testing.T) {
	clk := &clock{time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	st, h := newFakeStore(clk), newLimiterHost(clk)
	for i := 1; i <= 132; i++ {
		st.add(int64(i), "create", fmt.Sprintf("Home %d", i), fmt.Sprintf("Away %d", i))
	}
	start := clk.now()
	for calls := 0; countPending(st) > 0; calls++ {
		if calls > 30 {
			t.Fatal("did not finish")
		}
		h.writes = 0
		res, err := syncBatch(st, h, time.UTC, clk.now)
		if err != nil {
			t.Fatal(err)
		}
		if h.writes > batchMax || res.Written > batchMax {
			t.Fatalf("call wrote %d entries (result %d), max %d", h.writes, res.Written, batchMax)
		}
		clk.advance(20 * time.Second) // the UI poll
	}
	if elapsed := clk.now().Sub(start); elapsed >= 4*time.Minute {
		t.Fatalf("took %v, want under 4m", elapsed)
	}
	if len(h.entries) != 132 {
		t.Fatalf("%d entries, want 132", len(h.entries))
	}
	seen := map[string]bool{}
	for id, r := range st.rows {
		if r.sync != "none" || r.EntityID == "" || seen[r.EntityID] {
			t.Fatalf("row %d: sync %q entity %q", id, r.sync, r.EntityID)
		}
		seen[r.EntityID] = true
	}
}

func TestSyncBatchBurst(t *testing.T) {
	clk := &clock{time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	st, h := newFakeStore(clk), newLimiterHost(clk)
	for i := 1; i <= 40; i++ {
		st.add(int64(i), "create", fmt.Sprintf("H%d", i), fmt.Sprintf("A%d", i))
	}
	first, err := syncBatch(st, h, time.UTC, clk.now) // the poll
	if err != nil || first.Written != 15 || first.Limited {
		t.Fatalf("first = %+v, %v", first, err)
	}
	second, err := syncBatch(st, h, time.UTC, clk.now) // the cron, same second
	if err != nil {
		t.Fatal(err)
	}
	if !second.Limited || second.Written != 5 || h.writes != 20 {
		t.Fatalf("second = %+v, host writes %d; want 5 written, limited, 20 in all", second, h.writes)
	}
	for id, r := range st.rows {
		if r.attempts != 0 || r.errCode != "" {
			t.Fatalf("row %d counted an attempt (%d, %q)", id, r.attempts, r.errCode)
		}
		if r.sync == "create" && r.lease.After(clk.now()) {
			t.Fatalf("row %d still leased after a limited batch", id)
		}
	}
}

func TestSyncBatchCrashAdopts(t *testing.T) {
	clk := &clock{time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	st, h := newFakeStore(clk), newLimiterHost(clk)
	st.add(1, "create", "Home", "Away")
	st.failRecord, h.failRemove = 1, 1 // the store dies after the create and the cleanup fails too
	if _, err := syncBatch(st, h, time.UTC, clk.now); err != nil {
		t.Fatal(err)
	}
	if len(h.entries) != 1 || st.rows[1].EntityID != "" || !st.rows[1].Tried {
		t.Fatalf("after crash: %d entries, row %+v", len(h.entries), st.rows[1])
	}
	clk.advance(3 * time.Minute) // restart; leases are gone
	if _, err := syncBatch(st, h, time.UTC, clk.now); err != nil {
		t.Fatal(err)
	}
	if len(h.entries) != 1 || st.rows[1].EntityID == "" || st.rows[1].sync != "none" {
		t.Fatalf("after restart: %d entries, row %+v", len(h.entries), st.rows[1])
	}
}

func TestSyncBatchSameSlugTwice(t *testing.T) {
	clk := &clock{time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	st, h := newFakeStore(clk), newLimiterHost(clk)
	st.add(1, "create", "Home", "Away")
	st.add(2, "create", "Home", "Away")
	if _, err := syncBatch(st, h, time.UTC, clk.now); err != nil {
		t.Fatal(err)
	}
	s := st.rows[1].Slug
	if h.entries[st.rows[1].EntityID] != s || h.entries[st.rows[2].EntityID] != s+"-2" {
		t.Fatalf("slugs %v", h.entries)
	}

	// Adoption: row 3 has the same slug and an earlier create died; the entries
	// at S and S-2 belong to rows 1 and 2, so it takes the one at S-3.
	h.next++
	orphan := fmt.Sprintf("e%d", h.next)
	h.entries[orphan] = s + "-3"
	r3 := st.add(3, "create", "Home", "Away")
	r3.Tried = true
	if _, err := syncBatch(st, h, time.UTC, clk.now); err != nil {
		t.Fatal(err)
	}
	if r3.EntityID != orphan || len(h.entries) != 3 {
		t.Fatalf("row 3 entity %q, %d entries; want %q adopted", r3.EntityID, len(h.entries), orphan)
	}
}

func TestSyncBatchUpdateRace(t *testing.T) {
	clk := &clock{time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	st, h := newFakeStore(clk), newLimiterHost(clk)
	r := st.add(1, "update", "Home", "Away")
	r.EntityID = "e1"
	h.onUpdate = func() { r.Version++ } // an edit lands while the write is out
	if _, err := syncBatch(st, h, time.UTC, clk.now); err != nil {
		t.Fatal(err)
	}
	if r.sync != "update" {
		t.Fatalf("sync = %q, want update", r.sync)
	}
	h.onUpdate = nil
	if _, err := syncBatch(st, h, time.UTC, clk.now); err != nil || r.sync != "none" {
		t.Fatalf("second pass: sync %q, %v", r.sync, err)
	}
}

func TestSyncBatchDeleteNotFound(t *testing.T) {
	clk := &clock{time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	st, h := newFakeStore(clk), newLimiterHost(clk)
	st.add(1, "delete", "Home", "Away").EntityID = "ghost"
	st.add(2, "delete", "Home", "Away") // never written: no entity call
	if _, err := syncBatch(st, h, time.UTC, clk.now); err != nil {
		t.Fatal(err)
	}
	if len(st.rows) != 0 || h.calls != 1 {
		t.Fatalf("%d rows left, %d host calls", len(st.rows), h.calls)
	}
}

func TestSyncBatchErrorState(t *testing.T) {
	clk := &clock{time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	st, h := newFakeStore(clk), newLimiterHost(clk)
	r := st.add(1, "update", "Home", "Away")
	r.EntityID = "e1"
	h.failWith = sdk.ErrInvalidArgument
	for i := 0; i < maxRetries; i++ {
		if _, err := syncBatch(st, h, time.UTC, clk.now); err != nil {
			t.Fatal(err)
		}
	}
	if r.sync != "error" || r.errCode != sdk.ErrInvalidArgument || r.attempts != maxRetries {
		t.Fatalf("row = %+v", r)
	}
	before := h.calls
	if _, err := syncBatch(st, h, time.UTC, clk.now); err != nil || h.calls != before {
		t.Fatalf("an error row was retried (%d calls)", h.calls-before)
	}
}

func TestSyncBatchBudget(t *testing.T) {
	clk := &clock{time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	st, h := newFakeStore(clk), newLimiterHost(clk)
	for i := 1; i <= 5; i++ {
		st.add(int64(i), "create", fmt.Sprintf("H%d", i), "A")
	}
	ticks := 0
	slow := func() time.Time { ticks++; return clk.now().Add(time.Duration(ticks) * 4 * time.Second) }
	res, err := syncBatch(st, h, time.UTC, slow)
	if err != nil || res.Written >= 5 || res.Left == 0 {
		t.Fatalf("res = %+v, %v", res, err)
	}
	for _, r := range st.rows {
		if r.sync == "create" && r.lease.After(clk.now()) {
			t.Fatal("an unfinished row kept its lease")
		}
	}
}

// A row deleted while a batch holds its claim must not leave a published entry.
func TestDeleteOfClaimedRowLeavesNoOrphanEntry(t *testing.T) {
	clk := &clock{time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	st, h := newFakeStore(clk), newLimiterHost(clk)
	st.add(1, "create", "A", "B")
	st.add(2, "create", "C", "D")
	h.onCreate = func() {
		if len(h.entries) == 0 { // creating row 1: the owner deletes row 2
			st.deleteMatch(2)
		}
	}
	for i := 0; i < 4 && (countPending(st) > 0 || i == 0); i++ {
		if _, err := syncBatch(st, h, time.UTC, clk.now); err != nil {
			t.Fatal(err)
		}
		clk.advance(3 * time.Minute)
	}
	if len(st.rows) != 1 || len(h.entries) != 1 {
		t.Fatalf("%d rows, %d entries, want 1 and 1", len(st.rows), len(h.entries))
	}
	if st.rows[2] != nil {
		t.Fatal("deleted row is back")
	}
}

func TestSyncBatchBudgetArgument(t *testing.T) {
	clk := &clock{time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	st, h := newFakeStore(clk), newLimiterHost(clk)
	for i := 1; i <= 5; i++ {
		st.add(int64(i), "create", fmt.Sprintf("H%d", i), "A")
	}
	ticks := 0
	slow := func() time.Time { ticks++; return clk.now().Add(time.Duration(ticks) * time.Second) }
	res, err := syncBatchBudget(st, h, time.UTC, slow, cronSyncBudget)
	if err != nil || res.Written == 0 || res.Written >= 5 || res.Left == 0 {
		t.Fatalf("res = %+v, %v", res, err)
	}
}

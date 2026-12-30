package main

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// Real-Postgres tests for the call for proposals and the review: the
// per-email limit under concurrency, hashed edit tokens, anonymity over real
// rows, score upserts, the reveal record and retention. They skip when
// AGENDA_TEST_DATABASE_URL is unset (see pghost_test.go).

const (
	pgBobName  = "Bob Example"
	pgBobEmail = "bob@example.org"
	pgBobBio   = "Bob bio text"
	pgBobLink  = "https://bob.example.org"

	pgReviewSettings = `{"time_zone":"UTC","review_criteria":["Relevance","Clarity"],"tracks":[{"name":"Web"}],"formats":[{"name":"Talk","minutes":30}]}`
)

var (
	pgAda = []string{seedName, seedEmail, seedBio, seedLink}
	pgBob = []string{pgBobName, pgBobEmail, pgBobBio, pgBobLink}

	pgOwner  = &sdk.HTTPUser{ID: "owner-1", Role: "owner"}
	pgEditor = &sdk.HTTPUser{ID: "u1", Role: "editor"}
)

func (e *pgEnvT) use(raw string) {
	e.mu.Lock()
	e.settings = raw
	e.mu.Unlock()
}

// seedID runs fixture SQL that ends in RETURNING id and returns the id.
func seedID(t *testing.T, e *pgEnvT, sql string, args ...any) int64 {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := tx.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
		t.Fatalf("seedID: %v: %.80q", err, sql)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return id
}

// execErr runs one statement and returns its error (committed on success).
func execErr(e *pgEnvT, sql string, args ...any) error {
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// text returns the single text a query selects, in the test schema.
func text(t *testing.T, e *pgEnvT, sql string, args ...any) string {
	t.Helper()
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		t.Fatal(err)
	}
	var s string
	if err := tx.QueryRow(ctx, sql, args...).Scan(&s); err != nil {
		t.Fatalf("text: %v: %.80q", err, sql)
	}
	return s
}

func pgSpeaker(t *testing.T, e *pgEnvT, email, name, bio, link string) int64 {
	t.Helper()
	return seedID(t, e, `INSERT INTO speakers_map (email, name, bio, links) VALUES ($1, $2, $3, jsonb_build_array($4::text)) RETURNING id`, email, name, bio, link)
}

func pgProposal(t *testing.T, e *pgEnvT, speaker int64, title, status string, slot any) int64 {
	t.Helper()
	return seedID(t, e, `INSERT INTO proposals (speaker_id, slot, title, abstract, format, track, status) VALUES ($1, $2, $3, 'About it', 'Talk', 'Web', $4) RETURNING id`, speaker, slot, title, status)
}

func pgInput(email string) proposalInput {
	return proposalInput{Title: "A talk", Abstract: "About it", Format: "Talk", Name: "Pat Example", Email: email}
}

func TestPGPerEmailLimitRace(t *testing.T) {
	e := openPG(t)
	now := time.Date(2027, 2, 10, 6, 30, 0, 0, time.UTC)
	fixedClock(t, now)
	for i := 0; i < 20; i++ {
		email := "racer" + string(rune('a'+i)) + "@example.org"
		sp := pgSpeaker(t, e, email, "Racer", "", "https://example.org")
		pgProposal(t, e, sp, "one", "submitted", 1)
		pgProposal(t, e, sp, "two", "submitted", 2)

		var wg sync.WaitGroup
		start := make(chan struct{})
		ids, errs := make([]int64, 2), make([]error, 2)
		for g := 0; g < 2; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				ids[g], errs[g] = insertProposal(pgInput(email), 3, now)
			}()
		}
		close(start)
		wg.Wait()

		won := 0
		for g := range ids {
			switch {
			case errs[g] == nil && ids[g] > 0:
				won++
			case errors.Is(errs[g], errLimit) || errors.Is(errs[g], errBusy):
			default:
				t.Fatalf("round %d: id %d err %v", i, ids[g], errs[g])
			}
		}
		if won != 1 {
			t.Fatalf("round %d: %d posts won, want 1 (ids %v errs %v)", i, won, ids, errs)
		}
		if n := count(t, e, `SELECT count(*) FROM proposals WHERE speaker_id = $1 AND status <> 'withdrawn'`, sp); n != 3 {
			t.Fatalf("round %d: %d live proposals, want 3", i, n)
		}
	}
}

func TestPGWithdrawnFreesItsSlot(t *testing.T) {
	e := openPG(t)
	now := time.Date(2027, 2, 10, 6, 30, 0, 0, time.UTC)
	fixedClock(t, now)
	sp := pgSpeaker(t, e, "slot@example.org", "Slot", "", "https://example.org")
	pgProposal(t, e, sp, "one", "submitted", 1)
	pgProposal(t, e, sp, "two", "submitted", 2)
	if _, err := insertProposal(pgInput("slot@example.org"), 2, now); !errors.Is(err, errLimit) {
		t.Fatalf("at the limit: %v", err)
	}
	seed(t, e, `UPDATE proposals SET status = 'withdrawn' WHERE speaker_id = $1 AND slot = 2`, sp)
	id, err := insertProposal(pgInput("slot@example.org"), 2, now)
	if err != nil || id == 0 {
		t.Fatalf("after a withdrawal: %d %v", id, err)
	}
	if got := count(t, e, `SELECT slot FROM proposals WHERE id = $1`, id); got != 2 {
		t.Errorf("slot = %d, want the freed slot 2", got)
	}
}

func TestPGTokensHashed(t *testing.T) {
	e := openPG(t)
	e.use(`{"time_zone":"UTC","cfp_opens_at":"2027-02-01T09:00","cfp_closes_at":"2027-03-14T23:59","site_url":"https://example.org"}`)
	now := time.Date(2027, 2, 10, 6, 30, 0, 0, time.UTC)
	fixedClock(t, now)
	if _, err := insertProposal(pgInput("tok@example.org"), 3, now); err != nil {
		t.Fatal(err)
	}
	sendOutbox(now.Add(time.Minute))
	if len(e.mails) != 1 {
		t.Fatalf("%d mails sent, want 1", len(e.mails))
	}
	m := regexp.MustCompile(`token=([0-9a-f]{64})`).FindStringSubmatch(e.mails[0].Text)
	if m == nil {
		t.Fatalf("no token link in %q", e.mails[0].Text)
	}
	tok := m[1]
	if typ := text(t, e, `SELECT data_type FROM information_schema.columns WHERE table_schema = $1 AND table_name = 'tokens' AND column_name = 'hash'`, e.schema); typ != "bytea" {
		t.Errorf("tokens.hash is %s", typ)
	}
	if n := count(t, e, `SELECT count(*) FROM tokens WHERE hash = sha256(convert_to($1, 'UTF8'))`, tok); n != 1 {
		t.Errorf("rows keyed by sha256(token) = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tokens WHERE encode(hash, 'hex') = $1`, tok); n != 0 {
		t.Errorf("the raw token is stored: %d rows", n)
	}
	hash := tokenHashHex(tok)
	if v, err := loadEditable(hash, now); err != nil || v == nil {
		t.Fatalf("before the close: %v %v", v, err)
	}
	closes := time.Date(2027, 3, 14, 23, 59, 0, 0, time.UTC)
	if v, err := loadEditable(hash, closes.Add(-time.Second)); err != nil || v == nil {
		t.Errorf("just before the close: %v %v", v, err)
	}
	if v, err := loadEditable(hash, closes); err != nil || v != nil {
		t.Errorf("at the close: %v %v", v, err)
	}
}

func pgGet(path, pattern string, u *sdk.HTTPUser, pv map[string]string, q map[string][]string) sdk.HTTPResponse {
	res, _ := serve(adminReq(path, pattern, u, pv, q))
	return res
}

func pgPost(t *testing.T, path string, u *sdk.HTTPUser, body string) string {
	t.Helper()
	res, _ := serve(postJSON(path, u, body))
	if res.Status != 200 {
		t.Fatalf("POST %s as %s: %d %s", path, u.Role, res.Status, res.Body)
	}
	return res.Body
}

func pgAbsent(t *testing.T, where, body string, banned []string) {
	t.Helper()
	for _, b := range banned {
		if strings.Contains(body, b) {
			t.Errorf("%s shows %q", where, b)
		}
	}
}

// pgReads returns the body of every admin read route for both proposals.
func pgReads(t *testing.T, u *sdk.HTTPUser, a, b int64) map[string]string {
	t.Helper()
	out := map[string]string{}
	get := func(name, path, pattern string, pv map[string]string, q map[string][]string) {
		res := pgGet(path, pattern, u, pv, q)
		if res.Status != 200 {
			t.Fatalf("GET %s as %s: %d %s", name, u.Role, res.Status, res.Body)
		}
		out[name] = res.Body
	}
	get("overview", "/admin/overview", "/admin/overview", nil, nil)
	get("clashes", "/admin/clashes", "/admin/clashes", nil, nil)
	for _, v := range listViews {
		get("list "+v, "/admin/proposals", "/admin/proposals", nil, map[string][]string{"view": {v}})
	}
	for name, id := range map[string]int64{"detail A": a, "detail B": b} {
		sid := itoa(id)
		get(name, "/admin/proposal/"+sid, "/admin/proposal/{id}", map[string]string{"id": sid}, nil)
	}
	get("csv", "/admin/proposals.csv", "/admin/proposals.csv", nil, nil)
	return out
}

func TestPGAnonymousGrep(t *testing.T) {
	e := openPG(t)
	e.use(pgReviewSettings)
	fixedClock(t, time.Date(2027, 2, 10, 6, 30, 0, 0, time.UTC))
	spA := pgSpeaker(t, e, seedEmail, seedName, seedBio, seedLink)
	spB := pgSpeaker(t, e, pgBobEmail, pgBobName, pgBobBio, pgBobLink)
	a := pgProposal(t, e, spA, "Talk A", "submitted", 1)
	b := pgProposal(t, e, spB, "Talk B", "submitted", 1)
	all := append(append([]string{}, pgAda...), pgBob...)

	for _, u := range []*sdk.HTTPUser{pgOwner, pgEditor} {
		for _, id := range []int64{a, b} {
			sid := itoa(id)
			pgAbsent(t, "score response", pgPost(t, "/admin/score", u, `{"proposal_id":`+sid+`,"scores":{"Relevance":4,"Clarity":5}}`), all)
			pgAbsent(t, "comment response", pgPost(t, "/admin/comment", u, `{"proposal_id":`+sid+`,"body":"Looks good"}`), all)
		}
		for name, body := range pgReads(t, u, a, b) {
			pgAbsent(t, name+" as "+u.Role, body, all)
		}
	}

	// Revealing A shows A, and only A.
	pgAbsent(t, "reveal response", pgPost(t, "/admin/reveal", pgOwner, `{"proposal_id":`+itoa(a)+`}`), all)
	for _, u := range []*sdk.HTTPUser{pgOwner, pgEditor} {
		reads := pgReads(t, u, a, b)
		if !strings.Contains(reads["list all"], seedName) {
			t.Errorf("%s: the list does not show the revealed speaker: %s", u.Role, reads["list all"])
		}
		for _, w := range pgAda {
			if !strings.Contains(reads["detail A"], w) {
				t.Errorf("%s: detail A lacks %q", u.Role, w)
			}
		}
		for name, body := range reads {
			pgAbsent(t, name+" (B stays blind)", body, pgBob)
			if name == "csv" {
				pgAbsent(t, "csv after a reveal", body, all)
			}
		}
	}

	// With anonymous review off everything shows.
	e.use(`{"time_zone":"UTC","review_criteria":["Relevance","Clarity"],"anonymous_review":false}`)
	reads := pgReads(t, pgEditor, a, b)
	for _, w := range pgAda {
		if !strings.Contains(reads["detail A"], w) {
			t.Errorf("open review: detail A lacks %q", w)
		}
	}
	for _, w := range pgBob {
		if !strings.Contains(reads["detail B"], w) {
			t.Errorf("open review: detail B lacks %q", w)
		}
	}
	for _, w := range []string{seedName, seedEmail, pgBobName, pgBobEmail} {
		if !strings.Contains(reads["csv"], w) {
			t.Errorf("open review: csv lacks %q", w)
		}
	}
}

func TestPGScoreUpsert(t *testing.T) {
	e := openPG(t)
	e.use(pgReviewSettings)
	fixedClock(t, time.Date(2027, 2, 10, 6, 30, 0, 0, time.UTC))
	sp := pgSpeaker(t, e, seedEmail, seedName, seedBio, seedLink)
	a := pgProposal(t, e, sp, "Talk A", "submitted", 1)
	w := pgProposal(t, e, sp, "Gone", "withdrawn", nil)
	sid := itoa(a)
	u2 := &sdk.HTTPUser{ID: "u2", Role: "editor"}

	pgPost(t, "/admin/score", pgEditor, `{"proposal_id":`+sid+`,"scores":{"Relevance":4,"Clarity":5}}`)
	pgPost(t, "/admin/score", pgEditor, `{"proposal_id":`+sid+`,"scores":{"Relevance":2,"Clarity":3}}`)
	if n := count(t, e, `SELECT count(*) FROM scores WHERE proposal_id = $1 AND reviewer = 'u1'`, a); n != 2 {
		t.Fatalf("rows after a re-save = %d, want 2", n)
	}
	if r, c := count(t, e, `SELECT score FROM scores WHERE proposal_id = $1 AND reviewer = 'u1' AND criterion = 'Relevance'`, a),
		count(t, e, `SELECT score FROM scores WHERE proposal_id = $1 AND reviewer = 'u1' AND criterion = 'Clarity'`, a); r != 2 || c != 3 {
		t.Errorf("scores = %d, %d, want 2, 3", r, c)
	}

	pgPost(t, "/admin/score", u2, `{"proposal_id":`+sid+`,"scores":{"Relevance":4,"Clarity":4}}`)
	seed(t, e, `INSERT INTO scores (proposal_id, reviewer, criterion, score) VALUES ($1, 'u3', 'Old', 1)`, a)
	if n := count(t, e, `SELECT count(*) FROM scores WHERE proposal_id = $1 AND criterion <> 'Old'`, a); n != 4 {
		t.Fatalf("rows with two reviewers = %d, want 4", n)
	}
	var list struct {
		Proposals []struct {
			ID      int64    `json:"id"`
			Mean    *float64 `json:"mean"`
			Reviews int      `json:"reviews"`
		} `json:"proposals"`
	}
	res := pgGet("/admin/proposals", "/admin/proposals", pgOwner, nil, nil)
	if err := json.Unmarshal([]byte(res.Body), &list); err != nil || len(list.Proposals) != 1 {
		t.Fatalf("list: %v %s", err, res.Body)
	}
	if p := list.Proposals[0]; p.ID != a || p.Reviews != 2 || p.Mean == nil || *p.Mean != 3.25 {
		t.Errorf("list row = %+v (mean %v), want 2 reviews and mean 3.25; the stale criterion must not count", p, p.Mean)
	}

	if err := execErr(e, `INSERT INTO scores (proposal_id, reviewer, criterion, score) VALUES ($1, 'u9', 'Relevance', 6)`, a); err == nil {
		t.Error("a score of 6 was stored")
	}
	res, _ = serve(postJSON("/admin/score", pgEditor, `{"proposal_id":`+itoa(w)+`,"scores":{"Relevance":4,"Clarity":5}}`))
	if res.Status != 404 || count(t, e, `SELECT count(*) FROM scores WHERE proposal_id = $1`, w) != 0 {
		t.Errorf("withdrawn proposal: %d %s", res.Status, res.Body)
	}
	for _, bad := range []string{
		`{"proposal_id":` + sid + `,"scores":{"Relevance":6,"Clarity":5}}`,
		`{"proposal_id":` + sid + `,"scores":{"Relevance":4.5,"Clarity":5}}`,
		`{"proposal_id":` + sid + `,"scores":{"Relevance":4}}`,
		`{"proposal_id":` + sid + `,"scores":{"Relevance":4,"Clarity":5,"Style":3}}`,
	} {
		if res, _ := serve(postJSON("/admin/score", pgEditor, bad)); res.Status != 400 {
			t.Errorf("%s answered %d, want 400", bad, res.Status)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM scores WHERE reviewer = 'u1'`); n != 2 {
		t.Errorf("a refused score changed rows: %d", n)
	}
}

func TestPGRevealAudit(t *testing.T) {
	e := openPG(t)
	e.use(pgReviewSettings)
	t0 := time.Date(2027, 2, 10, 6, 30, 0, 0, time.UTC)
	fixedClock(t, t0)
	spA := pgSpeaker(t, e, seedEmail, seedName, seedBio, seedLink)
	spB := pgSpeaker(t, e, pgBobEmail, pgBobName, pgBobBio, pgBobLink)
	a := pgProposal(t, e, spA, "Talk A", "submitted", 1)
	b := pgProposal(t, e, spB, "Talk B", "submitted", 1)
	row := `SELECT concat_ws('|', COALESCE(outcome, 'NULL'), COALESCE(decided_by, 'NULL'), COALESCE(to_char(decided_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI'), 'NULL'),
  revealed_by, to_char(revealed_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI')) FROM decisions WHERE proposal_id = $1`

	pgPost(t, "/admin/reveal", pgOwner, `{"proposal_id":`+itoa(a)+`}`)
	if got, want := text(t, e, row, a), "NULL|NULL|NULL|owner-1|2027-02-10T06:30"; got != want {
		t.Fatalf("first reveal = %q, want %q", got, want)
	}
	if res, _ := serve(postJSON("/admin/reveal", pgEditor, `{"proposal_id":`+itoa(b)+`}`)); res.Status != 403 {
		t.Errorf("an editor revealed: %d", res.Status)
	}
	fixedClock(t, t0.Add(time.Hour))
	pgPost(t, "/admin/reveal", &sdk.HTTPUser{ID: "owner-2", Role: "owner"}, `{"proposal_id":`+itoa(a)+`}`)
	if got, want := text(t, e, row, a), "NULL|NULL|NULL|owner-1|2027-02-10T06:30"; got != want {
		t.Errorf("second reveal changed the record: %q", got)
	}

	// What a later decisions part does: upsert the outcome over the reveal.
	if err := execErr(e, `INSERT INTO decisions (proposal_id, outcome, decided_by, decided_at) VALUES ($1, 'accepted', 'owner-1', $2::timestamptz)
ON CONFLICT (proposal_id) DO UPDATE SET outcome = EXCLUDED.outcome, decided_by = EXCLUDED.decided_by, decided_at = EXCLUDED.decided_at`, a, "2027-02-11T08:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if got, want := text(t, e, row, a), "accepted|owner-1|2027-02-11T08:00|owner-1|2027-02-10T06:30"; got != want {
		t.Errorf("after a decision = %q, want %q", got, want)
	}

	if err := execErr(e, `INSERT INTO decisions (proposal_id) VALUES ($1)`, b); err == nil || !strings.Contains(err.Error(), "decisions_row_ck") {
		t.Errorf("an empty decisions row: %v", err)
	}
	if err := execErr(e, `INSERT INTO decisions (proposal_id, outcome) VALUES ($1, 'accepted')`, b); err == nil || !strings.Contains(err.Error(), "decisions_decided_ck") {
		t.Errorf("an outcome without who and when: %v", err)
	}
	if err := execErr(e, `INSERT INTO decisions (proposal_id, revealed_by) VALUES ($1, 'x')`, b); err == nil || !strings.Contains(err.Error(), "decisions_reveal_ck") {
		t.Errorf("half a reveal: %v", err)
	}
	seed(t, e, `DELETE FROM proposals WHERE id = $1`, a)
	if n := count(t, e, `SELECT count(*) FROM decisions WHERE proposal_id = $1`, a); n != 0 {
		t.Errorf("the decisions row survived its proposal: %d", n)
	}
}

func TestPGTidyRetention(t *testing.T) {
	e := openPG(t)
	e.use(`{"time_zone":"UTC","retention_months":6}`)
	seed(t, e, `INSERT INTO idx_sessions (entry_id, day, kind) VALUES ('s1', '2027-06-01', 'session')`)
	spW := pgSpeaker(t, e, "w@example.org", "Withdrawn", "", "https://example.org")
	spP := pgSpeaker(t, e, "p@example.org", "Kept", "", "https://example.org")
	pgSpeaker(t, e, "o@example.org", "Orphan", "", "https://example.org")
	w := pgProposal(t, e, spW, "Withdrawn", "withdrawn", 1)
	d := pgProposal(t, e, spP, "Declined", "declined", nil)
	p := pgProposal(t, e, spP, "Kept", "submitted", 1)
	for _, id := range []int64{w, d, p} {
		seed(t, e, `INSERT INTO scores (proposal_id, reviewer, criterion, score) VALUES ($1, 'u1', 'Relevance', 3)`, id)
		seed(t, e, `INSERT INTO comments (proposal_id, author, body) VALUES ($1, 'u1', 'note')`, id)
		seed(t, e, `INSERT INTO tokens (hash, proposal_id, purpose, expires_at) VALUES (sha256(convert_to($1::text, 'UTF8')), $2, 'edit', '2030-01-01')`, itoa(id), id)
		seed(t, e, `INSERT INTO outbox (mail, proposal_id) VALUES ('proposal-received', $1)`, id)
	}
	tables := []string{"proposals", "scores", "comments", "tokens", "outbox"}
	counts := func() (out []int64) {
		for _, tbl := range tables {
			out = append(out, count(t, e, `SELECT count(*) FROM `+tbl))
		}
		return out
	}

	tidy(time.Date(2027, 12, 1, 12, 0, 0, 0, time.UTC)) // before the cutoff, 2027-12-02
	for i, n := range counts() {
		if n != 3 {
			t.Errorf("%s before the cutoff = %d, want 3", tables[i], n)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM speakers_map`); n != 2 {
		t.Errorf("speakers before the cutoff = %d, want 2 (the orphan goes at once)", n)
	}

	tidy(time.Date(2027, 12, 2, 0, 0, 0, 0, time.UTC))
	for i, n := range counts() {
		if n != 1 {
			t.Errorf("%s after the cutoff = %d, want 1", tables[i], n)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM proposals WHERE id = $1 AND status = 'submitted'`, p); n != 1 {
		t.Error("the submitted proposal was deleted")
	}
	if n := count(t, e, `SELECT count(*) FROM speakers_map`); n != 1 {
		t.Errorf("speakers after the cutoff = %d, want 1", n)
	}
}

// A flood of receipts must not push a decision mail out of the first batch.
func TestPGMailReceiptsLast(t *testing.T) {
	e := openPG(t)
	sp := pgSpeaker(t, e, "ada@example.org", "Ada", "", "https://example.org")
	id := pgProposal(t, e, sp, "Talk", "declined", 1)
	seed(t, e, `INSERT INTO outbox (mail, proposal_id) SELECT 'proposal-received', $1 FROM generate_series(1, 25)`, id)
	seed(t, e, `INSERT INTO outbox (mail, proposal_id) VALUES ('decision-declined', $1)`, id)
	var rows []outboxRow
	if err := dbJSON(pendingMailSQL, &rows, mailMaxTries, mailBatch, true); err != nil {
		t.Fatal(err)
	}
	if len(rows) != mailBatch || rows[0].Mail != "decision-declined" {
		t.Fatalf("first batch has %d rows, first is %q", len(rows), rows[0].Mail)
	}
	for _, r := range rows[1:] {
		if r.Mail != "proposal-received" {
			t.Errorf("unexpected %q after the decision", r.Mail)
		}
	}
}

// The site cap is counted by the insert itself: once cfpNewPerHour proposals
// are younger than an hour the next one stores nothing and says so.
func TestPGSiteCapIsCountedInTheInsert(t *testing.T) {
	e := openPG(t)
	now := time.Date(2027, 2, 10, 6, 30, 0, 0, time.UTC)
	fixedClock(t, now)
	for i := 0; i < cfpNewPerHour-2; i++ {
		sp := pgSpeaker(t, e, "cap"+strconv.Itoa(i)+"@example.org", "Cap", "", "https://example.org")
		seedID(t, e, `INSERT INTO proposals (speaker_id, slot, title, abstract, format, track, created_at) VALUES ($1, 1, 't', 'a', 'Talk', 'Web', $2::timestamptz) RETURNING id`, sp, stamp(now.Add(-10*time.Minute)))
	}
	for i := 0; i < 2; i++ {
		if _, err := insertProposal(pgInput("ok"+strconv.Itoa(i)+"@example.org"), 3, now); err != nil {
			t.Fatalf("post %d under the cap: %v", i, err)
		}
	}
	if _, err := insertProposal(pgInput("over@example.org"), 3, now); !errors.Is(err, errFull) {
		t.Fatalf("post over the cap: err %v, want errFull", err)
	}
	if n := count(t, e, `SELECT count(*) FROM proposals`); n != cfpNewPerHour {
		t.Errorf("%d proposals, want %d", n, cfpNewPerHour)
	}
	if n := count(t, e, `SELECT count(*) FROM speakers_map WHERE email = 'over@example.org'`); n != 0 {
		t.Errorf("a refused post left %d speaker rows", n)
	}
	// an hour later the old ones no longer count
	if _, err := insertProposal(pgInput("later@example.org"), 3, now.Add(2*time.Hour)); err != nil {
		t.Errorf("an hour later: %v", err)
	}
}

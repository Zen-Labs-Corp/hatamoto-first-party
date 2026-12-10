package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

// commitBatch is how many rows one batch writes; commitBudget is the time one
// request spends (http_handle has 10 s).
const (
	commitBatch  = 500
	commitBudget = 8 * time.Second
	// commitTail is the time a batch needs left to be started.
	commitTail = 3000
	// deleteBatch is how many staged rows one statement removes at the end.
	deleteBatch = 5000
	// maxPlanAge is how old the Stripe read of a staged plan may be when the commit starts.
	maxPlanAge = 24 * time.Hour
)

// A batch is the next commitBatch rows after the run's cursor, as the window
// (chunk, line) in ($2, $3] .. ($4, $5]. Every statement below is repeatable:
// a batch cut short before the cursor moves runs again with the same end
// state, so a repeat changes nothing. The cursor is the last statement. Only
// this file writes members, consents, suppressions, labels and events for an
// import, and no statement here touches welcomes: imported members have
// added_by 'import', which the welcome rule skips.
const (
	// commitRows are the outcomes the commit writes or merges.
	commitRows = `('existing', 'existing_paid_found', 'free', 'comp', 'unsubscribed', 'paid_found', 'paid_missing', 'paid_unchecked')`
	// newRows are the ones that become a member.
	newRows = `('free', 'comp', 'unsubscribed', 'paid_found', 'paid_missing', 'paid_unchecked')`
	win     = `r.run_id = $1::text AND (r.chunk, r.line) > ($2::int, $3::int) AND (r.chunk, r.line) <= ($4::int, $5::int)`

	sqlCommitRun = `SELECT coalesce(jsonb_agg(jsonb_build_object('state', state, 'chunk', commit_chunk, 'line', commit_line, 'counts', counts)), '[]'::jsonb) ` +
		`FROM import_runs WHERE id = $1::text`

	// Staged plans the Stripe read of which is older than the bound. A subscription that changes after the read
	// gets an event no member matches yet, which is not kept, so a plan is only written while its read is fresh.
	sqlCommitStale = `SELECT jsonb_build_object('n', count(*)) FROM import_rows WHERE run_id = $1::text AND outcome IN ('paid_found', 'existing_paid_found') ` +
		`AND checked_at < $2::timestamptz ` +
		`AND (chunk, line) > ($3::int, $4::int)`

	// The end of the next batch, or nothing when no row is left.
	sqlCommitWindow = `SELECT coalesce(jsonb_agg(jsonb_build_object('chunk', chunk, 'line', line)), '[]'::jsonb) FROM (SELECT chunk, line FROM ` +
		`(SELECT chunk, line FROM import_rows WHERE run_id = $1::text AND (chunk, line) > ($2::int, $3::int) AND outcome IN ` + commitRows + ` ` +
		`ORDER BY chunk, line LIMIT $4::int) b ORDER BY chunk DESC, line DESC LIMIT 1) e`

	// A row of an address that came twice takes the stronger reason of its copies, so the
	// member, the consent and the suppression agree.
	sqlCommitMerge = `UPDATE import_rows r SET suppress = d.s FROM (SELECT k.chunk, k.line, ` +
		`CASE WHEN bool_or(o.suppress = 'bounce') THEN 'bounce' WHEN bool_or(o.suppress = 'unsubscribe') THEN 'unsubscribe' ELSE '' END AS s ` +
		`FROM import_rows k JOIN import_rows o ON o.run_id = k.run_id AND o.addr_hash = k.addr_hash AND o.outcome <> 'invalid' ` +
		`WHERE k.run_id = $1::text AND (k.chunk, k.line) > ($2::int, $3::int) AND (k.chunk, k.line) <= ($4::int, $5::int) AND k.outcome IN ` + newRows + ` ` +
		`GROUP BY k.chunk, k.line) d WHERE r.run_id = $1::text AND r.chunk = d.chunk AND r.line = d.line AND r.suppress <> d.s`

	// New members only: an address that is a member already is left alone. is_new marks the rows this run created.
	sqlCommitMembers = `WITH b AS (SELECT * FROM import_rows r WHERE ` + win + ` AND r.outcome IN ` + newRows + `), ` +
		`ins AS (INSERT INTO members (email, name, note, status, source, added_by, comp_until, created_at, confirmed_at, last_active_at) ` +
		`SELECT email, name, note, CASE WHEN suppress <> '' THEN 'unsubscribed' ELSE 'active' END, '', 'import', ` +
		`CASE WHEN outcome = 'comp' THEN comp_until END, $6::timestamptz, $6::timestamptz, $6::timestamptz FROM b ` +
		`ON CONFLICT (email) DO NOTHING RETURNING id, email) ` +
		`UPDATE import_rows r SET member_id = ins.id, is_new = true FROM ins WHERE ` + win + ` AND r.email = ins.email AND r.outcome IN ` + newRows

	// The member of every other row of the window (an existing one, or one made since the dry run).
	sqlCommitLink = `UPDATE import_rows r SET member_id = m.id FROM members m WHERE ` + win + ` AND r.member_id IS NULL AND r.outcome IN ` + commitRows + ` AND m.email = r.email`

	// One consent per new member; confirmed only when the address is not suppressed (a later opt-in is the member's to give).
	sqlCommitConsents = `INSERT INTO consents (member_id, kind, text_version, page, how, confirmed, created_at, confirmed_at) ` +
		`SELECT r.member_id, 'signup', 'import', (SELECT file_name FROM import_runs WHERE id = $1::text), 'import', r.suppress = '', $6::timestamptz, ` +
		`CASE WHEN r.suppress = '' THEN $6::timestamptz END FROM import_rows r WHERE ` + win + ` AND r.is_new AND r.member_id IS NOT NULL ` +
		`AND NOT EXISTS (SELECT 1 FROM consents c WHERE c.member_id = r.member_id AND c.how = 'import')`

	sqlCommitEvents = `INSERT INTO events (member_id, kind, ref, created_at) SELECT r.member_id, 'signup', 'import', $6::timestamptz FROM import_rows r ` +
		`WHERE ` + win + ` AND r.is_new AND r.member_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM events e WHERE e.member_id = r.member_id AND e.kind = 'signup')`

	// The plan of a paid row of a new member, or of an existing member that had none at the dry run, as the Stripe read found it. plan_event_at is the time of that read, so a later Stripe event
	// always applies and an older one does not. A member that already has a plan (a webhook got there first) is left alone,
	// and so is a customer or subscription another member holds (unique indexes of 002).
	sqlCommitPlans = `UPDATE members m SET tier_slug = r.tier_slug, plan_status = r.plan_status, plan_interval = r.plan_interval, ` +
		`stripe_customer_id = r.customer_id, stripe_subscription_id = r.sub_id, current_period_end = r.period_end, cancel_at_period_end = r.cancel_at_end, ` +
		`past_due_since = CASE WHEN r.plan_status = 'past_due' THEN r.checked_at END, plan_event_at = r.checked_at FROM import_rows r ` +
		`WHERE ` + win + ` AND (r.is_new AND r.outcome = 'paid_found' OR r.outcome = 'existing_paid_found' AND r.plan_status NOT IN ('canceled', 'unpaid', 'incomplete_expired')) AND m.id = r.member_id AND m.plan_status IS NULL ` +
		`AND m.stripe_subscription_id IS NULL ` +
		`AND NOT EXISTS (SELECT 1 FROM members x WHERE x.id <> m.id AND (x.stripe_customer_id = r.customer_id OR x.stripe_subscription_id = r.sub_id))`

	sqlCommitCompTier = `UPDATE members m SET comp_tier = r.tier_slug FROM import_rows r WHERE ` + win + ` AND r.is_new AND r.outcome = 'comp' ` +
		`AND r.tier_slug IS NOT NULL AND m.id = r.member_id AND m.comp_tier IS NULL`

	// Labels of a row and of its copies. Labels are only added, never removed (also for an existing member).
	labelFrom = `FROM import_rows k JOIN import_rows o ON o.run_id = k.run_id AND o.addr_hash = k.addr_hash AND o.outcome <> 'invalid' ` +
		`CROSS JOIN LATERAL jsonb_array_elements(o.labels) x `
	labelWhere = `WHERE k.run_id = $1::text AND (k.chunk, k.line) > ($2::int, $3::int) ` +
		`AND (k.chunk, k.line) <= ($4::int, $5::int) AND k.outcome IN ` + commitRows

	sqlCommitSegments = `INSERT INTO segments (kind, slug, name) SELECT DISTINCT ON (x->>'slug') 'label', x->>'slug', x->>'name' ` + labelFrom + labelWhere +
		` ORDER BY x->>'slug' ON CONFLICT (kind, slug) DO NOTHING`

	sqlCommitMemberSegments = `INSERT INTO member_segments (member_id, segment_id, created_at) SELECT DISTINCT k.member_id, s.id, $6::timestamptz ` + labelFrom +
		`JOIN segments s ON s.kind = 'label' AND s.slug = x->>'slug' ` + labelWhere + ` AND k.member_id IS NOT NULL ON CONFLICT DO NOTHING`

	// New members that are not suppressed join the default lists, as every member does when they become active.
	sqlCommitDefaultLists = `INSERT INTO member_segments (member_id, segment_id, created_at) SELECT r.member_id, g.id, $6::timestamptz FROM import_rows r ` +
		`JOIN segments g ON g.kind = 'list' AND g.default_on WHERE ` + win + ` AND r.is_new AND r.member_id IS NOT NULL AND r.suppress = '' ON CONFLICT DO NOTHING`

	// The reasons of the new members' addresses, by the hash staged for them (the same keyed hash newsletter uses).
	// An entry that exists keeps its time and is only ever made a bounce from an unsubscribe: a complaint or a bounce stays,
	// and a member's newer opt-in still wins over an older unsubscribe.
	sqlCommitSuppress = `INSERT INTO suppressions (hash, reason, created_at) SELECT r.addr_hash, r.suppress, $6::timestamptz FROM import_rows r ` +
		`WHERE ` + win + ` AND r.is_new AND r.suppress <> '' ON CONFLICT (hash) DO UPDATE SET reason = EXCLUDED.reason ` +
		`WHERE suppressions.reason = 'unsubscribe' AND EXCLUDED.reason = 'bounce'`

	// The cursor moves last.
	sqlCommitCursor = `UPDATE import_runs SET commit_chunk = $2::int, commit_line = $3::int, state = 'importing', updated_at = $4::timestamptz ` +
		`WHERE id = $1::text AND state IN ('checked', 'importing')`

	// What the run did, kept with the dry run counts before its staged rows are removed.
	sqlCommitResult = `UPDATE import_runs SET counts = counts || jsonb_build_object('result', (SELECT jsonb_build_object(` +
		`'imported', count(*) FILTER (WHERE is_new), 'merged', count(*) FILTER (WHERE outcome IN ('existing', 'duplicate')), ` +
		`'plans_added', count(*) FILTER (WHERE outcome = 'existing_paid_found' AND EXISTS (SELECT 1 FROM members m WHERE m.id = r.member_id AND m.stripe_subscription_id = r.sub_id)), 'suppressed', count(*) FILTER (WHERE is_new AND suppress <> ''), 'invalid', count(*) FILTER (WHERE outcome = 'invalid')) ` +
		`FROM import_rows r WHERE r.run_id = $1::text)), updated_at = $2::timestamptz WHERE id = $1::text AND counts -> 'result' IS NULL`

	sqlCommitDelete = `DELETE FROM import_rows WHERE ctid IN (SELECT ctid FROM import_rows WHERE run_id = $1::text LIMIT $2::int)`

	sqlCommitDone = `UPDATE import_runs SET state = 'done', updated_at = $2::timestamptz WHERE id = $1::text AND state = 'importing'`
)

// commitSteps are the statements of one batch, in order; the cursor follows them.
// stamp is set for the statements that write a time ($6); the host refuses an
// argument a statement does not use.
var commitSteps = []struct {
	name, sql string
	stamp     bool
}{
	{"merge", sqlCommitMerge, false},
	{"members", sqlCommitMembers, true},
	{"link", sqlCommitLink, false},
	{"consents", sqlCommitConsents, true},
	{"events", sqlCommitEvents, true},
	{"plans", sqlCommitPlans, false},
	{"comp tier", sqlCommitCompTier, false},
	{"segments", sqlCommitSegments, false},
	{"labels", sqlCommitMemberSegments, true},
	{"default lists", sqlCommitDefaultLists, true},
	{"suppressions", sqlCommitSuppress, true},
}

// runCommitStep runs one statement of the batch (after, up to].
func runCommitStep(i int, run string, after, to commitPos, stamp string) error {
	st := commitSteps[i]
	args := []any{run, after.Chunk, after.Line, to.Chunk, to.Line}
	if st.stamp {
		args = append(args, stamp)
	}
	return dbExec(st.sql, args...)
}

type commitRun struct {
	State  string `json:"state"`
	Chunk  int    `json:"chunk"`
	Line   int    `json:"line"`
	Counts struct {
		Result any `json:"result"`
	} `json:"counts"`
}

type commitPos struct {
	Chunk int `json:"chunk"`
	Line  int `json:"line"`
}

// serveCommit writes a checked run into the member tables, in batches, as far
// as the time of one request allows. It answers again:true until the last row
// is written and the staged rows are gone, then done:true with the counts. A
// repeated call, or one after a failure, goes on from the run's cursor.
func serveCommit(r sdk.HTTPRequest) sdk.HTTPResponse {
	var b dryBody
	if res := decodeImport(r, &b); res != nil {
		return *res
	}
	if !runIDRe.MatchString(b.Run) {
		return badRequest("bad run")
	}
	fail := func(step string, err error) sdk.HTTPResponse {
		logWarn("commit " + step + ": " + hostCode(err))
		return unavailable()
	}
	dl := newDeadline(commitBudget)
	var runs []commitRun
	if err := dbJSON(sqlCommitRun, &runs, b.Run); err != nil {
		return fail("read", err)
	}
	if len(runs) != 1 {
		return failReply(http.StatusNotFound, "not found")
	}
	run := runs[0]
	switch run.State {
	case "checked", "importing":
	case "done":
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "done": true, "counts": run.Counts.Result})
	default:
		return failReply(http.StatusConflict, "run the dry run first")
	}

	// a stale read is refused; a resumed commit checks only the rows it has not written yet
	var stale struct {
		N int `json:"n"`
	}
	if err := dbJSON(sqlCommitStale, &stale, b.Run, timeArg(now().Add(-maxPlanAge)), run.Chunk, run.Line); err != nil {
		return fail("stale", err)
	}
	if stale.N > 0 {
		return failReply(http.StatusConflict, "the Stripe check is more than 24 hours old: check the file again")
	}
	cur := commitPos{run.Chunk, run.Line}
	for dl.left() > commitTail {
		var end []commitPos
		if err := dbJSON(sqlCommitWindow, &end, b.Run, cur.Chunk, cur.Line, commitBatch); err != nil {
			return fail("window", err)
		}
		if len(end) == 0 {
			return finishCommit(b.Run, dl)
		}
		stamp := timeArg(now())
		for i, st := range commitSteps {
			if err := runCommitStep(i, b.Run, cur, end[0], stamp); err != nil {
				return fail(st.name, err)
			}
		}
		if err := dbExec(sqlCommitCursor, b.Run, end[0].Chunk, end[0].Line, stamp); err != nil {
			return fail("cursor", err)
		}
		cur = end[0]
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "again": true})
}

// finishCommit runs once no row is left to write: it keeps the counts, removes
// the staged rows in bounded statements and ends the run.
func finishCommit(run string, dl deadline) sdk.HTTPResponse {
	fail := func(step string, err error) sdk.HTTPResponse {
		logWarn("commit " + step + ": " + hostCode(err))
		return unavailable()
	}
	if err := dbExec(sqlCommitResult, run, timeArg(now())); err != nil {
		return fail("result", err)
	}
	for {
		n, err := dbExecN(sqlCommitDelete, run, deleteBatch)
		if err != nil {
			return fail("delete", err)
		}
		if n == 0 {
			break
		}
		if dl.left() <= commitTail {
			return jsonReply(http.StatusOK, map[string]any{"ok": true, "again": true})
		}
	}
	if err := dbExec(sqlCommitDone, run, timeArg(now())); err != nil {
		return fail("done", err)
	}
	var runs []commitRun
	if err := dbJSON(sqlCommitRun, &runs, run); err != nil || len(runs) != 1 {
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "done": true})
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "done": true, "counts": runs[0].Counts.Result})
}

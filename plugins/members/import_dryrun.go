package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// reconcileBatch is how many paid rows one pass over Stripe reads.
const reconcileBatch = 25

// dryRunBudget is the time one request spends; http_handle has 10 s.
const dryRunBudget = 8 * time.Second

// The set-based steps of the first call. Each statement is repeatable: a call
// cut short before the state moves on runs them again with the same result.
// None writes a member, consent, suppression, label or welcome row.
const (
	// The strongest row of an address wins (paid, then comp, then free; the first of equals); the others are duplicates.
	sqlMarkDuplicates = `UPDATE import_rows r SET outcome = 'duplicate' FROM (SELECT chunk, line, row_number() OVER (PARTITION BY addr_hash ` +
		`ORDER BY kind = 'paid' DESC, kind = 'comp' DESC, chunk, line) AS rn ` +
		`FROM import_rows WHERE run_id = $1::text AND outcome <> 'invalid') d WHERE r.run_id = $1::text AND r.chunk = d.chunk AND r.line = d.line AND d.rn > 1`

	// A member that is already here keeps everything but labels. A paid row whose member has no plan yet
	// is held as existing_paid: Stripe is read for it like for a new row, and it may get its plan at commit.
	sqlMarkExisting = `UPDATE import_rows r SET outcome = CASE WHEN r.kind = 'paid' AND m.plan_status IS NULL AND m.stripe_subscription_id IS NULL ` +
		`THEN 'existing_paid' ELSE 'existing' END FROM members m WHERE r.run_id = $1::text AND r.outcome = '' AND m.email = r.email`

	// An address already on the suppression list comes in unsubscribed (a bounce stays a bounce,
	// every other reason is an unsubscribe) and is never re-enabled. Only rows of new members:
	// an existing member's state is left alone.
	sqlMarkSuppressed = `UPDATE import_rows r SET suppress = CASE WHEN r.suppress <> '' THEN r.suppress WHEN s.reason = 'bounce' THEN 'bounce' ELSE 'unsubscribe' END, ` +
		`check_reason = CASE WHEN r.suppress = '' THEN 'already on the suppression list' ELSE r.check_reason END ` +
		`FROM suppressions s WHERE r.run_id = $1::text AND r.outcome = '' AND s.hash = r.addr_hash`

	// A comp row takes the tier its hint names (slug or name, not archived), else the default tier.
	sqlCompTier = `UPDATE import_rows r SET tier_slug = coalesce((SELECT t.slug FROM tiers t WHERE t.archived_at IS NULL AND r.tier_hint <> '' ` +
		`AND (lower(t.slug) = lower(r.tier_hint) OR lower(t.name) = lower(r.tier_hint)) ORDER BY t.sort_order, t.id LIMIT 1), ` +
		`(SELECT t.slug FROM tiers t WHERE t.archived_at IS NULL AND t.slug = $2::text)) ` +
		`WHERE r.run_id = $1::text AND r.outcome = '' AND r.kind = 'comp'`

	// A comp with neither a tier nor an end date would not be a live comp (compLiveSQL).
	sqlCompFree = `UPDATE import_rows SET kind = 'free', check_reason = 'comp without tier or end date' ` +
		`WHERE run_id = $1::text AND outcome = '' AND kind = 'comp' AND tier_slug IS NULL AND comp_until IS NULL`

	sqlMarkSimple = `UPDATE import_rows SET outcome = CASE WHEN kind = 'comp' THEN 'comp' WHEN suppress <> '' THEN 'unsubscribed' ELSE 'free' END ` +
		`WHERE run_id = $1::text AND outcome = '' AND kind <> 'paid'`

	sqlUnchecked = `UPDATE import_rows SET outcome = CASE WHEN outcome = 'existing_paid' THEN 'existing' ELSE 'paid_unchecked' END, ` +
		`check_reason = CASE WHEN outcome = 'existing_paid' THEN 'Stripe not checked: plan not imported' ELSE 'Stripe not checked' END ` +
		`WHERE run_id = $1::text AND outcome IN ('', 'existing_paid') AND kind = 'paid'`

	sqlNextPaid = `SELECT coalesce(jsonb_agg(jsonb_build_object('chunk', chunk, 'line', line, 'email', email, 'stripe_customer', stripe_customer, 'outcome', outcome) ORDER BY chunk, line), '[]'::jsonb) ` +
		`FROM (SELECT chunk, line, email, stripe_customer, outcome FROM import_rows WHERE run_id = $1::text AND outcome IN ('', 'existing_paid') AND kind = 'paid' ORDER BY chunk, line LIMIT $2::int) x`

	sqlPaidLeft = `SELECT jsonb_build_object('n', count(*)) FROM import_rows WHERE run_id = $1::text AND outcome IN ('', 'existing_paid') AND kind = 'paid'`

	sqlSetStripe = `UPDATE import_rows SET outcome = $4::text, check_reason = $5::text, tier_slug = nullif($6::text, ''), price_id = nullif($7::text, ''), ` +
		`sub_id = nullif($8::text, ''), customer_id = nullif($9::text, ''), plan_status = nullif($10::text, ''), period_end = $11::timestamptz, ` +
		`plan_interval = nullif($12::text, ''), cancel_at_end = $13::boolean, checked_at = $14::timestamptz ` +
		`WHERE run_id = $1::text AND chunk = $2::int AND line = $3::int`

	// A Stripe customer or subscription another member holds, or that two rows of this run matched,
	// cannot be written (unique indexes of 002): the later rows become paid_missing (existing, for an existing member).
	sqlMarkLinked = `UPDATE import_rows r SET outcome = CASE WHEN r.outcome = 'existing_paid_found' THEN 'existing' ELSE 'paid_missing' END, ` +
		`check_reason = 'Stripe customer already linked to another member' ` +
		`WHERE r.run_id = $1::text AND r.outcome IN ('paid_found', 'existing_paid_found') AND (EXISTS (SELECT 1 FROM members m WHERE m.email <> r.email AND ` +
		`(m.stripe_customer_id = r.customer_id OR m.stripe_subscription_id = r.sub_id)) OR EXISTS (SELECT 1 FROM import_rows o WHERE o.run_id = $1::text ` +
		`AND o.outcome IN ('paid_found', 'existing_paid_found') ` +
		`AND (o.customer_id = r.customer_id OR o.sub_id = r.sub_id) AND (o.chunk, o.line) < (r.chunk, r.line)))`

	sqlDryCounts = `SELECT jsonb_build_object('by_outcome', (SELECT coalesce(jsonb_object_agg(outcome, n), '{}'::jsonb) FROM (SELECT outcome, count(*) AS n FROM import_rows ` +
		`WHERE run_id = $1::text GROUP BY outcome) a), 'paid_by_tier', (SELECT coalesce(jsonb_object_agg(tier_slug, n), '{}'::jsonb) FROM (SELECT tier_slug, count(*) AS n ` +
		`FROM import_rows WHERE run_id = $1::text AND outcome = 'paid_found' GROUP BY tier_slug) b), 'checks', (SELECT count(*) FROM import_rows WHERE run_id = $1::text ` +
		`AND (check_reason <> '' OR outcome IN ('paid_missing', 'paid_unchecked', 'invalid'))), ` +
		// Rows a note explains: comps that become free, and paid rows that go on the suppression list (the commit counts those too).
		`'comp_as_free', (SELECT count(*) FROM import_rows WHERE run_id = $1::text AND check_reason = 'comp without tier or end date'), ` +
		`'paid_suppressed', (SELECT count(*) FROM import_rows WHERE run_id = $1::text AND suppress <> '' AND outcome IN ('paid_found', 'paid_missing', 'paid_unchecked')))`

	sqlDryRun = `SELECT coalesce(jsonb_agg(jsonb_build_object('state', state, 'chunks', chunks, 'have', (SELECT count(DISTINCT chunk) FROM import_rows WHERE run_id = $1::text), ` +
		`'counts', counts)), '[]'::jsonb) FROM import_runs WHERE id = $1::text`

	sqlRunState = `UPDATE import_runs SET state = $3::text, updated_at = $4::timestamptz WHERE id = $1::text AND state = $2::text`

	sqlRunChecked = `UPDATE import_runs SET state = 'checked', counts = $2::jsonb, updated_at = $3::timestamptz WHERE id = $1::text AND state = 'checking'`
)

type dryBody struct {
	Run string `json:"run"`
}

type dryRunInfo struct {
	State  string `json:"state"`
	Chunks int    `json:"chunks"`
	Have   int    `json:"have"`
	Counts any    `json:"counts"`
}

// serveDryRun checks a staged run and writes nothing but the run's own rows.
// The first call settles every row that needs no Stripe; paid rows are then
// matched in bounded batches. It answers again:true until every paid row has
// an outcome, then done:true with the counts, and the page calls it again
// while again is true.
func serveDryRun(r sdk.HTTPRequest) sdk.HTTPResponse {
	var b dryBody
	if res := decodeImport(r, &b); res != nil {
		return *res
	}
	if !runIDRe.MatchString(b.Run) {
		return badRequest("bad run")
	}
	s, err := loadSettings()
	if err != nil {
		logWarn("dry run settings: " + hostCode(err))
		return unavailable()
	}
	dl := newDeadline(dryRunBudget)
	var runs []dryRunInfo
	if err := dbJSON(sqlDryRun, &runs, b.Run); err != nil {
		logWarn("dry run read: " + hostCode(err))
		return unavailable()
	}
	if len(runs) != 1 {
		return failReply(http.StatusNotFound, "not found")
	}
	run := runs[0]
	switch run.State {
	case "checked":
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "done": true, "counts": run.Counts})
	case "staging":
		if run.Have < run.Chunks {
			return failReply(http.StatusConflict, "chunks missing: "+strconv.Itoa(run.Chunks-run.Have))
		}
		if res := settleSimple(b.Run, s.defaultTier()); res != nil {
			return *res
		}
	case "checking":
	default:
		return failReply(http.StatusConflict, "run already imported")
	}

	if !s.stripeReady() || s.reconcileMode() == "off" {
		if err := dbExec(sqlUnchecked, b.Run); err != nil {
			logWarn("dry run unchecked: " + hostCode(err))
			return unavailable()
		}
	} else if res := reconcilePaid(s, b.Run, dl); res != nil {
		return *res
	}
	return finishDryRun(b.Run)
}

// settleSimple runs the set-based steps and moves the run to checking.
func settleSimple(run, defTier string) *sdk.HTTPResponse {
	fail := func(step string, err error) *sdk.HTTPResponse {
		logWarn("dry run " + step + ": " + hostCode(err))
		res := unavailable()
		return &res
	}
	for _, st := range []struct {
		name, sql string
		args      []any
	}{
		{"duplicates", sqlMarkDuplicates, []any{run}},
		{"existing", sqlMarkExisting, []any{run}},
		{"suppressed", sqlMarkSuppressed, []any{run}},
		{"comp tier", sqlCompTier, []any{run, defTier}},
		{"comp free", sqlCompFree, []any{run}},
		{"simple", sqlMarkSimple, []any{run}},
		{"state", sqlRunState, []any{run, "staging", "checking", timeArg(now())}},
	} {
		if err := dbExec(st.sql, st.args...); err != nil {
			return fail(st.name, err)
		}
	}
	return nil
}

// reconcilePaid matches paid rows in batches until none is left or time runs
// out. A nil result means every paid row has an outcome. An answer is returned
// when the page has to call again, or when Stripe refuses the lookup.
func reconcilePaid(s settings, run string, dl deadline) *sdk.HTTPResponse {
	fail := func(step string, err error) *sdk.HTTPResponse {
		logWarn("dry run " + step + ": " + hostCode(err))
		res := unavailable()
		return &res
	}
	tiers, err := listTiers(true)
	if err != nil {
		return fail("tiers", err)
	}
	prices, defTier := priceTiers(tiers), s.defaultTier()
	badDefault := defTier != "" && !hasTier(tiers, defTier) // never write a tier that does not exist
	if badDefault {
		defTier = ""
	}
	for dl.left() > 2*minCallLeftMS {
		var rows []stagedRow
		if err := dbJSON(sqlNextPaid, &rows, run, reconcileBatch); err != nil {
			return fail("next paid", err)
		}
		if len(rows) == 0 {
			return nil
		}
		for _, row := range rows {
			res, err := reconcileRow(s, row, prices, defTier, dl)
			if badDefault && res.Reason == "price not mapped" {
				res.Reason = "price not mapped, and the default tier does not exist"
			}
			switch err {
			case nil:
			case errProviderRefused:
				r := failReply(http.StatusBadGateway, "Stripe refused the lookup: check the secret key and run the check again")
				return &r
			case errProviderBadAnswer:
				res = stripeResult{Outcome: "paid_unchecked", Reason: "Stripe answer not understood"}
			default: // no time left, or Stripe unreachable: the row stays, the page calls again
				return againReply(run)
			}
			if row.Outcome == "existing_paid" {
				res = forExisting(res)
			}
			if err := storeStripe(run, row, res); err != nil {
				return fail("store", err)
			}
		}
	}
	return againReply(run)
}

// forExisting turns the result for a paid row of an existing member: a found plan is
// kept to be written at commit, anything else leaves the member as it is, with a check line.
func forExisting(res stripeResult) stripeResult {
	if res.Outcome == "paid_found" && !endedStatus(res.Status) {
		res.Outcome = "existing_paid_found"
		return res
	}
	if res.Outcome == "paid_found" {
		res.Reason = "plan ended"
	}
	return stripeResult{Outcome: "existing", Reason: "plan not imported: " + res.Reason}
}

// endedStatus is a plan that is over: an existing member gets no plan from it.
func endedStatus(s string) bool { return s == "canceled" || s == "unpaid" || s == "incomplete_expired" }

func storeStripe(run string, row stagedRow, res stripeResult) error {
	var end, checked any
	if res.PeriodEnd != nil {
		end = timeArg(*res.PeriodEnd)
	}
	if !res.CheckedAt.IsZero() {
		checked = timeArg(res.CheckedAt)
	}
	return dbExec(sqlSetStripe, run, row.Chunk, row.Line, res.Outcome, res.Reason, res.Tier, res.PriceID, res.SubID, res.CustomerID,
		res.Status, end, res.Interval, res.CancelAtEnd, checked)
}

func againReply(run string) *sdk.HTTPResponse {
	var left struct {
		N int `json:"n"`
	}
	if err := dbJSON(sqlPaidLeft, &left, run); err != nil {
		logWarn("dry run left: " + hostCode(err))
		res := unavailable()
		return &res
	}
	res := jsonReply(http.StatusOK, map[string]any{"ok": true, "again": true, "left": left.N})
	return &res
}

// finishDryRun runs once every paid row has an outcome: it marks the rows
// that cannot be linked, counts, and stores the counts with state checked.
func finishDryRun(run string) sdk.HTTPResponse {
	fail := func(step string, err error) sdk.HTTPResponse {
		logWarn("dry run " + step + ": " + hostCode(err))
		return unavailable()
	}
	if err := dbExec(sqlMarkLinked, run); err != nil {
		return fail("linked", err)
	}
	var counts map[string]any
	if err := dbJSON(sqlDryCounts, &counts, run); err != nil {
		return fail("counts", err)
	}
	stored, _ := json.Marshal(counts)
	if err := dbExec(sqlRunChecked, run, string(stored), timeArg(now())); err != nil {
		return fail("checked", err)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "done": true, "counts": counts})
}

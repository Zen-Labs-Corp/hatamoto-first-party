package main

import (
	"errors"
	"time"
	"unicode/utf8"
)

// A delivery run is one dispatch to the members of a tier. Creating it copies
// the tier's members into delivery_items; refreshing re-reads them until the
// run is closed. Items already sent or collected never change.

const (
	runOpen   = "open"
	runClosed = "closed"
)

// Item states: the only six values of delivery_items.state.
const (
	itemToSend    = "to_send"
	itemSent      = "sent"
	itemToCollect = "to_collect"
	itemCollected = "collected"
	itemHold      = "hold"
	itemProblem   = "problem"
)

// Reasons an item is a problem (delivery_items.reason, never a state).
const (
	reasonNoAddress = "no_address"
	reasonOutside   = "outside"
)

const (
	runNameMax    = 80
	runListLimit  = 200
	runItemsLimit = 2000
	runDateLayout = "2006-01-02"
)

var (
	errRunClosed  = errors.New("run is closed")
	errRunMissing = errors.New("no such run")
)

const (
	sqlInsertRun = `WITH i AS (INSERT INTO delivery_runs (tier, name, date, state, created_at) VALUES ($1::bigint, $2, $3::date, 'open', $4::timestamptz) ON CONFLICT (tier, date, name) DO NOTHING RETURNING id) ` +
		`SELECT coalesce(jsonb_agg(jsonb_build_object('id', id)), '[]'::jsonb) FROM i`

	// sqlRunByKey is the run a repeated create (a double click) hit.
	sqlRunByKey = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', id)), '[]'::jsonb) FROM delivery_runs WHERE tier = $1::bigint AND date = $2::date AND name = $3`

	sqlDeliveryRunState = `SELECT coalesce(jsonb_agg(jsonb_build_object('state', state)), '[]'::jsonb) FROM delivery_runs WHERE id = $1::bigint`

	// sqlRefreshRun snapshots the members of the run's tier: a live plan of the
	// tier or a live comp of it. Only an open run is touched, and an item that is
	// sent or collected is neither changed nor removed. members.status is about
	// mail, so it is not filtered: a member who unsubscribed still gets the delivery.
	sqlRefreshRun = `WITH r AS (` +
		`SELECT dr.id, t.slug, t.includes_delivery, t.pickup_allowed, t.delivery_countries ` +
		`FROM delivery_runs dr JOIN tiers t ON t.id = dr.tier WHERE dr.id = $1::bigint AND dr.state = 'open'), ` +
		`q AS (` +
		`SELECT m.id, m.plan_status, m.current_period_end, m.delivery_address AS a, ` +
		`coalesce(m.fulfilment, CASE WHEN r.includes_delivery THEN 'delivery' ELSE 'pickup' END) AS method ` +
		`FROM members m CROSS JOIN r ` +
		`WHERE ((m.tier_slug = r.slug AND m.plan_status IN ('trialing', 'active', 'past_due')) ` +
		`OR (m.comp_tier = r.slug AND (m.comp_until IS NULL OR m.comp_until > $2::timestamptz)))), ` +
		`del AS (` +
		`DELETE FROM delivery_items i USING r ` +
		`WHERE i.run = r.id AND i.state NOT IN ('sent', 'collected') AND i.member NOT IN (SELECT id FROM q)) ` +
		`INSERT INTO delivery_items (run, member, method, state, reason, address, paid_through) ` +
		`SELECT r.id, q.id, q.method, ` +
		`CASE WHEN q.plan_status = 'past_due' THEN 'hold' ` +
		`WHEN q.method = 'pickup' THEN 'to_collect' ` +
		`WHEN coalesce(q.a->>'line1', '') = '' THEN 'problem' ` +
		`WHEN NOT (coalesce(q.a->>'country', '') = ANY (r.delivery_countries)) THEN 'problem' ` +
		`ELSE 'to_send' END, ` +
		`CASE WHEN q.plan_status = 'past_due' OR q.method = 'pickup' THEN '' ` +
		`WHEN coalesce(q.a->>'line1', '') = '' THEN 'no_address' ` +
		`WHEN NOT (coalesce(q.a->>'country', '') = ANY (r.delivery_countries)) THEN 'outside' ` +
		`ELSE '' END, ` +
		`CASE WHEN q.method = 'delivery' THEN q.a END, ` +
		`q.current_period_end ` +
		`FROM q CROSS JOIN r ` +
		`ON CONFLICT (run, member) DO UPDATE SET method = EXCLUDED.method, state = EXCLUDED.state, reason = EXCLUDED.reason, ` +
		`address = EXCLUDED.address, paid_through = EXCLUDED.paid_through ` +
		`WHERE delivery_items.state NOT IN ('sent', 'collected')`

	sqlRunByID = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', r.id, 'tier', r.tier, 'tier_name', t.name, 'name', r.name, ` +
		`'date', to_char(r.date, 'YYYY-MM-DD'), 'state', r.state)), '[]'::jsonb) ` +
		`FROM delivery_runs r JOIN tiers t ON t.id = r.tier WHERE r.id = $1::bigint`

	sqlSetRunState = `UPDATE delivery_runs SET state = $2 WHERE id = $1::bigint AND state <> $2`

	// sqlListRuns counts per run: to_send, to_collect, sent (sent and collected)
	// and problems (hold and problem). No amounts: editors see this list.
	sqlListRuns = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', x.id, 'tier', x.tier, 'tier_name', x.tier_name, 'name', x.name, ` +
		`'date', to_char(x.date, 'YYYY-MM-DD'), 'state', x.state, 'to_send', x.to_send, 'to_collect', x.to_collect, ` +
		`'sent', x.done, 'problems', x.problems) ORDER BY x.date DESC, x.id DESC), '[]'::jsonb) FROM (` +
		`SELECT r.id, r.tier, t.name AS tier_name, r.name, r.date, r.state, ` +
		`count(*) FILTER (WHERE i.state = 'to_send') AS to_send, ` +
		`count(*) FILTER (WHERE i.state = 'to_collect') AS to_collect, ` +
		`count(*) FILTER (WHERE i.state IN ('sent', 'collected')) AS done, ` +
		`count(*) FILTER (WHERE i.state IN ('hold', 'problem')) AS problems ` +
		`FROM delivery_runs r JOIN tiers t ON t.id = r.tier LEFT JOIN delivery_items i ON i.run = r.id ` +
		`GROUP BY r.id, t.name ORDER BY r.date DESC, r.id DESC LIMIT $1::int) x`

	sqlRunItems = `SELECT coalesce(jsonb_agg(jsonb_build_object('member', x.member, 'name', x.name, 'email', x.email, 'method', x.method, ` +
		`'state', x.state, 'reason', x.reason, 'name_to', x.a->>'name', 'line1', x.a->>'line1', 'line2', x.a->>'line2', ` +
		`'city', x.a->>'city', 'region', x.a->>'region', 'postcode', x.a->>'postcode', 'country', x.a->>'country', ` +
		`'paid_through', x.paid_through, 'mailed', x.mailed, 'ready_mailed', x.ready_mailed) ORDER BY x.state, x.name, x.member), '[]'::jsonb) FROM (` +
		`SELECT i.member, coalesce(nullif(m.name, ''), m.email) AS name, m.email, i.method, i.state, i.reason, i.address AS a, i.paid_through, ` +
		`i.mailed_at IS NOT NULL AS mailed, i.ready_mailed_at IS NOT NULL AS ready_mailed ` +
		`FROM delivery_items i JOIN members m ON m.id = i.member WHERE i.run = $1::bigint ` +
		`ORDER BY i.state, coalesce(nullif(m.name, ''), m.email), i.member LIMIT $2::int) x`

	sqlRunCounts = `SELECT jsonb_build_object('to_send', count(*) FILTER (WHERE state = 'to_send'), 'sent', count(*) FILTER (WHERE state = 'sent'), ` +
		`'to_collect', count(*) FILTER (WHERE state = 'to_collect'), 'collected', count(*) FILTER (WHERE state = 'collected'), ` +
		`'hold', count(*) FILTER (WHERE state = 'hold'), 'problem', count(*) FILTER (WHERE state = 'problem'), 'total', count(*)) ` +
		`FROM delivery_items WHERE run = $1::bigint`

	sqlDeliveryTiers = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', id, 'slug', slug, 'name', name) ORDER BY sort_order, id), '[]'::jsonb) ` +
		`FROM tiers WHERE (includes_delivery OR pickup_allowed) AND archived_at IS NULL`
)

// runRow is one run in the list, with its counts.
type runRow struct {
	ID        int64  `json:"id"`
	Tier      int64  `json:"tier"`
	TierName  string `json:"tier_name"`
	Name      string `json:"name"`
	Date      string `json:"date"`
	State     string `json:"state"`
	ToSend    int    `json:"to_send"`
	ToCollect int    `json:"to_collect"`
	Sent      int    `json:"sent"`
	Problems  int    `json:"problems"`
}

// runHead is the run itself, without counts.
type runHead struct {
	ID       int64  `json:"id"`
	Tier     int64  `json:"tier"`
	TierName string `json:"tier_name"`
	Name     string `json:"name"`
	Date     string `json:"date"`
	State    string `json:"state"`
}

// runItem is one member of a run. A member without a name shows as a masked email; the email itself is not returned.
type runItem struct {
	Member      int64      `json:"member"`
	Name        string     `json:"name"`
	Email       string     `json:"email,omitempty"`
	Method      string     `json:"method"`
	State       string     `json:"state"`
	Reason      string     `json:"reason"`
	NameTo      string     `json:"name_to"`
	Line1       string     `json:"line1"`
	Line2       string     `json:"line2"`
	City        string     `json:"city"`
	Region      string     `json:"region"`
	Postcode    string     `json:"postcode"`
	Country     string     `json:"country"`
	PaidThrough *time.Time `json:"paid_through"`
	Mailed      bool       `json:"mailed"`
	ReadyMailed bool       `json:"ready_mailed"`
}

// deliveryTier is a tier a run can be made for.
type deliveryTier struct {
	ID   int64  `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// cleanRunName trims the name and refuses an empty or too long one.
func cleanRunName(s string) (string, bool) {
	s = oneLine(s)
	n := utf8.RuneCountInString(s)
	return s, n >= 1 && n <= runNameMax
}

// createRun makes an open run for the tier and snapshots its members. The
// date is YYYY-MM-DD.
func createRun(tierID int64, name, date string) (int64, error) {
	name, ok := cleanRunName(name)
	if !ok {
		return 0, errors.New("run name must be 1 to 80 characters")
	}
	if _, err := time.Parse(runDateLayout, date); err != nil {
		return 0, errors.New("date must be YYYY-MM-DD")
	}
	var out []struct {
		ID int64 `json:"id"`
	}
	if err := dbJSON(sqlInsertRun, &out,
		tierID, name, date, timeArg(now())); err != nil {
		return 0, err
	}
	if len(out) == 0 {
		// The same tier, date and name exists: answer that run as it is, not a second one.
		if err := dbJSON(sqlRunByKey, &out, tierID, date, name); err != nil {
			return 0, err
		}
		if len(out) == 0 {
			return 0, errRunMissing
		}
		return out[0].ID, nil
	}
	return out[0].ID, refreshRun(out[0].ID)
}

// runStateOf is the state of the run, or errRunMissing.
func runStateOf(id int64) (string, error) {
	var out []struct {
		State string `json:"state"`
	}
	if err := dbJSON(sqlDeliveryRunState, &out, id); err != nil {
		return "", err
	}
	if len(out) == 0 {
		return "", errRunMissing
	}
	return out[0].State, nil
}

// runByID is the run, or errRunMissing.
func runByID(id int64) (runHead, error) {
	var out []runHead
	if err := dbJSON(sqlRunByID, &out, id); err != nil {
		return runHead{}, err
	}
	if len(out) == 0 {
		return runHead{}, errRunMissing
	}
	return out[0], nil
}

// refreshRun re-reads the members of an open run. A closed run answers errRunClosed.
func refreshRun(id int64) error {
	state, err := runStateOf(id)
	if err != nil {
		return err
	}
	if state != runOpen {
		return errRunClosed
	}
	return dbExec(sqlRefreshRun, id, timeArg(now()))
}

func closeRun(id int64) error  { return setRunState(id, runClosed) }
func reopenRun(id int64) error { return setRunState(id, runOpen) }

// setRunState is idempotent: a run already in the state is left alone.
func setRunState(id int64, state string) error {
	if _, err := runStateOf(id); err != nil {
		return err
	}
	return dbExec(sqlSetRunState, id, state)
}

// listRuns answers the newest runs first, with counts.
func listRuns() ([]runRow, error) {
	var out []runRow
	err := dbJSON(sqlListRuns, &out, runListLimit)
	return out, err
}

// runCountsOf counts the items of a run by state, all of them.
func runCountsOf(runID int64) (runCounts, error) {
	var c runCounts
	err := dbJSON(sqlRunCounts, &c, runID)
	return c, err
}

// runItems answers the items of a run, with the member's name or email.
func runItems(runID int64) ([]runItem, error) {
	var out []runItem
	if err := dbJSON(sqlRunItems, &out, runID, runItemsLimit); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Name == out[i].Email {
			out[i].Name = maskEmail(out[i].Email)
		}
		out[i].Email = ""
	}
	return out, nil
}

// deliveryTiers lists the tiers that deliver or allow pickup, by sort order.
func deliveryTiers() ([]deliveryTier, error) {
	var out []deliveryTier
	err := dbJSON(sqlDeliveryTiers, &out)
	return out, err
}

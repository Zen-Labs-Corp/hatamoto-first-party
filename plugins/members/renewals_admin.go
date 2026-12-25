package main

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

// The Renewals view is owner only. It is served by the members routes as
// ?view=renewals (the manifest has no room for two more routes).

const (
	renewalRows = 200
	// renewalHorizonDays is how far ahead a plan end is listed.
	renewalHorizonDays = 90
	renewalDuesRows    = 100
)

// plusDays is col plus $n whole UTC days, as a timestamptz.
func plusDays(col, n string) string {
	return "((" + col + " AT TIME ZONE 'UTC' + " + n + "::int * interval '1 day') AT TIME ZONE 'UTC')"
}

// renewalLive is the access rule of holdsPaid for a yearly plan, with the
// request time as $1 and the grace days as $2; a comp is not part of it.
var renewalLive = `((m.invoice_due_at IS NULL OR $1::timestamptz < ` + plusDays("m.invoice_due_at", "$2") + `) AND ` +
	`(m.plan_status IN ('trialing', 'active') OR ` +
	`(m.plan_status = 'past_due' AND m.past_due_since IS NOT NULL AND $1::timestamptz < ` + plusDays("m.past_due_since", "$2") + `) OR ` +
	`(m.plan_status = 'canceled' AND m.current_period_end > $1::timestamptz)))`

// renewalLapsedAt is when a plan that is not live stopped granting access.
var renewalLapsedAt = `least(` +
	`CASE WHEN m.plan_status = 'past_due' THEN ` + plusDays("m.past_due_since", "$2") +
	` WHEN m.plan_status IN ('canceled', 'unpaid') THEN m.current_period_end END, ` +
	`CASE WHEN m.invoice_due_at IS NOT NULL THEN ` + plusDays("m.invoice_due_at", "$2") + ` END)`

const renewalPlans = `m.plan_interval = 'year' AND m.plan_status IN ('trialing', 'active', 'past_due', 'canceled', 'unpaid')`

// renewalLapsedYear: not live, and its access ended between $3 and $1.
var renewalLapsedYear = `(NOT ` + renewalLive + ` AND ` + renewalLapsedAt + ` >= $3::timestamptz AND ` + renewalLapsedAt + ` <= $1::timestamptz)`

var (
	// sqlRenewalCounts takes the request time, the grace days and the start of
	// the UTC year.
	sqlRenewalCounts = `SELECT jsonb_build_object(` +
		`'due_30', count(*) FILTER (WHERE ` + renewalDue(30) + `), ` +
		`'due_60', count(*) FILTER (WHERE ` + renewalDue(60) + `), ` +
		`'due_90', count(*) FILTER (WHERE ` + renewalDue(90) + `), ` +
		`'grace', count(*) FILTER (WHERE ` + renewalLive + ` AND (m.plan_status = 'past_due' OR m.invoice_due_at <= $1::timestamptz)), ` +
		`'lapsed_year', count(*) FILTER (WHERE ` + renewalLapsedYear + `)) ` +
		`FROM members m WHERE ` + renewalPlans

	// sqlRenewalRows lists the plans ending within the horizon ($4 days), those
	// in grace and those that lapsed this year, nearest end first, lapsed ones last.
	sqlRenewalRows = `SELECT coalesce(jsonb_agg(to_jsonb(x) ORDER BY x.lapsed, x.period_end, x.id), '[]'::jsonb) FROM (` +
		`SELECT m.id, m.email, coalesce(m.billing_company, '') AS company, coalesce(t.name, m.tier_slug, '') AS tier_name, coalesce(m.tier_slug, '') AS tier, ` +
		`m.plan_status AS status, m.current_period_end AS period_end, m.cancel_at_period_end, m.past_due_since, m.invoice_due_at, coalesce(m.collection, '') AS collection, ` +
		`NOT ` + renewalLive + ` AS lapsed, ` +
		`EXISTS (SELECT 1 FROM renewal_reminders r WHERE r.member_id = m.id AND r.period_end = m.current_period_end) AS reminded ` +
		`FROM members m LEFT JOIN tiers t ON t.slug = m.tier_slug WHERE ` + renewalPlans + ` AND ` +
		`((` + renewalLive + ` AND (m.current_period_end <= ` + plusDays("$1::timestamptz", "$4") + ` OR m.plan_status = 'past_due' OR m.invoice_due_at <= $1::timestamptz)) OR ` + renewalLapsedYear + `) ` +
		`ORDER BY NOT ` + renewalLive + `, m.current_period_end, m.id LIMIT $5::int) x`

	// sqlRenewalDues sums the invoices paid from $1 up to $2 by the member's
	// current tier and currency.
	sqlRenewalDues = `SELECT coalesce(jsonb_agg(jsonb_build_object('tier', d.tier, 'currency', d.currency, 'amount', d.amount) ORDER BY d.tier, d.currency), '[]'::jsonb) FROM (` +
		`SELECT coalesce(t.name, m.tier_slug, '') AS tier, upper(i.currency) AS currency, sum(i.amount)::bigint AS amount ` +
		`FROM invoices i JOIN members m ON m.id = i.member_id LEFT JOIN tiers t ON t.slug = m.tier_slug ` +
		`WHERE i.status = 'paid' AND i.paid_at >= $1::timestamptz AND i.paid_at < $2::timestamptz GROUP BY 1, 2 LIMIT $3::int) d`
)

// renewalDue: a live, yearly plan that is not set to end and ends within n days.
func renewalDue(n int) string {
	days := map[int]string{30: "30", 60: "60", 90: "90"}[n]
	return `(m.plan_status IN ('trialing', 'active') AND NOT m.cancel_at_period_end AND m.current_period_end > $1::timestamptz AND ` +
		`m.current_period_end <= ` + plusDays("$1::timestamptz", days) + ` AND ` + renewalLive + `)`
}

type renewalCounts struct {
	Due30      int `json:"due_30"`
	Due60      int `json:"due_60"`
	Due90      int `json:"due_90"`
	Grace      int `json:"grace"`
	LapsedYear int `json:"lapsed_year"`
}

type renewalRow struct {
	ID          int64      `json:"id"`
	Email       string     `json:"email"`
	Company     string     `json:"company"`
	TierName    string     `json:"tier_name"`
	Tier        string     `json:"tier"`
	Status      string     `json:"status"`
	PeriodEnd   *time.Time `json:"period_end"`
	CancelAtEnd bool       `json:"cancel_at_period_end"`
	PastDueFrom *time.Time `json:"past_due_since"`
	InvoiceDue  *time.Time `json:"invoice_due_at"`
	Collection  string     `json:"collection"`
	Lapsed      bool       `json:"lapsed"`
	Reminded    bool       `json:"reminded"`
}

type renewalOut struct {
	ID            int64  `json:"id"`
	Label         string `json:"label"`
	Tier          string `json:"tier"`
	Ends          string `json:"ends"`
	PaysBy        string `json:"pays_by"`
	State         string `json:"state"`
	GraceDaysLeft int    `json:"grace_days_left,omitempty"`
	email         string
}

type renewalDues struct {
	Tier     string `json:"tier"`
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"`
}

const renewalDay = 24 * time.Hour

// out turns a row into what the admin sees: when it ends, how it is paid and
// where it stands at the request time.
func (r renewalRow) out(at time.Time, grace int) renewalOut {
	o := renewalOut{ID: r.ID, Label: r.Company, Tier: r.TierName, PaysBy: "card", email: r.Email}
	if o.Label == "" {
		o.Label = r.Email
	}
	if r.Collection == "invoice" {
		o.PaysBy = "invoice"
	}
	if r.PeriodEnd != nil {
		o.Ends = r.PeriodEnd.UTC().Format("2006-01-02")
	}
	left := func(from time.Time) int {
		d := from.UTC().AddDate(0, 0, grace).Sub(at)
		return int((d + renewalDay - 1) / renewalDay)
	}
	switch {
	case r.Lapsed:
		o.State = "lapsed"
	case r.Status == "past_due" && r.PastDueFrom != nil:
		o.State, o.GraceDaysLeft = "grace", left(*r.PastDueFrom)
	case r.InvoiceDue != nil && !at.Before(*r.InvoiceDue):
		o.State, o.GraceDaysLeft = "grace", left(*r.InvoiceDue)
	case r.CancelAtEnd || r.Status == "canceled":
		o.State = "ends"
	case r.InvoiceDue != nil:
		o.State = "invoice open"
	case r.Reminded:
		o.State = "reminder sent"
	case r.Collection == "invoice":
		o.State = "invoice to come"
	default:
		o.State = "auto-renews"
	}
	return o
}

// renewalsView loads the counts, rows and dues for the request time.
func renewalsView(at time.Time, withDues bool) (counts renewalCounts, rows []renewalOut, dues []renewalDues, err error) {
	grace := defaultGraceDays
	if s, serr := loadSettings(); serr == nil {
		grace = s.graceDays()
	}
	year := time.Date(at.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	if err = dbJSON(sqlRenewalCounts, &counts, timeArg(at), grace, timeArg(year)); err != nil {
		return
	}
	var raw []renewalRow
	if err = dbJSON(sqlRenewalRows, &raw, timeArg(at), grace, timeArg(year), renewalHorizonDays, renewalRows); err != nil {
		return
	}
	rows = make([]renewalOut, 0, len(raw))
	for _, r := range raw {
		rows = append(rows, r.out(at, grace))
	}
	dues = []renewalDues{}
	if withDues {
		err = dbJSON(sqlRenewalDues, &dues, timeArg(year), timeArg(year.AddDate(1, 0, 0)), renewalDuesRows)
	}
	return
}

func serveRenewals(sdk.HTTPRequest) sdk.HTTPResponse {
	counts, rows, dues, err := renewalsView(now(), true)
	if err != nil {
		logWarn("admin: renewals " + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "total": len(rows), "counts": counts, "rows": rows, "dues": dues})
}

func serveRenewalsCSV(sdk.HTTPRequest) sdk.HTTPResponse {
	_, rows, _, err := renewalsView(now(), false)
	if err != nil {
		logWarn("csv: renewals " + hostCode(err))
		return unavailable()
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"member", "email", "tier", "ends", "pays_by", "state"})
	for _, r := range rows {
		_ = w.Write([]string{csvCell(r.Label), csvCell(r.email), csvCell(r.Tier), r.Ends, r.PaysBy, r.State})
	}
	w.Flush()
	return sdk.HTTPResponse{Status: http.StatusOK, Body: buf.String(), Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="renewals.csv"`,
		"Cache-Control":       "no-store",
	}}
}

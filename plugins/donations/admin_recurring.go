package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

// recurringCountsSQL counts subscriptions; $1 is the start of this UTC month.
const recurringCountsSQL = `SELECT jsonb_build_object(
 'monthly_donors', count(DISTINCT donor_id) FILTER (WHERE frequency = 'monthly' AND status IN ('active', 'past_due')),
 'active', count(*) FILTER (WHERE status IN ('active', 'past_due')),
 'new_month', count(*) FILTER (WHERE started_at >= $1::timestamptz),
 'failed', count(*) FILTER (WHERE status = 'past_due'),
 'cancelled_month', count(*) FILTER (WHERE cancelled_at >= $1::timestamptz)) FROM subscriptions`

// recurringListSQL lists up to 100 subscriptions, failed payments first. $1 is
// a status or "" for any. It selects no email and no Stripe id.
const recurringListSQL = `SELECT COALESCE(jsonb_agg(x ORDER BY x.rank, x.id DESC), '[]'::jsonb) FROM (
 SELECT s.id, s.status, s.frequency, s.amount_minor, s.currency, g.designation_label AS label, g.first_name, g.last_name,
  s.started_at, s.current_period_end, s.failed_at, s.cancelled_at, CASE s.status WHEN 'past_due' THEN 0 ELSE 1 END AS rank
 FROM subscriptions s JOIN gifts g ON g.id = s.gift_id WHERE ($1::text = '' OR s.status = $1::text) ORDER BY rank, s.id DESC LIMIT 100) x`

var subStatuses = map[string]bool{"incomplete": true, "active": true, "past_due": true, "cancelled": true}

type recurringRow struct {
	ID          int64      `json:"id"`
	Status      string     `json:"status"`
	Frequency   string     `json:"frequency"`
	AmountMinor int64      `json:"amount_minor"`
	Currency    string     `json:"currency"`
	Label       string     `json:"label"`
	FirstName   string     `json:"first_name"`
	LastName    string     `json:"last_name"`
	StartedAt   *time.Time `json:"started_at"`
	PeriodEnd   *time.Time `json:"current_period_end"`
	FailedAt    *time.Time `json:"failed_at"`
	CancelledAt *time.Time `json:"cancelled_at"`
}

// day is a date for the admin table, "" when there is none.
func day(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format("2006-01-02")
}

// serveRecurring is GET /admin/recurring: the figures of running gifts and a
// list with failed payments first, without any email or Stripe id.
func serveRecurring(r sdk.HTTPRequest) sdk.HTTPResponse {
	status := queryValue(r, "status")
	if status != "" && !subStatuses[status] {
		return failReply(http.StatusBadRequest, "unknown status")
	}
	t := now().UTC()
	month := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
	var c struct {
		MonthlyDonors  int `json:"monthly_donors"`
		NewMonth       int `json:"new_month"`
		Failed         int `json:"failed"`
		CancelledMonth int `json:"cancelled_month"`
	}
	if err := dbJSON(recurringCountsSQL, &c, month); err != nil {
		logWarn("recurring counts failed: " + hostCode(err))
		return unavailable()
	}
	var list []recurringRow
	if err := dbJSON(recurringListSQL, &list, status); err != nil {
		logWarn("recurring list failed: " + hostCode(err))
		return unavailable()
	}
	rows := make([]map[string]any, 0, len(list))
	for _, s := range list {
		rows = append(rows, map[string]any{
			"id":           s.ID,
			"status":       s.Status,
			"frequency":    s.Frequency,
			"amount":       formatAmount(s.AmountMinor, s.Currency),
			"label":        s.Label,
			"donor":        giftView{FirstName: s.FirstName, LastName: s.LastName}.donorName(),
			"since":        day(s.StartedAt),
			"next":         day(s.PeriodEnd),
			"failed_at":    day(s.FailedAt),
			"cancelled_at": day(s.CancelledAt),
		})
	}
	return jsonReply(http.StatusOK, map[string]any{
		"monthly_donors":  c.MonthlyDonors,
		"new_month":       c.NewMonth,
		"failed":          c.Failed,
		"cancelled_month": c.CancelledMonth,
		"rows":            rows,
	})
}

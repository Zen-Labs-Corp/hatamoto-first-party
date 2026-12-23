package main

import (
	"strings"
	"time"
)

// Reports: one SQL statement per figure. The range is site-local dates; every
// bound and every bucket is computed in Postgres with AT TIME ZONE, so the module
// carries no zone database and no sum is ever formed in Go.

const (
	maxReportDays = 366
	defaultDays   = 30
	reportDay     = "2006-01-02"
)

type reportRange struct{ From, To string } // site-local YYYY-MM-DD, inclusive

// parseRange reads from and to. Both empty gives the last 30 local days including
// today. today is the site-local date. The second result is a refusal text, empty when the range is fine.
func parseRange(q map[string]string, today string) (reportRange, string) {
	t, err := time.Parse(reportDay, today)
	if err != nil {
		return reportRange{}, "the date is not valid"
	}
	to, from := t, t.AddDate(0, 0, -(defaultDays-1))
	if v := q["to"]; v != "" {
		if to, err = time.Parse(reportDay, v); err != nil {
			return reportRange{}, "to is not a date (use YYYY-MM-DD)"
		}
		from = to.AddDate(0, 0, -(defaultDays - 1))
	}
	if v := q["from"]; v != "" {
		if from, err = time.Parse(reportDay, v); err != nil {
			return reportRange{}, "from is not a date (use YYYY-MM-DD)"
		}
		if q["to"] == "" {
			to = t
		}
	}
	switch {
	case from.After(to):
		return reportRange{}, "from is after to"
	case to.Sub(from) > (maxReportDays-1)*24*time.Hour:
		return reportRange{}, "the range is longer than 366 days"
	}
	return reportRange{From: from.Format(reportDay), To: to.Format(reportDay)}, ""
}

type bucket struct {
	Key       string `json:"key"`
	Sales     int64  `json:"sales"`
	Orders    int64  `json:"orders"`
	Discounts int64  `json:"discounts"`
	Refunds   int64  `json:"refunds"`
}

type topProduct struct {
	ProductID string `json:"product_id"`
	Name      string `json:"name"`
	Qty       int64  `json:"qty"`
	Sales     int64  `json:"sales"`
}

type codeUse struct {
	Code     string `json:"code"`
	Uses     int64  `json:"uses"`
	Discount int64  `json:"discount"`
}

type report struct {
	TimeZone   string `json:"time_zone"`
	TZFallback bool   `json:"tz_fallback"`
	From       string `json:"from"`
	To         string `json:"to"`
	Currency   string `json:"currency"`
	Sales      int64  `json:"sales"`
	Orders     int64  `json:"orders"`
	Average    int64  `json:"average"`
	Discounts  int64  `json:"discounts"`
	Refunds    struct {
		Count  int64 `json:"count"`
		Amount int64 `json:"amount"`
	} `json:"refunds"`
	Net           int64        `json:"net"`
	Days          []bucket     `json:"days"`
	Months        []bucket     `json:"months"`
	Top           []topProduct `json:"top_products"`
	Codes         []codeUse    `json:"codes"`
	GiftOwed      int64        `json:"gift_card_owed"`
	Stock         stockValue   `json:"stock_value"`
	OtherCurrency int64        `json:"other_currency_orders"`
}

type stockValue struct {
	Value       int64 `json:"value"`
	MissingCost int64 `json:"missing_cost"`
}

// The statements take $1 from, $2 to, $3 currency and the zone as $4 (zoneJSON appends it).
const (
	paidFrom = ` FROM orders o WHERE o.paid_at >= ($1::date)::timestamp AT TIME ZONE $4
  AND o.paid_at < ($2::date + 1)::timestamp AT TIME ZONE $4
  AND o.status NOT IN ('pending', 'expired')`
	paidInCurrency = paidFrom + ` AND o.currency = $3`

	// A refund counts on the day it was made, in the currency of its order.
	refundsFrom = ` FROM refunds rf JOIN orders o ON o.id = rf.order_id
  WHERE rf.created_at >= ($1::date)::timestamp AT TIME ZONE $4
  AND rf.created_at < ($2::date + 1)::timestamp AT TIME ZONE $4 AND o.currency = $3`
)

const reportTodaySQL = `SELECT to_jsonb(to_char($1::timestamptz AT TIME ZONE $2, 'YYYY-MM-DD'))`

const reportTotalsSQL = `SELECT jsonb_build_object(
  'sales', COALESCE(sum(o.total) FILTER (WHERE o.currency = $3), 0)::bigint,
  'orders', count(*) FILTER (WHERE o.currency = $3),
  'discounts', COALESCE(sum(o.discount_total) FILTER (WHERE o.currency = $3), 0)::bigint,
  'other_currency_orders', count(*) FILTER (WHERE o.currency <> $3))` + paidFrom

const reportRefundsSQL = `SELECT jsonb_build_object('count', count(*), 'amount', COALESCE(sum(rf.amount), 0)::bigint)` + refundsFrom

// bucketSQL lists every day (or month) of the range, also the empty ones, with its
// sales, orders, discounts and refunds. %KEY% is the to_char format, %STEP% the series step,
// %FIRST% the first bucket start.
const bucketTemplate = `WITH b AS (SELECT g::date AS d FROM generate_series(%FIRST%, $2::date::timestamp, '%STEP%') g),
s AS (SELECT to_char(o.paid_at AT TIME ZONE $4, '%KEY%') AS k, count(*) AS n, sum(o.total) AS sales, sum(o.discount_total) AS disc` + paidInCurrency + ` GROUP BY 1),
r AS (SELECT to_char(rf.created_at AT TIME ZONE $4, '%KEY%') AS k, sum(rf.amount) AS amount` + refundsFrom + ` GROUP BY 1)
SELECT COALESCE(jsonb_agg(jsonb_build_object('key', to_char(b.d, '%KEY%'), 'sales', COALESCE(s.sales, 0)::bigint,
  'orders', COALESCE(s.n, 0), 'discounts', COALESCE(s.disc, 0)::bigint, 'refunds', COALESCE(r.amount, 0)::bigint) ORDER BY b.d), '[]'::jsonb)
FROM b LEFT JOIN s ON s.k = to_char(b.d, '%KEY%') LEFT JOIN r ON r.k = to_char(b.d, '%KEY%')`

var (
	reportDaysSQL = strings.NewReplacer("%KEY%", "YYYY-MM-DD", "%STEP%", "1 day", "%FIRST%", "$1::date::timestamp").Replace(bucketTemplate)
	// Months start at the first of the month of from; the series gives dates inside each month.
	reportMonthsSQL = strings.NewReplacer("%KEY%", "YYYY-MM", "%STEP%", "1 month", "%FIRST%", "date_trunc('month', $1::date::timestamp)").Replace(bucketTemplate)
)

// reportTopSQL: ten best sellers by sales (line amount less its discount), named by the latest order.
const reportTopSQL = `SELECT COALESCE(jsonb_agg(t ORDER BY (t->>'sales')::bigint DESC, t->>'product_id'), '[]'::jsonb) FROM (
  SELECT jsonb_build_object('product_id', l.product_id, 'name', (array_agg(l.name ORDER BY o.paid_at DESC))[1],
    'qty', sum(l.qty)::bigint, 'sales', sum(l.unit_amount * l.qty - l.discount)::bigint) AS t
  FROM order_lines l JOIN orders o ON o.id = l.order_id
  WHERE o.paid_at >= ($1::date)::timestamp AT TIME ZONE $4 AND o.paid_at < ($2::date + 1)::timestamp AT TIME ZONE $4
  AND o.status NOT IN ('pending', 'expired') AND o.currency = $3
  GROUP BY l.product_id ORDER BY sum(l.unit_amount * l.qty - l.discount) DESC, l.product_id LIMIT 10) x`

const reportCodesSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('code', c.code, 'uses', c.uses, 'discount', c.discount) ORDER BY c.uses DESC, c.code), '[]'::jsonb)
FROM (SELECT o.discount_code AS code, count(*) AS uses, sum(o.discount_total)::bigint AS discount` + paidInCurrency + ` AND o.discount_code <> ''
  GROUP BY o.discount_code ORDER BY count(*) DESC, o.discount_code LIMIT 50) c`

// reportGiftSQL: what live gift cards still owe, now. $1 currency, $2 now.
const reportGiftSQL = `SELECT to_jsonb(COALESCE(sum(balance), 0)::bigint) FROM gift_cards
WHERE disabled_at IS NULL AND currency = $1 AND (expires_at IS NULL OR expires_at > $2::timestamptz)`

const reportStockSQL = `SELECT jsonb_build_object('value', COALESCE(sum(s.on_hand::bigint * v.cost), 0)::bigint,
  'missing_cost', count(*) FILTER (WHERE v.cost IS NULL))
FROM stock s JOIN variants v ON v.product_id = s.product_id AND v.key = s.variant_key
WHERE s.tracked AND v.archived_at IS NULL`

// siteToday is the site-local date of now.
func siteToday(tz string, at time.Time) (string, bool, error) {
	var day string
	fb, err := zoneJSON(reportTodaySQL, &day, tz, stamp(at))
	return day, fb, err
}

// buildReport runs one statement per figure. A zone Postgres refuses falls back to UTC for the
// whole report.
func buildReport(rg reportRange, tz string, tzFallback bool, cur string, at time.Time) (report, error) {
	rep := report{TimeZone: tz, TZFallback: tzFallback, From: rg.From, To: rg.To, Currency: cur}
	args := []any{rg.From, rg.To, cur}
	run := func(sql string, out any, a ...any) error {
		fb, err := zoneJSON(sql, out, rep.TimeZone, a...)
		if fb {
			rep.TimeZone, rep.TZFallback = "UTC", true
		}
		return err
	}
	var totals struct {
		Sales     int64 `json:"sales"`
		Orders    int64 `json:"orders"`
		Discounts int64 `json:"discounts"`
		Other     int64 `json:"other_currency_orders"`
	}
	for _, step := range []struct {
		sql string
		out any
		a   []any
	}{
		{reportTotalsSQL, &totals, args},
		{reportRefundsSQL, &rep.Refunds, args},
		{reportDaysSQL, &rep.Days, args},
		{reportMonthsSQL, &rep.Months, args},
		{reportTopSQL, &rep.Top, args},
		{reportCodesSQL, &rep.Codes, args},
	} {
		if err := run(step.sql, step.out, step.a...); err != nil {
			return rep, err
		}
	}
	rep.Sales, rep.Orders, rep.Discounts, rep.OtherCurrency = totals.Sales, totals.Orders, totals.Discounts, totals.Other
	if rep.Orders > 0 {
		rep.Average = rep.Sales / rep.Orders
	}
	rep.Net = rep.Sales - rep.Refunds.Amount
	if err := dbJSON(reportGiftSQL, &rep.GiftOwed, cur, stamp(at)); err != nil {
		return rep, err
	}
	if err := dbJSON(reportStockSQL, &rep.Stock); err != nil {
		return rep, err
	}
	return rep, nil
}

package main

import (
	"fmt"
	"testing"
	"time"
)

// seedPaid inserts a paid order of one line. paidAt is a UTC timestamp.
func seedPaid(t *testing.T, e *pgEnvT, n int, paidAt, cur string, total int64, code string, disc int64, status string) int64 {
	t.Helper()
	token := fmt.Sprintf("%032x", n)
	seed(t, e, `INSERT INTO orders (token, status, hold_state, method, currency, items_total, shipping_total, total, discount_code, discount_total,
    hold_until, created_at, updated_at, paid_at) VALUES ($1, $2, 'sold', 'delivery', $3, $4, 0, $4, $5, $6, $7::timestamptz, $7::timestamptz, $7::timestamptz, $7::timestamptz)`,
		token, status, cur, total, code, disc, paidAt)
	id := count(t, e, `SELECT id FROM orders WHERE token = $1`, token)
	seed(t, e, `INSERT INTO order_lines (order_id, pos, product_id, name, unit_amount, qty, tracked, discount) VALUES ($1, 1, 'p1', 'Tea towel', $2, 1, true, $3)`, id, total+disc, disc)
	return id
}

func TestReportBucketsFollowSiteZone(t *testing.T) {
	for _, c := range []struct {
		tz            string
		before, after string // the last minute of the 10th and the first of the 11th, in UTC
	}{
		{"Europe/Berlin", "2026-01-10T22:59:00Z", "2026-01-10T23:30:00Z"},
		{"Pacific/Auckland", "2026-01-10T10:59:00Z", "2026-01-10T11:30:00Z"},
		{"UTC", "2026-01-10T23:59:00Z", "2026-01-11T00:01:00Z"},
	} {
		t.Run(c.tz, func(t *testing.T) {
			e := openPG(t)
			seedPaid(t, e, 1, c.before, "EUR", 1000, "", 0, "paid")
			seedPaid(t, e, 2, c.after, "EUR", 2000, "", 0, "paid")
			seedPaid(t, e, 3, c.after, "EUR", 4000, "", 0, "pending") // never counted
			seedPaid(t, e, 4, c.after, "USD", 8000, "", 0, "paid")    // other currency
			rep, err := buildReport(reportRange{"2026-01-10", "2026-01-11"}, c.tz, false, "EUR", time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatal(err)
			}
			if rep.TZFallback || rep.TimeZone != c.tz {
				t.Errorf("zone = %s fallback %v", rep.TimeZone, rep.TZFallback)
			}
			if len(rep.Days) != 2 || rep.Days[0].Key != "2026-01-10" || rep.Days[0].Sales != 1000 || rep.Days[1].Key != "2026-01-11" || rep.Days[1].Sales != 2000 {
				t.Errorf("days = %+v", rep.Days)
			}
			if rep.Sales != 3000 || rep.Orders != 2 || rep.Average != 1500 || rep.OtherCurrency != 1 {
				t.Errorf("totals = %d %d %d other %d", rep.Sales, rep.Orders, rep.Average, rep.OtherCurrency)
			}
			if len(rep.Months) != 1 || rep.Months[0].Key != "2026-01" || rep.Months[0].Sales != 3000 {
				t.Errorf("months = %+v", rep.Months)
			}
		})
	}
}

func TestReportFigures(t *testing.T) {
	e := openPG(t)
	a := seedPaid(t, e, 1, "2026-02-03T10:00:00Z", "EUR", 1800, "SAVE10", 200, "paid")
	seedPaid(t, e, 2, "2026-02-04T10:00:00Z", "EUR", 3000, "SAVE10", 400, "shipped")
	seedPaid(t, e, 3, "2026-02-05T10:00:00Z", "EUR", 500, "", 0, "paid")
	seedPaid(t, e, 4, "2026-03-05T10:00:00Z", "EUR", 700, "", 0, "paid") // outside the range
	seed(t, e, `INSERT INTO refunds (order_id, amount, source, created_at) VALUES ($1, 300, 'admin', '2026-02-06T09:00:00Z'), ($1, 100, 'admin', '2026-03-09T09:00:00Z')`, a)
	seed(t, e, `INSERT INTO gift_cards (actor, code_hash, initial, balance, currency, send_at, created_at, expires_at, disabled_at) VALUES
    ('u1', repeat('a', 64), 5000, 4000, 'EUR', now(), now(), NULL, NULL),
    ('u1', repeat('b', 64), 5000, 1000, 'EUR', now(), now(), '2026-01-01T00:00:00Z', NULL),
    ('u1', repeat('c', 64), 5000, 2000, 'EUR', now(), now(), NULL, now()),
    ('u1', repeat('d', 64), 5000, 3000, 'USD', now(), now(), NULL, NULL)`)
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, updated_at, tracked) VALUES ('p1', '', 10, 0, now(), true), ('p2', '', 4, 0, now(), true), ('p3', '', 9, 0, now(), false)`)
	seed(t, e, `INSERT INTO variants (product_id, key, cost, price) VALUES ('p1', '', 250, 900), ('p2', '', NULL, 900), ('p3', '', 100, 900)`)
	rep, err := buildReport(reportRange{"2026-02-01", "2026-02-28"}, "Europe/Berlin", false, "EUR", time.Date(2026, 2, 20, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Sales != 5300 || rep.Orders != 3 || rep.Discounts != 600 || rep.Average != 1766 {
		t.Errorf("totals = %+v", rep)
	}
	if rep.Refunds.Count != 1 || rep.Refunds.Amount != 300 || rep.Net != 5000 {
		t.Errorf("refunds = %+v net %d (a refund counts on its own date)", rep.Refunds, rep.Net)
	}
	if len(rep.Days) != 28 || rep.Days[5].Key != "2026-02-06" || rep.Days[5].Refunds != 300 || rep.Days[2].Discounts != 200 {
		t.Errorf("days = %+v", rep.Days)
	}
	if len(rep.Top) != 1 || rep.Top[0].ProductID != "p1" || rep.Top[0].Qty != 3 || rep.Top[0].Sales != 5300 {
		t.Errorf("top = %+v", rep.Top)
	}
	if len(rep.Codes) != 1 || rep.Codes[0] != (codeUse{"SAVE10", 2, 600}) {
		t.Errorf("codes = %+v", rep.Codes)
	}
	if rep.GiftOwed != 4000 {
		t.Errorf("gift owed = %d, want the live EUR card only", rep.GiftOwed)
	}
	if rep.Stock != (stockValue{Value: 2500, MissingCost: 1}) {
		t.Errorf("stock value = %+v", rep.Stock)
	}
}

func TestReportUnknownZoneFallsBackToUTC(t *testing.T) {
	e := openPG(t)
	seedPaid(t, e, 1, "2026-02-03T23:30:00Z", "EUR", 1000, "", 0, "paid")
	rep, err := buildReport(reportRange{"2026-02-03", "2026-02-03"}, "Nowhere/Land", false, "EUR", time.Date(2026, 2, 20, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if !rep.TZFallback || rep.TimeZone != "UTC" || rep.Sales != 1000 {
		t.Errorf("report = zone %s fallback %v sales %d", rep.TimeZone, rep.TZFallback, rep.Sales)
	}
	day, fb, err := siteToday("Nowhere/Land", time.Date(2026, 2, 20, 23, 30, 0, 0, time.UTC))
	if err != nil || !fb || day != "2026-02-20" {
		t.Errorf("siteToday = %q %v %v", day, fb, err)
	}
	if day, fb, err = siteToday("Asia/Tokyo", time.Date(2026, 2, 20, 23, 30, 0, 0, time.UTC)); err != nil || fb || day != "2026-02-21" {
		t.Errorf("siteToday Tokyo = %q %v %v", day, fb, err)
	}
}

func TestReportFiftyThousandOrders(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO orders (token, status, hold_state, method, currency, items_total, shipping_total, total, discount_code, discount_total, hold_until, created_at, updated_at, paid_at)
  SELECT md5(i::text), 'paid', 'sold', 'delivery', 'EUR', 1000 + i % 50, 0, 1000 + i % 50, CASE WHEN i % 7 = 0 THEN 'CODE' || (i % 5) ELSE '' END, CASE WHEN i % 7 = 0 THEN 100 ELSE 0 END,
    '2026-06-01T00:00:00Z', '2026-06-01T00:00:00Z', '2026-06-01T00:00:00Z', '2026-06-01T00:00:00Z'::timestamptz - (i % 360) * interval '1 day' - (i % 24) * interval '1 hour'
  FROM generate_series(1, 50000) i`)
	seed(t, e, `INSERT INTO order_lines (order_id, pos, product_id, name, unit_amount, qty, tracked)
  SELECT o.id, p, 'p' || (o.id % 40), 'Product ' || (o.id % 40), 500, 1 + (o.id % 3)::int, true FROM orders o, generate_series(1, 2) p`)
	seed(t, e, `INSERT INTO refunds (order_id, amount, source, created_at) SELECT id, 100, 'admin', paid_at FROM orders WHERE id % 20 = 0`)
	start := time.Now()
	rep, err := buildReport(reportRange{"2025-06-02", "2026-06-02"}, "Europe/Berlin", false, "EUR", time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("report took %s, want under 5s", d)
	}
	if rep.Orders != 50000 || len(rep.Days) != 366 || len(rep.Top) != 10 || rep.Refunds.Count != 2500 {
		t.Errorf("report = orders %d days %d top %d refunds %d", rep.Orders, len(rep.Days), len(rep.Top), rep.Refunds.Count)
	}
}

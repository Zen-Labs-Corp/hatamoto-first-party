package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// dailyShop opens a Postgres schema with a settings answer of its own and a
// product list of three products.
func dailyShop(t *testing.T, settings string) *pgEnvT {
	t.Helper()
	e := openPG(t)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		switch fn {
		case sdk.FnSettingsGet:
			return json.Unmarshal([]byte(settings), out)
		case sdk.FnEntitiesList:
			return json.Unmarshal([]byte(`{"items":[
 {"id":"p-tea","schema_slug":"product","name":"Tea","status":"published","attributes":{"variants":[{"key":"small","label":"Small"}]}},
 {"id":"p-pot","schema_slug":"product","name":"Pot","status":"published","attributes":{}}],"next_cursor":null}`), out)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	return e
}

func at(day, clock string) func() time.Time {
	tm, err := time.Parse(time.RFC3339, day+"T"+clock+":00Z")
	if err != nil {
		panic(err)
	}
	return func() time.Time { return tm }
}

func atTime(t *testing.T, day, clock string) {
	t.Helper()
	orig := now
	now = at(day, clock)
	t.Cleanup(func() { now = orig })
}

func lowStockSeed(t *testing.T, e *pgEnvT) {
	t.Helper()
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, tracked, updated_at) VALUES
 ('p-tea', 'small', 2, 0, true, now()), ('p-tea', 'large', 50, 0, true, now()), ('p-gone', '', 0, 0, false, now())`)
}

func TestLowStockRunSQLGuard(t *testing.T) {
	assertGuardWords(t, lowStockRunSQL)
	assertGuardWords(t, localNowSQL)
	assertGuardWords(t, sqlLowStock)
}

func TestDailyLowStockRuns(t *testing.T) {
	e := dailyShop(t, `{"owner_email":"owner@example.com","order_prefix":"HL-"}`)
	lowStockSeed(t, e)
	runs := func() int64 { return count(t, e, `SELECT count(*) FROM daily_runs WHERE job = 'low_stock'`) }
	mails := func() int64 { return count(t, e, `SELECT count(*) FROM mail_queue WHERE kind = 'owner_low_stock'`) }

	atTime(t, "2027-01-01", "07:00")
	daily()
	if runs() != 0 || mails() != 0 {
		t.Fatalf("before the hour: %d runs, %d mails", runs(), mails())
	}
	atTime(t, "2027-01-01", "09:00")
	daily()
	if runs() != 1 || mails() != 1 {
		t.Fatalf("first run: %d runs, %d mails", runs(), mails())
	}
	atTime(t, "2027-01-01", "10:00")
	daily()
	if runs() != 1 || mails() != 1 {
		t.Fatalf("second run of the day: %d runs, %d mails", runs(), mails())
	}
	atTime(t, "2027-01-02", "09:00")
	daily()
	if runs() != 2 || mails() != 1 {
		t.Fatalf("same list next day: %d runs, %d mails", runs(), mails())
	}
	seed(t, e, `UPDATE stock SET on_hand = 1 WHERE product_id = 'p-tea' AND variant_key = 'large'`)
	seed(t, e, `UPDATE stock SET on_hand = 3 WHERE product_id = 'p-tea' AND variant_key = 'large'`)
	atTime(t, "2027-01-03", "09:00")
	daily()
	if runs() != 3 || mails() != 2 {
		t.Fatalf("list grew: %d runs, %d mails", runs(), mails())
	}
	// the list empties: the run is recorded, no mail; it comes back: mail again
	seed(t, e, `UPDATE stock SET on_hand = 40 WHERE tracked`)
	atTime(t, "2027-01-04", "09:00")
	daily()
	if runs() != 4 || mails() != 2 {
		t.Fatalf("empty list: %d runs, %d mails", runs(), mails())
	}
	seed(t, e, `UPDATE stock SET on_hand = 1 WHERE product_id = 'p-tea' AND variant_key = 'small'`)
	atTime(t, "2027-01-05", "09:00")
	daily()
	if runs() != 5 || mails() != 3 {
		t.Fatalf("list back: %d runs, %d mails", runs(), mails())
	}
}

func TestDailyHonoursTheConfiguredHour(t *testing.T) {
	e := dailyShop(t, `{"low_stock_hour":"21:30","low_stock_threshold":0}`)
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, tracked, updated_at) VALUES ('p-pot', '', 0, 0, true, now())`)
	atTime(t, "2027-01-01", "20:59")
	daily()
	if n := count(t, e, `SELECT count(*) FROM daily_runs`); n != 0 {
		t.Fatalf("ran at 20:59: %d", n)
	}
	// the cron minute is arbitrary: minutes are rounded down to the hour
	atTime(t, "2027-01-01", "21:05")
	daily()
	if n := count(t, e, `SELECT count(*) FROM mail_queue`); n != 1 {
		t.Fatalf("mails at 21:05: %d", n)
	}
}

// 23:59 still sends on the tick at 23:05, the only tick of that hour.
func TestDailyLateHourFiresOnTheHourlyTick(t *testing.T) {
	e := dailyShop(t, `{"low_stock_hour":"23:59","low_stock_threshold":0}`)
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, tracked, updated_at) VALUES ('p-pot', '', 0, 0, true, now())`)
	atTime(t, "2027-01-01", "22:05")
	daily()
	if n := count(t, e, `SELECT count(*) FROM daily_runs`); n != 0 {
		t.Fatalf("ran at 22:05: %d", n)
	}
	atTime(t, "2027-01-01", "23:05")
	daily()
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE kind = 'owner_low_stock'`); n != 1 {
		t.Fatalf("mails at 23:05: %d", n)
	}
}

func TestLowStockMailBody(t *testing.T) {
	e := dailyShop(t, `{"owner_email":"owner@example.com","low_stock_threshold":3}`)
	lowStockSeed(t, e)
	m, ok, err := compose(mailOwnerLowStock, 0, "2027-01-01")
	if err != nil || !ok {
		t.Fatalf("compose: ok=%v err=%v", ok, err)
	}
	if m.To != "owner@example.com" || m.Subject != "Low stock: 1 product" ||
		!strings.Contains(m.Text, "Tea, Small: 2 left") || strings.Contains(m.Text, "large") || strings.Contains(m.Text, "p-gone") {
		t.Errorf("mail = %+v", m)
	}
	// every row is capped and the rest counted
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, tracked, updated_at)
 SELECT 'x' || g, '', 1, 0, true, now() FROM generate_series(1, 60) g`)
	m, ok, err = compose(mailOwnerLowStock, 0, "2027-01-02")
	if err != nil || !ok || !strings.Contains(m.Text, "and 11 more") || m.Subject != "Low stock: 61 products" {
		t.Errorf("long list: ok=%v err=%v subject=%q text=%.200q", ok, err, m.Subject, m.Text)
	}
	// nothing low: nothing to send
	seed(t, e, `UPDATE stock SET on_hand = 90`)
	if _, ok, err := compose(mailOwnerLowStock, 0, ""); ok || err != nil {
		t.Errorf("empty list: ok=%v err=%v", ok, err)
	}
}

func TestLowStockMailNeedsOwnerEmail(t *testing.T) {
	e := dailyShop(t, `{}`)
	lowStockSeed(t, e)
	if _, ok, err := compose(mailOwnerLowStock, 0, "2027-01-01"); ok || err != nil {
		t.Errorf("no owner email: ok=%v err=%v", ok, err)
	}
}

func TestDailyCronNeverFails(t *testing.T) {
	h := newFakeHost(t)
	h.settings = "{}"
	h.answer = func(c call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	}
	atTime(t, "2027-01-01", "23:00")
	daily() // must not panic; the failure is logged
	logs := strings.Join(h.logs, "\n")
	if !strings.Contains(logs, "daily zone failed") || !strings.Contains(logs, "daily site zone (using UTC) failed") {
		t.Errorf("logs = %v", h.logs)
	}
}

// zoneShop is dailyShop on a host that reports the site time zone.
func zoneShop(t *testing.T, settings, zone string) *pgEnvT {
	t.Helper()
	e := dailyShop(t, settings)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSiteInfo {
			return json.Unmarshal([]byte(`{"title":"Shop","time_zone":"`+zone+`"}`), out)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	return e
}

func TestDailyWaitsForTheSiteHour(t *testing.T) {
	e := zoneShop(t, `{"low_stock_hour":"08:00","low_stock_threshold":0}`, "Europe/Berlin")
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, tracked, updated_at) VALUES ('p-pot', '', 0, 0, true, now())`)
	// 06:30 UTC is 07:30 in Berlin in January: not yet
	atTime(t, "2027-01-11", "06:30")
	daily()
	if n := count(t, e, `SELECT count(*) FROM daily_runs`); n != 0 {
		t.Fatalf("ran at 07:30 local: %d", n)
	}
	// 07:30 UTC is 08:30 local
	atTime(t, "2027-01-11", "07:30")
	daily()
	if n := count(t, e, `SELECT count(*) FROM daily_runs WHERE day = '2027-01-11'`); n != 1 {
		t.Fatalf("no run at 08:30 local: %d", n)
	}
}

func TestDailyKeysTheRunByTheLocalDay(t *testing.T) {
	e := zoneShop(t, `{"low_stock_hour":"08:00","low_stock_threshold":0}`, "Pacific/Auckland")
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, tracked, updated_at) VALUES ('p-pot', '', 0, 0, true, now())`)
	// 20:30 UTC on the 11th is 09:30 on the 12th in Auckland (UTC+13 in January)
	atTime(t, "2027-01-11", "20:30")
	daily()
	if n := count(t, e, `SELECT count(*) FROM daily_runs WHERE day = '2027-01-12'`); n != 1 {
		t.Fatalf("run not keyed by the local day: %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM daily_runs WHERE day = '2027-01-11'`); n != 0 {
		t.Fatalf("a run is keyed by the UTC day: %d", n)
	}
}

func TestDailyWithoutSiteInfoUsesUTC(t *testing.T) {
	e := dailyShop(t, `{"low_stock_hour":"08:00","low_stock_threshold":0}`)
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, tracked, updated_at) VALUES ('p-pot', '', 0, 0, true, now())`)
	atTime(t, "2027-01-11", "07:30")
	daily()
	if n := count(t, e, `SELECT count(*) FROM daily_runs`); n != 0 {
		t.Fatalf("ran at 07:30 UTC: %d", n)
	}
	atTime(t, "2027-01-11", "08:30")
	daily()
	if n := count(t, e, `SELECT count(*) FROM daily_runs WHERE day = '2027-01-11'`); n != 1 {
		t.Fatalf("no run at 08:30 UTC: %d", n)
	}
}

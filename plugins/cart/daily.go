package main

import (
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnCron(cronDaily, func(sdk.CronEvent) error {
		daily()
		return nil
	})
}

// daily runs the once-a-day jobs. The cron fires hourly; a job waits for its
// hour (site time; UTC when the host does not share it), runs once per local
// day and swallows its errors: the next hour tries again. The setting is HH:MM
// but the cron minute is arbitrary, so the minutes are rounded down to the
// hour: the job is due on the first tick in hour HH or later.
func daily() {
	s, err := readSettings()
	if err != nil {
		logStep("daily settings", err)
		return
	}
	tz, why := siteZoneWhy()
	if why != nil {
		logStep("daily site zone (using UTC)", why)
	}
	t := now()
	var local struct{ Hour, Day string }
	if _, err := zoneJSON(localNowSQL, &local, tz, stamp(t)); err != nil {
		logStep("daily zone", err)
		return
	}
	if len(s.LowStockHour) < 2 || local.Hour < s.LowStockHour[:2] {
		return
	}
	if err := lowStockRun(local.Day, t, s.LowStock); err != nil {
		logStep("low stock", err)
	}
}

// localNowSQL is the site-local hour (HH24) and day (YYYY-MM-DD) of $1; $2 is the zone.
const localNowSQL = `SELECT jsonb_build_object(
  'hour', to_char($1::timestamptz AT TIME ZONE $2::text, 'HH24'),
  'day', to_char($1::timestamptz AT TIME ZONE $2::text, 'YYYY-MM-DD'))`

// lowStockRunSQL records today's low-stock run and queues the owner mail when
// the list is not empty and differs from the previous run's. $1 day (YYYY-MM-DD),
// $2 threshold, $3 now. A second run on the same day changes nothing.
const lowStockRunSQL = `WITH low AS (
  SELECT product_id || '/' || variant_key AS k FROM stock WHERE tracked AND on_hand - reserved <= $2::int
), d AS (
  SELECT md5(COALESCE(string_agg(k, ',' ORDER BY k), '')) AS digest, count(*) AS n FROM low
), prev AS (
  SELECT digest FROM daily_runs WHERE job = 'low_stock' AND day < $1::text::date ORDER BY day DESC LIMIT 1
), ins AS (
  INSERT INTO daily_runs (job, day, digest, ran_at) SELECT 'low_stock', $1::text::date, d.digest, $3::timestamptz FROM d
  ON CONFLICT (job, day) DO NOTHING RETURNING digest
), m AS (
  INSERT INTO mail_queue (kind, order_id, dedupe, next_at, created_at)
  SELECT 'owner_low_stock', 0, 'owner_low_stock:0:' || $1::text, $3::timestamptz, $3::timestamptz FROM ins, d
  WHERE d.n > 0 AND ins.digest IS DISTINCT FROM (SELECT digest FROM prev)
  ON CONFLICT (dedupe) DO NOTHING RETURNING 1
)
SELECT jsonb_build_object('ran', EXISTS (SELECT 1 FROM ins), 'queued', EXISTS (SELECT 1 FROM m))`

// lowStockRun runs the low-stock job for the site-local day (YYYY-MM-DD); t is the run time.
func lowStockRun(day string, t time.Time, threshold int) error {
	var res struct{ Ran, Queued bool }
	return dbJSON(lowStockRunSQL, &res, day, threshold, stamp(t))
}

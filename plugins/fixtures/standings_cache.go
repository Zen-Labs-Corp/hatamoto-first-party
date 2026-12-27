package main

import (
	"encoding/json"
	"errors"
	"strconv"
)

// The tables page is built from one snapshot and kept in fx_standings_cache, keyed by the filter, the
// page and the time zone. Every write that can change a table bumps fx_cache_gen, which makes older rows
// miss; a row also expires after five minutes, so a missed bump shows stale data for that long at most.
const (
	sqlCacheGet = `SELECT c.body FROM fx_standings_cache c JOIN fx_cache_gen g ON g.gen = c.gen ` +
		`WHERE c.key = $1::text AND c.built_at > now() - interval '5 minutes'`
	sqlCachePut = `INSERT INTO fx_standings_cache (key, gen, body) VALUES ($1::text, $2::bigint, $3::jsonb) ` +
		`ON CONFLICT (key) DO UPDATE SET gen = EXCLUDED.gen, body = EXCLUDED.body, built_at = now() ` +
		`WHERE fx_standings_cache.gen <= EXCLUDED.gen`
	sqlCacheBump  = `UPDATE fx_cache_gen SET gen = gen + 1`
	sqlCachePrune = `DELETE FROM fx_standings_cache WHERE built_at < now() - interval '1 day'`
)

// tablesKey names one cached page; the parts come from parsed numbers and the zone name.
func tablesKey(season, competition int64, page int, tz string) string {
	if len(tz) > 64 {
		tz = tz[:64]
	}
	return strconv.FormatInt(season, 10) + "|" + strconv.FormatInt(competition, 10) + "|" + strconv.Itoa(page) + "|" + tz
}

// standingsChanged marks every cached table stale. It never fails the caller: the five-minute age cap
// bounds what a missed bump costs.
func standingsChanged() {
	if err := dbExec(sqlCacheBump); err != nil {
		logWarn("fixtures: tables cache bump failed: " + hostCode(err))
	}
}

// cachedContent returns the content stored under key when it is current.
func cachedContent(key string) (map[string]any, bool) {
	var content map[string]any
	err := dbJSON(sqlCacheGet, &content, key)
	if err != nil {
		if !errors.Is(err, errNoRows) {
			logWarn("fixtures: tables cache read failed: " + hostCode(err))
		}
		return nil, false
	}
	return content, content["tables"] != nil
}

// storeContent keeps content under key, tagged with the generation its data was read at.
func storeContent(key string, gen int64, content map[string]any) {
	body, err := json.Marshal(content)
	if err != nil {
		return
	}
	if err := dbExec(sqlCachePut, key, gen, string(body)); err != nil {
		logWarn("fixtures: tables cache write failed: " + hostCode(err))
	}
}

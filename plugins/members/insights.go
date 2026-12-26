package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"sort"
	"time"

	"hatamoto.dev/sdk"
)

// The dashboard routes are owner only (importRoute). Every number is an
// aggregate: no route returns a member address or a per-member event. Opens and
// clicks come from sends only. Nothing here writes to the site's entities.

const (
	sourcesWindowDays = 90
	insightsWeeks     = 12
	topPostsMax       = 10
	// snapshotLookback holds the 12 weeks of the chart plus the 30 days the
	// month comparison needs.
	snapshotLookback = insightsWeeks*7 + 30
	// freeToPaidDays is the window of the free-to-paid ratio.
	freeToPaidDays = 90
)

// freeSignupCond is a member who signed up by themselves: not imported, not
// created by a Checkout, not waiting for a confirmation.
const freeSignupCond = "m.added_by <> 'import' AND m.source <> 'checkout' AND m.status <> 'pending'"

const (
	// sqlInsightsNow: $1 = 30 days ago, $2 = the free-to-paid window start.
	sqlInsightsNow = "SELECT jsonb_build_object('members', count(*) FILTER (WHERE " + memberCond + "), " +
		"'members_30d', count(*) FILTER (WHERE " + memberCond + " AND m.created_at >= $1::timestamptz), " +
		"'paid', count(*) FILTER (WHERE " + paidCond + "), " +
		"'ftp_base', count(*) FILTER (WHERE m.created_at >= $2::timestamptz AND " + freeSignupCond + "), " +
		"'ftp_paid', count(*) FILTER (WHERE m.created_at >= $2::timestamptz AND " + freeSignupCond + " AND " + paidCond + ")) FROM members m"
	// sqlSnapshotsWindow: $1 = first day wanted.
	sqlSnapshotsWindow = "SELECT coalesce(jsonb_agg(jsonb_build_object('day', day, 'members', members, 'paid', paid, 'mrr', mrr_minor, " +
		"'currency', currency, 'churned', churned) ORDER BY day), '[]'::jsonb) FROM snapshots WHERE day >= $1::date"

	// sqlTopPaths: $1 = window start. A post path is a source that starts with "/".
	sqlTopPaths = "SELECT coalesce(jsonb_agg(x), '[]'::jsonb) FROM (SELECT m.source AS path, count(*) AS signups, " +
		"count(*) FILTER (WHERE " + paidCond + ") AS paid FROM members m WHERE m.created_at >= $1::timestamptz " +
		"AND m.status <> 'pending' AND left(m.source, 1) = '/' GROUP BY m.source ORDER BY signups DESC, m.source LIMIT 10) x"
	// sqlOpensByEntity: $1 = jsonb array of entity ids; the latest issue of each.
	sqlOpensByEntity = "SELECT coalesce(jsonb_object_agg(x.entity_id, jsonb_build_object('sent', x.sent, 'opened', x.opened)), '{}'::jsonb) FROM (" +
		"SELECT DISTINCT ON (i.entity_id) i.entity_id, " +
		"(SELECT count(*) FROM sends s WHERE s.issue_id = i.id AND s.state = 'sent') AS sent, " +
		"(SELECT count(*) FROM sends s WHERE s.issue_id = i.id AND s.opened_at IS NOT NULL) AS opened " +
		"FROM issues i WHERE i.entity_id IN (SELECT jsonb_array_elements_text($1::jsonb)) AND i.state <> 'cancelled' " +
		"ORDER BY i.entity_id, i.id DESC) x"
	sqlIssues = "SELECT coalesce(jsonb_agg(jsonb_build_object('title', x.subject, 'sent', x.sent, 'opened', x.opened, 'clicked', x.clicked) ORDER BY x.id DESC), '[]'::jsonb) FROM (" +
		"SELECT i.id, i.subject, count(s.id) FILTER (WHERE s.state = 'sent') AS sent, " +
		"count(s.id) FILTER (WHERE s.opened_at IS NOT NULL) AS opened, count(s.id) FILTER (WHERE s.clicked_at IS NOT NULL) AS clicked " +
		"FROM issues i LEFT JOIN sends s ON s.issue_id = i.id WHERE i.state = 'done' GROUP BY i.id ORDER BY i.id DESC LIMIT 10) x"

	// sqlSources: $1 = window start. "labels" is the arrival label of the
	// signup event, "stored" what the member row says; both count the same members.
	sqlSources = "WITH src AS (SELECT CASE WHEN m.added_by = 'import' THEN 'import' WHEN m.added_by = 'admin' THEN 'added' " +
		"ELSE coalesce((SELECT e.ref FROM events e WHERE e.member_id = m.id AND e.kind = 'signup' ORDER BY e.created_at, e.id LIMIT 1), '') END AS label, " +
		"CASE WHEN m.added_by = 'import' THEN 'import' WHEN m.added_by = 'admin' THEN 'added' WHEN m.source = 'checkout' THEN 'checkout' " +
		"WHEN left(m.source, 1) = '/' THEN 'on-site' ELSE 'other' END AS stored " +
		"FROM members m WHERE m.created_at >= $1::timestamptz AND m.status <> 'pending') " +
		"SELECT jsonb_build_object(" +
		"'labels', (SELECT coalesce(jsonb_object_agg(k, n), '{}'::jsonb) FROM (SELECT label AS k, count(*) AS n FROM src GROUP BY label) a), " +
		"'stored', (SELECT coalesce(jsonb_object_agg(k, n), '{}'::jsonb) FROM (SELECT stored AS k, count(*) AS n FROM src GROUP BY stored) b))"
)

// snapRow is one row of the snapshots table as the window query returns it.
type snapRow struct {
	Day      string `json:"day"`
	Members  int64  `json:"members"`
	Paid     int64  `json:"paid"`
	MRR      int64  `json:"mrr"`
	Currency string `json:"currency"`
	Churned  int64  `json:"churned"`
}

func (s snapRow) date() time.Time {
	d, _ := time.Parse(snapshotDayLayout, s.Day)
	return d
}

// utcDay is t's UTC date at midnight.
func utcDay(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// percent1 is a/b in percent with one decimal; nil when b is 0.
func percent1(a, b int64) *float64 {
	if b == 0 {
		return nil
	}
	v := math.Round(float64(a)/float64(b)*1000) / 10
	return &v
}

// baseSnapshot is the newest snapshot at least days old, the start of a
// comparison window.
func baseSnapshot(snaps []snapRow, today time.Time, days int) (snapRow, bool) {
	limit := utcDay(today).AddDate(0, 0, -days)
	var best snapRow
	found := false
	for _, s := range snaps {
		d := s.date()
		if d.IsZero() || d.After(limit) {
			continue
		}
		if !found || d.After(best.date()) {
			best, found = s, true
		}
	}
	return best, found
}

// deltaFrom is the paid change since the base snapshot of days ago; ok is
// false without one.
func deltaFrom(snaps []snapRow, today time.Time, days int, paidNow int64) (int64, bool) {
	b, ok := baseSnapshot(snaps, today, days)
	return paidNow - b.Paid, ok
}

// churnPct is the members who left in the last 30 days (the churned of every
// snapshot after the base, up to today) over the paid members at the base. The
// note says why it is nil.
func churnPct(snaps []snapRow, today time.Time) (*float64, string) {
	b, ok := baseSnapshot(snaps, today, 30)
	if !ok {
		return nil, "History begins at install; churn appears after 30 days."
	}
	if b.Paid == 0 {
		return nil, "No paying members 30 days ago."
	}
	var left int64
	for _, s := range snaps {
		if d := s.date(); d.After(b.date()) && !d.After(utcDay(today)) {
			left += s.Churned
		}
	}
	return percent1(left, b.Paid), ""
}

type weekRow struct {
	Week    string `json:"week"`
	Members int64  `json:"members"`
	Paid    int64  `json:"paid"`
}

// weekly is the last snapshot of each ISO week of the last n weeks, oldest first.
func weekly(snaps []snapRow, today time.Time, n int) []weekRow {
	from := utcDay(today).AddDate(0, 0, -7*n)
	last := map[string]snapRow{}
	for _, s := range snaps {
		d := s.date()
		if d.IsZero() || !d.After(from) || d.After(utcDay(today)) {
			continue
		}
		y, w := d.ISOWeek()
		key := isoWeekKey(y, w)
		if cur, ok := last[key]; !ok || d.After(cur.date()) {
			last[key] = s
		}
	}
	out := make([]weekRow, 0, len(last))
	for k, s := range last {
		out = append(out, weekRow{Week: k, Members: s.Members, Paid: s.Paid})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Week < out[j].Week })
	return out
}

func isoWeekKey(y, w int) string { return fmt.Sprintf("%04d-W%02d", y, w) }

// serveInsights answers GET /admin/insights.
func serveInsights(r sdk.HTTPRequest) sdk.HTTPResponse {
	switch first(r.Query["view"]) {
	case "posts":
		return serveInsightsPosts(r)
	case "sources":
		return serveInsightsSources(r)
	}
	t := now()
	var raw struct {
		Members   int64 `json:"members"`
		Members30 int64 `json:"members_30d"`
		Paid      int64 `json:"paid"`
		FtpBase   int64 `json:"ftp_base"`
		FtpPaid   int64 `json:"ftp_paid"`
	}
	if err := dbJSON(sqlInsightsNow, &raw, timeArg(t.AddDate(0, 0, -30)), timeArg(t.AddDate(0, 0, -freeToPaidDays))); err != nil {
		logWarn("insights: counts " + hostCode(err))
		return unavailable()
	}
	var mrr []mrrRow
	if err := dbJSON(sqlMRR, &mrr, timeArg(t)); err != nil {
		logWarn("insights: mrr " + hostCode(err))
		return unavailable()
	}
	var snaps []snapRow
	if err := dbJSON(sqlSnapshotsWindow, &snaps, utcDay(t).AddDate(0, 0, -snapshotLookback).Format(snapshotDayLayout)); err != nil {
		logWarn("insights: snapshots " + hostCode(err))
		return unavailable()
	}
	out := map[string]any{
		"ok": true, "members": raw.Members, "members_30d": raw.Members30, "paid": raw.Paid,
		"paid_delta": nil, "mrr_change_pct": nil, "churn_note": "",
		"free_to_paid_pct": percent1(raw.FtpPaid, raw.FtpBase),
	}
	prices := make([]map[string]any, 0, len(mrr))
	for _, r := range mrr {
		prices = append(prices, map[string]any{"currency": r.Currency, "minor": r.Minor, "estimated": r.Estimated})
	}
	out["mrr"] = prices
	if d, ok := deltaFrom(snaps, t, 30, raw.Paid); ok {
		out["paid_delta"] = d
	}
	// The MRR change compares the headline currency with the base snapshot's.
	if b, ok := baseSnapshot(snaps, t, 30); ok && len(mrr) > 0 && mrr[0].Currency == b.Currency {
		out["mrr_change_pct"] = pctChange(mrr[0].Minor, b.MRR)
	}
	out["churn_pct"], out["churn_note"] = churnPct(snaps, t)
	out["weeks"] = weekly(snaps, t, insightsWeeks)
	return jsonReply(http.StatusOK, out)
}

// pctChange is (now-before)/before in percent with one decimal; nil when before is 0.
func pctChange(now, before int64) *float64 {
	if before == 0 {
		return nil
	}
	return percent1(now-before, before)
}

type postRow struct {
	Path     string   `json:"path"`
	Title    string   `json:"title"`
	Signups  int64    `json:"signups"`
	Paid     int64    `json:"paid"`
	OpensPct *float64 `json:"opens_pct"`
}

// serveInsightsPosts answers GET /admin/insights?view=posts: the top posts by
// signups, then the latest sent issues.
func serveInsightsPosts(sdk.HTTPRequest) sdk.HTTPResponse {
	t := now()
	var posts []postRow
	if err := dbJSON(sqlTopPaths, &posts, timeArg(t.AddDate(0, 0, -sourcesWindowDays))); err != nil {
		logWarn("insights: posts " + hostCode(err))
		return unavailable()
	}
	if len(posts) > topPostsMax {
		posts = posts[:topPostsMax]
	}
	// One entities.get per post (at most ten) for its title and id. A path the
	// host does not know keeps the path as title and gets no opens.
	ids := make([]string, len(posts))
	var wanted []string
	for i := range posts {
		var e struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		posts[i].Title = posts[i].Path
		if err := callHost(sdk.FnEntitiesGet, map[string]string{"path": posts[i].Path}, &e); err == nil {
			if n := oneLine(e.Name); n != "" {
				posts[i].Title = n
			}
			ids[i] = e.ID
			if e.ID != "" {
				wanted = append(wanted, e.ID)
			}
		}
	}
	if len(wanted) > 0 {
		wantedJSON, _ := json.Marshal(wanted)
		var opens map[string]struct{ Sent, Opened int64 }
		if err := dbJSON(sqlOpensByEntity, &opens, string(wantedJSON)); err != nil {
			logWarn("insights: opens " + hostCode(err))
		} else {
			for i := range posts {
				if o, ok := opens[ids[i]]; ok && ids[i] != "" {
					posts[i].OpensPct = percent1(o.Opened, o.Sent)
				}
			}
		}
	}
	issues := []struct {
		Title   string `json:"title"`
		Sent    int64  `json:"sent"`
		Opened  int64  `json:"opened"`
		Clicked int64  `json:"clicked"`
	}{}
	if err := dbJSON(sqlIssues, &issues); err != nil {
		logWarn("insights: issues " + hostCode(err))
		return unavailable()
	}
	if posts == nil {
		posts = []postRow{}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "posts": posts, "issues": issues})
}

// Keys of the two source splits, in the order they are shown.
var (
	labelKeys  = []string{"search", "direct", "social", "newsletter", "shared", "import", "added", "other"}
	storedKeys = []string{"on-site", "import", "added", "checkout", "other"}
)

type sourceRow struct {
	Key string   `json:"key"`
	N   int64    `json:"n"`
	Pct *float64 `json:"pct,omitempty"`
}

// sourceSplit chooses the split to show: the arrival labels when any signup of
// the window carries one, else the stored split. Labels this plugin does not
// know (older rows) count as other.
func sourceSplit(labels, stored map[string]int64) (mode string, total int64, rows []sourceRow) {
	folded := map[string]int64{}
	var arrived bool
	for k, n := range labels {
		if !slices.Contains(refLabels, k) {
			k = "other"
		}
		folded[k] += n
		if n > 0 && slices.Contains(labelKeys[:5], k) {
			arrived = true
		}
	}
	keys, counts := storedKeys, stored
	mode = "stored"
	if arrived {
		keys, counts, mode = labelKeys, folded, "labels"
	}
	rows = []sourceRow{}
	for _, k := range keys {
		if counts[k] > 0 {
			rows = append(rows, sourceRow{Key: k, N: counts[k]})
			total += counts[k]
		}
	}
	for i := range rows {
		rows[i].Pct = percent1(rows[i].N, total)
	}
	return mode, total, rows
}

// serveInsightsSources answers GET /admin/insights?view=sources.
func serveInsightsSources(sdk.HTTPRequest) sdk.HTTPResponse {
	var a struct {
		Labels map[string]int64 `json:"labels"`
		Stored map[string]int64 `json:"stored"`
	}
	if err := dbJSON(sqlSources, &a, timeArg(now().AddDate(0, 0, -sourcesWindowDays))); err != nil {
		logWarn("insights: sources " + hostCode(err))
		return unavailable()
	}
	mode, total, rows := sourceSplit(a.Labels, a.Stored)
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "window_days": sourcesWindowDays, "mode": mode, "total": total, "sources": rows,
		"note": "Page traffic lives in Analytics.",
	})
}

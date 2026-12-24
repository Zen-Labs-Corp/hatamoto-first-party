package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// The Courses Overview is the owner-only view of GET /admin/courses with
// ?view=overview: it shows revenue, so editors do not get it, and it adds no
// route of its own.
const (
	overviewDays = 30

	sqlOverviewCourses = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', c.id, 'title', c.title, 'entity_id', c.entity_id) ORDER BY c.title, c.id), '[]'::jsonb) ` +
		`FROM course_map c WHERE c.published`
	// sqlOverviewTotals takes the course id and the start of the window.
	sqlOverviewTotals = `SELECT jsonb_build_object('enrolled_30d', (SELECT count(*) FROM course_enrolments WHERE course_id = $1::bigint AND created_at >= $2::timestamptz), ` +
		`'enrolments', (SELECT count(*) FROM course_enrolments WHERE course_id = $1::bigint AND revoked_at IS NULL), ` +
		`'finished', (SELECT count(*) FROM course_certificates k JOIN course_enrolments e ON e.member_id = k.member_id AND e.course_id = k.course_id AND e.revoked_at IS NULL WHERE k.course_id = $1::bigint), ` +
		`'revenue', (SELECT coalesce(jsonb_agg(jsonb_build_object('currency', r.currency, 'amount', r.amount) ORDER BY r.currency), '[]'::jsonb) FROM ` +
		`(SELECT o.currency, sum(coalesce(o.amount_total, o.amount) - o.refunded_amount) AS amount FROM course_orders o JOIN course_offers f ON f.id = o.offer_id ` +
		`WHERE f.kind = 'course' AND o.courses[1] = $1::bigint AND o.paid_at >= $2::timestamptz GROUP BY o.currency) r))`
	// sqlOverviewLessons takes the course id, the ordered lesson ids and now:
	// active students by the furthest lesson they ticked.
	sqlOverviewLessons = `WITH ord AS (SELECT l.value AS lesson, l.n FROM jsonb_array_elements_text($2::jsonb) WITH ORDINALITY AS l(value, n)), ` +
		`far AS (SELECT p.member_id, max(ord.n) AS n FROM course_progress p JOIN ord ON ord.lesson = p.lesson JOIN course_enrolments e ON e.member_id = p.member_id ` +
		`AND e.course_id = $1::bigint AND e.revoked_at IS NULL AND e.starts_at <= $3::timestamptz AND (e.ends_at IS NULL OR e.ends_at > $3::timestamptz) GROUP BY p.member_id) ` +
		`SELECT coalesce(jsonb_agg(jsonb_build_object('n', x.n, 'students', x.c) ORDER BY x.n), '[]'::jsonb) FROM (SELECT n, count(*) AS c FROM far GROUP BY n) x`
)

type overviewCourse struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	EntityID string `json:"entity_id"`
}

type overviewRevenue struct {
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"`
}

type overviewTotals struct {
	Enrolled30d int64             `json:"enrolled_30d"`
	Enrolments  int64             `json:"enrolments"`
	Finished    int64             `json:"finished"`
	Revenue     []overviewRevenue `json:"revenue"`
}

type overviewStep struct {
	N        int `json:"n"`
	Students int `json:"students"`
}

func serveAdminOverview(r sdk.HTTPRequest) sdk.HTTPResponse {
	if _, bad := coursesGuard(); bad != nil {
		return *bad
	}
	var courses []overviewCourse
	if err := dbJSON(sqlOverviewCourses, &courses); err != nil {
		logWarn("admin: overview courses " + hostCode(err))
		return unavailable()
	}
	list := make([]map[string]any, 0, len(courses))
	for _, c := range courses {
		list = append(list, map[string]any{"id": c.ID, "title": c.Title})
	}
	out := map[string]any{"ok": true, "courses": list}
	if len(courses) == 0 {
		return jsonReply(http.StatusOK, out)
	}
	pick := courses[0]
	if c := first(r.Query["course"]); c != "" {
		id, err := strconv.ParseInt(c, 10, 64)
		if err != nil || id < 1 {
			return badRequest("bad course")
		}
		found := false
		for _, x := range courses {
			if x.ID == id {
				pick, found = x, true
			}
		}
		if !found {
			return failReply(http.StatusNotFound, "not found")
		}
	}
	at := now()
	var tot overviewTotals
	if err := dbJSON(sqlOverviewTotals, &tot, pick.ID, timeArg(at.AddDate(0, 0, -overviewDays))); err != nil {
		logWarn("admin: overview " + hostCode(err))
		return unavailable()
	}
	if tot.Revenue == nil {
		tot.Revenue = []overviewRevenue{}
	}
	course := map[string]any{
		"id": pick.ID, "title": pick.Title, "enrolled_30d": tot.Enrolled30d,
		"revenue": tot.Revenue, "finished_pct": percent1(tot.Finished, tot.Enrolments),
	}
	if lessons, err := overviewLessons(pick, at); err != nil {
		logWarn("admin: overview lessons " + hostCode(err))
	} else {
		course["lessons"] = lessons
	}
	out["course"] = course
	return jsonReply(http.StatusOK, out)
}

// overviewLessons lists the lessons in order with the active students whose
// furthest ticked lesson it is.
func overviewLessons(c overviewCourse, at time.Time) ([]map[string]any, error) {
	all, err := courseLessons()
	if err != nil {
		return nil, err
	}
	items := buildOutline(all, c.EntityID, viewer{}, "").Items
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	var steps []overviewStep
	if len(ids) > 0 {
		raw, _ := json.Marshal(ids)
		if err := dbJSON(sqlOverviewLessons, &steps, c.ID, string(raw), timeArg(at)); err != nil {
			return nil, err
		}
	}
	students := map[int]int{}
	for _, s := range steps {
		students[s.N] = s.Students
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, map[string]any{"n": it.N, "title": it.Title, "students": students[it.N]})
	}
	return out, nil
}

package main

import (
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	adminStudentsLimit = 100

	sqlAdminCourses = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', c.id, 'key', c.key, 'title', c.title, 'slug', c.slug, 'open', c.open, 'entity_id', c.entity_id, ` +
		`'price', (SELECT jsonb_build_object('amount', o.amount, 'currency', o.currency) FROM course_offers o WHERE o.kind = 'course' AND o.open AND o.courses[1] = c.id), ` +
		`'lessons', c.lessons, 'previews', c.previews, 'students', (SELECT count(*) FROM course_enrolments e WHERE e.course_id = c.id ` +
		`AND e.revoked_at IS NULL AND e.starts_at <= $1::timestamptz AND (e.ends_at IS NULL OR e.ends_at > $1::timestamptz))) ORDER BY c.title, c.id), '[]'::jsonb) ` +
		`FROM course_map c WHERE c.published`
	sqlCourseOpen = `UPDATE course_map SET open = $2::boolean, updated_at = $3::timestamptz WHERE id = $1::bigint`
	sqlStudents   = `SELECT coalesce(jsonb_agg(x.j ORDER BY x.id DESC), '[]'::jsonb) FROM (SELECT e.id, jsonb_build_object('id', e.id, 'member_id', e.member_id, ` +
		`'email', m.email, 'course_id', e.course_id, 'course_title', c.title, 'source', e.source, 'starts_at', e.starts_at, 'ends_at', e.ends_at, ` +
		`'revoked_at', e.revoked_at, 'lessons', c.lessons, ` +
		`'done', (SELECT count(*) FROM course_progress p WHERE p.member_id = e.member_id AND p.course_id = e.course_id), ` +
		`'certified', EXISTS (SELECT 1 FROM course_certificates k WHERE k.member_id = e.member_id AND k.course_id = e.course_id), 'active', (e.revoked_at IS NULL AND e.starts_at <= $3::timestamptz AND (e.ends_at IS NULL OR e.ends_at > $3::timestamptz))) AS j ` +
		`FROM course_enrolments e JOIN members m ON m.id = e.member_id JOIN course_map c ON c.id = e.course_id ` +
		`WHERE ($1::text = '' OR m.email ILIKE $1::text ESCAPE '\') AND ($2::bigint = 0 OR e.course_id = $2::bigint) ` +
		`ORDER BY e.id DESC LIMIT 100) x`
	sqlEnrol = `WITH i AS (INSERT INTO course_enrolments (member_id, course_id, source, starts_at, ends_at) ` +
		`SELECT $1::bigint, c.id, 'comp', $3::timestamptz, $4::timestamptz FROM course_map c WHERE c.id = $2::bigint AND c.published ` +
		`ON CONFLICT (member_id, course_id) DO UPDATE SET revoked_at = NULL, ends_at = excluded.ends_at RETURNING member_id, course_id), ` +
		`k AS (UPDATE course_certificates SET revoked_at = NULL WHERE revoked_at IS NOT NULL AND (member_id, course_id) IN (SELECT member_id, course_id FROM i)) ` +
		`SELECT coalesce(jsonb_agg(c.key), '[]'::jsonb) FROM i JOIN course_map c ON c.id = i.course_id`
	sqlRevoke = `UPDATE course_enrolments SET revoked_at = $2::timestamptz WHERE id = $1::bigint AND revoked_at IS NULL`
)

// coursesRoute answers the Courses tab routes; ok is false when the request
// is not one of them.
func coursesRoute(r sdk.HTTPRequest) (sdk.HTTPResponse, bool) {
	switch r.Method + " " + r.Pattern {
	case "GET /admin/courses", "HEAD /admin/courses":
		if first(r.Query["view"]) == "overview" {
			return ownerRoute(r, serveAdminOverview), true
		}
		return adminRoute(r, serveAdminCourses), true
	case "GET /admin/courses/offers", "HEAD /admin/courses/offers":
		return serveAdminOffers(r), true
	case "POST /admin/courses/offers":
		return serveAdminSaveOffer(r), true
	case "POST /admin/courses/offers/{id}/sync":
		return serveAdminOfferSync(r), true
	case "GET /admin/courses/orders", "HEAD /admin/courses/orders":
		return serveAdminOrders(r), true
	case "POST /admin/courses/orders/{id}/refund":
		return serveAdminRefund(r), true
	case "POST /admin/courses/{id}":
		return adminRoute(r, serveAdminCourseOpen), true
	case "GET /admin/courses/students", "HEAD /admin/courses/students":
		return adminRoute(r, serveAdminStudents), true
	case "POST /admin/courses/enrol":
		return adminRoute(r, serveAdminEnrol), true
	case "POST /admin/courses/enrolments/{id}/revoke":
		return adminRoute(r, serveAdminRevoke), true
	}
	return sdk.HTTPResponse{}, false
}

// coursesGuard loads the settings and says whether courses are on. A non-nil
// response is the answer: unavailable on a settings or kv error, 404 while off.
func coursesGuard() (settings, *sdk.HTTPResponse) {
	cfg, err := loadSettings()
	if err != nil {
		logWarn("admin: settings " + hostCode(err))
		res := unavailable()
		return cfg, &res
	}
	on, err := courseOn(cfg)
	if err != nil {
		logWarn("admin: courses " + hostCode(err))
		res := unavailable()
		return cfg, &res
	}
	if !on {
		res := failReply(http.StatusNotFound, "not found")
		return cfg, &res
	}
	return cfg, nil
}

func serveAdminCourses(r sdk.HTTPRequest) sdk.HTTPResponse {
	cfg, err := loadSettings()
	if err != nil {
		logWarn("admin: settings " + hostCode(err))
		return unavailable()
	}
	if cfg.coursesMode() != "off" && (first(r.Query["refresh"]) == "1" || !coursesFlagSet() && !coursesChecked()) {
		if err := courseSync(); err != nil {
			logWarn("admin: course sync " + hostCode(err))
		} else if err := callHost(sdk.FnKVSet, map[string]any{"key": coursesCheckedKey, "value": "1"}, nil); err != nil {
			logWarn("admin: course check " + hostCode(err))
		}
	}
	cfg, bad := coursesGuard()
	if bad != nil {
		return *bad
	}
	var rows []map[string]any
	if err := dbJSON(sqlAdminCourses, &rows, timeArg(now())); err != nil {
		logWarn("admin: courses " + hostCode(err))
		return unavailable()
	}
	lessonCheck(rows)
	nl, err := loadNL()
	if err != nil {
		logWarn("admin: courses mail " + hostCode(err))
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "enabled": true, "mode": cfg.coursesMode(), "stripe_ready": cfg.stripeReady(),
		"mail": nl.provider(), "sender_set": nl.SenderEmail != "", "courses": rows,
	})
}

// lessonCheck sets public_lessons on each course row: the published lessons
// that are public without being a free preview. On a host error the field is
// left out and the page still loads.
func lessonCheck(rows []map[string]any) {
	if len(rows) == 0 {
		return
	}
	lessons, err := courseLessons()
	if err != nil {
		logWarn("courses: lesson check " + hostCode(err))
		return
	}
	for _, row := range rows {
		id, _ := row["entity_id"].(string)
		n := 0
		for _, it := range buildOutline(lessons, id, viewer{}, "").Items {
			if !it.Locked && !it.Preview {
				n++
			}
		}
		row["public_lessons"] = n
	}
}

// coursesChecked reports whether the first sync of the admin page has run, so
// a site without courses pays for it once, not on every load.
func coursesChecked() bool {
	var kv struct {
		Found bool `json:"found"`
	}
	return callHost(sdk.FnKVGet, map[string]any{"key": coursesCheckedKey}, &kv) == nil && kv.Found
}

// coursesFlagSet reports whether the courses_on flag exists: courseSync has
// run and found a published course.
func coursesFlagSet() bool {
	var kv struct {
		Found bool `json:"found"`
	}
	return callHost(sdk.FnKVGet, map[string]any{"key": coursesOnKey}, &kv) == nil && kv.Found
}

func serveAdminCourseOpen(r sdk.HTTPRequest) sdk.HTTPResponse {
	if _, bad := coursesGuard(); bad != nil {
		return *bad
	}
	id, ok := memberID(r)
	if !ok {
		return badRequest("bad id")
	}
	var in struct {
		Open *bool `json:"open"`
	}
	if bad := adminBody(r, &in); bad != nil {
		return *bad
	}
	if in.Open == nil {
		return badRequest("bad request")
	}
	n, err := dbExecN(sqlCourseOpen, id, *in.Open, timeArg(now()))
	if err != nil {
		logWarn("admin: course open " + hostCode(err))
		return unavailable()
	}
	if n == 0 {
		return failReply(http.StatusNotFound, "not found")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

func serveAdminStudents(r sdk.HTTPRequest) sdk.HTTPResponse {
	if _, bad := coursesGuard(); bad != nil {
		return *bad
	}
	q := oneLine(first(r.Query["q"]))
	if utf8.RuneCountInString(q) > maxSearch {
		return badRequest("search too long")
	}
	pattern := ""
	if q != "" {
		pattern = "%" + likeEscape(q) + "%"
	}
	var course int64
	if c := first(r.Query["course"]); c != "" {
		n, err := strconv.ParseInt(c, 10, 64)
		if err != nil || n < 1 {
			return badRequest("bad course")
		}
		course = n
	}
	var rows []map[string]any
	if err := dbJSON(sqlStudents, &rows, pattern, course, timeArg(now())); err != nil {
		logWarn("admin: students " + hostCode(err))
		return unavailable()
	}
	if rows == nil {
		rows = []map[string]any{}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "students": rows})
}

func serveAdminEnrol(r sdk.HTTPRequest) sdk.HTTPResponse {
	if _, bad := coursesGuard(); bad != nil {
		return *bad
	}
	var in struct {
		Email    string `json:"email"`
		CourseID int64  `json:"course_id"`
		Until    string `json:"until"`
	}
	if bad := adminBody(r, &in); bad != nil {
		return *bad
	}
	email, ok := normEmail(in.Email)
	if !ok || in.CourseID < 1 {
		return badRequest("bad request")
	}
	var until any // nil: no end
	if in.Until != "" {
		d, err := time.Parse(compDateLayout, in.Until)
		if err != nil {
			return badRequest("bad date")
		}
		end := d.Add(24*time.Hour - time.Second) // the whole day counts
		if at := now(); !end.After(at) || end.After(at.AddDate(maxCompYears, 0, 0)) {
			return badRequest("bad date")
		}
		until = timeArg(end)
	}
	m, err := memberByEmail(email)
	if err != nil {
		logWarn("admin: enrol member " + hostCode(err))
		return unavailable()
	}
	if m == nil {
		return failReply(http.StatusNotFound, "No member with that address. Add them under Members first.")
	}
	var keys []string
	if err := dbJSON(sqlEnrol, &keys, m.ID, in.CourseID, timeArg(now()), until); err != nil {
		logWarn("admin: enrol " + hostCode(err))
		return unavailable()
	}
	if len(keys) == 0 {
		return failReply(http.StatusNotFound, "not found")
	}
	logEvent(m.ID, "enrol", keys[0])
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

func serveAdminRevoke(r sdk.HTTPRequest) sdk.HTTPResponse {
	if _, bad := coursesGuard(); bad != nil {
		return *bad
	}
	id, ok := memberID(r)
	if !ok {
		return badRequest("bad id")
	}
	n, err := dbExecN(sqlRevoke, id, timeArg(now()))
	if err != nil {
		logWarn("admin: revoke " + hostCode(err))
		return unavailable()
	}
	if n == 0 {
		return failReply(http.StatusNotFound, "not found")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

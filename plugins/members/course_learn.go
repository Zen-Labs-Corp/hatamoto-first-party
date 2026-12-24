package main

import (
	"fmt"
	"net/http"
	"net/url"

	"hatamoto.dev/sdk"
)

// sqlCourseViewer says whether the member is actively enrolled in the course
// (same predicate as sqlCourseEnrolled) and which lessons they ticked. Ticks
// are read without the course: a tick keeps the course recorded at the first
// tick, so a moved lesson stays ticked. buildOutline keeps only the lessons
// of the course.
const sqlCourseViewer = `SELECT jsonb_build_object('enrolled', EXISTS (SELECT 1 FROM course_enrolments e JOIN course_map c ON c.id = e.course_id ` +
	`WHERE e.member_id = $1::bigint AND c.entity_id = $2::text AND e.revoked_at IS NULL AND e.starts_at <= $3::timestamptz ` +
	`AND (e.ends_at IS NULL OR e.ends_at > $3::timestamptz)), 'done', coalesce((SELECT jsonb_agg(p.lesson ORDER BY p.lesson) ` +
	`FROM course_progress p WHERE p.member_id = $1::bigint), '[]'::jsonb))`

// courseViewer is the viewer of a course page. A signed-out visitor, or a
// member who is not active, is not enrolled and costs no query.
func courseViewer(sess *session, courseID string) (viewer, error) {
	if sess == nil || sess.Status != "active" {
		return viewer{}, nil
	}
	var res struct {
		Enrolled bool     `json:"enrolled"`
		Done     []string `json:"done"`
	}
	if err := dbJSON(sqlCourseViewer, &res, sess.MemberID, courseID, timeArg(now())); err != nil {
		return viewer{}, err
	}
	v := viewer{Active: true, Enrolled: res.Enrolled, Done: map[string]bool{}}
	for _, id := range res.Done {
		v.Done[id] = true
	}
	return v, nil
}

// progressText is "6 of 14 lessons done".
func progressText(done, total int) string {
	return fmt.Sprintf("%d of %d lessons done", done, total)
}

// sqlProgressInsert ticks a lesson once. It writes only while the member is
// actively enrolled in the course (the same predicate as sqlCourseEnrolled)
// and does nothing when the lesson is already ticked.
const sqlProgressInsert = `INSERT INTO course_progress (member_id, lesson, course_id, completed_at) ` +
	`SELECT $1::bigint, $2::text, c.id, $4::timestamptz FROM course_map c WHERE c.entity_id = $3::text AND EXISTS (` +
	`SELECT 1 FROM course_enrolments e WHERE e.member_id = $1::bigint AND e.course_id = c.id AND e.revoked_at IS NULL ` +
	`AND e.starts_at <= $4::timestamptz AND (e.ends_at IS NULL OR e.ends_at > $4::timestamptz)) ON CONFLICT (member_id, lesson) DO NOTHING`

// serveComplete answers POST /complete (Mark complete): a signed-in, actively
// enrolled student ticks a published lesson of the course. Doing it twice
// changes nothing. It answers 404 before any session lookup while courses are
// off and sends the student back to the lesson's own path.
func serveComplete(r sdk.HTTPRequest) sdk.HTTPResponse {
	if _, res := coursesGuard(); res != nil {
		return *res
	}
	form, sess, res := memberForm(r, true, false)
	if res != nil {
		return *res
	}
	id := form.Get("lesson")
	if !validEntityID(id) {
		return plain(http.StatusBadRequest, "bad request")
	}
	var e struct {
		SchemaSlug string `json:"schema_slug"`
		Status     string `json:"status"`
		ParentID   string `json:"parent_id"`
		Path       string `json:"path"`
		URL        string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]string{"id": id}, &e); err != nil {
		if hostCode(err) == sdk.ErrNotFound {
			return plain(http.StatusNotFound, "not found")
		}
		logWarn("complete: lesson " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	back := pathOrEmpty(e.Path)
	if e.SchemaSlug != lessonSchema || e.Status != "published" || e.ParentID == "" || back == "" {
		return plain(http.StatusNotFound, "not found")
	}
	if !sameSite(r, e.URL) {
		return plain(http.StatusForbidden, "forbidden")
	}
	var enrolled bool
	if err := dbJSON(sqlCourseEnrolled, &enrolled, sess.MemberID, e.ParentID, timeArg(now())); err != nil {
		logWarn("complete: enrolment " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if !enrolled {
		return plain(http.StatusForbidden, "forbidden")
	}
	n, err := dbExecN(sqlProgressInsert, sess.MemberID, id, e.ParentID, timeArg(now()))
	if err != nil {
		logWarn("complete: insert " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if n == 1 {
		logEvent(sess.MemberID, "complete", id)
	}
	if to := maybeIssueCertificate(sess, e.ParentID); to != "" {
		return see(to)
	}
	return see(back)
}

// maybeIssueCertificate issues the certificate when the tick finished the
// course. It returns the certificate page to send the student to when a new
// one was made, and "" otherwise: every failure is logged and the tick still
// goes through.
func maybeIssueCertificate(sess *session, courseID string) string {
	var has bool
	if err := dbJSON(sqlCertExists, &has, sess.MemberID, courseID); err != nil {
		logWarn("complete: certificate " + hostCode(err))
		return ""
	}
	if has {
		return ""
	}
	lessons, err := courseLessons()
	if err != nil {
		logWarn("complete: certificate lessons " + hostCode(err))
		return ""
	}
	v, err := courseViewer(sess, courseID)
	if err != nil {
		logWarn("complete: certificate " + hostCode(err))
		return ""
	}
	var done []string
	for id := range v.Done {
		done = append(done, id)
	}
	ok, n, minutes := courseFinished(lessons, courseID, done)
	if !ok {
		return ""
	}
	c, err := issueCertificate(sess.MemberID, courseID, n, minutes)
	if err != nil {
		logWarn("complete: certificate " + hostCode(err))
		return ""
	}
	if c == nil {
		return ""
	}
	logEvent(sess.MemberID, "certificate", courseID)
	path := "/p/members/certificate?c=" + showCode(c.Code)
	if c.Email != "" {
		if base, err := siteBase(); err != nil {
			logWarn("courses: mail course_certificate " + hostCode(err))
		} else {
			cfg, _ := loadSettings()
			_ = sendCourseMail(c.Email, certificateMail(c.Title, base+path), cfg)
		}
	}
	return path + "&new=1"
}

// sameSite reports whether the request comes from the site's own host. With no
// Origin and no Referer, or when core gives the entry no absolute URL (no
// public origin to compare with), the check cannot run and passes: the CSRF
// token and the SameSite session cookie still hold.
func sameSite(r sdk.HTTPRequest, entityURL string) bool {
	from := selfHostOf(r)
	if from == "" {
		return true
	}
	u, err := url.Parse(entityURL)
	if err != nil || u.Host == "" {
		return true
	}
	return bareHost(u.Host) == from
}

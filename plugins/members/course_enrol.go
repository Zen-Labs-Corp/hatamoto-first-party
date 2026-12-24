package main

import (
	"net/http"
	"net/url"
	"strconv"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// POST /enrol: a free course enrols the student at once, a paid one goes to
// Checkout. What is sold is read from the database only: a posted price,
// amount or currency is never looked at.

const (
	maxStudentName = 120

	// sqlInsertStudent adds an active member who enrolled in a course. Unlike
	// sqlInsertPending it joins no default list: a list is joined only when the
	// student ticks the newsletter box. The name is '' when none was typed.
	sqlInsertStudent = `WITH i AS (INSERT INTO members (email, name, status, source, added_by, created_at, last_active_at, confirmed_at, checkout_ref) ` +
		`VALUES ($1, coalesce($4::text, ''), 'active', 'enrol', 'form', $2::timestamptz, $2::timestamptz, $2::timestamptz, nullif($3::text, '')) ` +
		`ON CONFLICT (email) DO NOTHING RETURNING id, email, name, status, source, created_at) ` +
		`SELECT coalesce(jsonb_agg(` + memberCols + `), '[]'::jsonb) FROM i`

	sqlJoinDefaultListsFor = `INSERT INTO member_segments (member_id, segment_id, created_at) SELECT $1::bigint, g.id, $2::timestamptz FROM segments g ` +
		`WHERE g.kind = 'list' AND g.default_on ON CONFLICT DO NOTHING`

	// sqlEnrolFree enrols a member in an open, published course. It changes
	// nothing when any enrolment row exists, whatever its state, and answers
	// how many rows it added.
	sqlEnrolFree = `WITH i AS (INSERT INTO course_enrolments (member_id, course_id, source, starts_at) SELECT $1::bigint, c.id, 'free', $3::timestamptz FROM course_map c ` +
		`WHERE c.id = $2::bigint AND c.published AND c.open ON CONFLICT (member_id, course_id) DO NOTHING RETURNING id) SELECT (SELECT count(*) FROM i)`
)

// insertStudent creates an active member for a course enrolment, nil when the
// address already exists. checkoutRef is set for a member a paid order made.
func insertStudent(email, name, checkoutRef string) (*member, error) {
	var rows []member
	if err := dbJSON(sqlInsertStudent, &rows, email, timeArg(now()), checkoutRef, name); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// studentName is a name typed into a form: one line, at most maxStudentName runes.
func studentName(s string) string {
	s = oneLine(s)
	if utf8.RuneCountInString(s) > maxStudentName {
		s = string([]rune(s)[:maxStudentName])
	}
	return s
}

// enrolBack is the /enrol page of what the form was about.
func enrolBack(c *coursePrice) string {
	if c.Key != "" {
		return pathEnrol + "?course=" + url.QueryEscape(c.Key)
	}
	if c.Offer != nil {
		return pathEnrol + "?offer=" + strconv.FormatInt(c.Offer.ID, 10)
	}
	return pathEnrol
}

// serveEnrol is POST /enrol. It answers 404 while courses are off, refuses a
// cross-origin post and a bad CSRF token, and resolves the course or offer
// from the database.
func serveEnrol(r sdk.HTTPRequest) sdk.HTTPResponse {
	cfg, res := coursesGuard()
	if res != nil {
		return *res
	}
	form, refused := readForm(r)
	if refused != nil {
		return *refused
	}
	tryLater := func() sdk.HTTPResponse {
		return noticePage(http.StatusServiceUnavailable, "Try again later", "This page could not be prepared. Please try again in a moment.", pathEnrol)
	}
	origin, err := siteBase()
	if err != nil {
		return tryLater()
	}
	if o := headerValue(r.Headers, "origin"); o != "" && o != origin {
		return noticePage(http.StatusForbidden, "Not allowed", "This request did not come from this site.", "")
	}
	sess, err := sessionStatus(r.Cookies[sessionCookie])
	if err != nil {
		logWarn("courses: session " + hostCode(err))
		return tryLater()
	}
	if !signedIn(sess) {
		sess = nil
	} else if !ctEq(form.Get("csrf"), sess.CSRF) {
		return noticePage(http.StatusForbidden, "Not allowed", "This request did not come from this site.", "")
	}
	var memberID int64
	if sess != nil {
		memberID = sess.MemberID
	}
	c, ok, err := enrolTarget(form.Get("course"), form.Get("offer"), memberID)
	if err != nil {
		logWarn("courses: enrol " + hostCode(err))
		return tryLater()
	}
	if !ok {
		return noticePage(http.StatusOK, "Not available", noticeUnavailable, "")
	}
	back := enrolBack(c)
	switch enrolState(c, cfg) {
	case "free":
		return enrolFree(form, sess, cfg, c, origin)
	case "paid":
		return enrolPaid(form, sess, cfg, c, origin)
	case "enrolled":
		return see(coursePath(c.EntityID))
	case "soon":
		return noticePage(http.StatusOK, "Enrolment opens soon", noticeSoon, back)
	}
	return noticePage(http.StatusOK, "Not open", noticeClosed, back)
}

// enrolFree enrols a signed-in member, or a signed-out student by address.
// An address that is already a member is never changed from this unverified
// form: it only gets a sign-in link.
func enrolFree(form url.Values, sess *session, cfg settings, c *coursePrice, origin string) sdk.HTTPResponse {
	tryLater := func() sdk.HTTPResponse {
		return noticePage(http.StatusServiceUnavailable, "Try again later", "This page could not be prepared. Please try again in a moment.", enrolBack(c))
	}
	if sess != nil {
		n, err := dbExecN(sqlEnrolFree, sess.MemberID, c.ID, timeArg(now()))
		if err != nil {
			logWarn("courses: enrol " + hostCode(err))
			return tryLater()
		}
		path := coursePath(c.EntityID)
		if n == 1 {
			logEvent(sess.MemberID, "enrol", "free:"+c.Key)
			_ = sendCourseMail(sess.Email, welcomeFreeMail(c.Title, origin+path), cfg)
			return see(enrolledPath(path))
		}
		again, err := loadCoursePrice(c.Key, sess.MemberID)
		if err != nil {
			logWarn("courses: enrol " + hostCode(err))
			return tryLater()
		}
		if again != nil && again.Enrolled {
			return see(path)
		}
		return noticePage(http.StatusOK, "Not open", "Enrolment is closed for this account. Please contact the school.", path)
	}

	email, ok := normEmail(form.Get("email"))
	if !ok {
		return noticePage(http.StatusUnprocessableEntity, "Check the address", "Enter a valid email address.", enrolBack(c))
	}
	checkEmail := noticePage(http.StatusOK, "Check your email", "We sent a link to "+email+". Open it to start "+oneLine(c.Title)+".", "")
	if !rateAllow(email) {
		return checkEmail
	}
	m, err := memberByEmail(email)
	if err != nil {
		logWarn("courses: lookup " + hostCode(err))
		return tryLater()
	}
	if m == nil {
		if !newMailAllow() {
			return tryLater()
		}
		// The ref marks the session below as one nobody proved the address for:
		// the owner's first verified sign-in ends it (sqlReleaseCheckout).
		m, err = insertStudent(email, studentName(form.Get("name")), "enrol_"+hashHex(newToken()))
		if err != nil {
			logWarn("courses: student " + hostCode(err))
			return tryLater()
		}
		if m == nil {
			// Another request added the address first.
			if m, err = memberByEmail(email); err != nil || m == nil {
				return tryLater()
			}
		} else {
			return enrolNewStudent(form, m, cfg, c, origin, checkEmail)
		}
	}
	mailEnrolLink(m, c, cfg)
	return checkEmail
}

// enrolNewStudent finishes the enrolment of an address that was not a member:
// the newsletter choice, the enrolment, a session and the welcome mail.
func enrolNewStudent(form url.Values, m *member, cfg settings, c *coursePrice, origin string, checkEmail sdk.HTTPResponse) sdk.HTTPResponse {
	if form.Get("newsletter") == "1" {
		if err := dbExec(sqlJoinDefaultListsFor, m.ID, timeArg(now())); err != nil {
			logWarn("courses: lists " + hostCode(err))
		}
		if err := recordConsent(m.ID, "signup", consentTextVersion, pathEnrol, "enrol", true); err != nil {
			logWarn("courses: consent " + hostCode(err))
		}
	}
	logEvent(m.ID, "signup", "enrol")
	n, err := dbExecN(sqlEnrolFree, m.ID, c.ID, timeArg(now()))
	if err != nil {
		logWarn("courses: enrol " + hostCode(err))
		return noticePage(http.StatusServiceUnavailable, "Try again later", "This page could not be prepared. Please try again in a moment.", enrolBack(c))
	}
	if n == 1 {
		logEvent(m.ID, "enrol", "free:"+c.Key)
	}
	path := coursePath(c.EntityID)
	_ = sendCourseMail(m.Email, welcomeFreeMail(c.Title, origin+path), cfg)
	raw, _, err := createSession(m.ID)
	if err != nil {
		logWarn("courses: session " + hostCode(err))
		mailEnrolLink(m, c, cfg)
		return checkEmail
	}
	return see(enrolledPath(path), sdk.SetCookie{Name: sessionCookie, Value: raw, MaxAge: sessionMaxAge, Path: "/"})
}

// mailEnrolLink mails an existing member the link that signs them in and
// brings them back to the enrol page.
func mailEnrolLink(m *member, c *coursePrice, cfg settings) {
	purpose := "signin"
	switch m.Status {
	case "pending":
		purpose = "confirm"
	case "active":
	default:
		return
	}
	raw, err := newSignInToken(m.ID, purpose, enrolBack(c))
	if err != nil {
		logWarn("courses: token " + hostCode(err))
		return
	}
	_ = sendLink(m.Email, purpose, raw, cfg)
}

// enrolledPath is where a new enrolment lands: the course page with the
// confirmation flag (from is a declared page_query key).
func enrolledPath(path string) string {
	if path == pathAccount {
		return path
	}
	return path + "?from=enrol"
}

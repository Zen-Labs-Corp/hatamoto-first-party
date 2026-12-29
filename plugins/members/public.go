package main

import (
	"net/http"
	"net/url"
	"slices"

	"hatamoto.dev/sdk"
)

const (
	sessionCookie = "s"
	sessionMaxAge = int(sessionTTL / 1e9) // seconds
	sentPath      = "/signin?sent=1"
	sentJoinPath  = "/signin?sent=join" // a join request: confirm the address
	linkErrPath   = "/signin?e=link"
	sentCookie    = "sent"
	sentTTL       = 900 // seconds: the sign-in link lifetime
	// sentPerHour is the site-wide budget of sent-to records per UTC hour. Each
	// lives 15 minutes, so at most about this many are in kv at once, far below
	// the host's 10 000 keys per plugin.
	sentPerHour = 300
)

func sentKey(nonce string) string { return "signin.sent." + hashToken(nonce) }

// sentAnswer is the 303 to the sent page. Every answer carries a fresh nonce
// cookie, whatever the address, so the response never tells a member from a
// stranger. The address is remembered (kv, keyed by the hash of the nonce) only
// when remember is set (a valid address that passed the rate limit and loaded
// the settings) and the site-wide hourly budget has room, and only for the life
// of the sign-in link, to show it back to the visitor. Without a record the page
// falls back to the generic copy. The address itself never goes in the cookie,
// a URL or a log line.
func sentAnswer(to, email string, remember bool) sdk.HTTPResponse {
	nonce := newToken()
	if remember && sentBudgetAllow() {
		if err := callHost(sdk.FnKVSet, map[string]any{"key": sentKey(nonce), "value": email, "ttl_seconds": sentTTL}, nil); err != nil {
			logWarn("signin: remember " + hostCode(err))
		}
	}
	return see(to, sdk.SetCookie{Name: sentCookie, Value: nonce, MaxAge: sentTTL, Path: pathSignin})
}

// sentBudgetAllow counts one sent-to record in the current UTC hour and reports
// whether the site-wide budget has room. When the counter does not answer, no
// record is written.
func sentBudgetAllow() bool {
	n, err := counterBump("sent")
	if err != nil {
		logWarn("signin: sent budget " + hostCode(err))
		return false
	}
	return n <= sentPerHour
}

// sentTo is the address the nonce was given for, or "" on any doubt.
func sentTo(nonce string) string {
	if !validTokenShape(nonce) {
		return ""
	}
	var kv struct {
		Found bool   `json:"found"`
		Value string `json:"value"`
	}
	if err := callHost(sdk.FnKVGet, map[string]any{"key": sentKey(nonce)}, &kv); err != nil || !kv.Found {
		return ""
	}
	if e, ok := normEmail(kv.Value); ok {
		return e
	}
	return ""
}

// refLabels are the values the ref cookie may hold: one coarse arrival label,
// never a URL. The plugin only reads the cookie, at signup.
var refLabels = []string{"search", "direct", "social", "newsletter", "shared", "import", "added", "other"}

func refLabel(r sdk.HTTPRequest) string {
	if v := r.Cookies["ref"]; slices.Contains(refLabels, v) {
		return v
	}
	return "other"
}

// serveSignup answers POST /signup. Whatever the address, the visitor gets the
// same 303, so the answer never says whether it was already a member.
func serveSignup(r sdk.HTTPRequest) sdk.HTTPResponse {
	form, refused := readForm(r)
	if refused != nil {
		return *refused
	}
	if _, err := siteBase(); err != nil {
		logWarn("signin: site address unknown")
		return noticePage(http.StatusServiceUnavailable, "Sign-in is not ready",
			"This site cannot send sign-in links yet. Please try again later.", "")
	}
	email, ok := normEmail(form.Get("email"))
	if !ok {
		return see("/signin?e=email")
	}
	if !rateAllow(email) {
		return sentAnswer(sentJoinPath, email, false)
	}
	st, err := loadSettings()
	if err != nil {
		logWarn("signup: settings " + hostCode(err))
		return sentAnswer(sentJoinPath, email, false)
	}
	signup(email, pathOrEmpty(form.Get("source")), pathOrEmpty(form.Get("page")), signupLabel(r, form), st)
	return sentAnswer(sentJoinPath, email, true)
}

func signup(email, source, page, ref string, st settings) {
	existing, err := memberByEmail(email)
	if err != nil {
		logWarn("signup: lookup " + hostCode(err))
		return
	}
	if existing != nil {
		mailExisting(existing, source, st)
		return
	}
	if !newMailAllow() {
		return
	}
	doubleOptIn := st.doubleOptIn()
	m, err := insertPending(email, source, !doubleOptIn, "")
	if err != nil {
		logWarn("signup: member " + hostCode(err))
		return
	}
	if m == nil {
		// Another request added the address first.
		if existing, err = memberByEmail(email); err != nil {
			logWarn("signup: lookup " + hostCode(err))
			return
		}
		mailExisting(existing, source, st)
		return
	}
	if err := recordConsent(m.ID, "signup", consentTextVersion, page, "form", false); err != nil {
		logWarn("signup: consent " + hostCode(err))
	}
	logEvent(m.ID, "signup", ref)
	purpose := "confirm"
	if !doubleOptIn {
		purpose = "signin"
	}
	mailLink(m, purpose, source, st)
}

// mailExisting sends a known member the link that fits their state: pending
// gets the confirm link again, active the sign-in link, anyone else nothing.
// A pending address draws on the site-wide budget for strangers, an active
// member does not, so members keep their links when the budget is spent.
func mailExisting(m *member, from string, st settings) {
	if m == nil {
		return
	}
	switch m.Status {
	case "pending":
		if newMailAllow() {
			mailLink(m, "confirm", from, st)
		}
	case "active":
		mailLink(m, "signin", from, st)
	}
}

// mailLink stores a token for the member and mails the link. Failures are
// logged by step and code; the caller answers the visitor the same either way.
func mailLink(m *member, purpose, from string, st settings) {
	raw, err := newSignInToken(m.ID, purpose, from)
	if err != nil {
		logWarn("signin: token " + hostCode(err))
		return
	}
	_ = sendLink(m.Email, purpose, raw, st)
}

// serveSignin answers POST /signin with the same 303 for every address. A
// plain request only mails a link to a known member. With join=1 (the Join free
// links) an unknown address is signed up like POST /signup; the answer is the
// same for every address either way.
func serveSignin(r sdk.HTTPRequest) sdk.HTTPResponse {
	form, refused := readForm(r)
	if refused != nil {
		return *refused
	}
	origin, err := siteBase()
	if err != nil {
		logWarn("signin: site address unknown")
		return noticePage(http.StatusServiceUnavailable, "Sign-in is not ready",
			"This site cannot send sign-in links yet. Please try again later.", "")
	}
	if foreignOrigin(r, origin) {
		return noticePage(http.StatusForbidden, "Not allowed", "This request did not come from this site.", "")
	}
	join := form.Get("join") == "1"
	from := pathOrEmpty(form.Get("from"))
	email, ok := normEmail(form.Get("email"))
	st, err := loadSettings()
	if err != nil {
		logWarn("signin: settings " + hostCode(err))
	}
	// With free sign-up off a join request only signs a known member in, unless
	// it comes from an offered household tier's join link.
	join = join && err == nil && (st.freeSignup() || householdJoinTier(from))
	done := sentPath
	if join {
		done = sentJoinPath
	}
	if from != "" {
		done += "&from=" + url.QueryEscape(from)
	}
	if !ok {
		return sentAnswer(done, "", false)
	}
	if !rateAllow(email) {
		return sentAnswer(done, email, false)
	}
	if err != nil {
		return sentAnswer(done, email, false)
	}
	if join {
		signup(email, from, pathSignin, signupLabel(r, form), st)
		return sentAnswer(done, email, true)
	}
	m, err := memberByEmail(email)
	if err != nil {
		logWarn("signin: lookup " + hostCode(err))
		return sentAnswer(done, email, true)
	}
	mailExisting(m, from, st)
	return sentAnswer(done, email, true)
}

// serveVerifyGet answers GET (and HEAD) /verify. It makes no host call and
// never consumes the token: mail scanners that open links must not burn it.
// It only moves the token to the sign-in page, which shows the Continue form.
func serveVerifyGet(r sdk.HTTPRequest) sdk.HTTPResponse {
	// ?c= with no token is the certificate and its check page: the plugin is
	// at its route limit, so the page shares this public GET route.
	if len(r.Query["t"]) == 0 && len(r.Query["c"]) > 0 {
		return serveCertificate(r)
	}
	var t string
	if v := r.Query["t"]; len(v) > 0 {
		t = v[0]
	}
	if !validTokenShape(t) {
		return see(linkErrPath)
	}
	return see("/signin?t=" + url.QueryEscape(t))
}

// serveVerifyPost answers POST /verify, the only route that consumes a token.
// There is no session yet, so no CSRF token to check (a forged post can only
// sign a visitor in to the forger's own account). Every failure is the same
// 303 to the sign-in page.
func serveVerifyPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	form, refused := readForm(r)
	if refused != nil {
		return *refused
	}
	t := form.Get("t")
	if !validTokenShape(t) {
		return see(linkErrPath)
	}
	row, err := takeToken(t)
	if err != nil {
		if err != errUsed && err != errExpired {
			logWarn("verify: token " + hostCode(err))
		}
		return see(linkErrPath)
	}
	if row.Purpose == "confirm" || row.Purpose == "claim" || row.Purpose == "invoice" {
		if err := confirmMember(row.MemberID); err != nil {
			logWarn("verify: confirm " + hostCode(err))
			return see(linkErrPath)
		}
		logEvent(row.MemberID, "confirmed", "")
	}
	held := false
	if row.Purpose == "claim" {
		attached, err := attachClaim(row.MemberID, row.Claim)
		if err != nil {
			logWarn("verify: claim " + hostCode(err))
		}
		held = !attached
	} else {
		attachPending(row.MemberID)
	}
	attachCourseOrders(row.MemberID)
	if err := confirmEnrolWish(row.MemberID); err != nil {
		logWarn("verify: newsletter " + hostCode(err))
	}
	// Fail closed: a session the payer holds must not outlive the first link.
	if err := dbExec(sqlReleaseCheckout, row.MemberID); err != nil {
		logWarn("verify: release " + hostCode(err))
		return see(linkErrPath)
	}
	raw, _, err := createSession(row.MemberID)
	if err != nil {
		logWarn("verify: session " + hostCode(err))
		return see(linkErrPath)
	}
	if err := touchMember(row.MemberID); err != nil {
		logWarn("verify: touch " + hostCode(err))
	}
	logEvent(row.MemberID, "signin", "")
	q := url.Values{}
	if from := pathOrEmpty(row.From); from != "" {
		q.Set("from", from)
	}
	if held {
		q.Set("claim", "held")
	}
	to := "/welcome"
	if len(q) > 0 {
		to += "?" + q.Encode()
	}
	if from := pathOrEmpty(row.From); !held && householdJoinSlug(from) != "" {
		to = from // the household join continues on the people form, not the welcome page
	}
	if row.Purpose == "invoice" {
		to = finishInvoiceJoin(row.MemberID, t, pathOrEmpty(row.From))
	}
	return see(to, sdk.SetCookie{Name: sessionCookie, Value: raw, MaxAge: sessionMaxAge, Path: "/"})
}

// serveSignout answers POST /signout: a valid session and its CSRF token end
// the session; a browser without one is just sent home.
func serveSignout(r sdk.HTTPRequest) sdk.HTTPResponse {
	form, refused := readForm(r)
	if refused != nil {
		return *refused
	}
	raw := r.Cookies[sessionCookie]
	sess, err := sessionStatus(raw)
	if err != nil {
		logWarn("signout: session " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if sess == nil {
		return see("/", clearCookie(sessionCookie))
	}
	if !ctEq(form.Get("csrf"), sess.CSRF) {
		return plain(http.StatusForbidden, "forbidden")
	}
	if err := deleteSession(raw); err != nil {
		logWarn("signout: delete " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	logEvent(sess.MemberID, "signout", "")
	return see("/", clearCookie(sessionCookie))
}

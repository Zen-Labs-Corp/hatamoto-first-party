package main

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const enrolOrigin = "https://site.example.com"

// enrolFix is a site with a free course "basics" (id 4, entry c1) and a model
// of its enrolments: (member, course) -> "active" | "revoked".
type enrolFix struct {
	h         *fakeHost
	m         *model
	row       string // course price row without the viewer's state; "%s" is the enrolled flag
	enrolled  map[[2]int64]string
	students  int
	listJoins []int64
	enrolSQL  [][]any
}

func newEnrolFix(t *testing.T) *enrolFix {
	t.Helper()
	h, m := site(t)
	h.settings = `{"courses_enabled":"on"}`
	h.kv[coursesOnKey] = "1"
	h.entities = append(h.entities, map[string]any{"id": "c1", "path": "/courses/basics"})
	m.segments = append(m.segments, &segmentRow{ID: 1, Kind: "list", Slug: "news", Name: "News", DefaultOn: true})
	f := &enrolFix{h: h, m: m, enrolled: map[[2]int64]string{}}
	f.row = enrolCourseRow(freeOffer, false)
	h.db[sqlCoursePrice] = func(a []any) (string, int64, error) {
		if a[0] != "basics" {
			return "null", 0, nil
		}
		row := f.row
		if f.enrolled[[2]int64{argInt(a, 1), 4}] == "active" {
			row = strings.Replace(row, `"enrolled":false`, `"enrolled":true`, 1)
		}
		return row, 0, nil
	}
	h.db[sqlOfferByID] = func(a []any) (string, int64, error) {
		if argInt(a, 0) == 9 {
			return bundleOffer, 0, nil
		}
		return "[]", 0, nil
	}
	h.db[sqlBundleLessons] = func([]any) (string, int64, error) { return `{"n":2,"lessons":20}`, 0, nil }
	h.db[sqlEnrolFree] = func(a []any) (string, int64, error) {
		f.enrolSQL = append(f.enrolSQL, a)
		k := [2]int64{argInt(a, 0), argInt(a, 1)}
		if _, has := f.enrolled[k]; has {
			return "0", 0, nil
		}
		f.enrolled[k] = "active"
		return "1", 1, nil
	}
	h.db[sqlInsertStudent] = func(a []any) (string, int64, error) {
		if m.byEmail(argStr(a, 0)) != nil {
			return "[]", 0, nil
		}
		m.nextID++
		f.students++
		t := argTime(a, 1)
		r := &memberRow{ID: m.nextID, Email: argStr(a, 0), Name: argStr(a, 3), Status: "active", Source: "enrol", AddedBy: "form", Created: t, LastActive: t, Confirmed: &t, CheckoutRef: argStr(a, 2)}
		m.members = append(m.members, r)
		return memberCell(r), 1, nil
	}
	h.db[sqlJoinDefaultListsFor] = func(a []any) (string, int64, error) {
		f.listJoins = append(f.listJoins, argInt(a, 0))
		m.joinDefaultLists(argInt(a, 0))
		return "", 1, nil
	}
	return f
}

func (f *enrolFix) member(id int64, email, status string) {
	f.m.members = append(f.m.members, &memberRow{ID: id, Email: email, Name: "Before", Status: status, Created: t0, LastActive: t0})
	if id > f.m.nextID {
		f.m.nextID = id
	}
}

// signIn gives member id a session and returns its cookies and CSRF token.
func (f *enrolFix) signIn(t *testing.T, id int64) (map[string]string, string) {
	t.Helper()
	raw, csrf, err := createSession(id)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{sessionCookie: raw}, csrf
}

func enrolPost(vals url.Values, cookies map[string]string) sdk.HTTPResponse {
	r := formReq("/enrol", vals, cookies)
	r.Headers["origin"] = enrolOrigin
	return do(r)
}

func (f *enrolFix) events(kind string) int {
	n := 0
	for _, e := range f.m.events {
		if e.Kind == kind {
			n++
		}
	}
	return n
}

func (f *enrolFix) writes() int { return len(f.h.callsOf(sdk.FnDBExec)) }

func TestEnrolCoursesOffAnswers404(t *testing.T) {
	f := newEnrolFix(t)
	f.h.settings = `{"courses_enabled":"off"}`
	f.h.calls = nil
	res := enrolPost(url.Values{"course": {"basics"}, "email": {"new@example.com"}}, nil)
	if res.Status != 404 || len(f.h.dbCalls()) != 0 {
		t.Fatalf("%d, %d db calls", res.Status, len(f.h.dbCalls()))
	}
}

// TestEnrolWithoutSiteAddressSaysSo: with no site address the order form
// answers a clear 503 that names the missing address, not a bare retry text.
func TestEnrolWithoutSiteAddressSaysSo(t *testing.T) {
	f := newEnrolFix(t)
	f.h.entities = nil
	res := enrolPost(url.Values{"course": {"basics"}}, nil)
	if res.Status != 503 || !strings.Contains(res.Body, "This site is not ready") || !strings.Contains(res.Body, "Site address") {
		t.Errorf("%d %s", res.Status, res.Body)
	}
}

func TestEnrolRefusesBadCSRFAndCrossOrigin(t *testing.T) {
	f := newEnrolFix(t)
	f.member(1, "ada@example.com", "active")
	cookies, csrf := f.signIn(t, 1)
	before := f.writes()
	if res := enrolPost(url.Values{"course": {"basics"}, "csrf": {"nope"}}, cookies); res.Status != 403 {
		t.Errorf("bad csrf: %d", res.Status)
	}
	if res := enrolPost(url.Values{"course": {"basics"}}, cookies); res.Status != 403 {
		t.Errorf("no csrf: %d", res.Status)
	}
	r := formReq("/enrol", url.Values{"course": {"basics"}, "csrf": {csrf}}, cookies)
	r.Headers["origin"] = "https://evil.example"
	if res := do(r); res.Status != 403 {
		t.Errorf("cross origin: %d", res.Status)
	}
	if f.writes() != before || len(f.enrolled) != 0 {
		t.Errorf("writes %d -> %d, enrolments %v", before, f.writes(), f.enrolled)
	}
}

func TestEnrolNewAddress(t *testing.T) {
	f := newEnrolFix(t)
	res := enrolPost(url.Values{"course": {"basics"}, "email": {"New@Example.com"}, "name": {"Nia\nBcc"}}, nil)
	if res.Status != 303 || loc(res) != "/courses/basics?from=enrol" {
		t.Fatalf("%d %s", res.Status, loc(res))
	}
	if len(res.SetCookies) != 1 || res.SetCookies[0].Name != sessionCookie || res.SetCookies[0].Path != "/" || res.SetCookies[0].MaxAge != sessionMaxAge {
		t.Fatalf("cookies %+v", res.SetCookies)
	}
	mem := f.m.byEmail("new@example.com")
	if mem == nil || mem.Status != "active" || mem.Source != "enrol" || mem.Name != "Nia Bcc" || mem.CheckoutRef == "" {
		t.Fatalf("member %+v", mem)
	}
	if len(f.m.memberSegs) != 0 || len(f.m.consents) != 0 || len(f.listJoins) != 0 {
		t.Errorf("lists %v consents %v without the newsletter box", f.m.memberSegs, f.m.consents)
	}
	if f.enrolled[[2]int64{mem.ID, 4}] != "active" || f.events("signup") != 1 || f.events("enrol") != 1 {
		t.Errorf("enrolments %v, events %v", f.enrolled, f.m.events)
	}
	if len(f.h.mails) != 1 || f.h.mails[0]["subject"] != "You're enrolled in Basics" {
		t.Fatalf("mails %v", f.h.mails)
	}
	if text := f.h.mails[0]["text"].(string); !strings.Contains(text, enrolOrigin+"/courses/basics") {
		t.Errorf("mail text %q", text)
	}
	if sess, err := sessionStatus(res.SetCookies[0].Value); err != nil || sess == nil || sess.MemberID != mem.ID {
		t.Errorf("session %+v %v", sess, err)
	}
	assertNoSecrets(t, f.h.logs)
}

func TestEnrolNewAddressNewsletter(t *testing.T) {
	f := newEnrolFix(t)
	res := enrolPost(url.Values{"course": {"basics"}, "email": {"new@example.com"}, "newsletter": {"1"}}, nil)
	if res.Status != 303 {
		t.Fatalf("%d", res.Status)
	}
	mem := f.m.byEmail("new@example.com")
	if len(f.m.memberSegs) != 0 || len(f.listJoins) != 0 || len(f.m.consents) != 1 {
		t.Fatalf("lists %v consents %v", f.m.memberSegs, f.m.consents)
	}
	if c := f.m.consents[0]; c.MemberID != mem.ID || c.How != "enrol" || c.Kind != "signup" || c.Page != "/enrol" || c.Confirmed || c.ConfirmedAt != nil || c.TextVersion != consentTextVersion {
		t.Errorf("consent %+v", c)
	}
}

func TestEnrolExistingAddressGetsALinkOnly(t *testing.T) {
	for status, purpose := range map[string]string{"active": "signin", "pending": "confirm"} {
		f := newEnrolFix(t)
		f.member(1, "ada@example.com", status)
		res := enrolPost(url.Values{"course": {"basics"}, "email": {"ada@example.com"}, "name": {"Mallory"}, "newsletter": {"1"}}, nil)
		if res.Status != 200 || len(res.SetCookies) != 0 || !strings.Contains(res.Body, "Check your email") || !strings.Contains(res.Body, "Basics") {
			t.Fatalf("%s: %d %+v %s", status, res.Status, res.SetCookies, res.Body)
		}
		if len(f.enrolled) != 0 || f.students != 0 || len(f.m.memberSegs) != 0 || len(f.m.consents) != 0 || f.m.members[0].Name != "Before" {
			t.Errorf("%s: existing member touched: %v %v", status, f.enrolled, f.m.members[0])
		}
		if len(f.m.tokens) != 1 || f.m.tokens[0].Purpose != purpose || f.m.tokens[0].From != "/enrol?course=basics" {
			t.Errorf("%s: tokens %+v", status, f.m.tokens)
		}
		if len(f.h.mails) != 1 || len(f.m.sessions) != 0 {
			t.Errorf("%s: %d mails, %d sessions", status, len(f.h.mails), len(f.m.sessions))
		}
	}
}

func TestEnrolExistingAddressOthersGetNoMail(t *testing.T) {
	f := newEnrolFix(t)
	f.member(1, "ada@example.com", "unsubscribed")
	res := enrolPost(url.Values{"course": {"basics"}, "email": {"ada@example.com"}}, nil)
	if res.Status != 200 || !strings.Contains(res.Body, "Check your email") || len(f.h.mails) != 0 || len(f.enrolled) != 0 {
		t.Fatalf("%d %d mails", res.Status, len(f.h.mails))
	}
}

func TestEnrolLostInsertRaceTreatsAsExisting(t *testing.T) {
	f := newEnrolFix(t)
	inner := f.h.db[sqlInsertStudent]
	f.h.db[sqlInsertStudent] = func(a []any) (string, int64, error) {
		f.member(7, argStr(a, 0), "active")
		return inner(a)
	}
	res := enrolPost(url.Values{"course": {"basics"}, "email": {"race@example.com"}}, nil)
	if res.Status != 200 || len(res.SetCookies) != 0 || len(f.enrolled) != 0 || len(f.h.mails) != 1 {
		t.Fatalf("%d %+v %v %d", res.Status, res.SetCookies, f.enrolled, len(f.h.mails))
	}
}

func TestEnrolBadAddressAndRateLimit(t *testing.T) {
	f := newEnrolFix(t)
	if res := enrolPost(url.Values{"course": {"basics"}, "email": {"nope"}}, nil); res.Status != 422 || f.writes() != 0 {
		t.Errorf("bad address: %d", res.Status)
	}
	f.member(1, "ada@example.com", "active")
	for i := 0; i < signInsPerHour+2; i++ {
		res := enrolPost(url.Values{"course": {"basics"}, "email": {"ada@example.com"}}, nil)
		if res.Status != 200 || !strings.Contains(res.Body, "Check your email") {
			t.Fatalf("request %d: %d", i, res.Status)
		}
	}
	if len(f.h.mails) != signInsPerHour {
		t.Errorf("%d mails for %d requests", len(f.h.mails), signInsPerHour+2)
	}
}

func TestEnrolSignedIn(t *testing.T) {
	f := newEnrolFix(t)
	f.member(1, "ada@example.com", "active")
	cookies, csrf := f.signIn(t, 1)
	vals := url.Values{"course": {"basics"}, "csrf": {csrf}}
	res := enrolPost(vals, cookies)
	if res.Status != 303 || loc(res) != "/courses/basics?from=enrol" || len(res.SetCookies) != 0 {
		t.Fatalf("%d %s %+v", res.Status, loc(res), res.SetCookies)
	}
	if f.enrolled[[2]int64{1, 4}] != "active" || f.events("enrol") != 1 || len(f.h.mails) != 1 {
		t.Fatalf("%v events %v mails %d", f.enrolled, f.m.events, len(f.h.mails))
	}
	if f.h.mails[0]["to"].([]any)[0] != "ada@example.com" {
		t.Errorf("mail to %v", f.h.mails[0]["to"])
	}
	// Posting again changes nothing and sends nothing.
	res = enrolPost(vals, cookies)
	if res.Status != 303 || loc(res) != "/courses/basics" || f.events("enrol") != 1 || len(f.h.mails) != 1 || len(f.enrolSQL) != 1 {
		t.Errorf("second post: %d events %d mails %d", res.Status, f.events("enrol"), len(f.h.mails))
	}
}

func TestEnrolRevokedStaysClosed(t *testing.T) {
	f := newEnrolFix(t)
	f.member(1, "ada@example.com", "active")
	f.enrolled[[2]int64{1, 4}] = "revoked"
	cookies, csrf := f.signIn(t, 1)
	res := enrolPost(url.Values{"course": {"basics"}, "csrf": {csrf}}, cookies)
	if res.Status != 200 || !strings.Contains(res.Body, "Enrolment is closed for this account. Please contact the school.") {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	if f.enrolled[[2]int64{1, 4}] != "revoked" || f.events("enrol") != 0 || len(f.h.mails) != 0 {
		t.Errorf("changed: %v", f.enrolled)
	}
}

func TestEnrolNothingToSell(t *testing.T) {
	closed := strings.Replace(enrolCourseRow(freeOffer, false), `"open":true,"lessons"`, `"open":false,"lessons"`, 1)
	for name, c := range map[string]struct {
		row  string
		vals url.Values
		body string
	}{
		"closed course": {closed, url.Values{"course": {"basics"}}, noticeClosed},
		"no offer":      {enrolCourseRow("null", false), url.Values{"course": {"basics"}}, noticeClosed},
		"unknown":       {enrolCourseRow(freeOffer, false), url.Values{"course": {"nope"}}, noticeUnavailable},
		"foreign offer": {enrolCourseRow(freeOffer, false), url.Values{"course": {"basics"}, "offer": {"9"}}, noticeUnavailable},
		"no course":     {enrolCourseRow(freeOffer, false), url.Values{}, noticeUnavailable},
		"soon":          {enrolCourseRow(unsynced, false), url.Values{"course": {"basics"}}, noticeSoon},
		"paid offer":    {enrolCourseRow(paidOffer, false), url.Values{"course": {"basics"}}, noticeSoon},
	} {
		f := newEnrolFix(t)
		f.row = c.row
		c.vals.Set("email", "new@example.com")
		res := enrolPost(c.vals, nil)
		if res.Status != 200 || !strings.Contains(res.Body, strings.ReplaceAll(c.body, "'", "&#39;")) {
			t.Errorf("%s: %d %s", name, res.Status, res.Body)
		}
		if f.writes() != 0 || len(f.h.mails) != 0 || f.students != 0 {
			t.Errorf("%s: wrote %d, %d mails", name, f.writes(), len(f.h.mails))
		}
	}
}

func TestEnrolForgedPriceFields(t *testing.T) {
	f := newEnrolFix(t)
	f.row = enrolCourseRow(paidOffer, false)
	res := enrolPost(url.Values{"course": {"basics"}, "email": {"new@example.com"}, "amount": {"0"}, "price": {"0"}, "currency": {"EUR"}}, nil)
	if res.Status != 200 || len(f.enrolled) != 0 || f.students != 0 || f.writes() != 0 {
		t.Fatalf("%d enrolled %v", res.Status, f.enrolled)
	}
}

func TestEnrolAlreadyEnrolledGoesToTheCourse(t *testing.T) {
	f := newEnrolFix(t)
	f.member(1, "ada@example.com", "active")
	f.enrolled[[2]int64{1, 4}] = "active"
	cookies, csrf := f.signIn(t, 1)
	res := enrolPost(url.Values{"course": {"basics"}, "csrf": {csrf}}, cookies)
	if res.Status != 303 || loc(res) != "/courses/basics" || len(f.enrolSQL) != 0 {
		t.Errorf("%d %s", res.Status, loc(res))
	}
}

func TestEnrolPostSQLGuardWords(t *testing.T) {
	for _, q := range []string{sqlInsertStudent, sqlJoinDefaultListsFor, sqlEnrolFree} {
		assertGuardWords(t, q)
	}
	if strings.Contains(sqlInsertStudent, "member_segments") {
		t.Error("a student joins no list on insert")
	}
}

func TestEnrolLogsCarryNoSecrets(t *testing.T) {
	f := newEnrolFix(t)
	f.h.hostErr[sdk.FnMailSend] = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "smtp to new@example.com failed"}
	res := enrolPost(url.Values{"course": {"basics"}, "email": {"new@example.com"}}, nil)
	if res.Status != 303 {
		t.Fatalf("%d", res.Status)
	}
	assertNoSecrets(t, f.h.logs, res.SetCookies[0].Value)
	for _, l := range f.h.logs {
		if strings.Contains(l, "@") {
			t.Errorf("log %q", l)
		}
	}
}

// A session handed out for a typed address is not proof of ownership: the
// owner's first verified sign-in must end it.
func TestEnrolNewAddressSessionEndsAtOwnersFirstLink(t *testing.T) {
	f := newEnrolFix(t)
	res := enrolPost(url.Values{"course": {"basics"}, "email": {"victim@example.com"}}, nil)
	if res.Status != 303 || len(res.SetCookies) != 1 {
		t.Fatalf("%d %+v", res.Status, res.SetCookies)
	}
	squatter := res.SetCookies[0].Value
	if s, _ := sessionStatus(squatter); s == nil {
		t.Fatal("no session after enrol")
	}
	if ref := f.m.byEmail("victim@example.com").CheckoutRef; ref == "" {
		t.Fatal("free-enrolled member has no checkout_ref")
	}
	f.h.mails = nil
	post("/signin", url.Values{"email": {"victim@example.com"}}, nil)
	mm := tokenInMail.FindStringSubmatch(fmt.Sprint(f.h.mails[len(f.h.mails)-1]["text"]))
	if mm == nil {
		t.Fatal("no sign-in link mailed")
	}
	owner := verifyPost(t, mm[1])
	if len(owner.SetCookies) != 1 {
		t.Fatalf("cookies %+v", owner.SetCookies)
	}
	if s, _ := sessionStatus(squatter); s != nil {
		t.Fatal("the squatter's session survived the owner's first link")
	}
	if s, _ := sessionStatus(owner.SetCookies[0].Value); s == nil {
		t.Fatal("the owner has no session")
	}
}

func TestEnrolNewAddressEmptyName(t *testing.T) {
	for _, form := range []url.Values{
		{"course": {"basics"}, "email": {"new@example.com"}},
		{"course": {"basics"}, "email": {"new@example.com"}, "name": {"  "}},
	} {
		f := newEnrolFix(t)
		res := enrolPost(form, nil)
		if res.Status != 303 || loc(res) != "/courses/basics?from=enrol" {
			t.Fatalf("%d %s", res.Status, loc(res))
		}
		mem := f.m.byEmail("new@example.com")
		if mem == nil || mem.Status != "active" || mem.Name != "" {
			t.Fatalf("member %+v", mem)
		}
		if len(res.SetCookies) != 1 || res.SetCookies[0].Name != sessionCookie {
			t.Errorf("cookies %+v", res.SetCookies)
		}
	}
}

func TestInsertStudentNameNeverNull(t *testing.T) {
	if !strings.Contains(sqlInsertStudent, "coalesce($4::text, '')") || strings.Contains(sqlInsertStudent, "nullif($4") {
		t.Errorf("name must be stored as '' when empty: %s", sqlInsertStudent)
	}
}

func TestEnrolNewsletterThirdPartyAddress(t *testing.T) {
	f := newEnrolFix(t)
	res := enrolPost(url.Values{"course": {"basics"}, "email": {"victim@example.com"}, "newsletter": {"1"}}, nil)
	if res.Status != 303 {
		t.Fatalf("%d", res.Status)
	}
	if len(f.m.memberSegs) != 0 || len(f.listJoins) != 0 {
		t.Errorf("the address is on lists %v", f.m.memberSegs)
	}
	if len(f.m.consents) != 1 || f.m.consents[0].Confirmed {
		t.Errorf("consents %+v", f.m.consents)
	}
	if len(f.h.mails) != 1 || f.h.mails[0]["subject"] != "You're enrolled in Basics" {
		t.Errorf("mails %v", f.h.mails)
	}
}

func TestEnrolNewsletterJoinsAfterFirstVerifiedSignIn(t *testing.T) {
	f := newEnrolFix(t)
	enrolPost(url.Values{"course": {"basics"}, "email": {"ana@example.com"}, "newsletter": {"1"}}, nil)
	mem := f.m.byEmail("ana@example.com")
	if mem == nil || len(f.m.memberSegs) != 0 {
		t.Fatalf("member %+v lists %v", mem, f.m.memberSegs)
	}
	signIn := func() {
		t.Helper()
		f.h.mails = nil
		post("/signin", url.Values{"email": {"ana@example.com"}}, nil)
		mm := tokenInMail.FindStringSubmatch(fmt.Sprint(f.h.mails[len(f.h.mails)-1]["text"]))
		if mm == nil {
			t.Fatal("no sign-in link mailed")
		}
		if res := verifyPost(t, mm[1]); len(res.SetCookies) != 1 {
			t.Fatalf("cookies %+v", res.SetCookies)
		}
	}
	signIn()
	if len(f.m.consents) != 1 || !f.m.consents[0].Confirmed || f.m.consents[0].ConfirmedAt == nil || !f.m.memberSegs[[2]int64{mem.ID, 1}] {
		t.Fatalf("after the first sign-in: consents %+v lists %v", f.m.consents, f.m.memberSegs)
	}
	at := *f.m.consents[0].ConfirmedAt
	f.m.memberSegs = map[[2]int64]bool{}
	signIn()
	if len(f.m.consents) != 1 || !f.m.consents[0].ConfirmedAt.Equal(at) || len(f.m.memberSegs) != 0 {
		t.Errorf("a later sign-in changed consents %+v lists %v", f.m.consents, f.m.memberSegs)
	}
}

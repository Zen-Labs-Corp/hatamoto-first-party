package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const courseReturnID = "cs_test_c1"

type courseReturnRig struct {
	*orderRig
	st      *stripeFake
	claimed map[string]bool
	session string // the Stripe answer for the session
}

// courseSessionJSON is the Checkout session of order 1 as Stripe reports it.
func courseSessionJSON(clientRef string) string {
	ref := ""
	if clientRef != "" {
		ref = `"client_reference_id":"` + clientRef + `",`
	}
	return fmt.Sprintf(`{"id":"%s","status":"complete","mode":"payment","payment_status":"paid","created":%d,"payment_intent":"pi_c1","amount_total":8900,`+
		`"total_details":{"amount_tax":0},"currency":"eur",%s"customer_details":{"email":"ana@example.com"},"metadata":{"hm_course_order":"1","hm_course_offer":"1"}}`,
		courseReturnID, t0.Add(-time.Minute).Unix(), ref)
}

func newCourseReturnRig(t *testing.T) *courseReturnRig {
	t.Helper()
	r := &courseReturnRig{orderRig: newOrderRig(t), claimed: map[string]bool{}}
	r.st = useStripe(t)
	r.session = courseSessionJSON("")
	r.st.answers["GET "+stripeAPI+"/v1/checkout/sessions/"+courseReturnID] = [2]string{"200", r.session}
	r.h.entities = append(r.h.entities, map[string]any{"id": "c1", "path": "/courses/basics"})
	r.h.db[sqlClaimReturn] = func(a []any) (string, int64, error) {
		if r.claimed[argStr(a, 0)] {
			return "", 0, nil
		}
		r.claimed[argStr(a, 0)] = true
		return "", 1, nil
	}
	r.h.db[sqlReleaseReturn] = func(a []any) (string, int64, error) {
		delete(r.claimed, argStr(a, 0))
		return "", 1, nil
	}
	r.h.db[sqlListsForMember] = func([]any) (string, int64, error) { return "[]", 0, nil }
	return r
}

func (r *courseReturnRig) setSession(body string) {
	r.st.answers["GET "+stripeAPI+"/v1/checkout/sessions/"+courseReturnID] = [2]string{"200", body}
}

func (r *courseReturnRig) back(cookies map[string]string) (sdk.PageContext, map[string]any) {
	out, _ := pageFilter(pageAt("/welcome", map[string]string{"session_id": courseReturnID}, cookies))
	for _, b := range out.Blocks {
		if b.Type == "members_welcome" {
			return out, b.Content
		}
	}
	return out, nil
}

func (r *courseReturnRig) order1() *orderView {
	return r.order(func(o *orderView) { o.EntityID = "c1" })
}

func TestCourseReturnSignsNewPayerIn(t *testing.T) {
	r := newCourseReturnRig(t)
	r.order1()
	out, c := r.back(nil)
	cookies := sessionCookies(out)
	if len(cookies) != 1 || cookies[0].MaxAge != sessionMaxAge || cookies[0].Path != "/" {
		t.Fatalf("cookies %+v", out.SetCookies)
	}
	mem := r.m.byEmail("ana@example.com")
	if mem == nil || mem.CheckoutRef != hashHex(courseReturnID) {
		t.Fatalf("member %+v", mem)
	}
	wantNote := "If you change your mind, you can withdraw from Your account until " + t0.AddDate(0, 0, 14).Format(courseDateLayout) + "."
	if c["state"] != "member" || c["paid_line"] != "Basics is now in your account." || c["course_start"] != "/courses/basics" || c["course_note"] != wantNote || c["paid_note"] != nil {
		t.Fatalf("content %v", c)
	}
	if sess, _ := sessionStatus(cookies[0].Value); sess == nil || sess.MemberID != mem.ID {
		t.Fatalf("session %+v", sess)
	}
	if r.orders[1].Status != "paid" || r.enrolled[[2]int64{mem.ID, 4}] != "order" || len(r.h.mails) != 1 {
		t.Errorf("order %+v enrolments %v mails %d", r.orders[1], r.enrolled, len(r.h.mails))
	}
	html := renderSection(t, "members_welcome", c)
	for _, want := range []string{"Basics is now in your account.", `<a class="hm-crs-btn" href="/courses/basics">Go to the course</a>`, "Receipt sent to ana@example.com", wantNote} {
		if !strings.Contains(html, want) {
			t.Errorf("page lacks %q:\n%s", want, html)
		}
	}
	assertNoSecrets(t, r.h.logs, testStripeKey, cookies[0].Value)
}

func TestCourseReturnWaiverNote(t *testing.T) {
	r := newCourseReturnRig(t)
	r.order(func(o *orderView) { w := t0; o.EntityID = "c1"; o.WaiverAt = &w })
	_, c := r.back(nil)
	if c["course_note"] != "The receipt records that you chose to start now." {
		t.Errorf("note %v", c["course_note"])
	}
	// With the waiver switched off by the owner and not ticked: no note.
	r2 := newCourseReturnRig(t)
	r2.h.settings = strings.Replace(r2.h.settings, `"sender_name"`, `"eu_waiver":false,"sender_name"`, 1)
	r2.order1()
	_, c = r2.back(nil)
	if c["course_note"] != nil || c["course_start"] != "/courses/basics" {
		t.Errorf("waiver off: %v", c)
	}
}

func TestCourseReturnBundleGoesToAccount(t *testing.T) {
	r := newCourseReturnRig(t)
	r.order(func(o *orderView) { o.Courses = []int64{4, 5} })
	_, c := r.back(nil)
	if c["course_start"] != "/account" || c["paid_line"] != "Basics is now in your account." {
		t.Errorf("bundle: %v", c)
	}
}

func TestCourseReturnExistingAddressIsHeld(t *testing.T) {
	r := newCourseReturnRig(t)
	r.member(1, "ana@example.com", "active")
	r.order1()
	out, c := r.back(nil)
	if len(sessionCookies(out)) != 0 || len(r.m.sessions) != 0 {
		t.Fatalf("signed in: %+v", out.SetCookies)
	}
	want := "Payment received. We sent a link to ana@example.com. Open it to add Basics to your account."
	if c["state"] != "signed_out" || c["paid_note"] != want || c["paid_line"] != nil || c["course_start"] != nil {
		t.Fatalf("content %v", c)
	}
	if r.orders[1].Status != "held" || len(r.enrolled) != 0 || len(r.h.mails) != 1 {
		t.Errorf("order %+v enrolments %v mails %d", r.orders[1], r.enrolled, len(r.h.mails))
	}
}

func TestCourseReturnSecondLoadDoesNothing(t *testing.T) {
	r := newCourseReturnRig(t)
	r.order1()
	r.back(nil)
	sessions, mails := len(r.m.sessions), len(r.h.mails)
	out, c := r.back(nil)
	if len(sessionCookies(out)) != 0 || c["state"] != "signed_out" || c["paid_line"] != nil || c["paid_note"] != nil {
		t.Fatalf("cookies %+v content %v", out.SetCookies, c)
	}
	if len(r.m.sessions) != sessions || len(r.h.mails) != mails || r.events("enrol") != 1 {
		t.Errorf("sessions %d mails %d events %v", len(r.m.sessions), len(r.h.mails), r.m.events)
	}
}

func TestCourseReturnAfterWebhook(t *testing.T) {
	r := newCourseReturnRig(t)
	r.order1()
	if status, _ := r.post(t, courseEventBody(t, "checkout_completed")); status != 200 {
		t.Fatalf("webhook %d", status)
	}
	mails, students := len(r.h.mails), len(r.students)
	out, c := r.back(nil)
	if len(sessionCookies(out)) != 1 || c["paid_line"] != "Basics is now in your account." || c["course_start"] != "/courses/basics" {
		t.Fatalf("cookies %+v content %v", out.SetCookies, c)
	}
	if len(r.h.mails) != mails || len(r.students) != students || r.events("enrol") != 1 || len(r.enrolled) != 1 {
		t.Errorf("mails %d students %d events %v", len(r.h.mails), len(r.students), r.m.events)
	}
}

func TestCourseReturnSignedInOrder(t *testing.T) {
	r := newCourseReturnRig(t)
	r.member(1, "ana@example.com", "active")
	r.order(func(o *orderView) { o.EntityID = "c1"; o.MemberID = 1 })
	r.setSession(courseSessionJSON("1"))
	out, c := r.back(nil)
	if len(sessionCookies(out)) != 1 || c["state"] != "member" || c["course_start"] != "/courses/basics" {
		t.Fatalf("cookies %+v content %v", out.SetCookies, c)
	}
	// The browser still holds the member's session: it is kept, no new cookie.
	r2 := newCourseReturnRig(t)
	r2.member(1, "ana@example.com", "active")
	r2.order(func(o *orderView) { o.EntityID = "c1"; o.MemberID = 1 })
	raw, _, err := createSession(1)
	if err != nil {
		t.Fatal(err)
	}
	out, c = r2.back(map[string]string{sessionCookie: raw})
	if len(sessionCookies(out)) != 0 || c["state"] != "member" || c["paid_line"] != "Basics is now in your account." {
		t.Fatalf("kept session: cookies %+v content %v", out.SetCookies, c)
	}
	if len(r2.m.sessions) != 1 {
		t.Errorf("%d sessions", len(r2.m.sessions))
	}
}

func TestCourseReturnForgedClientReferenceSignsNobodyIn(t *testing.T) {
	// A session that names a member who is not the buyer's: the claim of an
	// unproven member never signs anyone in.
	r := newCourseReturnRig(t)
	r.member(1, "ana@example.com", "active")
	r.order(func(o *orderView) { o.EntityID = "c1"; o.MemberID = 1 })
	r.setSession(courseSessionJSON("2"))
	out, c := r.back(nil)
	if len(sessionCookies(out)) != 0 || c["paid_line"] != nil || c["paid_note"] != paidNote {
		t.Fatalf("cookies %+v content %v", out.SetCookies, c)
	}
}

func TestCourseReturnReleasesClaimOnTrouble(t *testing.T) {
	r := newCourseReturnRig(t)
	r.order1()
	r.h.db[sqlOrderByID] = func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "boom ana@example.com"}
	}
	out, c := r.back(nil)
	if len(sessionCookies(out)) != 0 || c["paid_note"] != paidNote || len(r.claimed) != 0 {
		t.Fatalf("cookies %+v content %v claimed %v", out.SetCookies, c, r.claimed)
	}
	for _, l := range r.h.logs {
		if strings.Contains(l, "@") {
			t.Errorf("log %q", l)
		}
	}
}

func TestCourseReturnOtherSessionsRunNoCourseSQL(t *testing.T) {
	course := map[string]bool{sqlOrderByID: true, sqlGrantOrder: true, sqlHoldOrder: true, sqlAttachHeld: true}
	for name, body := range map[string]string{
		"payment, no order": strings.Replace(courseSessionJSON(""), `"metadata":{"hm_course_order":"1","hm_course_offer":"1"}`, `"metadata":{}`, 1),
		"subscription":      sessionJSON(t0.Add(-time.Minute), "complete", "subscription", "ada@example.com"),
	} {
		r := newCourseReturnRig(t)
		r.order1()
		r.h.db[sqlSetCheckoutPlan] = func([]any) (string, int64, error) { return "", 1, nil }
		r.h.db[sqlTierBySlug] = func([]any) (string, int64, error) { return mustJSON([]tier{{ID: 1, Slug: "pro", Name: "Pro"}}), 0, nil }
		r.st.answers["GET "+stripeAPI+"/v1/checkout/sessions/"+courseReturnID] = [2]string{"200", strings.Replace(body, "cs_test_ret1", courseReturnID, 1)}
		r.back(nil)
		for _, c := range r.h.dbCalls() {
			if course[c.sql] {
				t.Errorf("%s: course SQL ran: %.60s", name, c.sql)
			}
		}
		if r.orders[1].Status != "open" {
			t.Errorf("%s: order moved to %s", name, r.orders[1].Status)
		}
	}
}

func TestCourseWelcomeContent(t *testing.T) {
	c := courseWelcome(map[string]any{"state": "member"}, returnOutcome{Session: &session{}, Course: &courseReturn{Title: "Basics", Start: "/account"}})
	if c["paid_line"] != "Basics is now in your account." || c["course_start"] != "/account" || c["course_note"] != nil {
		t.Errorf("%v", c)
	}
	c = courseWelcome(map[string]any{"state": "signed_out"}, returnOutcome{Note: "x", Course: &courseReturn{Title: "Basics"}})
	if c["paid_note"] != "x" || c["paid_line"] != nil {
		t.Errorf("%v", c)
	}
}

func TestWelcomeSectionUnchangedWithoutCourseKeys(t *testing.T) {
	out := renderSection(t, "members_welcome", map[string]any{"state": "member", "email": "ada@example.com", "paid_line": "Pro starts today."})
	if strings.Contains(out, "hm-crs") || strings.Contains(out, "Go to the course") {
		t.Errorf("course markup without course keys:\n%s", out)
	}
}

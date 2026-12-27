package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const returnID = "cs_test_ret1"

type returnRig struct {
	h         *fakeHost
	m         *model
	st        *stripeFake
	claimed   map[string]bool
	plan      [][]any
	failApply bool
}

func sessionJSON(created time.Time, status, mode, email string) string {
	return fmt.Sprintf(`{"id":"%s","status":"%s","mode":"%s","payment_status":"paid","created":%d,"customer":"cus_test1","subscription":"sub_test1",`+
		`"customer_details":{"email":"%s"},"metadata":{"hm_tier":"pro","hm_interval":"month"}}`, returnID, status, mode, created.Unix(), email)
}

func newReturnRig(t *testing.T) *returnRig {
	t.Helper()
	h, m := site(t)
	r := &returnRig{h: h, m: m, claimed: map[string]bool{}}
	h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `","welcome_text":"Glad you are here."}`
	r.st = useStripe(t)
	r.st.answers["GET "+stripeAPI+"/v1/checkout/sessions/"+returnID] = [2]string{"200", sessionJSON(t0.Add(-time.Minute), "complete", "subscription", "ada@example.com")}
	h.db[sqlSetCheckoutPlan] = func(a []any) (string, int64, error) {
		if r.failApply {
			return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "boom"}
		}
		r.plan = append(r.plan, a)
		return "", 1, nil
	}
	h.db[sqlClaimReturn] = func(a []any) (string, int64, error) {
		if r.claimed[argStr(a, 0)] {
			return "", 0, nil
		}
		r.claimed[argStr(a, 0)] = true
		return "", 1, nil
	}
	h.db[sqlReleaseReturn] = func(a []any) (string, int64, error) {
		delete(r.claimed, argStr(a, 0))
		return "", 1, nil
	}
	h.db[sqlListsForMember] = func([]any) (string, int64, error) { return "[]", 0, nil }
	h.db[sqlTierBySlug] = func([]any) (string, int64, error) {
		return mustJSON([]tier{{ID: 1, Slug: "pro", Name: "Pro"}}), 0, nil
	}
	return r
}

func (r *returnRig) back(id string, cookies map[string]string) (sdk.PageContext, map[string]any) {
	out, _ := pageFilter(pageAt("/welcome", map[string]string{"session_id": id}, cookies))
	for _, b := range out.Blocks {
		if b.Type == "members_welcome" {
			return out, b.Content
		}
	}
	return out, nil
}

func sessionCookies(p sdk.PageContext) []sdk.SetCookie {
	var out []sdk.SetCookie
	for _, c := range p.SetCookies {
		if c.Name == sessionCookie {
			out = append(out, c)
		}
	}
	return out
}

func TestWelcomeReturn(t *testing.T) {
	t.Run("the first return signs the payer in", func(t *testing.T) {
		r := newReturnRig(t)
		out, c := r.back(returnID, nil)
		cookies := sessionCookies(out)
		if len(cookies) != 1 || cookies[0].Value == "" || cookies[0].MaxAge != sessionMaxAge || cookies[0].Path != "/" {
			t.Fatalf("cookies %+v", out.SetCookies)
		}
		if c["state"] != "member" || c["paid_line"] != "Pro starts today." || c["paid_note"] != nil {
			t.Fatalf("content %v", c)
		}
		mem := r.m.byEmail("ada@example.com")
		if mem == nil || mem.Source != "checkout" || mem.Status != "active" {
			t.Fatalf("member %+v", mem)
		}
		if len(r.plan) != 1 || argStr(r.plan[0], 3) != "pro" || argStr(r.plan[0], 2) != "sub_test1" {
			t.Fatalf("plan write %v", r.plan)
		}
		if sess, _ := sessionStatus(cookies[0].Value); sess == nil || sess.MemberID != mem.ID {
			t.Fatalf("cookie does not hold a session of the member: %+v", sess)
		}
		html := renderSection(t, "members_welcome", c)
		if !strings.Contains(html, "Pro starts today.") || !strings.Contains(html, "<h2>You're in. Pro starts today.</h2>") || !strings.Contains(html, "Receipt sent to ada@example.com") || strings.Contains(strings.ToLower(html), "stripe") {
			t.Errorf("page:\n%s", html)
		}
		assertNoSecrets(t, r.h.logs, testStripeKey, cookies[0].Value)
	})

	t.Run("a tier that does not exist signs nobody in and applies no plan", func(t *testing.T) {
		r := newReturnRig(t)
		r.h.db[sqlTierBySlug] = func([]any) (string, int64, error) { return "[]", 0, nil }
		out, _ := r.back(returnID, nil)
		if len(sessionCookies(out)) != 0 || len(r.plan) != 0 || len(r.claimed) != 0 || len(r.m.members) != 0 {
			t.Fatalf("cookies %+v plan %v claimed %v", out.SetCookies, r.plan, r.claimed)
		}
	})

	t.Run("a second use of the same id signs nobody in", func(t *testing.T) {
		r := newReturnRig(t)
		r.back(returnID, nil)
		sessions := len(r.m.sessions)
		out, c := r.back(returnID, nil)
		if len(sessionCookies(out)) != 0 || c["state"] != "signed_out" || c["paid_line"] != nil || c["paid_note"] != nil {
			t.Fatalf("cookies %+v content %v", out.SetCookies, c)
		}
		if len(r.m.sessions) != sessions || len(r.plan) != 1 || len(r.m.members) != 1 {
			t.Fatalf("sessions %d plan writes %d members %d", len(r.m.sessions), len(r.plan), len(r.m.members))
		}
	})

	t.Run("a Stripe failure burns nothing and shows the note", func(t *testing.T) {
		r := newReturnRig(t)
		key := "GET " + stripeAPI + "/v1/checkout/sessions/" + returnID
		good := r.st.answers[key]
		r.st.answers[key] = [2]string{"500", ``}
		out, c := r.back(returnID, nil)
		if len(sessionCookies(out)) != 0 || len(r.claimed) != 0 || c["paid_note"] != paidNote || c["state"] != "signed_out" {
			t.Fatalf("cookies %+v claimed %v content %v", out.SetCookies, r.claimed, c)
		}
		r.st.answers[key] = good
		if out, _ := r.back(returnID, nil); len(sessionCookies(out)) != 1 {
			t.Fatal("the reload did not sign in")
		}
	})

	t.Run("an id Stripe does not know shows nothing", func(t *testing.T) {
		r := newReturnRig(t)
		out, c := r.back("cs_test_unknown", nil)
		if len(sessionCookies(out)) != 0 || c["paid_note"] != nil {
			t.Fatalf("cookies %+v content %v", out.SetCookies, c)
		}
	})

	t.Run("a failed apply releases the claim", func(t *testing.T) {
		r := newReturnRig(t)
		r.failApply = true
		out, c := r.back(returnID, nil)
		if len(sessionCookies(out)) != 0 || len(r.claimed) != 0 || c["paid_note"] != paidNote {
			t.Fatalf("cookies %+v claimed %v content %v", out.SetCookies, r.claimed, c)
		}
		r.failApply = false
		if out, _ := r.back(returnID, nil); len(sessionCookies(out)) != 1 {
			t.Fatal("the reload did not sign in")
		}
	})

	t.Run("sessions that are not a finished subscription of ours sign nobody in", func(t *testing.T) {
		cases := map[string]string{
			"open":            sessionJSON(t0.Add(-time.Minute), "open", "subscription", "ada@example.com"),
			"payment mode":    sessionJSON(t0.Add(-time.Minute), "complete", "payment", "ada@example.com"),
			"25 hours old":    sessionJSON(t0.Add(-25*time.Hour), "complete", "subscription", "ada@example.com"),
			"from the future": sessionJSON(t0.Add(time.Hour), "complete", "subscription", "ada@example.com"),
			"no tier":         strings.Replace(sessionJSON(t0.Add(-time.Minute), "complete", "subscription", "ada@example.com"), "hm_tier", "other", 1),
			"unpaid":          strings.Replace(sessionJSON(t0.Add(-time.Minute), "complete", "subscription", "ada@example.com"), `"paid"`, `"unpaid"`, 1),
			"no address":      sessionJSON(t0.Add(-time.Minute), "complete", "subscription", ""),
		}
		for name, body := range cases {
			r := newReturnRig(t)
			r.st.answers["GET "+stripeAPI+"/v1/checkout/sessions/"+returnID] = [2]string{"200", body}
			out, c := r.back(returnID, nil)
			if len(sessionCookies(out)) != 0 || len(r.claimed) != 0 || len(r.m.members) != 0 || c["paid_line"] != nil {
				t.Errorf("%s: cookies %+v claimed %v members %d", name, out.SetCookies, r.claimed, len(r.m.members))
			}
		}
	})

	t.Run("a malformed id makes no call", func(t *testing.T) {
		for _, id := range []string{"cs_test_", "cs_live_a/b", "sub_123", "cs_test_" + strings.Repeat("a", 251), "../x"} {
			r := newReturnRig(t)
			out, c := r.back(id, nil)
			if len(r.st.calls) != 0 || len(sessionCookies(out)) != 0 || c["paid_note"] != nil {
				t.Errorf("%q: %d calls, cookies %+v", id, len(r.st.calls), out.SetCookies)
			}
		}
	})

	t.Run("no key stored makes no call", func(t *testing.T) {
		r := newReturnRig(t)
		r.h.settings = `{}`
		out, _ := r.back(returnID, nil)
		if len(r.st.calls) != 0 || len(sessionCookies(out)) != 0 {
			t.Fatalf("%d calls", len(r.st.calls))
		}
	})

	t.Run("the cookie the browser held is replaced, not kept beside the new one", func(t *testing.T) {
		r := newReturnRig(t)
		out, _ := r.back(returnID, map[string]string{"s": newToken()}) // a stale cookie
		cookies := sessionCookies(out)
		if len(cookies) != 1 || cookies[0].Value == "" {
			t.Fatalf("cookies %+v", out.SetCookies)
		}
	})

	t.Run("a member already signed in as the payer gets no second session", func(t *testing.T) {
		r := newReturnRig(t)
		r.m.members = append(r.m.members, &memberRow{ID: 5, Email: "ada@example.com", Status: "active"})
		r.m.nextID = 5
		r.st.answers["GET "+stripeAPI+"/v1/checkout/sessions/"+returnID] = [2]string{"200",
			strings.Replace(sessionJSON(t0.Add(-time.Minute), "complete", "subscription", "ada@example.com"), `"customer":`, `"client_reference_id":"5","customer":`, 1)}
		raw, _, _ := createSession(5)
		sessions := len(r.m.sessions)
		out, c := r.back(returnID, map[string]string{"s": raw})
		if len(r.m.sessions) != sessions || len(sessionCookies(out)) != 0 || c["state"] != "member" || c["paid_line"] == nil {
			t.Fatalf("sessions %d cookies %+v content %v", len(r.m.sessions), out.SetCookies, c)
		}
	})

	t.Run("webhook then return, and return then webhook, end with one member", func(t *testing.T) {
		hook := func() {
			p, _, _ := mapEvent(fixtureEvent(t, "checkout_completed"))
			p.MemberRef, p.SessionID = "", returnID
			if _, _, err := applyCheckoutCompleted(p); err != nil {
				t.Fatal(err)
			}
		}
		r := newReturnRig(t)
		hook()
		r.back(returnID, nil)
		if len(r.m.members) != 1 || len(r.m.consents) != 1 {
			t.Fatalf("webhook first: %d members, %d consents", len(r.m.members), len(r.m.consents))
		}
		r = newReturnRig(t)
		r.back(returnID, nil)
		hook()
		if len(r.m.members) != 1 || len(r.m.consents) != 1 {
			t.Fatalf("return first: %d members, %d consents", len(r.m.members), len(r.m.consents))
		}
	})

	t.Run("a welcome page without session_id is unchanged", func(t *testing.T) {
		r := newReturnRig(t)
		out, _ := pageFilter(pageAt("/welcome", nil, nil))
		if len(r.st.calls) != 0 || len(out.SetCookies) != 0 {
			t.Fatalf("calls %d cookies %+v", len(r.st.calls), out.SetCookies)
		}
	})
}

// The address on an anonymous Checkout is typed by the payer: it must never
// sign anyone in as an existing member, confirm them, or change their plan.
func TestAnonymousCheckoutExistingMember(t *testing.T) {
	for _, status := range []string{"pending", "active"} {
		seed := func(r *returnRig) *memberRow {
			row := &memberRow{ID: 5, Email: "ada@example.com", Status: status, Source: "form"}
			r.m.members = append(r.m.members, row)
			r.m.nextID = 5
			return row
		}
		check := func(t *testing.T, r *returnRig, row *memberRow) {
			t.Helper()
			if row.Status != status || len(r.plan) != 0 || len(r.m.members) != 1 || len(r.m.consents) != 0 || len(r.m.sessions) != 0 {
				t.Fatalf("member %+v plan writes %v members %d consents %d sessions %d", row, r.plan, len(r.m.members), len(r.m.consents), len(r.m.sessions))
			}
		}
		t.Run(status+" member, return page", func(t *testing.T) {
			r := newReturnRig(t)
			row := seed(r)
			out, c := r.back(returnID, nil)
			if len(sessionCookies(out)) != 0 || c["state"] != "signed_out" || c["paid_note"] != mailedNote || c["paid_line"] != nil {
				t.Fatalf("cookies %+v content %v", out.SetCookies, c)
			}
			check(t, r, row)
			if len(r.m.tokens) != 1 || r.m.tokens[0].MemberID != 5 {
				t.Fatalf("tokens %+v", r.m.tokens)
			}
		})
		t.Run(status+" member, webhook then return", func(t *testing.T) {
			r := newReturnRig(t)
			row := seed(r)
			p, _, _ := mapEvent(fixtureEvent(t, "checkout_completed"))
			p.MemberRef, p.SessionID = "", returnID
			if id, signIn, err := applyCheckoutCompleted(p); err != nil || id != 5 || signIn {
				t.Fatalf("id %d signIn %v err %v", id, signIn, err)
			}
			out, _ := r.back(returnID, nil)
			if len(sessionCookies(out)) != 0 {
				t.Fatalf("cookies %+v", out.SetCookies)
			}
			check(t, r, row)
		})
	}
}

func TestCheckoutCreatedMemberSignsInOnce(t *testing.T) {
	r := newReturnRig(t)
	p, _, _ := mapEvent(fixtureEvent(t, "checkout_completed"))
	p.MemberRef, p.SessionID = "", returnID
	if _, signIn, err := applyCheckoutCompleted(p); err != nil || !signIn {
		t.Fatalf("webhook: signIn %v err %v", signIn, err)
	}
	out, _ := r.back(returnID, nil)
	if len(sessionCookies(out)) != 1 {
		t.Fatalf("cookies %+v", out.SetCookies)
	}
	if out, _ := r.back(returnID, nil); len(sessionCookies(out)) != 0 {
		t.Fatal("a second return signed in")
	}
	// another session for the same address is not the one that created the member
	p.SessionID = "cs_test_other"
	if _, signIn, err := applyCheckoutCompleted(p); err != nil || signIn {
		t.Fatalf("other session: signIn %v err %v", signIn, err)
	}
}

func TestWelcomeInvoiceNote(t *testing.T) {
	h, m := site(t)
	m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: "active", Created: t0, LastActive: t0})
	raw, _, err := createSession(1)
	if err != nil {
		t.Fatal(err)
	}
	cookies := map[string]string{sessionCookie: raw}
	end := time.Date(2027, 12, 6, 0, 0, 0, 0, time.UTC)
	note := func(q map[string]string, c map[string]string) any {
		out, err := pageFilter(pageAt("/welcome", q, c))
		if err != nil {
			t.Fatal(err)
		}
		return blockOf(t, out, "members_welcome").Content["paid_note"]
	}

	m.plans[1] = planState{Tier: "pro", Status: "active", Interval: "year", PeriodEnd: &end, Collection: "invoice"}
	want := "Your invoice is on its way to your billing email. Membership runs to 6 Dec 2027."
	if got := note(map[string]string{"sent": "invoice"}, cookies); got != want {
		t.Fatalf("note %v", got)
	}
	// Only after an invoice join, only for an invoice plan, only signed in.
	if got := note(nil, cookies); got != nil {
		t.Errorf("note without sent=invoice: %v", got)
	}
	if got := note(map[string]string{"sent": "invoice"}, nil); got != nil {
		t.Errorf("note signed out: %v", got)
	}
	m.plans[1] = planState{Tier: "pro", Status: "active", Interval: "year", PeriodEnd: &end, Collection: "card"}
	if got := note(map[string]string{"sent": "invoice"}, cookies); got != nil {
		t.Errorf("note for a card plan: %v", got)
	}
	// Fail open: an unreadable plan leaves the page as it was.
	m.plans[1] = planState{Tier: "pro", Status: "active", PeriodEnd: &end, Collection: "invoice"}
	h.db[sqlPlanOf] = func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "boom"}
	}
	if got := note(map[string]string{"sent": "invoice"}, cookies); got != nil {
		t.Errorf("note with an unreadable plan: %v", got)
	}
}

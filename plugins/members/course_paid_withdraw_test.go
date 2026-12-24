package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// withdrawRig is a signed-in buyer (member 1) with a paid order 1, the
// refund rig behind it and the withdrawable query modelled on the order.
type withdrawRig struct {
	*refundRig
	cookies map[string]string
	csrf    string
	queries int
}

func newWithdrawRig(t *testing.T, mod func(*orderView)) *withdrawRig {
	t.Helper()
	r := &withdrawRig{refundRig: newRefundRig(t)}
	useClock(t, t0.Add(48*time.Hour))
	paid := t0
	r.paid(func(o *orderView) {
		o.PaidAt = &paid
		o.Title = "Basics"
		if mod != nil {
			mod(o)
		}
	})
	raw, _, err := createSession(1)
	if err != nil {
		t.Fatal(err)
	}
	r.cookies = map[string]string{"s": raw}
	r.csrf = r.m.sessions[0].CSRF
	r.st.answers["POST "+stripeAPI+"/v1/refunds"] = [2]string{"200", `{"id":"re_1"}`}
	r.h.db[sqlMyCourses] = func([]any) (string, int64, error) { return `[]`, 0, nil }
	r.h.db[sqlListTiers] = func([]any) (string, int64, error) { return "[]", 0, nil }
	r.h.db[sqlWithdrawable] = func(a []any) (string, int64, error) {
		r.queries++
		var rows []map[string]any
		for _, o := range r.orders {
			if o.MemberID == argInt(a, 0) && o.Status == "paid" && o.WaiverAt == nil && o.PaidAt != nil && o.PaidAt.After(argTime(a, 1)) {
				rows = append(rows, map[string]any{"id": o.ID, "title": o.Title, "paid_at": o.PaidAt, "amount_total": *o.AmountTotal, "currency": o.Currency})
			}
		}
		return mustJSON(rows), 0, nil
	}
	return r
}

func (r *withdrawRig) withdraw(vals url.Values, cookies map[string]string) (status int, body, location string) {
	res := do(formReq("/withdraw", vals, cookies))
	return res.Status, res.Body, res.Headers["Location"]
}

func (r *withdrawRig) form(order string) url.Values {
	return url.Values{"csrf": {r.csrf}, "order": {order}, "confirm": {"1"}}
}

func TestCourseWithdrawListShownOnlyWhenWithdrawable(t *testing.T) {
	show := func(t *testing.T, r *withdrawRig) []map[string]any {
		t.Helper()
		out, _ := pageFilter(pageAt("/account", nil, r.cookies))
		w, _ := blockOf(t, out, "members_account").Content["withdrawals"].([]map[string]any)
		return w
	}
	t.Run("inside 14 days, unwaived, courses and waiver on", func(t *testing.T) {
		r := newWithdrawRig(t, nil)
		w := show(t, r)
		if len(w) != 1 {
			t.Fatalf("%v", w)
		}
		row := w[0]
		if row["title"] != "Basics" || row["until"] != "15 January 2027" || row["amount"] != "EUR 89.00" || row["id"] != int64(1) {
			t.Errorf("row %v", row)
		}
	})
	for name, set := range map[string]func(*withdrawRig){
		"waived": func(r *withdrawRig) { w := t0; r.orders[1].WaiverAt = &w },
		"held":   func(r *withdrawRig) { r.orders[1].Status = "held" },
		"day 15": func(r *withdrawRig) { r.orders[1].PaidAt = &[]time.Time{t0.Add(-13 * 24 * time.Hour)}[0] },
		"waiver off": func(r *withdrawRig) {
			r.h.settings = strings.Replace(r.h.settings, `"courses_enabled":"on"`, `"courses_enabled":"on","eu_waiver":false`, 1)
		},
		"courses off": func(r *withdrawRig) { r.h.settings = `{"courses_enabled":"off"}` },
	} {
		t.Run("not shown: "+name, func(t *testing.T) {
			r := newWithdrawRig(t, nil)
			set(r)
			out, _ := pageFilter(pageAt("/account", nil, r.cookies))
			if _, has := blockOf(t, out, "members_account").Content["withdrawals"]; has {
				t.Fatal("withdrawals key present")
			}
		})
	}
}

func TestCourseWithdrawListCosts(t *testing.T) {
	r := newWithdrawRig(t, nil)
	r.h.settings = `{"courses_enabled":"off"}`
	r.queries = 0
	if courseWithdrawList(1) != nil || r.queries != 0 {
		t.Fatalf("courses off made %d queries", r.queries)
	}
	r.h.settings = `{"courses_enabled":"on","eu_waiver":false}`
	if courseWithdrawList(1) != nil || r.queries != 0 {
		t.Fatalf("waiver off made %d queries", r.queries)
	}
}

func TestWithdrawSuccess(t *testing.T) {
	r := newWithdrawRig(t, nil)
	status, _, loc := r.withdraw(r.form("1"), r.cookies)
	if status != http.StatusSeeOther || loc != "/account" {
		t.Fatalf("%d %s", status, loc)
	}
	if len(r.st.calls) != 1 {
		t.Fatalf("stripe calls %d", len(r.st.calls))
	}
	c := r.st.calls[0]
	if c.headers["Idempotency-Key"] != "hm-course-refund-1" || c.form().Get("payment_intent") != "pi_c1" {
		t.Errorf("call %v %v", c.headers, c.form())
	}
	if r.orders[1].Status != "withdrawn" || r.enrolled[[2]int64{1, 4}] != "revoked" || r.events("withdraw") != 1 {
		t.Errorf("order %+v enrolments %v events %v", r.orders[1], r.enrolled, r.m.events)
	}
	if len(r.h.mails) != 1 || r.h.mails[0]["subject"] != "Your withdrawal: Basics" {
		t.Errorf("mails %v", r.h.mails)
	}
	// An owner refund afterwards is a conflict and never reaches Stripe.
	if code, _ := refundPost(t, "owner", "1"); code != http.StatusConflict || len(r.st.calls) != 1 {
		t.Errorf("owner refund after withdrawal: %d, calls %d", code, len(r.st.calls))
	}
	// And so is a second withdrawal.
	if status, _, _ := r.withdraw(r.form("1"), r.cookies); status != http.StatusForbidden || len(r.st.calls) != 1 {
		t.Errorf("second withdrawal: %d", status)
	}
	assertNoSecrets(t, r.h.logs, testStripeKey, testStripeSecret)
}

func TestWithdrawRefusals(t *testing.T) {
	writes := func(r *withdrawRig) int { return len(r.st.calls) + len(r.h.mails) + r.ends }
	t.Run("no csrf", func(t *testing.T) {
		r := newWithdrawRig(t, nil)
		f := r.form("1")
		f.Del("csrf")
		if status, _, _ := r.withdraw(f, r.cookies); status != 403 || writes(r) != 0 {
			t.Errorf("%d", status)
		}
		f.Set("csrf", "wrong")
		if status, _, _ := r.withdraw(f, r.cookies); status != 403 || writes(r) != 0 {
			t.Errorf("wrong csrf: %d", status)
		}
	})
	t.Run("signed out", func(t *testing.T) {
		r := newWithdrawRig(t, nil)
		if status, _, _ := r.withdraw(r.form("1"), nil); status != 403 || writes(r) != 0 {
			t.Errorf("%d", status)
		}
	})
	t.Run("no confirmation", func(t *testing.T) {
		r := newWithdrawRig(t, nil)
		f := r.form("1")
		f.Del("confirm")
		if status, _, _ := r.withdraw(f, r.cookies); status != 400 || writes(r) != 0 {
			t.Errorf("%d", status)
		}
		if status, _, _ := r.withdraw(r.form("x"), r.cookies); status != 400 {
			t.Errorf("bad order: %d", status)
		}
	})
	t.Run("another member's order", func(t *testing.T) {
		r := newWithdrawRig(t, func(o *orderView) { o.MemberID = 2 })
		if status, body, _ := r.withdraw(r.form("1"), r.cookies); status != 403 || writes(r) != 0 || !strings.Contains(body, "This order can no longer be withdrawn.") {
			t.Errorf("%d %s", status, body)
		}
	})
	t.Run("day 15", func(t *testing.T) {
		r := newWithdrawRig(t, nil)
		late := t0.Add(-13 * 24 * time.Hour)
		r.orders[1].PaidAt = &late
		if status, _, _ := r.withdraw(r.form("1"), r.cookies); status != 403 || writes(r) != 0 {
			t.Errorf("%d", status)
		}
	})
	t.Run("waived", func(t *testing.T) {
		r := newWithdrawRig(t, func(o *orderView) { w := t0; o.WaiverAt = &w })
		if status, _, _ := r.withdraw(r.form("1"), r.cookies); status != 403 || writes(r) != 0 {
			t.Errorf("%d", status)
		}
	})
	t.Run("stripe down", func(t *testing.T) {
		r := newWithdrawRig(t, nil)
		r.st.answers["POST "+stripeAPI+"/v1/refunds"] = [2]string{"503", ``}
		status, body, _ := r.withdraw(r.form("1"), r.cookies)
		if status != 503 || !strings.Contains(body, "Try again later") || r.orders[1].Status != "paid" || r.enrolled[[2]int64{1, 4}] != "order" || len(r.h.mails) != 0 {
			t.Errorf("%d %s", status, body)
		}
	})
}

func TestWithdrawSQLGuardWords(t *testing.T) {
	assertGuardWords(t, sqlWithdrawable)
}

func TestAccountSectionWithdrawBlock(t *testing.T) {
	content := map[string]any{
		"state": "member", "plan": "Free member", "csrf": "tok", "export": exportPath, "email": "ada@example.com",
		"withdrawals": []map[string]any{{"id": 7, "title": "Basics", "until": "15 January 2027", "amount": "EUR 89.00"}},
	}
	html := renderSection(t, "members_account", content)
	for _, want := range []string{
		`<h3>Withdraw from a course</h3>`, `<summary>Basics: you can withdraw until 15 January 2027</summary>`,
		`<form method="post" action="/p/members/withdraw">`, `name="csrf" value="tok"`, `name="order" value="7"`,
		`<input type="checkbox" name="confirm" value="1" required>`, "My access ends and I get EUR 89.00 back.",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q in %s", want, html)
		}
	}
	if strings.Contains(html, "checked") {
		t.Error("a box is pre-checked")
	}
}

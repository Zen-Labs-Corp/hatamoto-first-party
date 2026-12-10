package main

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// pagePG renders a booking page as the customer of a live session.
func pagePG(t *testing.T, e *pgEnvT, cust int64, path string, q map[string]string) map[string]any {
	t.Helper()
	cookie := fmt.Sprintf("%s%d", strings.Repeat("p", tokenLen-4), 1000+cust)
	seed(t, e, `INSERT INTO cb_auth_sessions (token_hash, customer_id, expires_at) VALUES ($1, $2, now() + interval '1 day') ON CONFLICT ON CONSTRAINT cb_auth_sessions_hash_key DO NOTHING`, hashToken(cookie), cust)
	out, err := pageFilter(sdk.PageContext{Path: path, Query: q, Cookies: map[string]string{sessionCookieName: cookie}})
	if err != nil || len(out.Blocks) != 1 {
		t.Fatalf("%s: %v %+v", path, err, out.Blocks)
	}
	return out.Blocks[0].Content
}

func TestPGBookScreens(t *testing.T) {
	e := openPG(t)
	e.settings = `{"timezone":"UTC","pay_at_desk":false}`
	bh := withBookHost(t)
	s := bookFixture(t, e, 1)
	sid := strconv.FormatInt(s, 10)
	q := map[string]string{"session": sid}
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 3, "", "all")

	if got := pagePG(t, e, c, "/book", q); got["screen"] != "confirm" || got["expect"] != "credit" {
		t.Fatalf("confirm: %v", got)
	}
	res := mustBook(t, bookArgs{Session: s, Customer: c, TermsVersion: 1, OpensBefore: opensBefore(defaultSettings(), now()), TZ: "UTC"})
	if res.Reason != "booked" {
		t.Fatalf("book: %+v", res)
	}
	got := pagePG(t, e, c, "/book", q)
	if got["screen"] != "booked" || got["credits"] != "Credits left 2 of 3" || got["first_class"] == "" {
		t.Fatalf("booked: %v", got)
	}
	if got = pagePG(t, e, c, "/book", map[string]string{"session": sid, "step": "cancel"}); got["screen"] != "cancel" || got["late"] != "0" {
		t.Fatalf("cancel: %v", got)
	}
	acc := pagePG(t, e, c, "/account", nil)
	up, _ := acc["upcoming"].([]map[string]any)
	if acc["screen"] != "account" || acc["credits"] != "Credits left 2" || len(up) != 1 {
		t.Fatalf("account: %v", acc)
	}

	// The session is full now: a member sees the waitlist, then lists.
	m := addCustomer(t, e, true)
	seedMembership(t, e, m, 0, "", "all")
	got = pagePG(t, e, m, "/book", q)
	if got["screen"] != "waitlist" || got["state"] != "join" || got["button"] != "Join the waitlist (you're 1st)" {
		t.Fatalf("waitlist: %v", got)
	}
	if r, err := joinWaitlist(s, m, defaultSettingsWith(t, e)); err != nil || r != "joined" {
		t.Fatalf("join: %s %v", r, err)
	}
	if got = pagePG(t, e, m, "/book", q); got["state"] != "listed" || got["position"] != "You're 1st on the waitlist." {
		t.Fatalf("listed: %v", got)
	}
	if got = pagePG(t, e, m, "/account", nil); len(got["waitlist"].([]map[string]any)) != 1 {
		t.Fatalf("account waitlist: %v", got)
	}

	// No usable payment, no terms.
	n := addCustomer(t, e, false)
	if got = pagePG(t, e, n, "/book", q); got["screen"] != "terms" || got["back"] != "waitlist" {
		t.Fatalf("terms: %v", got)
	}
	_ = bh
}

func defaultSettingsWith(t *testing.T, e *pgEnvT) settings {
	t.Helper()
	s, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPGBookScreenCategory(t *testing.T) {
	e := openPG(t)
	e.settings = `{"timezone":"UTC","pay_at_desk":false}`
	bh := withBookHost(t)
	s := bookFixture(t, e, 5)
	q := map[string]string{"session": strconv.FormatInt(s, 10)}
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 2, "", "category:yoga")
	bh.categories["c1"] = "pilates"
	if got := pagePG(t, e, c, "/book", q); got["screen"] != "pay" {
		t.Fatalf("other category: %v", got)
	}
	bh.categories["c1"] = "yoga"
	if got := pagePG(t, e, c, "/book", q); got["screen"] != "confirm" || got["expect"] != "credit" {
		t.Fatalf("matching category: %v", got)
	}
}

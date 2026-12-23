package main

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLookupSQLGuard(t *testing.T) {
	for _, s := range []string{sqlHitLimit, sqlPruneLimits, sqlLookupOrders} {
		assertGuardWords(t, s)
	}
}

func TestEmailScope(t *testing.T) {
	s := emailScope("A@B.c")
	if s != emailScope(" a@b.c") || len(s) != 64 || strings.Contains(s, "@") || s == emailScope("a@b.d") {
		t.Errorf("scope = %q", s)
	}
	if strings.Trim(s, "0123456789abcdef") != "" {
		t.Errorf("scope is not hex: %q", s)
	}
}

// seedLookupOrder inserts a minimal order of an address; number 0 is NULL (not paid yet).
func seedLookupOrder(t *testing.T, e *pgEnvT, token, email string, number int, age string, anonymised bool) {
	t.Helper()
	var num any
	if number > 0 {
		num = number
	}
	seed(t, e, `INSERT INTO orders (token, cart_id, status, hold_state, method, country, currency, items_total, shipping_total, total,
    hold_until, email, number, anonymised_at, created_at, updated_at)
  VALUES ($1, $1, 'paid', 'sold', 'delivery', 'GB', 'GBP', 1000, 0, 1000, now(), $2, $3::bigint,
    CASE WHEN $5::boolean THEN now() END, now() - $4::interval, now() - $4::interval)`, token, email, num, age, anonymised)
}

func TestPGLookupList(t *testing.T) {
	e := openPG(t)
	tok := func(n int) string { return strings.Repeat("a", 28) + fmt.Sprintf("%04d", n) }
	seedLookupOrder(t, e, tok(90), "Buyer@Example.com", 900, "1 hour", true)     // anonymised
	seedLookupOrder(t, e, tok(91), "buyer@example.com", 0, "1 hour", false)      // not paid yet
	seedLookupOrder(t, e, tok(92), "buyer@example.com", 901, "25 months", false) // too old
	seedLookupOrder(t, e, tok(93), "other@example.com", 902, "1 hour", false)    // another address
	for i := 1; i <= 22; i++ {
		seedLookupOrder(t, e, tok(i), "BUYER@example.com", 100+i, strconv.Itoa(i)+" days", false)
	}
	got, err := lookupList("buyer@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != maxLookupOrders {
		t.Fatalf("%d orders, want %d", len(got), maxLookupOrders)
	}
	for i, o := range got {
		if o.Number != int64(101+i) || o.Token != tok(i+1) {
			t.Errorf("order %d = %+v, want number %d (newest first)", i, o, 101+i)
		}
	}
	if none, err := lookupList("nobody@example.com"); err != nil || len(none) != 0 {
		t.Errorf("unknown address: %v %v", none, err)
	}
}

func TestPGHitLimit(t *testing.T) {
	e := openPG(t)
	base := time.Date(2027, 1, 1, 12, 30, 0, 0, time.UTC)
	orig := now
	now = func() time.Time { return base }
	t.Cleanup(func() { now = orig })
	for want := 1; want <= 3; want++ {
		if n, err := hitLimit("x"); err != nil || n != want {
			t.Fatalf("hit %d = %d, %v", want, n, err)
		}
	}
	if n, _ := hitLimit("y"); n != 1 {
		t.Errorf("another scope starts at 1, got %d", n)
	}
	now = func() time.Time { return base.Add(time.Hour) }
	if n, _ := hitLimit("x"); n != 1 {
		t.Errorf("the next hour starts at 1, got %d", n)
	}
	if c := count(t, e, `SELECT count(*) FROM mail_limits WHERE scope = 'x'`); c != 2 {
		t.Errorf("%d rows for x, want one per hour", c)
	}
}

func TestPGPruneLimits(t *testing.T) {
	e := openPG(t)
	orig := now
	now = func() time.Time { return time.Date(2027, 1, 1, 12, 30, 0, 0, time.UTC) }
	t.Cleanup(func() { now = orig })
	seed(t, e, `INSERT INTO mail_limits (scope, hour, n) VALUES ('old', '2027-01-01T09:00:00Z', 1), ('new', '2027-01-01T11:00:00Z', 1)`)
	if err := pruneLimits(); err != nil {
		t.Fatal(err)
	}
	if c := count(t, e, `SELECT count(*) FROM mail_limits WHERE scope = 'old'`); c != 0 {
		t.Error("a 3 hour old counter is kept")
	}
	if c := count(t, e, `SELECT count(*) FROM mail_limits WHERE scope = 'new'`); c != 1 {
		t.Error("a 1 hour old counter is gone")
	}
}

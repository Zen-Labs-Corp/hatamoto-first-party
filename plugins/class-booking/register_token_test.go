package main

import (
	"strings"
	"testing"
	"time"
)

func TestRegisterTokenParse(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no tzdata")
	}
	start := time.Date(2027, 3, 4, 18, 0, 0, 0, loc)
	exp := registerExpiry(start, loc)
	tok := signRegister(key, 42, exp, "i1")
	at := exp.Add(-time.Hour)

	c, ok := parseRegister(tok, at)
	if !ok || c.SessionID != 42 || c.Exp != exp.Unix() || !registerMACOK(key, c, "i1") {
		t.Fatalf("round trip: %+v ok=%v", c, ok)
	}
	if registerMACOK(key, c, "i2") || registerMACOK(key, c, "") {
		t.Error("another instructor passes the MAC")
	}

	parts := strings.Split(tok, ".")
	last := parts[2]
	repl := "0"
	if strings.HasSuffix(last, "0") {
		repl = "1"
	}
	for name, bad := range map[string]string{
		"sig":     parts[0] + "." + parts[1] + "." + last[:31] + repl,
		"session": "43." + parts[1] + "." + parts[2],
		"exp":     parts[0] + "." + strings.Replace(parts[1], parts[1][len(parts[1])-1:], "0", 1) + "." + parts[2],
	} {
		if bad == tok {
			continue
		}
		if c, ok := parseRegister(bad, at); ok && registerMACOK(key, c, "i1") {
			t.Errorf("altered %s passes", name)
		}
	}

	if _, ok := parseRegister(tok, exp); ok {
		t.Error("token valid at the expiry second")
	}
	if _, ok := parseRegister(tok, exp.Add(-time.Second)); !ok {
		t.Error("token refused one second before the expiry")
	}
	for _, s := range []string{"", "garbage", strings.Repeat("a", 200), "1.2.3", signID(key, "ics", 5), "0." + parts[1] + "." + parts[2]} {
		if _, ok := parseRegister(s, at); ok {
			t.Errorf("%.20q accepted", s)
		}
	}

	// 23:30 local start is still that day; across the spring DST change (2027-03-28).
	late := time.Date(2027, 3, 4, 23, 30, 0, 0, loc)
	if got := registerExpiry(late, loc); got != time.Date(2027, 3, 4, 23, 59, 59, 0, loc) {
		t.Errorf("late start expiry = %v", got)
	}
	dst := time.Date(2027, 3, 28, 20, 0, 0, 0, loc)
	if got := registerExpiry(dst.UTC(), loc); got.Hour() != 23 || got.Day() != 28 {
		t.Errorf("DST day expiry = %v", got)
	}

	if registerFormToken(key, tok) == registerFormToken(key, signRegister(key, 43, exp, "i1")) || len(registerFormToken(key, tok)) != 32 {
		t.Error("form token is not per link")
	}
}

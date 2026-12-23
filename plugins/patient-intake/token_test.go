package main

import "testing"

func TestTokenShapeAndHash(t *testing.T) {
	a, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := newToken()
	if !tokenRe.MatchString(a) || len(a) != 43 {
		t.Fatalf("token shape: %d chars", len(a))
	}
	if a == b {
		t.Fatal("two tokens are equal")
	}
	if len(tokenHash(a)) != 64 || tokenHash(a) == tokenHash(b) || tokenHash(a) != tokenHash(a) {
		t.Fatal("token hash")
	}
}

func TestStepParam(t *testing.T) {
	cases := []struct {
		in    string
		n     int
		state string
		ok    bool
	}{
		{"3", 3, "", true}, {"3e", 3, "e", true}, {"12big", 12, "big", true},
		{"1busy", 1, "busy", true}, {"2s", 2, "s", true},
		{"0", 0, "", false}, {"100", 0, "", false}, {"3x", 0, "", false}, {"", 0, "", false},
	}
	for _, c := range cases {
		n, st, ok := stepParam(c.in)
		if n != c.n || st != c.state || ok != c.ok {
			t.Errorf("stepParam(%q) = %d %q %v", c.in, n, st, ok)
		}
		if ok && stepValue(n, st) != c.in {
			t.Errorf("stepValue round trip %q", c.in)
		}
	}
}

package main

import (
	"regexp"
	"testing"
)

func TestViewRoundTrip(t *testing.T) {
	newFakeHost(t)
	v := view{K: "claim", E: "e1", L: "7", X: now().Unix() + 60}
	got, ok := readView(testKey, signView(testKey, v))
	if !ok || got != v {
		t.Fatalf("round trip = %+v %v", got, ok)
	}
	tok := signView(testKey, v)
	flip := "0"
	if tok[len(tok)-1] == '0' {
		flip = "1"
	}
	for _, bad := range []string{"", "v1.", tok[:len(tok)-1] + flip, "v2" + tok[2:], "x" + tok, tok + "a"} {
		if _, ok := readView(testKey, bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, ok := readView([]byte("another key another key another!"), tok); ok {
		t.Error("accepted under another key")
	}
	if _, ok := readView(testKey, signView(testKey, view{K: "msg", X: now().Unix() - 1})); ok {
		t.Error("accepted an expired view")
	}
}

func TestViewDomainSeparation(t *testing.T) {
	newFakeHost(t)
	f := signFilters(testKey, []byte(`{"p":"/a","x":9999999999}`))
	if _, ok := readView(testKey, viewPrefix+f); ok {
		t.Error("alert value verifies as view")
	}
	if _, ok := readBack(testKey, f); ok {
		t.Error("alert value verifies as back")
	}
	b := signBack(testKey, back{P: "/claim", E: "e1"})
	if _, ok := readView(testKey, viewPrefix+b); ok {
		t.Error("back value verifies as view")
	}
	v := signView(testKey, view{K: "msg", X: now().Unix() + 60})
	if _, ok := readBack(testKey, v[len(viewPrefix):]); ok {
		t.Error("view value verifies as back")
	}
}

func TestBackRoundTrip(t *testing.T) {
	b := back{P: "/claim", E: "e1"}
	s := signBack(testKey, b)
	got, ok := readBack(testKey, s)
	if !ok || got != b {
		t.Fatalf("round trip = %+v %v", got, ok)
	}
	for _, p := range []string{"//host", "http://x", "/a?b", "", "a", "/a//b"} {
		if signBack(testKey, back{P: p}) != "" {
			t.Errorf("signed path %q", p)
		}
		// A correctly signed but unsafe path is refused at read too.
		payload, _ := b64JSON(back{P: p})
		if _, ok := readBack(testKey, payload+"."+mac(testKey, "back:"+payload)[:viewMACLen]); ok {
			t.Errorf("read path %q", p)
		}
	}
	if _, ok := readBack(testKey, s+"0"); ok {
		t.Error("accepted a long mac")
	}
	if got := backURL(b, "v1.a b"); got != "/claim?t=v1.a+b" {
		t.Errorf("backURL = %q", got)
	}
}

func TestCSRF(t *testing.T) {
	c := csrfFor(testKey, "sid1")
	if !csrfOK(testKey, "sid1", c) || csrfOK(testKey, "sid2", c) || csrfOK(testKey, "sid1", "") || csrfOK(testKey, "sid1", c[:10]) {
		t.Error("csrf binding broken")
	}
}

func TestCodeDigitsAndHash(t *testing.T) {
	re := regexp.MustCompile(`^[0-9]{6}$`)
	for i := 0; i < 1000; i++ {
		c, err := newCode()
		if err != nil || !re.MatchString(c) {
			t.Fatalf("code %q %v", c, err)
		}
	}
	if codeHash(testKey, 1, "listed_code", "123456") == codeHash(testKey, 2, "listed_code", "123456") {
		t.Error("code hash ignores the claim id")
	}
	if codeHash(testKey, 1, "listed_code", "123456") == codeHash(testKey, 1, "domain_code", "123456") {
		t.Error("code hash ignores the method")
	}
	if codeHash(testKey, 1, "listed_code", "123456") != codeHash(testKey, 1, "listed_code", "123456") || codeHash(testKey, 1, "listed_code", "123456") == codeHash(testKey, 1, "listed_code", "123457") {
		t.Error("code hash not deterministic or ignores the code")
	}
}

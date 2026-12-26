package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestFeedToken(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	nonce := strings.Repeat("a", 32)
	tok := feedToken(key, 7, nonce)
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`).MatchString(tok) {
		t.Fatalf("token shape %q", tok)
	}
	if tok != feedToken(key, 7, nonce) {
		t.Error("not deterministic")
	}
	for name, other := range map[string]string{
		"member": feedToken(key, 8, nonce),
		"nonce":  feedToken(key, 7, strings.Repeat("b", 32)),
		"key":    feedToken([]byte("another key another key another!"), 7, nonce),
	} {
		if other == tok {
			t.Errorf("token does not depend on the %s", name)
		}
	}
	if tok == tokMAC(key, "podcast-feed", nonce) {
		t.Error("token shares a MAC with tokMAC")
	}
}

func TestFeedTokenOf(t *testing.T) {
	tok := strings.Repeat("A", 43)
	if got := feedTokenOf(tok + ".xml"); got != tok {
		t.Errorf("valid file gave %q", got)
	}
	for _, f := range []string{"x.xml", strings.Repeat("A", 44) + ".xml", "../" + strings.Repeat("A", 40) + ".xml",
		tok, tok + ".json", strings.Repeat("%2e", 14) + "AA.xml", tok + ".xml/", ""} {
		if got := feedTokenOf(f); got != "" {
			t.Errorf("%q accepted as %q", f, got)
		}
	}
}

func TestAppOf(t *testing.T) {
	a := appOf("Overcast/3.0 (+http://overcast.fm/; iOS podcast app)")
	if a != appOf("overcast/4") || len(a) != 12 {
		t.Errorf("app hash %q", a)
	}
	if strings.Contains(a, "vercast") || appOf("Pocket Casts") == a {
		t.Error("app hash leaks or collides")
	}
	if len(appOf("")) != 12 {
		t.Error("empty User-Agent not hashed")
	}
	if appOf("Pocket Casts/7") != appOf("Pocket") {
		t.Error("product token ends at a space")
	}
}

func TestFeedSQLHasNoPublic(t *testing.T) {
	for i, s := range []string{sqlFeedTokenLive, sqlFeedTokenInsert, sqlFeedTokenRevokeMember, sqlFeedTokenRevokeID,
		sqlFeedTokenLookup, sqlFeedFetch, sqlFeedOwnerList, sqlFeedPruneFetches, sqlFeedPruneRevoked} {
		if strings.Contains(strings.ToLower(s), "public") {
			t.Errorf("statement %d contains the word public", i)
		}
	}
}

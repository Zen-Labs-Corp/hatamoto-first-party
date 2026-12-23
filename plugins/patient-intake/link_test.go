package main

import (
	"strings"
	"testing"
	"time"
)

const otherKey = "pik1_" + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

const goodLink = `{"f":"first-visit","b":"K7M2QX","at":"2027-01-12T10:00:00Z","n":"Alex Example","e":"alex@example.com","x":1800352800}`

// mustSeal seals a plaintext with the vector key.
func mustSeal(t *testing.T, plain string) string {
	t.Helper()
	d, err := sealLink(vecKey, []byte(plain), nil)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// TestReadLinkTable: every refusal is linkBad (or linkExpired) with no payload.
func TestReadLinkTable(t *testing.T) {
	flipped := []byte(vecD)
	if flipped[10] == 'A' {
		flipped[10] = 'B'
	} else {
		flipped[10] = 'A'
	}
	without := func(key string) string {
		return strings.Replace(goodLink, key, `"zz":"1"`, 1)
	}
	cases := []struct {
		name string
		v, d string
		keys []string
		at   time.Time
		want linkResult
	}{
		{"good", "1", mustSeal(t, goodLink), []string{vecKey}, vecAt, linkOK},
		{"byte changed", "1", string(flipped), []string{vecKey}, vecAt, linkBad},
		{"wrong key", "1", vecD, []string{otherKey}, vecAt, linkBad},
		{"no key", "1", vecD, nil, vecAt, linkBad},
		{"v2", "2", vecD, []string{vecKey}, vecAt, linkBad},
		{"empty d", "1", "", []string{vecKey}, vecAt, linkBad},
		{"d too long", "1", strings.Repeat("A", 2049), []string{vecKey}, vecAt, linkBad},
		{"bad base64", "1", "!!!!", []string{vecKey}, vecAt, linkBad},
		{"too short", "1", "AAAA", []string{vecKey}, vecAt, linkBad},
		{"expired", "1", vecD, []string{vecKey}, time.Unix(1800352801, 0), linkExpired},
		{"unknown key ignored", "1", mustSeal(t, strings.Replace(goodLink, `"x"`, `"extra":"y","x"`, 1)), []string{vecKey}, vecAt, linkOK},
		{"missing f", "1", mustSeal(t, without(`"f":"first-visit"`)), []string{vecKey}, vecAt, linkBad},
		{"missing b", "1", mustSeal(t, without(`"b":"K7M2QX"`)), []string{vecKey}, vecAt, linkBad},
		{"missing at", "1", mustSeal(t, without(`"at":"2027-01-12T10:00:00Z"`)), []string{vecKey}, vecAt, linkBad},
		{"missing n", "1", mustSeal(t, without(`"n":"Alex Example"`)), []string{vecKey}, vecAt, linkBad},
		{"missing e", "1", mustSeal(t, without(`"e":"alex@example.com"`)), []string{vecKey}, vecAt, linkBad},
		{"missing x", "1", mustSeal(t, without(`,"x":1800352800`)), []string{vecKey}, vecAt, linkBad},
		{"bad slug", "1", mustSeal(t, strings.Replace(goodLink, "first-visit", "First Visit", 1)), []string{vecKey}, vecAt, linkBad},
		{"bad ref", "1", mustSeal(t, strings.Replace(goodLink, "K7M2QX", "k7m", 1)), []string{vecKey}, vecAt, linkBad},
		{"bad email", "1", mustSeal(t, strings.Replace(goodLink, "alex@example.com", "alex", 1)), []string{vecKey}, vecAt, linkBad},
		{"blank name", "1", mustSeal(t, strings.Replace(goodLink, "Alex Example", "  ", 1)), []string{vecKey}, vecAt, linkBad},
		{"bad at", "1", mustSeal(t, strings.Replace(goodLink, "2027-01-12T10:00:00Z", "tomorrow", 1)), []string{vecKey}, vecAt, linkBad},
		{"bad bd", "1", mustSeal(t, strings.Replace(goodLink, `"x"`, `"bd":"17/05/1990","x"`, 1)), []string{vecKey}, vecAt, linkBad},
		{"not json", "1", mustSeal(t, "nope"), []string{vecKey}, vecAt, linkBad},
	}
	for _, c := range cases {
		p, _, res := readLink(c.v, c.d, c.keys, c.at)
		if res != c.want {
			t.Errorf("%s: result %v, want %v", c.name, res, c.want)
		}
		if res != linkOK && p != (linkPayload{}) {
			t.Errorf("%s: payload returned with a refusal", c.name)
		}
	}
}

// TestReadLinkSlot: the second key opens an older link and reports slot 1.
func TestReadLinkSlot(t *testing.T) {
	d, err := sealLink(otherKey, []byte(goodLink), []byte("012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	p, slot, res := readLink("1", d, []string{vecKey, otherKey}, vecAt)
	if res != linkOK || slot != 1 || p.Ref != "K7M2QX" {
		t.Fatalf("res %v slot %d ref %q", res, slot, p.Ref)
	}
	if _, err := sealLink("nope", []byte(goodLink), nil); err == nil {
		t.Fatal("sealed with a bad key")
	}
}

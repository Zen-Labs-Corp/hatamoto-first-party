package main

import (
	"encoding/json"
	"math/rand/v2"
	"strings"
	"testing"
)

func checkJSONLen(t *testing.T, s string) {
	t.Helper()
	enc, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if got := jsonEscapedLen(s) + 2; got != len(enc) {
		t.Errorf("jsonEscapedLen(%q)+2 = %d, json.Marshal gives %d", s, got, len(enc))
	}
}

func TestJSONEscapedLenMatchesMarshal(t *testing.T) {
	for b := 0; b < 256; b++ {
		c := string([]byte{byte(b)})
		checkJSONLen(t, c)
		checkJSONLen(t, "a"+c+"z")
	}
	for _, s := range []string{
		"", "<>&", `"\`, "\u2028\u2029", "\xEF\xBB\xBF", "é", "😀", "\xff",
		"\xe2\x80", "\xed\xa0\x80", "\xf4\x90\x80\x80", "a,b\r\n\"c\"\n",
	} {
		checkJSONLen(t, s)
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < 5000; i++ {
		b := make([]byte, rng.IntN(65))
		for j := range b {
			b[j] = byte(rng.IntN(256))
		}
		checkJSONLen(t, string(b))
	}
}

func TestJSONEscapedLenAllocatesNothing(t *testing.T) {
	big := strings.Repeat("a\"<é\n", 1<<20/6)
	if n := testing.AllocsPerRun(10, func() { jsonEscapedLen(big) }); n != 0 {
		t.Errorf("allocs = %v, want 0", n)
	}
}

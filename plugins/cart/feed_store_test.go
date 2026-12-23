package main

import (
	"testing"
)

func TestFeedStatementsAreGuarded(t *testing.T) {
	for _, s := range []string{sqlFeedState, sqlFeedClaim, sqlFeedPartsClear, sqlFeedPartWrite, sqlFeedFlip, sqlFeedRelease, sqlFeedPartRead} {
		assertGuardWords(t, s)
	}
}

func TestFeedSettingsKey(t *testing.T) {
	base := flow{ShopName: "Acme", Currency: "EUR", NewStock: "5"}
	if feedSettingsKey(base) != feedSettingsKey(base) {
		t.Error("the key is not stable")
	}
	for name, f := range map[string]flow{
		"shop name": {ShopName: "Acme 2", Currency: "EUR", NewStock: "5"},
		"currency":  {ShopName: "Acme", Currency: "USD", NewStock: "5"},
		"new stock": {ShopName: "Acme", Currency: "EUR", NewStock: "6"},
		"shifted":   {ShopName: "AcmeE", Currency: "UR", NewStock: "5"},
	} {
		if feedSettingsKey(f) == feedSettingsKey(base) {
			t.Errorf("a changed %s keeps the key", name)
		}
	}
}

func TestReadFeedBodyMissingPart(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == sqlFeedPartRead && c.args[1] == 1 {
			return "null", nil
		}
		return `"<item/>\n"`, nil
	}
	if _, err := readFeedBody(feedCopy{Build: 3, Head: "<h>", Parts: 2}); err == nil {
		t.Fatal("a missing part gave a short feed")
	}
	body, err := readFeedBody(feedCopy{Build: 3, Head: "<h>", Parts: 1})
	if err != nil || body != "<h><item/>\n"+feedTail {
		t.Fatalf("%q %v", body, err)
	}
}

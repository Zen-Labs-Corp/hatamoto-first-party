package main

import (
	"strings"
	"testing"
)

func TestAnonymiseSQLGuardWords(t *testing.T) {
	assertGuardWords(t, anonymiseOneSQL)
}

func TestAnonymiseSQLKeepsFinance(t *testing.T) {
	text := strings.ToLower(anonymiseOneSQL)
	for _, bad := range []string{"update cb_credits", "delete from cb_credits", "update cb_memberships", "delete from cb_memberships",
		"delete from cb_purchases", "cb_terms_acceptances x", "update cb_terms_acceptances", "delete from cb_terms_acceptances", "amount_cents ="} {
		if strings.Contains(text, bad) {
			t.Errorf("anonymiseSQL holds %q", bad)
		}
	}
	if strings.Contains(anonymiseOneSQL, "$2::bigint") && !strings.Contains(anonymiseOneSQL, "x.id") {
		t.Error("the intro rule still reads the actor id as the customer")
	}
}

func TestIntroUsedFor(t *testing.T) {
	got := introUsedFor("x.id")
	if strings.Contains(got, "$2") || !strings.Contains(got, "x.id") {
		t.Errorf("introUsedFor left the argument in: %.120s", got)
	}
}

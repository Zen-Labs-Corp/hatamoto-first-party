package main

import (
	"strconv"
	"strings"
	"testing"
)

const testGiftCode = "0123-4567-89AB-CDEF"

func TestGiftGuardSQLGuard(t *testing.T) {
	for _, s := range []string{sqlLiveCard, sqlGiftFails, sqlGiftFail, sqlPruneGiftFails} {
		assertGuardWords(t, s)
		if strings.Contains(s, ";") {
			t.Errorf("not a single statement: %.60q", s)
		}
	}
}

func TestGiftScope(t *testing.T) {
	if got := giftScope(liveID); got != "cart:"+liveID {
		t.Errorf("scope = %q", got)
	}
	for _, bad := range []string{"", "xyz", strings.ToUpper(liveID)} {
		if got := giftScope(bad); got != "" {
			t.Errorf("scope of %q = %q, want none", bad, got)
		}
	}
}

// guardHost answers the counter reads with fails and every lookup with no card.
func guardHost(t *testing.T, fails int) (*fakeHost, *int) {
	h := newFakeHost(t)
	lookups := 0
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlGiftFails:
			return itoa(fails), nil
		case sqlLiveCard:
			lookups++
		case sqlGiftFail:
			return "1", nil
		}
		return "null", nil
	}
	return h, &lookups
}

func itoa(n int) string { return strconv.Itoa(n) }

func countCalls(h *fakeHost, sql string) (n int) {
	for _, c := range h.calls {
		if c.sql == sql {
			n++
		}
	}
	return
}

func TestCheckCardBlockedSkipsTheLookup(t *testing.T) {
	h, lookups := guardHost(t, maxGiftFailsCart)
	c, err := checkCard(testGiftCode, liveID, "GBP")
	if c != nil || err != nil {
		t.Fatalf("card = %v, err = %v", c, err)
	}
	if *lookups != 0 || countCalls(h, sqlGiftFail) != 0 {
		t.Errorf("a blocked request ran %d lookups and %d counts, want none", *lookups, countCalls(h, sqlGiftFail))
	}
}

func TestCheckCardBelowTheLimitLooksUpAndCountsAFailure(t *testing.T) {
	h, lookups := guardHost(t, maxGiftFailsCart-1)
	if c, err := checkCard(testGiftCode, liveID, "GBP"); c != nil || err != nil {
		t.Fatalf("card = %v, err = %v", c, err)
	}
	if *lookups != 1 || countCalls(h, sqlGiftFail) != 1 {
		t.Fatalf("lookups = %d, counts = %d, want 1 and 1", *lookups, countCalls(h, sqlGiftFail))
	}
	for _, c := range h.calls {
		if c.sql == sqlLiveCard && c.args[0] != giftHash("0123456789ABCDEF") {
			t.Errorf("lookup args = %v", c.args)
		}
		if c.sql == sqlGiftFail && c.args[0] != "cart:"+liveID {
			t.Errorf("fail scope = %v", c.args[0])
		}
	}
}

func TestCheckCardWithoutCookieCountsOnlyTheSite(t *testing.T) {
	h, _ := guardHost(t, 0)
	if c, err := checkCard(testGiftCode, "", "GBP"); c != nil || err != nil {
		t.Fatalf("card = %v, err = %v", c, err)
	}
	if countCalls(h, sqlGiftFails) != 0 {
		t.Error("a request without a cart has no counter to read")
	}
	for _, c := range h.calls {
		if c.sql == sqlGiftFail && c.args[0] != "" {
			t.Errorf("fail scope = %v, want none", c.args[0])
		}
	}
	if countCalls(h, sqlGiftFail) != 1 {
		t.Errorf("counts = %d, want 1", countCalls(h, sqlGiftFail))
	}
}

func TestCheckCardBadShapeIsAFailureWithoutALookup(t *testing.T) {
	h, lookups := guardHost(t, 0)
	for _, raw := range []string{"", "short", strings.Repeat("A", 80), "0123-4567-89AB-CDEI"} {
		if c, err := checkCard(raw, liveID, "GBP"); c != nil || err != nil {
			t.Fatalf("%q: card = %v, err = %v", raw, c, err)
		}
	}
	if *lookups != 0 || countCalls(h, sqlGiftFail) != 4 {
		t.Errorf("lookups = %d, counts = %d, want 0 and 4", *lookups, countCalls(h, sqlGiftFail))
	}
}

func TestCheckCardLiveCardIsNotCounted(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlGiftFails:
			return "0", nil
		case sqlLiveCard:
			return `{"id":7,"balance":3750,"last4":"CDEF","expires_at":null}`, nil
		}
		return "null", nil
	}
	c, err := checkCard(testGiftCode, liveID, "GBP")
	if err != nil || c == nil || c.ID != 7 || c.Balance != 3750 || c.Last4 != "CDEF" {
		t.Fatalf("card = %+v, err = %v", c, err)
	}
	if countCalls(h, sqlGiftFail) != 0 {
		t.Error("a success was counted as a failure")
	}
}

func TestGiftFailAlarmLogDoesNotQuoteTheCode(t *testing.T) {
	h := newFakeHost(t)
	answerWith(h, "201")
	if err := giftFail(""); err != nil {
		t.Fatal(err)
	}
	if len(h.logs) != 1 || strings.Contains(h.logs[0], "0123") {
		t.Errorf("logs = %q", h.logs)
	}
	h.logs = nil
	answerWith(h, "202")
	if err := giftFail(""); err != nil || len(h.logs) != 0 {
		t.Errorf("the log line is written once, got %q (%v)", h.logs, err)
	}
}

func TestMaintainPrunesGiftFails(t *testing.T) {
	h := expiryHost(t, []string{`{"count":0,"sessions":[]}`}, nil)
	maintain(maintainBudget)
	var got *call
	for i := range h.calls {
		if h.calls[i].sql == sqlPruneGiftFails {
			got = &h.calls[i]
		}
	}
	if got == nil || got.args[0] != "2027-01-01T10:00:00Z" {
		t.Fatalf("prune call = %+v", got)
	}
}

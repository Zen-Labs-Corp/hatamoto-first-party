package main

import (
	"strings"
	"testing"
	"time"
)

// balanceCalls is the index of the first call whose statement has the text,
// else -1.
func balanceCalls(h *fakeHost, text string) int {
	for i, c := range h.dbCalls() {
		if strings.Contains(c.sql, text) {
			return i
		}
	}
	return -1
}

// The mail cron queues the balance reminders before it drains, with the
// hotel-local date as the only argument, and skips the step when out of time.
func TestMailCronQueuesBalanceRemindersBeforeDrain(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `null`, nil }
	mailCron(8 * time.Second)
	rem, drain := balanceCalls(h, "'balance_reminder'"), balanceCalls(h, "FROM stay_mail_queue WHERE next_at")
	if rem < 0 || drain < 0 || rem > drain {
		t.Fatalf("reminders at %d, drain at %d", rem, drain)
	}
	if args := h.dbCalls()[rem].args; len(args) != 1 || args[0] != "2027-01-01" {
		t.Errorf("args = %v", args)
	}
	assertGuardWords(t, h.dbCalls()[rem].sql)

	h2 := newFakeHost(t)
	h2.answer = func(call) (string, error) { return `null`, nil }
	mailCron(0)
	if balanceCalls(h2, "'balance_reminder'") >= 0 {
		t.Error("the balance step ran with no time left")
	}
}

// Maintenance sends the owner alert with the hotel-local date and skips it
// when out of time.
func TestMaintainAlertsUnpaidBalances(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `null`, nil }
	maintain(time.Second)
	i := balanceCalls(h, "'owner_balance_unpaid'")
	if i < 0 {
		t.Fatal("no unpaid-balance alert")
	}
	if args := h.dbCalls()[i].args; len(args) != 1 || args[0] != "2027-01-01" {
		t.Errorf("args = %v", args)
	}
	assertGuardWords(t, h.dbCalls()[i].sql)

	h2 := newFakeHost(t)
	maintain(0)
	if balanceCalls(h2, "'owner_balance_unpaid'") >= 0 {
		t.Error("the alert ran with no time left")
	}
}

package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const upkeepSettings = `{"notify_mode":"daily","notify_email":"owner@example.org","retention_years":7}`

const dueGift = `{"id":5,"first_name":"Ann","last_name":"Lee","email":"ann@example.org","label":"General","currency":"GBP","amount_minor":2500,"paid_at":"2027-01-14T10:30:00Z"}`

// upkeepHost answers the due receipts with receipts and the day's gifts with day.
func upkeepHost(t *testing.T, receipts, day string) *fakeHost {
	h := newFakeHost(t)
	h.settings = upkeepSettings
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "receipt_tries < 5"):
			return receipts, nil
		case strings.Contains(c.sql, "paid_at >= $1"):
			return day, nil
		}
		return "null", nil
	}
	return h
}

func sqlHas(h *fakeHost, part string) int {
	n := 0
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, part) {
			n++
		}
	}
	return n
}

func TestUpkeepStepOrder(t *testing.T) {
	h := upkeepHost(t, `[]`, `[]`)
	upkeep(upkeepBudget)
	var order []string
	for _, c := range h.dbCalls() {
		assertGuardWords(t, c.sql)
		for _, k := range []string{"receipt_tries < 5", "SET status = 'expired'", "paid_at >= $1", "SET first_name", "UPDATE donors", "giftaid_declarations", "DELETE FROM stripe_events"} {
			if strings.Contains(c.sql, k) {
				order = append(order, k)
			}
		}
	}
	want := "receipt_tries < 5|SET status = 'expired'|paid_at >= $1|SET first_name|UPDATE donors|giftaid_declarations|giftaid_declarations|giftaid_declarations|giftaid_declarations|giftaid_declarations|giftaid_declarations|giftaid_declarations|DELETE FROM stripe_events"
	if strings.Join(order, "|") != want {
		t.Errorf("order = %v", order)
	}
}

func TestUpkeepReceiptRetry(t *testing.T) {
	h := upkeepHost(t, `[`+dueGift+`]`, `[]`)
	upkeep(upkeepBudget)
	if len(h.mails) != 1 || sqlHas(h, "receipt_sent_at = now()") != 1 {
		t.Fatalf("%d mails, %d marks", len(h.mails), sqlHas(h, "receipt_sent_at = now()"))
	}
	if h.mails[0]["subject"] != "Receipt for your gift of £25" {
		t.Errorf("subject = %v", h.mails[0]["subject"])
	}
}

func TestUpkeepReceiptKeepsFrequency(t *testing.T) {
	rec := strings.Replace(dueGift, `"amount_minor":2500`, `"frequency":"monthly","amount_minor":1000`, 1)
	h := upkeepHost(t, `[`+rec+`]`, `[]`)
	upkeep(upkeepBudget)
	if len(h.mails) != 1 || h.mails[0]["subject"] != "Receipt for your monthly gift of £10" {
		t.Fatalf("mails %v", h.mails)
	}
	if sqlHas(h, "'frequency', x.frequency") != 1 {
		t.Error("the receipts query does not select the frequency")
	}
}

func TestUpkeepReceiptMailFailureBumpsTries(t *testing.T) {
	h := upkeepHost(t, `[`+dueGift+`]`, `[]`)
	h.mailErr = &sdk.HostError{Code: sdk.ErrUnavailable}
	upkeep(upkeepBudget)
	if sqlHas(h, "receipt_sent_at = now()") != 0 || sqlHas(h, "SET receipt_tries = receipt_tries + 1 WHERE") != 1 {
		t.Errorf("sent marks %d, try bumps %d", sqlHas(h, "receipt_sent_at = now()"), sqlHas(h, "SET receipt_tries = receipt_tries + 1 WHERE"))
	}
	for _, l := range h.logs {
		if strings.Contains(l, "@") {
			t.Errorf("log holds an address: %s", l)
		}
	}
}

func TestUpkeepDigestSentOnce(t *testing.T) {
	h := upkeepHost(t, `[]`, `[`+dueGift+`]`)
	upkeep(upkeepBudget)
	if len(h.mails) != 1 || h.mails[0]["subject"] != "Gifts on 14 January 2027: 1, total £25" {
		t.Fatalf("mails = %v", h.mails)
	}
	if _, ok := h.kv["digest:2027-01-14"]; !ok || h.kvTTL["digest:2027-01-14"] != 259200 {
		t.Fatalf("kv = %v ttl %v", h.kv, h.kvTTL)
	}
	upkeep(upkeepBudget)
	if len(h.mails) != 1 {
		t.Errorf("second run sent %d mails", len(h.mails))
	}
}

func TestUpkeepDigestNoGiftsSetsKey(t *testing.T) {
	h := upkeepHost(t, `[]`, `[]`)
	upkeep(upkeepBudget)
	if len(h.mails) != 0 {
		t.Errorf("sent %d mails", len(h.mails))
	}
	if _, ok := h.kv["digest:2027-01-14"]; !ok {
		t.Error("the key must be set")
	}
}

func TestUpkeepNoDigestForEachOrOff(t *testing.T) {
	for _, mode := range []string{"each", "off"} {
		h := upkeepHost(t, `[]`, `[`+dueGift+`]`)
		h.settings = `{"notify_mode":"` + mode + `","notify_email":"owner@example.org"}`
		upkeep(upkeepBudget)
		if len(h.mails) != 0 || len(h.kv) != 0 || sqlHas(h, "paid_at >= $1") != 0 {
			t.Errorf("%s: %d mails, kv %v", mode, len(h.mails), h.kv)
		}
	}
}

func TestUpkeepAnonymiseCutoff(t *testing.T) {
	h := upkeepHost(t, `[]`, `[]`)
	upkeep(upkeepBudget)
	var got []string
	for _, c := range h.dbCalls() {
		switch c.sql {
		case anonymiseGiftsSQL, anonymiseSubsSQL, anonymiseDonorsSQL:
			got = append(got, c.sql)
			if len(c.args) != 1 || c.args[0] != "2020-01-15T12:00:00Z" {
				t.Errorf("args = %v", c.args)
			}
		}
	}
	want := []string{anonymiseGiftsSQL, anonymiseSubsSQL, anonymiseDonorsSQL}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("anonymise statements %d, want gifts, subscriptions, donors in order", len(got))
	}
	for _, q := range want {
		assertGuardWords(t, q)
	}
}

func TestUpkeepAnonymiseKeepsLiveSubscriptions(t *testing.T) {
	if !strings.Contains(anonymiseGiftsSQL, "s.gift_id = gifts.id") || !strings.Contains(anonymiseGiftsSQL, "status <> 'cancelled'") {
		t.Error("the origin gift of a live subscription is anonymised")
	}
	if !strings.Contains(anonymiseDonorsSQL, "NOT EXISTS (SELECT 1 FROM subscriptions") || !strings.Contains(anonymiseDonorsSQL, "status <> 'cancelled'") {
		t.Error("donors SQL lacks the live subscription guard")
	}
	if !strings.Contains(anonymiseDonorsSQL, "stripe_customer_id = NULL") || !strings.Contains(anonymiseSubsSQL, "stripe_customer_id = NULL") {
		t.Error("customer ids are not cleared")
	}
	if strings.Contains(anonymiseSubsSQL, "stripe_subscription_id") || !strings.Contains(anonymiseSubsSQL, "status = 'cancelled'") {
		t.Error("subscriptions SQL must keep the sub_ id and touch only cancelled rows")
	}
}

func TestUpkeepDBErrorKeepsLaterSteps(t *testing.T) {
	h := upkeepHost(t, `[]`, `[]`)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "SET status = 'expired'") || strings.Contains(c.sql, "receipt_tries < 5") {
			return "", &sdk.HostError{Code: sdk.ErrTimeout, Message: "secret text"}
		}
		return inner(c)
	}
	upkeep(upkeepBudget)
	if sqlHas(h, "paid_at >= $1") != 1 || sqlHas(h, "DELETE FROM stripe_events") != 1 {
		t.Error("later steps did not run")
	}
	if len(h.logs) != 2 || strings.Contains(strings.Join(h.logs, ""), "secret") {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestUpkeepCronReturnsNil(t *testing.T) {
	h := upkeepHost(t, `[]`, `[]`)
	h.answer = func(call) (string, error) { return "", errors.New("down") }
	upkeep(upkeepBudget)
	if len(h.logs) == 0 {
		t.Error("failures must be logged")
	}
}

package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const purchaseSettings = `{"provider":"mailchimp","api_key":"SECRETKEY-us1","list_id":"abc","send_purchases":true}`

func purchase(payload string) sdk.EventDelivery {
	return sdk.EventDelivery{Name: evPurchase, Payload: []byte(payload)}
}

const consentOrder = `{"order_ref":"HL-1042","email":"ada@example.com","newsletter_consent":true,"total":1000}`

func noDelivery(t *testing.T) {
	t.Helper()
	deliverFn = func(cfg, job) result { t.Fatal("delivered"); return result{} }
}

func TestPurchaseSwitchOffDoesNothing(t *testing.T) {
	h := &fakeHost{settings: strings.Replace(purchaseSettings, `"send_purchases":true`, `"send_purchases":false`, 1)}
	h.install(t)
	noDelivery(t)
	if err := onPurchase(purchase(consentOrder)); err != nil {
		t.Fatal(err)
	}
	if h.dbWrites() != 0 {
		t.Fatalf("writes %d", h.dbWrites())
	}
}

func TestPurchaseWithoutConsentWritesNothing(t *testing.T) {
	h := &fakeHost{settings: purchaseSettings}
	h.install(t)
	noDelivery(t)
	for _, body := range []string{
		`{"order_ref":"HL-1","email":"ada@example.com","newsletter_consent":false}`,
		`{"order_ref":"HL-1","email":"ada@example.com"}`,
	} {
		if err := onPurchase(purchase(body)); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.calls) != 0 {
		t.Fatalf("calls %+v", h.calls)
	}
}

func TestPurchaseWithConsentIsQueuedAndSent(t *testing.T) {
	h := &fakeHost{settings: purchaseSettings}
	h.install(t)
	var got job
	deliverFn = func(_ cfg, j job) result { got = j; return result{kind: kindSent, status: 200} }
	if err := onPurchase(purchase(consentOrder)); err != nil {
		t.Fatal(err)
	}
	if got.Email != "ada@example.com" || got.SubmissionID != "order:HL-1042" || got.FirstName != "" || got.LastName != "" {
		t.Fatalf("job %+v", got)
	}
	var insert *hostCallRec
	for i, c := range h.calls {
		if strings.HasPrefix(c.sql, "INSERT INTO queue") {
			insert = &h.calls[i]
		}
	}
	if insert == nil || insert.args[0] != "order:HL-1042" || insert.args[1] != "order:HL-1042" {
		t.Fatalf("queue insert %+v", insert)
	}
	rows := h.logRows()
	if len(rows) != 1 || rows[0][0] != "sent" {
		t.Fatalf("rows %v", rows)
	}
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "INSERT INTO log") && c.args[1] != "order:HL-1042" {
			t.Fatalf("log form %v", c.args[1])
		}
	}
}

func TestPurchaseAlreadyHandledIsNotSentAgain(t *testing.T) {
	for name, h := range map[string]*fakeHost{
		"settled": {settings: purchaseSettings, settled: true},
		"queued":  {settings: purchaseSettings, dup: true},
	} {
		h.install(t)
		noDelivery(t)
		if err := onPurchase(purchase(consentOrder)); err != nil {
			t.Fatal(name, err)
		}
		if name == "settled" && h.dbWrites() != 0 {
			t.Fatalf("settled: writes %d", h.dbWrites())
		}
	}
}

func TestPurchaseSkips(t *testing.T) {
	for name, tc := range map[string]struct{ settings, body, reason string }{
		"no email":       {purchaseSettings, `{"order_ref":"HL-1","newsletter_consent":true}`, "no email"},
		"bad email":      {purchaseSettings, `{"order_ref":"HL-1","email":"nope","newsletter_consent":true}`, "no email"},
		"not configured": {`{"send_purchases":true}`, consentOrder, "not configured"},
	} {
		h := &fakeHost{settings: tc.settings}
		h.install(t)
		noDelivery(t)
		if err := onPurchase(purchase(tc.body)); err != nil {
			t.Fatal(name, err)
		}
		rows := h.logRows()
		if len(rows) != 1 || rows[0] != [2]string{"skipped", tc.reason} || h.dbWrites() != 1 {
			t.Fatalf("%s: rows %v writes %d", name, rows, h.dbWrites())
		}
	}
}

func TestPurchaseBadPayloadsAreIgnored(t *testing.T) {
	h := &fakeHost{settings: purchaseSettings}
	h.install(t)
	noDelivery(t)
	long := strings.Repeat("x", 65)
	for _, body := range []string{``, `[]`, `{`, `{"newsletter_consent":true}`, `{"order_ref":"","newsletter_consent":true}`,
		`{"order_ref":"` + long + `","newsletter_consent":true}`, `{"order_ref":"a\nb","newsletter_consent":true}`} {
		if err := onPurchase(purchase(body)); err != nil {
			t.Fatalf("%q: %v", body, err)
		}
	}
	if h.dbWrites() != 0 {
		t.Fatalf("writes %d", h.dbWrites())
	}
}

func TestPurchaseDatabaseErrorsAreReturned(t *testing.T) {
	boom := errors.New("db down")
	for name, h := range map[string]*fakeHost{
		"settled check": {settings: purchaseSettings, queryErr: boom},
		"enqueue":       {settings: purchaseSettings, execErr: boom},
	} {
		h.install(t)
		noDelivery(t)
		if err := onPurchase(purchase(consentOrder)); err == nil {
			t.Fatalf("%s: error swallowed", name)
		}
	}
}

func TestPurchaseProviderFailureIsRescheduled(t *testing.T) {
	h := &fakeHost{settings: purchaseSettings}
	h.install(t)
	deliverFn = func(cfg, job) result { return result{kind: kindRetry, status: 500} }
	if err := onPurchase(purchase(consentOrder)); err != nil {
		t.Fatal(err)
	}
	rows := h.logRows()
	if len(rows) != 1 || rows[0][0] != "retrying" {
		t.Fatalf("rows %v", rows)
	}
	found := false
	for _, c := range h.calls {
		found = found || strings.HasPrefix(c.sql, "UPDATE queue")
	}
	if !found {
		t.Fatal("job not rescheduled")
	}
}

func TestPurchaseLeaksNoPersonalData(t *testing.T) {
	h := &fakeHost{settings: purchaseSettings}
	h.install(t)
	for _, r := range []result{
		{kind: kindSent, status: 200}, {kind: kindRetry, status: 503}, {kind: kindFail, status: 400, reason: "rejected"},
	} {
		deliverFn = func(cfg, job) result { return r }
		h.calls = nil
		if err := onPurchase(purchase(consentOrder)); err != nil {
			t.Fatal(err)
		}
		for _, c := range h.calls {
			if strings.HasPrefix(c.sql, "INSERT INTO queue") {
				continue // the queue holds the email until delivery, by design
			}
			dump := c.msg + c.sql + toJSON(c.args)
			for _, s := range []string{"ada@example.com", "SECRETKEY"} {
				if strings.Contains(dump, s) {
					t.Fatalf("%q leaked into %+v", s, c)
				}
			}
		}
	}
}

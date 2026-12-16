package main

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// seedMailCard stores an active paid card with its sealed pair, due at sendAt
// (a SQL expression), and returns its id.
func seedMailCard(t *testing.T, e *pgEnvT, sendAt string, recipientEmail string) int64 {
	t.Helper()
	id := seedGiftCard(t, e, "money", 5000)
	sealed, err := sealGiftPair(id, strings.Repeat("ab", 16), "ABCD2345")
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE tb_gift_cards SET buyer_name = 'Ana Reis', buyer_email = 'ana@example.com', recipient_name = 'Rui Costa', recipient_email = NULLIF($2, ''),
		secret_sealed = $3, send_at = `+sendAt+`, paid_at = now(), receipt_sent_at = now() WHERE id = $1`, id, recipientEmail, sealed)
	return id
}

func giftRun(t *testing.T) {
	t.Helper()
	if err := drainGiftMail(now().Add(time.Minute), giftMailPerRun); err != nil {
		t.Fatal(err)
	}
}

func mailsTo(e *pgEnvT, addr string) int {
	n := 0
	for _, m := range e.mails {
		if len(m.To) == 1 && m.To[0] == addr {
			n++
		}
	}
	return n
}

func TestDeliveryOncePG(t *testing.T) {
	e := openPG(t)
	seedMailCard(t, e, "now() - interval '1 minute'", "rui@example.com")
	giftRun(t)
	giftRun(t)
	if mailsTo(e, "rui@example.com") != 1 || len(e.mails) != 1 {
		t.Fatalf("mails %+v", e.mails)
	}
	m := e.mails[0]
	if !strings.Contains(m.Text, "Gift card code: GC-ABCD-2345") || !strings.Contains(m.Text, "https://restaurant.example/gift-card?t="+strings.Repeat("ab", 16)) {
		t.Errorf("mail text: %s", m.Text)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE sent_at IS NOT NULL AND mail_attempts = 0`); n != 1 {
		t.Error("the card is not marked sent")
	}
}

func TestDeliveryRetryAfterFailurePG(t *testing.T) {
	e := openPG(t)
	seedMailCard(t, e, "now() - interval '1 minute'", "rui@example.com")
	e.mailErr = func(n int) error {
		if n == 1 {
			return errors.New("smtp down")
		}
		return nil
	}
	giftRun(t)
	if len(e.mails) != 0 || count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE sent_at IS NULL AND mail_attempts = 1`) != 1 {
		t.Fatalf("after the failure: %d mails", len(e.mails))
	}
	giftRun(t)
	giftRun(t)
	if len(e.mails) != 1 || mailsTo(e, "rui@example.com") != 1 {
		t.Errorf("after the retry: %+v", e.mails)
	}
}

func TestDeliveryGivesUpAfterFiveAttemptsPG(t *testing.T) {
	e := openPG(t)
	seedMailCard(t, e, "now() - interval '1 minute'", "rui@example.com")
	e.mailErr = func(int) error { return errors.New("smtp down") }
	for range 8 {
		giftRun(t)
	}
	if e.mailTries != giftMailTries {
		t.Errorf("%d attempts, want %d", e.mailTries, giftMailTries)
	}
}

func TestRateLimitedDoesNotCountPG(t *testing.T) {
	e := openPG(t)
	seedMailCard(t, e, "now() - interval '1 minute'", "rui@example.com")
	e.mailErr = func(int) error { return &sdk.HostError{Code: sdk.ErrRateLimited, Message: "slow down"} }
	giftRun(t)
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE sent_at IS NULL AND mail_attempts = 0`); n != 1 || e.mailTries != 1 {
		t.Errorf("rate limit: %d cards free, %d tries", n, e.mailTries)
	}
}

func TestNotBeforeSendAtPG(t *testing.T) {
	e := openPG(t)
	seedMailCard(t, e, "now() + interval '2 days'", "rui@example.com")
	giftRun(t)
	if len(e.mails) != 0 {
		t.Fatalf("mailed before the send date: %+v", e.mails)
	}
	seed(t, e, `UPDATE tb_gift_cards SET send_at = now() - interval '1 second'`)
	giftRun(t)
	if mailsTo(e, "rui@example.com") != 1 {
		t.Errorf("not mailed once due: %+v", e.mails)
	}
}

func TestPendingAndVoidNotMailedPG(t *testing.T) {
	e := openPG(t)
	id := seedMailCard(t, e, "now() - interval '1 minute'", "rui@example.com")
	for _, state := range []string{"pending", "void"} {
		seed(t, e, `UPDATE tb_gift_cards SET state = $2 WHERE id = $1`, id, state)
		giftRun(t)
	}
	if len(e.mails) != 0 {
		t.Errorf("mailed a %d cards that are not active: %+v", id, e.mails)
	}
}

func TestReceiptOncePG(t *testing.T) {
	e := openPG(t)
	id := seedMailCard(t, e, "now() + interval '2 days'", "rui@example.com")
	seed(t, e, `UPDATE tb_gift_cards SET receipt_sent_at = NULL WHERE id = $1`, id)
	giftRun(t)
	giftRun(t)
	if mailsTo(e, "ana@example.com") != 1 || len(e.mails) != 1 {
		t.Fatalf("mails %+v", e.mails)
	}
	if !strings.Contains(e.mails[0].Text, "payment of €50") || !strings.Contains(e.mails[0].Text, "gift-card?t="+strings.Repeat("ab", 16)) {
		t.Errorf("receipt: %s", e.mails[0].Text)
	}
	// A failed receipt is tried again; one from long ago is not.
	seed(t, e, `UPDATE tb_gift_cards SET receipt_sent_at = NULL WHERE id = $1`, id)
	e.mailErr = func(n int) error {
		if n == e.mailTries {
			return errors.New("smtp down")
		}
		return nil
	}
	giftRun(t)
	e.mailErr = nil
	giftRun(t)
	if mailsTo(e, "ana@example.com") != 2 {
		t.Errorf("receipt after a failure: %d", mailsTo(e, "ana@example.com"))
	}
	seed(t, e, `UPDATE tb_gift_cards SET receipt_sent_at = NULL, paid_at = now() - interval '3 days' WHERE id = `+strconv.FormatInt(id, 10))
	giftRun(t)
	if mailsTo(e, "ana@example.com") != 2 {
		t.Error("an old receipt was sent")
	}
}

func TestNoRecipientMailGoesToBuyerPG(t *testing.T) {
	e := openPG(t)
	seedMailCard(t, e, "now() - interval '1 minute'", "")
	giftRun(t)
	if mailsTo(e, "ana@example.com") != 1 || !strings.Contains(e.mails[0].Subject, "Your gift card") {
		t.Errorf("mails %+v", e.mails)
	}
}

func TestRunMailDrainsGiftsPG(t *testing.T) {
	e := openPG(t)
	seedMailCard(t, e, "now() - interval '1 minute'", "rui@example.com")
	if err := runMail(); err != nil {
		t.Fatal(err)
	}
	if mailsTo(e, "rui@example.com") != 1 {
		t.Errorf("the mail cron did not send the card: %+v", e.mails)
	}
}

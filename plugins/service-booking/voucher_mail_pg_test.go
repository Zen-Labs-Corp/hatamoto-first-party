package main

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

var voucherLink = regexp.MustCompile(`/voucher\?t=([0-9a-f.]+)`)

const voucherMailSettings = `{"timezone":"Europe/London","address":"1 High Street, Springfield","phone":"+1 555 0100"}`

// mailedVoucher buys and pays a voucher of 50 EUR from Bea to Cy, to be sent
// on 2027-01-05 (the plugin clock is 2027-01-01 12:00), with mail recorded.
func mailedVoucher(t *testing.T, kv ...string) (*pgEnvT, *sentMail, int64) {
	t.Helper()
	e, _ := giftPages(t)
	e.settings = withKeys(voucherMailSettings)
	rec := withMail(t)
	postBuy(t, buyForm(t, kv...))
	id := count(t, e, `SELECT id FROM sbk_vouchers`)
	if _, word := deliver(t, voucherPaid("evt_v1", id, 5000, "eur", "pi_v1")); word != "voucher_active" {
		t.Fatalf("paid event = %q", word)
	}
	return e, rec, id
}

func voucherCode(t *testing.T, id int64) string {
	t.Helper()
	var got struct{ Code string }
	if err := dbJSON(`SELECT jsonb_build_object('code', code) FROM sbk_vouchers WHERE id = $1::bigint`, &got, id); err != nil {
		t.Fatal(err)
	}
	return got.Code
}

// TestPGVoucherMailsOnTheDay: the receipt goes on the first run, the gift only
// once its send time is reached, once, and both links open the voucher.
func TestPGVoucherMailsOnTheDay(t *testing.T) {
	e, rec, id := mailedVoucher(t)
	code := voucherCode(t, id)

	mailCron(time.Minute)
	mailCron(time.Minute)
	receipts := rec.to("bea@example.test", "Your gift voucher for Cy")
	if len(receipts) != 1 || len(rec.all()) != 1 {
		t.Fatalf("first runs: %d receipts, %d mails; the gift must wait for its day", len(receipts), len(rec.all()))
	}
	r := receipts[0]
	for _, want := range []string{"Amount: 50 EUR", "For: Cy", "Valid until: 1 Jan 2032", "We email it to the recipient on 5 Jan 2027.", "Phone: +1 555 0100"} {
		if !strings.Contains(r.Text, want) {
			t.Errorf("the receipt lacks %q:\n%s", want, r.Text)
		}
	}
	if strings.Contains(r.Text, code) {
		t.Error("the receipt carries the code meant for the recipient")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'voucher_gift' AND sent_at IS NULL AND send_after = '2027-01-05T08:00:00Z'`); n != 1 {
		t.Error("the gift is not waiting for 08:00 on the send date")
	}

	// Its time arrives (the claim reads the database clock).
	seed(t, e, `UPDATE sbk_mail_queue SET send_after = now() - interval '1 minute' WHERE kind = 'voucher_gift'`)
	mailCron(time.Minute)
	mailCron(time.Minute)
	gifts := rec.to("cy@example.test", "A gift voucher from Bea")
	if len(gifts) != 1 || len(rec.all()) != 2 {
		t.Fatalf("after the day: %d gifts, %d mails", len(gifts), len(rec.all()))
	}
	g := gifts[0]
	for _, want := range []string{"Code: " + code, "Amount: 50 EUR", "Enjoy", "Valid until: 1 Jan 2032", testOrigin + pathSlots, "Bea has given you a gift voucher."} {
		if !strings.Contains(g.Text, want) {
			t.Errorf("the gift lacks %q:\n%s", want, g.Text)
		}
	}
	for _, m := range []outMail{r, g} {
		link := voucherLink.FindStringSubmatch(m.Text)
		if link == nil || !strings.Contains(m.Text, testOrigin+"/voucher?t=") {
			t.Fatalf("no voucher link in:\n%s", m.Text)
		}
		b := renderPath(t, pathVoucher, map[string]string{"t": link[1]})
		if b.Type != "sbk_voucher_view" || b.Content["state"] != "ok" || b.Content["code"] != code {
			t.Errorf("the link of %q does not open the voucher: %s", m.Subject, contentJSON(b))
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE sent_at IS NULL`); n != 0 {
		t.Errorf("%d rows left unsent", n)
	}
}

func TestPGVoucherMailEscapesBuyerText(t *testing.T) {
	e, rec, _ := mailedVoucher(t, "message", `<script>alert(1)</script>`, "buyer_name", `Bea <b>`, "to_name", `Cy "x"`)
	seed(t, e, `UPDATE sbk_mail_queue SET send_after = now() - interval '1 minute'`)
	mailCron(time.Minute)
	mailCron(time.Minute)
	if len(rec.all()) != 2 {
		t.Fatalf("%d mails", len(rec.all()))
	}
	for _, m := range rec.all() {
		if strings.Contains(m.HTML, "<script>") || strings.Contains(m.HTML, "<b>") {
			t.Errorf("buyer text is not escaped in %q:\n%s", m.Subject, m.HTML)
		}
	}
	if g := rec.to("cy@example.test", "A gift voucher from"); len(g) != 1 || !strings.Contains(g[0].HTML, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("the message is not shown escaped: %+v", g)
	}
}

func TestPGVoucherMailsRefuseAVoidOrExpiredVoucher(t *testing.T) {
	e, rec, _ := mailedVoucher(t)
	seed(t, e, `UPDATE sbk_vouchers SET status = 'void'`)
	seed(t, e, `UPDATE sbk_mail_queue SET send_after = now() - interval '1 minute'`)
	mailCron(time.Minute)
	mailCron(time.Minute)
	if len(rec.all()) != 0 {
		t.Errorf("a void voucher was mailed: %+v", rec.all())
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE sent_at IS NOT NULL`); n != 2 {
		t.Errorf("%d rows marked done, want both", n)
	}

	// An expired voucher is not given as a gift (the receipt still goes).
	e2, rec2, _ := mailedVoucher(t)
	seed(t, e2, `UPDATE sbk_vouchers SET expires_on = '2026-12-31'`)
	seed(t, e2, `UPDATE sbk_mail_queue SET send_after = now() - interval '1 minute'`)
	mailCron(time.Minute)
	mailCron(time.Minute)
	if len(rec2.all()) != 1 || len(rec2.to("cy@example.test", "")) != 0 {
		t.Errorf("mails of an expired voucher: %+v", rec2.all())
	}
}

func TestVoucherMailRowsAreNotBookingRefs(t *testing.T) {
	// A voucher ref is read as a voucher id: no booking lookup (the harness has no database here).
	for _, ref := range []string{"abc", "0", "-3", "12:rest"} {
		if _, ok, err := composeVoucher(mailVoucherGift, ref, "cy@example.test", mailEnv{}); ok || err != nil {
			t.Errorf("ref %q composed: ok=%v err=%v", ref, ok, err)
		}
	}
	if _, ok, _ := composeVoucher(mailVoucherGift, "1", "not an address", mailEnv{}); ok {
		t.Error("a bad recipient composed")
	}
	assertGuardWords(t, voucherMailSQL)
}

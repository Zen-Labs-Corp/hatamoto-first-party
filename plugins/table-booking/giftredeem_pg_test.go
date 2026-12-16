package main

import (
	"net/http"
	"net/url"
	"testing"

	"hatamoto.dev/sdk"
)

// giftCode is the code of the cards the tests seed.
const giftCode = "GC-7KQ2-M9XD"

// giftCardWithCode stores an active card (see seedGiftCard) whose code is
// giftCode and returns its id.
func giftCardWithCode(t *testing.T, e *pgEnvT, kind string, cents int64) int64 {
	t.Helper()
	id := seedGiftCard(t, e, kind, cents)
	hash, ok := giftHashOf(giftCode)
	if !ok {
		t.Fatal("no code hash")
	}
	seed(t, e, `UPDATE tb_gift_cards SET code_hash = $2 WHERE id = $1`, id, hash)
	return id
}

// heldSecret holds a table for two under a rule of this kind (15.00 or 20.00 per
// guest) and saves the guest's details; it returns the booking and its secret.
func heldSecret(t *testing.T, e *pgEnvT, kind string) (*bookingView, string) {
	t.Helper()
	svc := newGuestPG(t, e, 1)
	seedRule(t, e, kind, 1500)
	res, err := hold(dinnerReq("19:00", 2, svc))
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	b, ok := bookingByToken(res.Secret, "manage")
	if !ok {
		t.Fatal("no booking")
	}
	saveGuest(t, b, "secret-for-the-test")
	return b, res.Secret
}

// payAs posts the pay form of the booking with the given extra fields.
func payAs(secret string, kv ...string) sdk.HTTPResponse {
	v := url.Values{"t": {secret}}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return servePay(sdk.HTTPRequest{Method: "POST", Pattern: "/book/pay",
		Headers: map[string]string{"content-type": "application/x-www-form-urlencoded", "origin": "https://restaurant.example"},
		Body:    v.Encode()})
}

func redirectsTo(t *testing.T, res sdk.HTTPResponse, path, step string) {
	t.Helper()
	if res.Status != http.StatusSeeOther {
		t.Fatalf("status %d %q", res.Status, res.Body)
	}
	u, err := url.Parse(res.Headers["Location"])
	if err != nil || u.Path != path || u.Query().Get("step") != step {
		t.Fatalf("redirect to %q, want %s step=%q", res.Headers["Location"], path, step)
	}
}

func TestDepositPartlyByCardPG(t *testing.T) {
	e := openPG(t)
	f := withFakeStripe(t, e)
	b, secret := heldSecret(t, e, "deposit")
	id := giftCardWithCode(t, e, "money", 1000)
	redirectsTo(t, payAs(secret, "gift", "gc-7kq2 m9xd"), pathDetails, "pay")
	reqs := f.calls("POST /v1/checkout/sessions")
	if len(reqs) != 1 || reqs[0].Form.Get("line_items[0][price_data][unit_amount]") != "2000" {
		t.Fatalf("sessions = %+v, want one of 2000", reqs)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND gift_card_id = $2 AND gift_cents = 1000 AND pay_cents = 3000`, b.ID, id); n != 1 {
		t.Error("the booking does not carry the gift")
	}
	if sum, bal := ledgerSum(t, e, id); sum != -1000 || bal != 0 {
		// the seeded card has no issue line: the one redeem line is the sum
		t.Errorf("ledger sum %d, balance %d", sum, bal)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger WHERE card_id = $1 AND kind = 'redeem' AND booking_id = $2 AND by_role = 'guest'`, id, b.ID); n != 1 {
		t.Error("no redeem line for the booking")
	}
	// The signed payment event of the net amount confirms the booking.
	sess := sessionDone{Event: "evt_gift1", Session: "cs_test_fake1", Kind: "deposit", Mode: "payment", Booking: b.ID, Subtotal: 2000, Total: 2000, Intent: "pi_test_g1"}
	if code, body := post(t, sess.body()); code != http.StatusOK || body != `{"status":"confirmed"}` {
		t.Fatalf("webhook %d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'confirmed'`, b.ID); n != 1 {
		t.Error("the booking is not confirmed")
	}
}

func TestDepositFullyByCardPG(t *testing.T) {
	e := openPG(t)
	f := withFakeStripe(t, e)
	b, secret := heldSecret(t, e, "deposit")
	id := giftCardWithCode(t, e, "money", 5000)
	res := payAs(secret, "gift", giftCode)
	if res.Status != http.StatusSeeOther || res.Headers["Location"] == "" {
		t.Fatalf("%d %q", res.Status, res.Body)
	}
	if u, _ := url.Parse(res.Headers["Location"]); u.Path != pathConfirmed {
		t.Errorf("redirect %q", res.Headers["Location"])
	}
	if n := f.fetches(); n != 0 {
		t.Errorf("%d Stripe calls for a fully covered deposit", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'confirmed' AND gift_cents = 3000`, b.ID); n != 1 {
		t.Error("the booking is not confirmed")
	}
	if _, bal := ledgerSum(t, e, id); bal != 2000 {
		t.Errorf("balance %d, want 2000", bal)
	}
}

// expHeld holds the tasting experience for two (170.00).
func expHeld(t *testing.T, e *pgEnvT, code string) (*bookingView, string) {
	t.Helper()
	svc := newGuestPG(t, e, 1)
	seed(t, e, `INSERT INTO tb_experiences (code, name, service_id, area_id, weekdays, times)
		VALUES ($2, 'Tasting', $1, (SELECT id FROM tb_areas WHERE code = 'inside'), '{5}', '{19:30}')`, svc, code)
	e.entries = `[{"slug":"t","name":"Tasting","status":"published","attributes":{"code":"` + code + `","price_per_person":"85.00","guests_min":2,"guests_max":4,"duration_minutes":120}}]`
	res, err := hold(holdRequest{Date: "2027-01-15", Time: "19:30", Party: 2, Exp: code})
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	b, _ := bookingByToken(res.Secret, "manage")
	saveGuest(t, b, "secret-for-the-test")
	return b, res.Secret
}

// TestExperienceCardBooksFreePG: ISC-6.
func TestExperienceCardBooksFreePG(t *testing.T) {
	e := openPG(t)
	f := withFakeStripe(t, e)
	b, secret := expHeld(t, e, "tasting")
	id := giftCardWithCode(t, e, "experience", 17000)
	res := payAs(secret, "gift", giftCode)
	if u, _ := url.Parse(res.Headers["Location"]); res.Status != http.StatusSeeOther || u.Path != pathConfirmed {
		t.Fatalf("%d %q", res.Status, res.Headers["Location"])
	}
	if n := f.fetches(); n != 0 {
		t.Errorf("%d Stripe calls", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'confirmed' AND gift_cents = 17000 AND pay_cents = 17000`, b.ID); n != 1 {
		t.Error("the booking is not confirmed and covered")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE id = $1 AND uses_left = 0 AND closed_at IS NOT NULL`, id); n != 1 {
		t.Error("the card is not used up")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger WHERE card_id = $1 AND kind = 'use' AND uses_delta = -1 AND booking_id = $2`, id, b.ID); n != 1 {
		t.Error("no use line")
	}
}

func TestWrongExperienceRefusedPG(t *testing.T) {
	e := openPG(t)
	withFakeStripe(t, e)
	b, secret := expHeld(t, e, "dinner-x")
	id := giftCardWithCode(t, e, "experience", 17000) // the card is for "tasting"
	redirectsTo(t, payAs(secret, "gift", giftCode), pathDetails, "gift")
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE id = $1 AND uses_left = 1`, id); n != 1 {
		t.Error("the card was used")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND gift_card_id IS NULL`, b.ID); n != 1 {
		t.Error("the booking carries a gift")
	}
	// A deposit booking refuses an experience card too.
	e2 := openPG(t)
	withFakeStripe(t, e2)
	_, s2 := heldSecret(t, e2, "deposit")
	giftCardWithCode(t, e2, "experience", 17000)
	redirectsTo(t, payAs(s2, "gift", giftCode), pathDetails, "gift")
}

func TestGiftTwiceOneDebitPG(t *testing.T) {
	e := openPG(t)
	withFakeStripe(t, e)
	b, secret := heldSecret(t, e, "deposit")
	id := giftCardWithCode(t, e, "money", 1000)
	other := seedGiftCard(t, e, "money", 1000)
	hash2, _ := giftHashOf("GC-AAAA-BBBB")
	seed(t, e, `UPDATE tb_gift_cards SET code_hash = $2 WHERE id = $1`, other, hash2)
	payAs(secret, "gift", giftCode)
	// A second card (or the same code again) on the same booking is ignored.
	payAs(secret, "gift", giftCode)
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger WHERE booking_id = $1`, b.ID); n != 1 {
		t.Errorf("%d ledger lines for the booking, want 1", n)
	}
	got, err := applyGift(b.ID, hash2, 3000, payPlan{})
	if err != nil || got.Found || got.Applied {
		t.Errorf("second apply = %+v, %v", got, err)
	}
	if n := count(t, e, `SELECT balance_cents FROM tb_gift_cards WHERE id = $1`, id); n != 0 {
		t.Errorf("first card balance %d", n)
	}
	if n := count(t, e, `SELECT balance_cents FROM tb_gift_cards WHERE id = $1`, other); n != 1000 {
		t.Errorf("second card balance %d", n)
	}
}

func TestGuaranteeRefusesCardPG(t *testing.T) {
	e := openPG(t)
	f := withFakeStripe(t, e)
	b, secret := heldSecret(t, e, "guarantee")
	id := giftCardWithCode(t, e, "money", 5000)
	redirectsTo(t, payAs(secret, "gift", giftCode, "agree", "1"), pathDetails, "giftnotdeposit")
	if n := count(t, e, `SELECT balance_cents FROM tb_gift_cards WHERE id = $1`, id); n != 5000 {
		t.Errorf("balance %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND gift_card_id IS NULL`, b.ID); n != 1 {
		t.Error("the booking carries a gift")
	}
	if n := len(f.calls("POST /v1/checkout/sessions")); n != 0 {
		t.Errorf("%d sessions", n)
	}
}

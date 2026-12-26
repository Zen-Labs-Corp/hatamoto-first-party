package main

import (
	"strings"
	"testing"
	"time"
)

const tourPGEntries = `[{"slug":"t","name":"Guided tour","status":"published","attributes":{"code":"tour","price_per_person":"25.00","guests_min":1,"guests_max":6,"duration_minutes":120,"price_options":[{"label":"Adult","price":"25.00"},{"label":"Child","price":"10.00"}]}}]`

var adultChild = []optCount{{Label: "Adult", Qty: 2}, {Label: "Child", Qty: 1}}

// tourHeldPG holds the tour for a party of 3 and returns the booking and its secret.
func tourHeldPG(t *testing.T, e *pgEnvT) (*bookingView, string) {
	t.Helper()
	svc := newGuestPG(t, e, 1)
	seed(t, e, `INSERT INTO tb_experiences (code, name, service_id, area_id, weekdays, times)
		VALUES ('tour', 'Guided tour', $1, (SELECT id FROM tb_areas WHERE code = 'inside'), '{5}', '{19:30}')`, svc)
	e.entries = tourPGEntries
	res, err := hold(holdRequest{Date: "2027-01-15", Time: "19:30", Party: 3, Exp: "tour"})
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	b, ok := bookingByToken(res.Secret, "manage")
	if !ok {
		t.Fatal("no booking")
	}
	return b, res.Secret
}

func tourPlan(t *testing.T, b *bookingView, counts []optCount) (payPlan, []sessionLine) {
	t.Helper()
	s, err := readEngineSettings()
	if err != nil {
		t.Fatal(err)
	}
	x, ok := loadExperience("tour", s)
	if !ok {
		t.Fatal("no experience")
	}
	plan, lines, ok := expPlanQty(x, counts, b.Starts(), b.Party, s)
	if !ok {
		t.Fatal("no plan")
	}
	return plan, lines
}

func saveCounts(t *testing.T, b *bookingView, counts []optCount) {
	t.Helper()
	tok, diet, _ := sealDetails(b.ID, "secret-for-the-test", confirmGuest.Notes)
	if saved, err := saveDetailsQty(b.ID, confirmGuest, false, tok, diet, counts); err != nil || !saved {
		t.Fatalf("saveDetailsQty = %v, %v", saved, err)
	}
}

func hasCounts(t *testing.T, e *pgEnvT, id int64, json string) bool {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND party_options = $2::jsonb`, id, json) == 1
}

const adultChildJSON = `[{"label":"Adult","qty":2},{"label":"Child","qty":1}]`

func TestPartyOptionsPayPG(t *testing.T) {
	e := openPG(t)
	b, _ := tourHeldPG(t, e)
	saveCounts(t, b, adultChild)
	if !hasCounts(t, e, b.ID, adultChildJSON) {
		t.Fatal("the counts were not stored")
	}
	plan, _ := tourPlan(t, b, adultChild)
	out, err := startPay(b.ID, "prepaid", time.Now().Add(40*time.Minute), plan)
	if err != nil || !out.Found || out.Cents != 6000 {
		t.Fatalf("startPay = %+v, %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND pay_cents = 6000 AND per_guest_cents = 2000 AND price_option = ''`, b.ID); n != 1 {
		t.Error("the booking does not carry the mixed plan")
	}
	countsMatch(t, e)
}

func TestPartyOptionsLockedPG(t *testing.T) {
	e := openPG(t)
	b, _ := tourHeldPG(t, e)
	saveCounts(t, b, adultChild)
	other := []optCount{{Label: "Adult", Qty: 3}}
	// Nil counts never clear the stored ones.
	tok, diet, _ := sealDetails(b.ID, "secret-for-the-test", "")
	if _, err := saveDetails(b.ID, confirmGuest, false, tok, diet); err != nil || !hasCounts(t, e, b.ID, adultChildJSON) {
		t.Fatalf("saveDetails cleared the counts: %v", err)
	}
	// Without a session or a card the counts change.
	saveCounts(t, b, other)
	if !hasCounts(t, e, b.ID, `[{"label":"Adult","qty":3}]`) {
		t.Fatal("the counts did not change while free")
	}
	saveCounts(t, b, adultChild)
	// An open Checkout session keeps them.
	plan, _ := tourPlan(t, b, adultChild)
	if _, err := startPay(b.ID, "prepaid", time.Now().Add(40*time.Minute), plan); err != nil {
		t.Fatal(err)
	}
	if err := recordSession(b.ID, "prepaid", "cs_test_lock", "https://checkout.stripe.com/c/pay/cs_test_lock", time.Now().Add(30*time.Minute), 6000, "EUR"); err != nil {
		t.Fatal(err)
	}
	saveCounts(t, b, other)
	if !hasCounts(t, e, b.ID, adultChildJSON) {
		t.Error("the counts changed under an open session")
	}
	// So does an applied gift card.
	seed(t, e, `UPDATE tb_payments SET status = 'expired'`)
	card := seedGiftCard(t, e, "money", 5000)
	seed(t, e, `UPDATE tb_bookings SET gift_card_id = $2 WHERE id = $1`, b.ID, card)
	saveCounts(t, b, other)
	if !hasCounts(t, e, b.ID, adultChildJSON) {
		t.Error("the counts changed under a gift card")
	}
}

func TestPartyOptionsGiftCardPG(t *testing.T) {
	for _, tc := range []struct {
		party        int
		cents        int64
		covered, due int64
	}{{3, 7500, 6000, 0}, {2, 5000, 5000, 1000}} {
		e := openPG(t)
		b, _ := tourHeldPG(t, e)
		saveCounts(t, b, adultChild)
		id := giftCardWithCode(t, e, "experience", tc.cents)
		seed(t, e, `UPDATE tb_gift_cards SET experience_code = 'tour', party = $2 WHERE id = $1`, id, tc.party)
		hash, _ := giftHashOf(giftCode)
		plan, _ := tourPlan(t, b, adultChild)
		got, err := applyGift(b.ID, hash, plan.PayCents, plan)
		if err != nil || !got.Applied || got.GiftCents == nil || *got.GiftCents != tc.covered || *got.PayCents != 6000 {
			t.Fatalf("party %d: applyGift = %+v, %v", tc.party, got, err)
		}
		if left := *got.PayCents - *got.GiftCents; left != tc.due {
			t.Errorf("party %d: %d left to pay, want %d", tc.party, left, tc.due)
		}
	}
}

// TestPartyOptionsGiftCardDearestFirstPG: a card for 2 guests at 25.00 covers
// the two adults of 2 adults + 1 child, not an average of the three.
func TestPartyOptionsGiftCardDearestFirstPG(t *testing.T) {
	e := openPG(t)
	b, _ := tourHeldPG(t, e)
	saveCounts(t, b, adultChild)
	id := giftCardWithCode(t, e, "experience", 5000)
	seed(t, e, `UPDATE tb_gift_cards SET experience_code = 'tour', party = 2 WHERE id = $1`, id)
	hash, _ := giftHashOf(giftCode)
	plan, _ := tourPlan(t, b, adultChild)
	got, err := applyGift(b.ID, hash, plan.PayCents, plan)
	if err != nil || !got.Applied || *got.GiftCents != 5000 || *got.PayCents-*got.GiftCents != 1000 {
		t.Fatalf("applyGift = %+v, %v; want 5000 covered, 1000 to pay", got, err)
	}
}

// TestPartyOptionsOverwrittenAbortsPayPG: counts saved after the plan was priced
// stop the pay, so no session is opened for the old total.
func TestPartyOptionsOverwrittenAbortsPayPG(t *testing.T) {
	e := openPG(t)
	b, _ := tourHeldPG(t, e)
	saveCounts(t, b, adultChild)
	plan, _ := tourPlan(t, b, adultChild)
	saveCounts(t, b, []optCount{{Label: "Adult", Qty: 3}})
	out, err := startPay(b.ID, "prepaid", time.Now().Add(40*time.Minute), plan)
	if err != nil || out.Found {
		t.Fatalf("startPay = %+v, %v; want not found", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND pay_cents <> 6000`, b.ID); n != 1 {
		t.Error("the old plan was stored")
	}
}

func TestPartyOptionsMigrationPG(t *testing.T) {
	e := openPG(t)
	b, _ := tourHeldPG(t, e)
	if !hasCounts(t, e, b.ID, `[]`) {
		t.Error("a new booking must start with no counts")
	}
	err := tryExec(e, `UPDATE tb_bookings SET party_options = '{}'::jsonb WHERE id = $1`, b.ID)
	if err == nil || !strings.Contains(err.Error(), "tb_bookings_party_options_chk") {
		t.Errorf("object: err = %v, want tb_bookings_party_options_chk", err)
	}
}

func TestPartyOptionsCheckoutFlowPG(t *testing.T) {
	e := openPG(t)
	f := withFakeStripe(t, e)
	b, secret := tourHeldPG(t, e)
	saveCounts(t, b, adultChild)
	redirectsTo(t, payAs(secret, "option", "Child"), pathDetails, "pay")
	reqs := f.calls("POST /v1/checkout/sessions")
	if len(reqs) != 1 {
		t.Fatalf("sessions = %d", len(reqs))
	}
	form := reqs[0].Form
	if form.Get("line_items[0][quantity]") != "2" || form.Get("line_items[0][price_data][unit_amount]") != "2500" ||
		form.Get("line_items[1][quantity]") != "1" || form.Get("line_items[1][price_data][unit_amount]") != "1000" {
		t.Errorf("lines %v", form)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND amount_cents = 6000 AND status = 'pending'`, b.ID); n != 1 {
		t.Error("the recorded amount is not the sum of the lines")
	}
	countsMatch(t, e)
}

// TestPartyOptionsKeptAfterPayStartPG: counts saved while the session of a
// started payment is being made do not replace the ones it was priced from.
func TestPartyOptionsKeptAfterPayStartPG(t *testing.T) {
	e := openPG(t)
	b, _ := tourHeldPG(t, e)
	saveCounts(t, b, adultChild)
	plan, _ := tourPlan(t, b, adultChild)
	if out, err := startPay(b.ID, "prepaid", time.Now().Add(40*time.Minute), plan); err != nil || !out.Found || out.Open {
		t.Fatalf("startPay = %+v, %v", out, err)
	}
	saveCounts(t, b, []optCount{{Label: "Adult", Qty: 3}})
	if !hasCounts(t, e, b.ID, adultChildJSON) {
		t.Error("the counts changed after the payment started")
	}
}

// TestPartyOptionsGiftAfterChangeNotAppliedPG: a card is not taken for a plan
// priced from counts that were overwritten since.
func TestPartyOptionsGiftAfterChangeNotAppliedPG(t *testing.T) {
	e := openPG(t)
	b, _ := tourHeldPG(t, e)
	saveCounts(t, b, adultChild)
	plan, _ := tourPlan(t, b, adultChild)
	saveCounts(t, b, []optCount{{Label: "Adult", Qty: 3}})
	id := giftCardWithCode(t, e, "experience", 7500)
	seed(t, e, `UPDATE tb_gift_cards SET experience_code = 'tour', party = 3 WHERE id = $1`, id)
	hash, _ := giftHashOf(giftCode)
	got, err := applyGift(b.ID, hash, plan.PayCents, plan)
	if err != nil || got.Applied || got.Found {
		t.Fatalf("applyGift = %+v, %v; want not applied", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND gift_card_id IS NOT NULL`, b.ID); n != 0 {
		t.Error("a card was stored")
	}
}

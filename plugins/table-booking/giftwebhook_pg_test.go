package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// giftDone is a checkout.session.completed body of a gift purchase.
type giftDone struct {
	Event, Type, Session, Intent, Currency, Status string
	Gift, Total                                    int64
	Site                                           string
}

func (d giftDone) body(t *testing.T) string {
	if d.Type == "" {
		d.Type = "checkout.session.completed"
	}
	if d.Currency == "" {
		d.Currency = "eur"
	}
	if d.Status == "" {
		d.Status = "paid"
	}
	if d.Site == "" {
		d.Site = mustSite(t)
	}
	return fmt.Sprintf(`{"id":%q,"type":%q,"data":{"object":{"id":%q,"client_reference_id":"gift-%d","mode":"payment","payment_status":%q,
 "amount_subtotal":%d,"amount_total":%d,"currency":%q,"payment_intent":%q,"metadata":{"tb_kind":"gift","tb_gift":"%d","tb_site":%q}}}}`,
		d.Event, d.Type, d.Session, d.Gift, d.Status, d.Total, d.Total, d.Currency, d.Intent, d.Gift, d.Site)
}

func (d giftDone) post(t *testing.T) (int, string) {
	t.Helper()
	return post(t, d.body(t))
}

// boughtGift buys a card of 50.00 through the route and returns its id and
// Checkout session.
func boughtGift(t *testing.T, e *pgEnvT) (int64, string) {
	t.Helper()
	withFakeStripe(t, e)
	e.settings = withKeys("{}")
	if _, q := location(t, publicPost(t, "/gift-cards/buy", buyKV("kind", "amount", "preset", "5000")...)); q.Get("step") != "pay" {
		t.Fatalf("buy step %v", q)
	}
	var row struct {
		ID      int64  `json:"id"`
		Session string `json:"stripe_session_id"`
	}
	if err := dbJSON(`SELECT to_jsonb(g) FROM (SELECT id, stripe_session_id FROM tb_gift_cards) g`, &row); err != nil {
		t.Fatal(err)
	}
	return row.ID, row.Session
}

func TestGiftPaidActivatesPG(t *testing.T) {
	e := openPG(t)
	id, session := boughtGift(t, e)
	code, body := giftDone{Event: "evt_g1", Session: session, Intent: "pi_test_g1", Gift: id, Total: 5000}.post(t)
	if code != http.StatusOK || body != `{"status":"gift_paid"}` {
		t.Fatalf("%d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE id = $1 AND state = 'active' AND balance_cents = 5000 AND uses_left = 0
		AND stripe_intent_id = 'pi_test_g1' AND paid_at IS NOT NULL
		AND valid_until BETWEEN now() + interval '59 months 27 days' AND now() + interval '60 months 1 day'`, id); n != 1 {
		t.Error("the card is not active with its balance, intent and validity")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger WHERE card_id = $1 AND kind = 'issue' AND amount_cents = 5000 AND balance_after = 5000 AND by_role = 'system'`, id); n != 1 {
		t.Error("the issue line is missing")
	}
	if sum, bal := ledgerSum(t, e, id); sum != bal {
		t.Errorf("ledger %d, balance %d", sum, bal)
	}
	if len(e.mails) != 0 {
		t.Errorf("%d mails: the webhook sends none", len(e.mails))
	}
}

func TestGiftPaidReplayPG(t *testing.T) {
	e := openPG(t)
	id, session := boughtGift(t, e)
	if code, body := (giftDone{Event: "evt_g2", Session: session, Gift: id, Total: 5000}).post(t); code != http.StatusOK || body != `{"status":"gift_paid"}` {
		t.Fatalf("%d %s", code, body)
	}
	// The same event again is a duplicate; a new event for the same session
	// changes nothing.
	if _, body := (giftDone{Event: "evt_g2", Session: session, Gift: id, Total: 5000}).post(t); body != `{"status":"duplicate"}` {
		t.Errorf("same event: %s", body)
	}
	if _, body := (giftDone{Event: "evt_g3", Session: session, Gift: id, Total: 5000}).post(t); body != `{"status":"gift_repeat"}` {
		t.Errorf("new event: %s", body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger WHERE card_id = $1`, id); n != 1 {
		t.Errorf("%d ledger lines", n)
	}
}

func TestGiftLateOnSweptCardLoggedPG(t *testing.T) {
	e := openPG(t)
	id, session := boughtGift(t, e)
	seed(t, e, `DELETE FROM tb_gift_cards WHERE id = $1`, id)
	if _, out := (giftDone{Event: "evt_late", Session: session, Gift: id, Total: 5000}).post(t); out != `{"status":"ignored"}` {
		t.Fatalf("late payment: %s", out)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.errLogs) != 1 || !strings.Contains(e.errLogs[0], "gift_paid_unknown") {
		t.Errorf("error logs %q", e.errLogs)
	}
}

func TestGiftAmountMismatchPG(t *testing.T) {
	e := openPG(t)
	id, session := boughtGift(t, e)
	cases := map[string]giftDone{
		"amount":   {Event: "evt_m1", Session: session, Gift: id, Total: 4999},
		"currency": {Event: "evt_m2", Session: session, Gift: id, Total: 5000, Currency: "usd"},
	}
	for name, d := range cases {
		if code, body := d.post(t); code != http.StatusOK || body != `{"status":"gift_mismatch"}` {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	// A mismatch is flagged so the sweep keeps the card.
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE id = $1 AND state = 'pending' AND closed_at IS NOT NULL`, id); n != 1 {
		t.Error("the mismatched card is not flagged")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE id = $1 AND state = 'pending' AND balance_cents = 0 AND valid_until IS NULL`, id); n != 1 {
		t.Error("a mismatch must leave the card pending")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger`); n != 0 {
		t.Errorf("%d ledger lines", n)
	}
}

func TestGiftUntrustedEventsIgnoredPG(t *testing.T) {
	e := openPG(t)
	id, session := boughtGift(t, e)
	bad := map[string]string{
		"wrong session": giftDone{Event: "evt_u1", Session: "cs_test_other", Gift: id, Total: 5000}.body(t),
		"wrong card":    giftDone{Event: "evt_u2", Session: session, Gift: id + 1, Total: 5000}.body(t),
		"unpaid":        giftDone{Event: "evt_u3", Session: session, Gift: id, Total: 5000, Status: "unpaid"}.body(t),
		"expired":       giftDone{Event: "evt_u4", Type: "checkout.session.expired", Session: session, Gift: id, Total: 5000}.body(t),
		"reference":     strings.Replace(giftDone{Event: "evt_u5", Session: session, Gift: id, Total: 5000}.body(t), `"gift-`, `"gifts-`, 1),
	}
	for name, body := range bad {
		if code, out := post(t, body); code != http.StatusOK || out != `{"status":"ignored"}` {
			t.Errorf("%s: %d %s", name, code, out)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE state = 'pending'`); n != 1 {
		t.Error("an untrusted event changed the card")
	}
	// Another site on the same Stripe account is ignored before any lookup.
	if _, out := (giftDone{Event: "evt_u6", Session: session, Gift: id, Total: 5000, Site: "ffffffffffffffffffffffffffffffff"}).post(t); out != `{"status":"ignored"}` {
		t.Errorf("foreign site: %s", out)
	}
}

func TestGiftExperiencePaidPG(t *testing.T) {
	e := openPG(t)
	withFakeStripe(t, e)
	seedVenue(t, e, 1)
	seed(t, e, `INSERT INTO tb_experiences (code, name, service_id, area_id, weekdays, times)
		VALUES ('tasting', 'Tasting', (SELECT id FROM tb_services), (SELECT id FROM tb_areas WHERE code = 'inside'), '{5}', '{19:30}')`)
	e.entries = `[{"slug":"t","name":"Tasting","status":"published","attributes":{"code":"tasting","price_per_person":"85.00","guests_min":2,"guests_max":4}}]`
	e.settings = withKeys("{}")
	if _, q := location(t, publicPost(t, "/gift-cards/buy", buyKV("kind", "experience", "exp", "tasting", "party", "2")...)); q.Get("step") != "pay" {
		t.Fatal("buy")
	}
	var row struct {
		ID      int64  `json:"id"`
		Session string `json:"stripe_session_id"`
	}
	if err := dbJSON(`SELECT to_jsonb(g) FROM (SELECT id, stripe_session_id FROM tb_gift_cards) g`, &row); err != nil {
		t.Fatal(err)
	}
	if _, body := (giftDone{Event: "evt_x1", Session: row.Session, Gift: row.ID, Total: 17000}).post(t); body != `{"status":"gift_paid"}` {
		t.Fatalf("%s", body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE id = $1 AND state = 'active' AND balance_cents = 0 AND uses_left = 1`, row.ID); n != 1 {
		t.Error("an experience card has no balance and one use")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger WHERE card_id = $1 AND kind = 'issue' AND amount_cents = 0 AND uses_delta = 1`, row.ID); n != 1 {
		t.Error("the issue line of an experience card")
	}
}

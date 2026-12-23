package main

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const giftAdmin = "/admin/gift-cards"

// The gift card routes are for the owner alone, before any host call.
func TestAdminGiftCardsEditorRefused(t *testing.T) {
	newFakeHost(t)
	for _, c := range []struct{ method, body string }{
		{"GET", ""},
		{"POST", `{"do":"issue","amount":1000}`},
		{"POST", `{"do":"disable","id":1}`},
	} {
		if code, _, _ := adminCall(t, c.method, giftAdmin, "editor", 0, nil, c.body); code != 403 {
			t.Errorf("editor %s %s = %d, want 403", c.method, c.body, code)
		}
	}
}

func TestAdminGiftCardsStatementsPassGuardWords(t *testing.T) {
	for _, s := range []string{sqlGiftCardList, sqlGiftCardLedger, sqlGiftCardIssue, sqlGiftCardDisable} {
		assertGuardWords(t, s)
	}
}

var shownCode = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{4}(-[0-9A-HJKMNP-TV-Z]{4}){3}$`)

// An issue without a recipient shows the code once and keeps only its hash.
func TestAdminGiftCardIssueShowsTheCodeOnce(t *testing.T) {
	e, _ := adminShop(t, nil)
	code, m, body := adminCall(t, "POST", giftAdmin, "owner", 0, nil, `{"do":"issue","amount":2500}`)
	shown, _ := m["code"].(string)
	if code != 200 || !shownCode.MatchString(shown) {
		t.Fatalf("issue = %d %s", code, body)
	}
	norm, ok := normaliseGiftCode(shown)
	if !ok {
		t.Fatal("the shown code does not normalise")
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE code_hash = $1 AND last4 = $2 AND initial = 2500 AND balance = 2500 AND actor = 'u1' AND order_id IS NULL`, giftHash(norm), giftLast4(norm)); n != 1 {
		t.Errorf("cards with the hash = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves WHERE reason = 'issue' AND delta = 2500 AND order_id IS NULL`); n != 1 {
		t.Errorf("issue moves = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue`); n != 0 {
		t.Errorf("mail rows = %d, want 0", n)
	}

	// The list and the ledger never carry a code.
	code, m, body = adminCall(t, "GET", giftAdmin, "owner", 0, nil, "")
	if code != 200 || strings.Contains(body, shown) || strings.Contains(body, norm) || strings.Contains(body, "code") {
		t.Fatalf("list = %d %s", code, body)
	}
	cards := m["cards"].([]any)
	c := cards[0].(map[string]any)
	if len(cards) != 1 || c["source"] != "issued" || c["status"] != "issued" || c["last4"] != giftLast4(norm) || c["balance"] != 2500.0 {
		t.Errorf("card = %v", c)
	}
	id := strconv.FormatInt(int64(c["id"].(float64)), 10)
	code, m, body = adminCall(t, "GET", giftAdmin, "owner", 0, map[string]string{"id": id}, "")
	if moves, _ := m["moves"].([]any); code != 200 || len(moves) != 1 || strings.Contains(body, norm) {
		t.Errorf("ledger = %d %s", code, body)
	}
	if code, _, _ := adminCall(t, "GET", giftAdmin, "owner", 0, map[string]string{"id": "999"}, ""); code != 404 {
		t.Errorf("ledger of no card = %d, want 404", code)
	}
}

// An issue with a recipient makes no code now: the mail cron does.
func TestAdminGiftCardIssueWithRecipientQueuesMail(t *testing.T) {
	e, _ := adminShop(t, nil)
	code, m, body := adminCall(t, "POST", giftAdmin, "owner", 0, nil, `{"do":"issue","amount":1000,"recipient":"friend@example.org","message":"Enjoy"}`)
	if _, has := m["code"]; code != 200 || has {
		t.Fatalf("issue = %d %s", code, body)
	}
	id := int64(m["id"].(float64))
	if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE id = $1 AND code_hash IS NULL AND last4 = '' AND recipient_email = 'friend@example.org' AND message = 'Enjoy'`, id); n != 1 {
		t.Error("the card has a code or lost its recipient")
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE kind = 'gift_card_sent' AND order_id = 0 AND dedupe = $1`, "gift_card_sent:0:"+strconv.FormatInt(id, 10)); n != 1 {
		t.Errorf("queue rows = %d, want 1", n)
	}
	if code, m, _ := adminCall(t, "GET", giftAdmin, "owner", 0, nil, ""); code != 200 || m["cards"].([]any)[0].(map[string]any)["status"] != "scheduled" {
		t.Errorf("list = %v", m)
	}
}

func TestAdminGiftCardIssueRefusals(t *testing.T) {
	adminShop(t, nil)
	for _, body := range []string{
		`{"do":"issue","amount":0}`, `{"do":"issue","amount":-5}`, `{"do":"issue","amount":1000000001}`,
		`{"do":"issue","amount":100,"recipient":"nope"}`,
		`{"do":"issue","amount":100,"message":"` + strings.Repeat("x", 501) + `"}`,
		`{"do":"other"}`, `{"do":"disable"}`,
	} {
		if code, _, _ := adminCall(t, "POST", giftAdmin, "owner", 0, nil, body); code != 400 {
			t.Errorf("%.60s = %d, want 400", body, code)
		}
	}
}

// Disabling twice is the same answer; a card that does not exist is a 404.
func TestAdminGiftCardDisableIsIdempotent(t *testing.T) {
	e, _ := adminShop(t, nil)
	_, m, _ := adminCall(t, "POST", giftAdmin, "owner", 0, nil, `{"do":"issue","amount":1000}`)
	id := strconv.FormatInt(int64(m["id"].(float64)), 10)
	for range 2 {
		if code, _, body := adminCall(t, "POST", giftAdmin, "owner", 0, nil, `{"do":"disable","id":`+id+`}`); code != 200 {
			t.Fatalf("disable = %d %s", code, body)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE disabled_at IS NOT NULL`); n != 1 {
		t.Errorf("disabled cards = %d, want 1", n)
	}
	if code, _, _ := adminCall(t, "POST", giftAdmin, "owner", 0, nil, `{"do":"disable","id":999}`); code != 404 {
		t.Errorf("disable of no card = %d, want 404", code)
	}
	if _, m, _ := adminCall(t, "GET", giftAdmin, "owner", 0, nil, ""); m["cards"].([]any)[0].(map[string]any)["status"] != "disabled" {
		t.Errorf("list = %v", m)
	}
}

// The list pages by id, 50 cards at a time.
func TestAdminGiftCardListPages(t *testing.T) {
	e, _ := adminShop(t, nil)
	for range 51 {
		seed(t, e, `WITH c AS (INSERT INTO gift_cards (initial, balance, currency, actor, send_at, created_at) VALUES (100, 100, 'GBP', 'u1', now(), now()) RETURNING id)
  INSERT INTO gift_card_moves (card_id, delta, reason, at) SELECT id, 100, 'issue', now() FROM c`)
	}
	_, m, _ := adminCall(t, "GET", giftAdmin, "owner", 0, nil, "")
	cards := m["cards"].([]any)
	if len(cards) != 50 || m["more"] != true {
		t.Fatalf("first page = %d cards, more %v", len(cards), m["more"])
	}
	last := strconv.FormatInt(int64(cards[49].(map[string]any)["id"].(float64)), 10)
	_, m, _ = adminCall(t, "GET", giftAdmin, "owner", 0, map[string]string{"before": last}, "")
	if len(m["cards"].([]any)) != 1 || m["more"] != false {
		t.Errorf("second page = %v", m)
	}
}

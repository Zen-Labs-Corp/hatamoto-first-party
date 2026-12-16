package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestIssueDeskCardPG(t *testing.T) {
	e := openPG(t)
	setNow(t, time.Now())
	code, body := adminPost(t, giftIssuePattern, nil, asOwner,
		`{"amount":"75.50","recipient_name":"Rui Costa","recipient_email":"rui@example.com","message":"Enjoy","reason":"paid in cash"}`)
	if code != http.StatusOK {
		t.Fatalf("issue = %d %v", code, body)
	}
	id := int64(body["id"].(float64))
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE id = $1 AND state = 'active' AND source = 'desk' AND kind = 'money'
		AND balance_cents = 7550 AND amount_cents = 7550 AND valid_until > now() + interval '59 months' AND secret_sealed IS NOT NULL AND send_at <= now()
		AND stripe_session_id IS NULL`, id); n != 1 {
		t.Fatal("the card is not an active desk card")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger WHERE card_id = $1 AND kind = 'issue' AND amount_cents = 7550 AND balance_after = 7550
		AND by_role = 'owner' AND by_user = 'u-owner' AND reason = 'paid in cash'`, id); n != 1 {
		t.Fatal("no issue ledger line")
	}
	// The returned code opens the card.
	hash := giftHash(t, e, id)
	key, _ := hmacKey()
	if hash != codeHash(key, normaliseCode(body["code"].(string))) {
		t.Error("the code does not match the stored hash")
	}
	// Task 12 mails it to the recipient, with the code.
	giftRun(t)
	if mailsTo(e, "rui@example.com") != 1 {
		t.Fatalf("mails %+v", e.mails)
	}
	// The mail and the card page show the code once formatted, and it redeems.
	shown := body["code"].(string)
	if strings.Count(shown, "GC") != 1 || normaliseCode(shown) == "" {
		t.Fatalf("code %q", shown)
	}
	if m := e.mails[len(e.mails)-1]; !strings.Contains(m.Text, "Gift card code: "+shown+"\n") {
		t.Errorf("mail has no %q: %q", shown, m.Text)
	}
	link, _ := url.Parse(body["link"].(string))
	out, _ := pageFilter(pageIn("/gift-card", map[string]string{"t": link.Query().Get("t")}))
	if got := placed(t, out, "tb_gift_card").Content["code"]; got != shown {
		t.Errorf("card page code %v, want %q", got, shown)
	}
	if left, ok, err := redeem(codeHash(key, normaliseCode(shown)), 1, 0, "owner", "u-owner"); err != nil || !ok || left != 7549 {
		t.Errorf("redeem by the shown code = %d %v %v", left, ok, err)
	}
	// And the desk can redeem it.
	left, ok, err := redeem(hash, 1000, 0, "owner", "u-owner")
	if err != nil || !ok || left != 6549 {
		t.Errorf("redeem = %d %v %v", left, ok, err)
	}
}

func TestIssueDeskCardLaterDateNotMailedPG(t *testing.T) {
	e := openPG(t)
	setNow(t, time.Now())
	day := time.Now().AddDate(0, 1, 0).Format("2006-01-02")
	code, body := adminPost(t, giftIssuePattern, nil, asOwner, `{"amount":"20","recipient_email":"rui@example.com","send_on":"`+day+`"}`)
	if code != http.StatusOK {
		t.Fatalf("issue = %d %v", code, body)
	}
	giftRun(t)
	if len(e.mails) != 0 {
		t.Errorf("mailed before its date: %+v", e.mails)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE send_at > now() AND send_at < 'infinity'`); n != 1 {
		t.Error("the delivery date was not kept")
	}
}

func TestAdjustAndVoidPG(t *testing.T) {
	e := openPG(t)
	id, _ := seedIssued(t, e, "money", 5000)
	pv := map[string]string{"id": strconv.FormatInt(id, 10)}
	if code, body := adminPost(t, giftAdjustPattern, pv, asOwner, `{"amount":"-12.50","reason":"goodwill"}`); code != http.StatusOK || body["left"] != float64(3750) {
		t.Fatalf("adjust = %d %v", code, body)
	}
	if code, _ := adminPost(t, giftAdjustPattern, pv, asOwner, `{"amount":"-100","reason":"too much"}`); code != http.StatusConflict {
		t.Errorf("an adjust below zero got %d", code)
	}
	if code, _ := adminPost(t, giftAdjustPattern, map[string]string{"id": "999999"}, asOwner, `{"amount":"1","reason":"x"}`); code != http.StatusNotFound {
		t.Errorf("an unknown card got %d", code)
	}
	if code, _ := adminPost(t, giftVoidPattern, pv, asOwner, `{"reason":"lost card"}`); code != http.StatusOK {
		t.Fatalf("void got %d", code)
	}
	if code, _ := adminPost(t, giftVoidPattern, pv, asOwner, `{"reason":"again"}`); code != http.StatusConflict {
		t.Errorf("a second void got %d", code)
	}
	if sum, bal := ledgerSum(t, e, id); sum != bal || bal != 0 {
		t.Errorf("ledger sum %d, balance %d", sum, bal)
	}
}

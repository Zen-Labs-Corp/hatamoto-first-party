package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

// giftPageHost is a flow host whose card lookup answers card (JSON, or null)
// and whose experience list is empty.
func giftPageHost(t *testing.T, card string) *flowHost {
	t.Helper()
	h := newFlowHost(t, nil)
	h.settings = `{"timezone":"Europe/Lisbon","venue_name":"Osteria Marea","giftcard_terms":"One card, one use."}`
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "SELECT COALESCE((SELECT jsonb_build_object('id', id, 'kind', kind, 'state', state"):
			return card, nil
		case strings.HasPrefix(c.sql, "SELECT COALESCE((SELECT jsonb_build_object('kind', c.kind, 'balance'"):
			return `null`, nil
		case strings.HasPrefix(c.sql, "SELECT COALESCE(jsonb_agg(code ORDER BY name)"):
			return `[]`, nil
		}
		return inner(c)
	}
	return h
}

const tok32 = "0123456789abcdef0123456789abcdef"

func pendingCard() string {
	return `{"id":4,"kind":"money","state":"pending","amount":5000,"currency":"EUR","experience":"","party":0,"prefix":"GC","recipient":"Rui Costa",
 "send_at":"2027-01-10T08:00:00Z","sent_at":null,"valid_until":null,"checkout_url":"https://checkout.stripe.com/c/pay/cs_test_1"}`
}

func TestGiftBuyContent(t *testing.T) {
	giftPageHost(t, "null")
	out, err := pageFilter(pageIn("/gift-cards", map[string]string{"step": "busy"}))
	if err != nil {
		t.Fatal(err)
	}
	b := placed(t, out, "tb_gift_buy")
	if b.Content["venue"] != "Osteria Marea" || b.Content["message"] != giftStepText["busy"] || b.Content["terms"] != "One card, one use." || b.Content["ft"] == "" {
		t.Errorf("content %v", b.Content)
	}
	html := renderSection(t, "tb_gift_buy", b.Content)
	assertFlowMarkup(t, "tb_gift_buy", html)
	for _, want := range []string{`name="preset" value="2500"`, `name="preset" value="10000"`, `€25`, `name="preset" value="other"`, `action="/p/table-booking/gift-cards/buy"`,
		`name="buyer_email"`, `name="send_on"`, "Valid for 5 years", "One card, one use."} {
		if !strings.Contains(html, want) {
			t.Errorf("buy page lacks %q", want)
		}
	}
	if strings.Contains(html, `value="experience"`) {
		t.Error("an experience choice without experiences")
	}
	// An unknown step is never echoed.
	out, _ = pageFilter(pageIn("/gift-cards", map[string]string{"step": "<b>x"}))
	if m := placed(t, out, "tb_gift_buy").Content["message"]; m != "" {
		t.Errorf("message %q", m)
	}
}

func TestGiftBuyPayStepLinkNoReferrer(t *testing.T) {
	giftPageHost(t, pendingCard())
	out, _ := pageFilter(pageIn("/gift-cards", map[string]string{"step": "pay", "t": tok32}))
	html := renderSection(t, "tb_gift_buy", placed(t, out, "tb_gift_buy").Content)
	assertFlowMarkup(t, "tb_gift_buy", html)
	if !strings.Contains(html, `<a class="tb-btn" href="https://checkout.stripe.com/c/pay/cs_test_1" rel="noreferrer">Pay €50</a>`) || !strings.Contains(html, "Rui") {
		t.Errorf("pay step: %s", markup(html))
	}
	if strings.Contains(html, "Costa") {
		t.Error("the pay step shows more than the recipient's first name")
	}
	// A foreign checkout address is never linked.
	giftPageHost(t, strings.Replace(pendingCard(), "https://checkout.stripe.com", "https://evil.example", 1))
	out, _ = pageFilter(pageIn("/gift-cards", map[string]string{"step": "pay", "t": tok32}))
	if strings.Contains(renderSection(t, "tb_gift_buy", placed(t, out, "tb_gift_buy").Content), "evil.example") {
		t.Error("a foreign checkout address was linked")
	}
}

func TestGiftPagesUnknownTokenNotice(t *testing.T) {
	giftPageHost(t, "null")
	for _, path := range []string{"/gift-cards", "/gift-cards/thanks"} {
		for _, tok := range []string{tok32, "short", ""} {
			q := map[string]string{"t": tok}
			if path == "/gift-cards" {
				q["step"] = "pay"
			}
			if path == "/gift-cards/thanks" && tok == "" {
				continue
			}
			out, _ := pageFilter(pageIn(path, q))
			if b := out.Blocks[1]; b.Type != "tb_notice" || b.Content["title"] != "This gift card link is not valid" {
				t.Errorf("%s t=%q: %+v", path, tok, b)
			}
		}
	}
}

func TestGiftThanksStates(t *testing.T) {
	setNow(t, time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))
	active := func(sendAt, sentAt string) string {
		return strings.Replace(strings.Replace(strings.Replace(pendingCard(), `"state":"pending"`, `"state":"active"`, 1),
			`"send_at":"2027-01-10T08:00:00Z"`, `"send_at":"`+sendAt+`"`, 1), `"sent_at":null`, `"sent_at":`+sentAt, 1)
	}
	cases := []struct{ card, want, link string }{
		{pendingCard(), "appears in a minute", "reload_href"},
		{active("2027-01-22T08:00:00Z", "null"), "Sends to Rui on Fri 22 Jan at 08:00", "card_href"},
		{active("2027-01-09T08:00:00Z", `"2027-01-09T08:01:00Z"`), "was sent to Rui", "card_href"},
		{active("2027-01-09T08:00:00Z", "null"), "within a few minutes", "card_href"},
	}
	for _, c := range cases {
		giftPageHost(t, c.card)
		out, _ := pageFilter(pageIn("/gift-cards/thanks", map[string]string{"t": tok32}))
		b := placed(t, out, "tb_gift_thanks")
		text, _ := b.Content["text"].(string)
		if !strings.Contains(text, c.want) || b.Content[c.link] == nil {
			t.Errorf("%s: text %q, %s %v", c.want, text, c.link, b.Content[c.link])
		}
		assertFlowMarkup(t, "tb_gift_thanks", renderSection(t, "tb_gift_thanks", b.Content))
	}
	giftPageHost(t, strings.Replace(pendingCard(), `"state":"pending"`, `"state":"void"`, 1))
	out, _ := pageFilter(pageIn("/gift-cards/thanks", map[string]string{"t": tok32}))
	if out.Blocks[1].Type != "tb_notice" {
		t.Error("a void card has a thanks page")
	}
}

func activeCard(extra string) string {
	return strings.Replace(pendingCard(), `"state":"pending"`, `"state":"active"`+extra, 1)
}

func TestCardPageShowsCodeAndQR(t *testing.T) {
	setNow(t, time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))
	card := activeCard(`,"message":"Happy <b>birthday</b>","secret_sealed":"S(gift:4):` + tok32 + ` ABCD2345"`)
	card = strings.Replace(card, `"valid_until":null`, `"valid_until":"2032-01-10T09:00:00Z"`, 1)
	giftPageHost(t, card)
	out, _ := pageFilter(pageIn("/gift-card", map[string]string{"t": tok32}))
	b := placed(t, out, "tb_gift_card")
	rows, _ := b.Content["qr"].([]map[string]any)
	if b.Content["code"] != "GC-ABCD-2345" || len(rows) < 21 || b.Content["book_href"] != "/reserve" || b.Content["to"] != "Rui Costa" {
		t.Fatalf("content %v", b.Content)
	}
	html := renderSection(t, "tb_gift_card", b.Content)
	assertFlowMarkup(t, "tb_gift_card", html)
	for _, want := range []string{"GC-ABCD-2345", "€50", "Rui Costa", "Valid until Sat 10 Jan 2032", `<i class="tb-qb">`, `<i class="tb-qw">`, `href="/reserve"`, "Happy &lt;b&gt;birthday&lt;/b&gt;"} {
		if !strings.Contains(html, want) {
			t.Errorf("card page lacks %q", want)
		}
	}
	if strings.Contains(html, "<b>birthday") || strings.Contains(html, tok32) || strings.Contains(html, "data:") {
		t.Error("the message is not escaped, or the token or a data URL is printed")
	}
	// The QR encodes the code, as the first row of a version-2 code begins
	// with the finder pattern (seven dark modules).
	if cells, _ := rows[0]["cells"].([]string); len(cells) < 21 || strings.Join(cells[:7], "") != strings.Repeat("tb-qb", 7) {
		t.Errorf("first QR row %v", rows[0])
	}
}

func TestCardPageExperienceBookLink(t *testing.T) {
	card := strings.Replace(activeCard(`,"experience_code":"tasting","secret_sealed":"S(gift:4):`+tok32+` ABCD2345"`), `"kind":"money"`, `"kind":"experience"`, 1)
	card = strings.Replace(card, `"experience":""`, `"experience":"Tasting"`, 1)
	card = strings.Replace(card, `"party":0`, `"party":2`, 1)
	giftPageHost(t, card)
	out, _ := pageFilter(pageIn("/gift-card", map[string]string{"t": tok32}))
	b := placed(t, out, "tb_gift_card")
	if b.Content["book_href"] != "/reserve?exp=tasting" || b.Content["value"] != "Tasting for 2" {
		t.Errorf("content %v", b.Content)
	}
}

func TestCardPageSealFailureShowsNoCode(t *testing.T) {
	giftPageHost(t, activeCard(`,"secret_sealed":"garbage"`))
	out, _ := pageFilter(pageIn("/gift-card", map[string]string{"t": tok32}))
	b := placed(t, out, "tb_gift_card")
	if b.Content["code"] != nil || b.Content["qr"] != nil || b.Content["code_missing"] == nil {
		t.Errorf("content %v", b.Content)
	}
}

func TestCardPageVoidNotice(t *testing.T) {
	for _, state := range []string{"void", "pending"} {
		giftPageHost(t, strings.Replace(pendingCard(), `"state":"pending"`, `"state":"`+state+`"`, 1))
		out, _ := pageFilter(pageIn("/gift-card", map[string]string{"t": tok32}))
		b := out.Blocks[1]
		if b.Type != "tb_notice" || b.Content["title"] != "This gift card link is not valid" || b.Content["code"] != nil {
			t.Errorf("%s: %+v", state, b)
		}
	}
}

func TestBalancePageForm(t *testing.T) {
	giftPageHost(t, "null")
	out, _ := pageFilter(pageIn("/gift-cards/balance", map[string]string{"step": "notfound"}))
	b := placed(t, out, "tb_gift_balance")
	html := renderSection(t, "tb_gift_balance", b.Content)
	assertFlowMarkup(t, "tb_gift_balance", html)
	for _, want := range []string{`action="/p/table-booking/gift-cards/balance"`, `name="code"`, `autocomplete="off"`, `name="ft"`, giftBalanceText["notfound"]} {
		if !strings.Contains(html, want) {
			t.Errorf("balance form lacks %q", want)
		}
	}
	// A view token the table does not know shows the form again.
	out, _ = pageFilter(pageIn("/gift-cards/balance", map[string]string{"t": tok32}))
	b = placed(t, out, "tb_gift_balance")
	if b.Content["result"] != nil || b.Content["message"] != giftBalanceText["gone"] || b.Content["ft"] == "" {
		t.Errorf("content %v", b.Content)
	}
}

func TestBalanceResultLines(t *testing.T) {
	setNow(t, time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))
	until := time.Date(2028, 3, 4, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		v    balanceView
		want string
		date string
	}{
		{balanceView{Kind: "money", Balance: 4250, Currency: "EUR", ValidUntil: &until}, "Balance €42.50", "Valid until Sat 4 Mar 2028"},
		{balanceView{Kind: "experience", UsesLeft: 1, Experience: "Tasting", Party: 2, Currency: "EUR", ValidUntil: &until}, "1 use: Tasting for 2", "Valid until Sat 4 Mar 2028"},
		{balanceView{Kind: "experience", UsesLeft: 0, Currency: "EUR", ValidUntil: &until}, "Used", "Valid until Sat 4 Mar 2028"},
		{balanceView{Kind: "money", Balance: 100, Currency: "EUR", ValidUntil: ptrTime(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))}, "Balance €1", "Expired on Thu 1 Jan 2026"},
	}
	for _, c := range cases {
		r := c.v.result(time.UTC)
		if r["value"] != c.want || r["valid"] != c.date {
			t.Errorf("%+v = %v, want %q %q", c.v, r, c.want, c.date)
		}
	}
}

func ptrTime(t time.Time) *time.Time { return &t }

// TestBalancePageNoBuyerData: with a view token the page carries the value and
// the validity and nothing of the buyer, the recipient or the message.
func TestBalancePageNoBuyerData(t *testing.T) {
	e := openPG(t)
	id := seedGiftCard(t, e, "money", 5000)
	seed(t, e, `UPDATE tb_gift_cards SET buyer_name = 'Zelda Buyerson', buyer_email = 'zelda.buyer@example.org', recipient_name = 'Rex Recipient',
		recipient_email = 'rex.recipient@example.org', message = 'Secret birthday message', stripe_session_id = 'cs_test_secretsession' WHERE id = $1`, id)
	key, err := hmacKey()
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `INSERT INTO tb_meta (key, value, expires_at) VALUES ($1, $2, now() + interval '10 minutes')`, viewKey(key, tok32), strconv.FormatInt(id, 10))
	out, _ := pageFilter(pageIn("/gift-cards/balance", map[string]string{"t": tok32}))
	b := placed(t, out, "tb_gift_balance")
	html := renderSection(t, "tb_gift_balance", b.Content)
	if !strings.Contains(html, "Balance €50") || !strings.Contains(html, "Valid until") {
		t.Errorf("balance page: %s", markup(html))
	}
	for _, leak := range []string{"Zelda", "Buyerson", "zelda.buyer", "Rex", "Recipient", "rex.recipient", "Secret birthday", "cs_test_secret", "ABCD", "example.org"} {
		if strings.Contains(html, leak) || strings.Contains(strings.ToLower(jsonString(b.Content)), strings.ToLower(leak)) {
			t.Errorf("the balance page leaks %q", leak)
		}
	}
	// Expired view token: the form again.
	seed(t, e, `UPDATE tb_meta SET expires_at = now() - interval '1 second' WHERE key LIKE 'gv:%'`)
	out, _ = pageFilter(pageIn("/gift-cards/balance", map[string]string{"t": tok32}))
	if b := placed(t, out, "tb_gift_balance"); b.Content["result"] != nil {
		t.Error("an expired view token shows a result")
	}
	// A void card shows nothing either.
	seed(t, e, `UPDATE tb_meta SET expires_at = now() + interval '1 minute' WHERE key LIKE 'gv:%'`)
	seed(t, e, `UPDATE tb_gift_cards SET state = 'void' WHERE id = $1`, id)
	out, _ = pageFilter(pageIn("/gift-cards/balance", map[string]string{"t": tok32}))
	if b := placed(t, out, "tb_gift_balance"); b.Content["result"] != nil {
		t.Error("a void card shows a result")
	}
}

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

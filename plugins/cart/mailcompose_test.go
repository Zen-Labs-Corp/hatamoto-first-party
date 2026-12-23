package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestMailTextExpand(t *testing.T) {
	v := mailVars{Order: "A-1001", Name: "Alex", Shop: "Mug {order}"}
	for _, c := range []struct{ in, want string }{
		{"{order} {name} {shop}", "A-1001 Alex Mug {order}"},
		{"{orders} {Name} {x} {", "{orders} {Name} {x} {"},
		{"{{name}}", "{Alex}"},
		{"", ""},
	} {
		if got := expand(c.in, v); got != c.want {
			t.Errorf("expand(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestMailTextValidate(t *testing.T) {
	long := func(n int) string { return strings.Repeat("é", n) }
	for _, c := range []struct {
		name string
		t    mailText
		bad  int
	}{
		{"subject 150", mailText{Subject: strings.Repeat("a", 150)}, 0},
		{"subject 151", mailText{Subject: strings.Repeat("a", 151)}, 1},
		{"subject 100 two-byte", mailText{Subject: long(100)}, 0},
		{"subject 101 two-byte", mailText{Subject: long(101)}, 1},
		{"subject 70 three-byte", mailText{Subject: strings.Repeat("日", 70)}, 1},
		{"subject newline", mailText{Subject: "a\nb"}, 1},
		{"subject return", mailText{Subject: "a\rb"}, 1},
		{"intro 2000", mailText{Intro: long(2000)}, 0},
		{"intro 2001", mailText{Intro: long(2001)}, 1},
		{"footer 2000", mailText{Footer: long(2000)}, 0},
		{"footer 2001", mailText{Footer: long(2001)}, 1},
		{"intro lines", mailText{Intro: "a\n\nb"}, 0},
		{"subject url", mailText{Subject: "see https://x"}, 1},
		{"intro www", mailText{Intro: "go to WWW.x"}, 1},
		{"footer mailto", mailText{Footer: "MailTo:a@example.com"}, 1},
		{"intro url", mailText{Intro: "HTTPS://x"}, 1},
		{"all broken", mailText{Subject: "http://x", Intro: "www.x", Footer: "mailto:x"}, 3},
		{"bare domain", mailText{Intro: "example.com"}, 0},
	} {
		if got := c.t.validate(); len(got) != c.bad {
			t.Errorf("%s: validate = %v, want %d messages", c.name, got, c.bad)
		}
	}
}

func TestMailTextClean(t *testing.T) {
	got := mailText{Subject: " a\tb ", Intro: "a\r\n\r\nb\n c ", Footer: "  x  "}.clean()
	want := mailText{Subject: "a b", Intro: "a\n\nb\n c", Footer: "x"}
	if got != want {
		t.Errorf("clean = %#v, want %#v", got, want)
	}
}

func TestMailParagraphs(t *testing.T) {
	got := paragraphs("a\r\n\r\nb\n c ")
	if !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("paragraphs = %q", got)
	}
	m, _, err := mailDoc{Intro: got}.out()
	if err != nil {
		t.Fatal(err)
	}
	if m.Text != "a\n\nb\n\nc\n\n" {
		t.Errorf("text = %q", m.Text)
	}
	if m.HTML != "<p>a</p>\n<p>b</p>\n<p>c</p>\n" {
		t.Errorf("html = %q", m.HTML)
	}
}

func TestMailTextEscapes(t *testing.T) {
	d := mailText{Intro: "<b>&"}.apply(mailDoc{}, mailVars{})
	m, _, err := d.out()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.HTML, "&lt;b&gt;&amp;") || strings.Contains(m.HTML, "<b>") {
		t.Errorf("html not escaped: %q", m.HTML)
	}
	if m.Text != "<b>&\n\n" {
		t.Errorf("text = %q", m.Text)
	}
}

func TestMailTextEmptyKeepsDoc(t *testing.T) {
	d := mailDoc{Subject: "S", To: "a@example.com", Lead: []string{"l"}, Rows: [][2]string{{"k", "v"}},
		After: []string{"after"}, DefaultIntro: []string{"def"}, Links: [][2]string{{"L", "https://x.example/o"}}}
	got := mailText{}.apply(d, mailVars{Order: "1"})
	if !reflect.DeepEqual(got, d) {
		t.Fatalf("empty text changed the doc: %#v", got)
	}
	a, _, _ := d.out()
	b, _, _ := got.out()
	if !reflect.DeepEqual(a, b) {
		t.Errorf("out differs: %#v vs %#v", a, b)
	}
}

func TestMailTextApplyIgnoresBadField(t *testing.T) {
	d := mailDoc{Subject: "S", DefaultIntro: []string{"def"}}
	got := mailText{Subject: "see https://x", Intro: "www.x", Footer: "ok"}.apply(d, mailVars{})
	if got.Subject != "S" || len(got.Intro) != 0 || !reflect.DeepEqual(got.DefaultIntro, []string{"def"}) {
		t.Errorf("bad fields were not ignored: %#v", got)
	}
	if !reflect.DeepEqual(got.Footer, []string{"ok"}) {
		t.Errorf("good footer lost: %#v", got)
	}
}

func TestMailDocOrder(t *testing.T) {
	d := mailDoc{
		Subject: "S", To: "a@example.com",
		Intro: []string{"intro"}, Lead: []string{"lead"}, Rows: [][2]string{{"k", "v"}},
		After: []string{"after"}, DefaultIntro: []string{"def"},
		Links: [][2]string{{"Order", "https://x.example/o"}}, Footer: []string{"foot"},
	}
	m, ok, err := d.out()
	if err != nil || !ok {
		t.Fatal(err)
	}
	wantText := "intro\n\nlead\n\nk: v\n\nafter\n\ndef\n\nOrder: https://x.example/o\n\nfoot\n\n"
	if m.Text != wantText {
		t.Errorf("text = %q, want %q", m.Text, wantText)
	}
	wantHTML := "<p>intro</p>\n<p>lead</p>\n<table><tr><td>k</td><td>v</td></tr>\n</table>\n<p>after</p>\n<p>def</p>\n" +
		"<p>Order: <a href=\"https://x.example/o\">https://x.example/o</a></p>\n<p>foot</p>\n"
	if m.HTML != wantHTML {
		t.Errorf("html = %q, want %q", m.HTML, wantHTML)
	}
}

func TestShopLabel(t *testing.T) {
	for _, c := range []struct {
		f    flow
		want string
	}{
		{flow{ShopName: "Mugs", Sender: "S"}, "Mugs"},
		{flow{Sender: "S"}, "S"},
		{flow{}, "our shop"},
	} {
		if got := shopLabel(c.f); got != c.want {
			t.Errorf("shopLabel = %q, want %q", got, c.want)
		}
	}
}

func TestMailInfos(t *testing.T) {
	if len(mailInfos) != 21 {
		t.Fatalf("%d emails, want 21", len(mailInfos))
	}
	if i, ok := mailInfoOf(mailOwnerLowStock); !ok || i.To != "owner" {
		t.Errorf("owner_low_stock = %v %v", i, ok)
	}
	if _, ok := mailInfoOf("nope"); ok {
		t.Error("unknown name found")
	}
}

const savedMailText = `{"subject":"S {order} {shop}","intro":"Hi {name}\nLine two","footer":"Bye from {shop}"}`

// withMailText answers the mail_texts read with row ("" is no row).
func withMailText(h *mailHostT, row string) {
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlMailText {
			if row == "" {
				return "null", nil
			}
			return row, nil
		}
		return inner(c)
	}
}

func TestMailComposeAppliesOwnerText(t *testing.T) {
	order := map[string]any{"email": "sam@example.com"}
	kinds := []string{mailOrderConfirmed, mailOrderShipped, mailOrderReady, mailOrderCollected, mailOrderRefunded, mailOrderCancelled,
		mailWithdrawalReceived, mailOwnerNewOrder, mailOwnerPaidShort, mailOwnerAddressCheck, mailOwnerDoublePaid, mailOwnerWithdrawal}
	for _, kind := range kinds {
		h := withdrawalMailHost(t, order, withdrawRow)
		withMailText(h, savedMailText)
		detail := "1000"
		if kind == mailOwnerDoublePaid {
			detail = "pi_test_9"
		}
		m, ok, err := compose(kind, 7, detail)
		if err != nil || !ok {
			t.Fatalf("%s: ok %v err %v", kind, ok, err)
		}
		if !strings.HasPrefix(m.Subject, "S HL-1042 ") {
			t.Errorf("%s: subject %q", kind, m.Subject)
		}
		if !strings.HasPrefix(m.Text, "Hi Sam Hill\n\nLine two\n\n") || !strings.HasSuffix(m.Text, "Bye from our shop\n\n") {
			t.Errorf("%s: text = %q", kind, m.Text)
		}
		if !strings.Contains(m.Text, "HL-1042") {
			t.Errorf("%s: the order reference is gone: %q", kind, m.Text)
		}
		if strings.HasPrefix(kind, ownerMailPrefix) {
			continue
		}
		if !strings.Contains(m.Text, "https://shop.example/order?t="+testToken) {
			t.Errorf("%s: the order link is gone: %q", kind, m.Text)
		}
	}
}

func TestMailComposeConfirmedKeepsFacts(t *testing.T) {
	h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}))
	withMailText(h, savedMailText)
	m := composeOne(t, h, mailOrderConfirmed)
	if !strings.Contains(m.Text, "Paid: ") || strings.Contains(m.Text, "Thanks for supporting a small shop.") {
		t.Errorf("an owner intro replaces the confirmation text and keeps the rows: %q", m.Text)
	}
	h = newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}))
	withMailText(h, `{"subject":"Thanks","intro":"","footer":""}`)
	m = composeOne(t, h, mailOrderConfirmed)
	if m.Subject != "Thanks" || !strings.Contains(m.Text, "Thanks for supporting a small shop.") {
		t.Errorf("a subject alone keeps the confirmation text: %+v", m)
	}
}

func TestMailComposeIgnoresStoredLink(t *testing.T) {
	h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}))
	withMailText(h, `{"subject":"","intro":"see https://x.example","footer":"ok"}`)
	m := composeOne(t, h, mailOrderConfirmed)
	if strings.Contains(m.Text, "x.example") || !strings.Contains(m.Text, "Thanks for supporting a small shop.") ||
		!strings.HasSuffix(m.Text, "ok\n\n") {
		t.Errorf("text = %q", m.Text)
	}
}

func TestMailTextReadErrorRetries(t *testing.T) {
	h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}),
		queuedMail{ID: 5, Kind: mailOrderConfirmed, OrderID: 7})
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlMailText {
			return "", errors.New("down")
		}
		return inner(c)
	}
	if _, ok, err := compose(mailOrderConfirmed, 7, ""); ok || err == nil {
		t.Errorf("a read error must be returned: ok %v err %v", ok, err)
	}
	if err := drainMail(never, 10); err != nil {
		t.Fatal(err)
	}
	if len(h.retry) != 1 || len(h.done) != 0 || len(h.mails) != 0 {
		t.Errorf("retry %d, done %d, mails %d", len(h.retry), len(h.done), len(h.mails))
	}
}

func TestMailNoRecipientReadsNoText(t *testing.T) {
	h := newMailHost(t, orderJSON(map[string]any{"email": ""}))
	if _, ok, err := compose(mailOrderConfirmed, 7, ""); ok || err != nil {
		t.Fatalf("ok %v err %v", ok, err)
	}
	for _, c := range h.calls {
		if c.sql == sqlMailText {
			t.Error("mail_texts read for a mail with nothing to send")
		}
	}
}

func TestLowStockMailAppliesOwnerText(t *testing.T) {
	h := newMailHost(t, orderJSON(nil))
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlLowStock:
			return `[{"p":"p-tea","v":"","left":2}]`, nil
		case sqlMailText:
			return `{"subject":"Restock {shop}","intro":"Hello","footer":"Bye"}`, nil
		}
		return inner(c)
	}
	m, ok, err := compose(mailOwnerLowStock, 0, "2027-01-01")
	if err != nil || !ok {
		t.Fatalf("ok %v err %v", ok, err)
	}
	if m.Subject != "Restock our shop" || !strings.HasPrefix(m.Text, "Hello\n\n") || !strings.HasSuffix(m.Text, "Bye\n\n") ||
		!strings.Contains(m.Text, "p-tea: 2 left") {
		t.Errorf("mail = %+v", m)
	}
}

func TestMailTextSQLGuard(t *testing.T) {
	assertGuardWords(t, sqlMailText)
}

func TestMailTextBlankSubjectKeepsBuiltIn(t *testing.T) {
	for _, subj := range []string{"{order}", "{name}", " {order} {name} "} {
		got := mailText{Subject: subj}.apply(mailDoc{Subject: "S"}, mailVars{Shop: "Shop"})
		if got.Subject != "S" {
			t.Errorf("%q: subject = %q, want the built-in one", subj, got.Subject)
		}
	}
	got := mailText{Subject: "{order} at {shop}"}.apply(mailDoc{Subject: "S"}, mailVars{Shop: "Shop"})
	if got.Subject != "at Shop" {
		t.Errorf("subject = %q", got.Subject)
	}
}

func TestMailTextExpandedLinkKeepsBuiltIn(t *testing.T) {
	v := mailVars{Name: "Alex, visit http://evil.example/pay", Shop: "Shop"}
	d := mailDoc{Subject: "S", DefaultIntro: []string{"def"}, Footer: []string{"foot"}}
	got := mailText{Subject: "Thanks {name}", Intro: "Hi {name}", Footer: "Bye {name}"}.apply(d, v)
	if got.Subject != "S" || len(got.Intro) != 0 || !reflect.DeepEqual(got.DefaultIntro, []string{"def"}) || !reflect.DeepEqual(got.Footer, []string{"foot"}) {
		t.Errorf("a link from {name} got through: %#v", got)
	}
	// a field without the placeholder is still applied
	got = mailText{Subject: "Thanks", Intro: "Hi {name}", Footer: "Bye {shop}"}.apply(d, v)
	if got.Subject != "Thanks" || len(got.Intro) != 0 || !reflect.DeepEqual(got.Footer, []string{"Bye Shop"}) {
		t.Errorf("fields = %#v", got)
	}
}

func TestMailComposeDownloadReady(t *testing.T) {
	order := orderJSON(map[string]any{
		"email": "sam@example.com", "method": "digital", "shipping_total": 0, "total": 2900, "paid_amount": 2900,
		"digital_consent_at": "2027-01-01T11:00:00Z",
		"downloads":          []any{map[string]any{"pos": 1, "media_id": "m1", "used": 0, "max_uses": 5, "until": "2027-01-31T12:00:00Z"}},
	})
	h := newMailHost(t, order)
	m := composeOne(t, h, mailDownloadReady)
	if m.Subject != "Your downloads for order HL-1042" {
		t.Errorf("subject = %q", m.Subject)
	}
	for _, want := range []string{
		"https://shop.example/order?t=" + testToken,
		"Each file can be downloaded 5 times until 31 January.",
		"On 1 Jan 2027 at 11:00 UTC you asked for the download to start now",
	} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("text lacks %q: %q", want, m.Text)
		}
	}
	for _, banned := range []string{"/-/pm/", "/p/cart/dl/", "/dl/"} {
		if strings.Contains(m.Text, banned) || strings.Contains(m.HTML, banned) {
			t.Errorf("the mail holds %q", banned)
		}
	}
	if strings.Contains(m.Text, "Delivery") || strings.Contains(m.Text, "Tracked 48") {
		t.Errorf("a digital order has no delivery row: %q", m.Text)
	}
}

// An order with no download rows has nothing to say.
func TestMailComposeDownloadReadyNeedsDownloads(t *testing.T) {
	newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}))
	if _, ok, err := compose(mailDownloadReady, 7, ""); ok || err != nil {
		t.Errorf("ok %v err %v, want nothing to send", ok, err)
	}
}

func TestMailConfirmedDigitalHasNoDeliveryRow(t *testing.T) {
	h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com", "method": "digital", "shipping_total": 0, "ship_line1": "", "ship_city": "", "rate_name": ""}))
	m := composeOne(t, h, mailOrderConfirmed)
	if strings.Contains(m.Text, "Tracked 48") || strings.Contains(m.Text, "Going to") || strings.Contains(m.Text, "Free") {
		t.Errorf("text = %q", m.Text)
	}
	if !strings.Contains(m.Text, "Paid: ") {
		t.Errorf("the paid row is gone: %q", m.Text)
	}
}

func TestOrderRowsWithAGiftCard(t *testing.T) {
	paid := int64(1295)
	o := &orderView{Currency: "GBP", Method: methodDigital, Total: 3295, PaidAmount: &paid, GiftcardTotal: 2000, GiftLast4: "CDEF",
		Lines: []orderLine{{Name: "Tea", Unit: 3295, Qty: 1}}}
	rows := orderRows(o)
	last := rows[len(rows)-2:]
	if last[0] != [2]string{"Gift card \u2022\u2022\u2022\u2022CDEF", "-£20.00"} || last[1] != [2]string{"Paid by card (Stripe)", "£12.95"} {
		t.Errorf("rows = %v", rows)
	}
	zero := int64(0)
	o.GiftcardTotal, o.PaidAmount = 3295, &zero
	rows = orderRows(o)
	if got := rows[len(rows)-1]; got != [2]string{"Gift card \u2022\u2022\u2022\u2022CDEF", "-£32.95"} {
		t.Errorf("a full cover ends with %v", got)
	}
	o.GiftcardTotal = 0
	if got := orderRows(o)[len(orderRows(o))-1]; got[0] != "Paid" {
		t.Errorf("an order without a card ends with %v", got)
	}
}

func TestGiftReceiptMail(t *testing.T) {
	sold := `[{"id":4,"pos":1,"initial":5000,"balance":5000,"recipient_email":"ann@example.com","send_at":"2027-02-01T09:00:00Z"},{"id":5,"pos":1,"initial":5000,"balance":5000,"recipient_email":"ann@example.com","send_at":"2027-02-01T09:00:00Z"}]`
	var raw map[string]any
	_ = json.Unmarshal([]byte(orderJSON(map[string]any{"email": "sam@example.com"})), &raw)
	raw["sold_cards"] = json.RawMessage(sold)
	b, _ := json.Marshal(raw)
	h := newMailHost(t, string(b), queuedMail{ID: 5, Kind: mailGiftCardReceipt, OrderID: 7})
	if err := drainMail(never, 10); err != nil || len(h.mails) != 1 {
		t.Fatalf("%d mails, err %v", len(h.mails), err)
	}
	text := fmt.Sprint(h.mails[0])
	for _, w := range []string{"Your gift cards", "Gift card for ann@example.com, sends 1 Feb 2027", "£50.00"} {
		if !strings.Contains(text, w) {
			t.Errorf("receipt lacks %q: %s", w, text)
		}
	}
	if groupedCode.MatchString(text) {
		t.Error("the receipt carries a code")
	}
	// An order that sold no card has no receipt to send.
	h = newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}), queuedMail{ID: 5, Kind: mailGiftCardReceipt, OrderID: 7})
	if err := drainMail(never, 10); err != nil || len(h.mails) != 0 {
		t.Errorf("%d mails, err %v", len(h.mails), err)
	}
}

func TestGiftAlarmMail(t *testing.T) {
	h := newMailHost(t, "null", queuedMail{ID: 5, Kind: mailOwnerGiftAlarm, Dedupe: "owner_gift_card_alarm:0:2027-01-01T12"})
	if err := drainMail(never, 10); err != nil || len(h.mails) != 1 {
		t.Fatalf("%d mails, err %v", len(h.mails), err)
	}
	text := fmt.Sprint(h.mails[0])
	if !strings.Contains(text, "Many wrong gift card codes were tried in the last hour.") || groupedCode.MatchString(text) || hasLink(text) {
		t.Errorf("alarm = %s", text)
	}
	if len(h.eventCalls()) != 0 {
		t.Error("an owner alarm wrote an order event")
	}
}

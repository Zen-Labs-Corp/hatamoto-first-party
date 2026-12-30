package main

import (
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const mailSettings = `{"currency":"GBP","order_prefix":"HL-","owner_email":"owner@example.com","confirmation_text":"Thanks for supporting a small shop.",` +
	`"stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `"}`

// mailHost answers the queue and the order read. queue is the entries still
// to claim; each claim pops one.
type mailHostT struct {
	*coHostT
	queue []queuedMail
	done  []int64 // ids deleted
	retry []call
}

func newMailHost(t *testing.T, order string, queue ...queuedMail) *mailHostT {
	h := &mailHostT{coHostT: newCoHost(t), queue: queue}
	h.settings = mailSettings
	h.order = order
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlClaimMail:
			if len(h.queue) == 0 {
				return "null", nil
			}
			q := h.queue[0]
			h.queue = h.queue[1:]
			b, _ := json.Marshal(q)
			return string(b), nil
		case sqlMailDone:
			h.done = append(h.done, c.args[0].(int64))
			return "null", nil
		case sqlMailRetry:
			h.retry = append(h.retry, c)
			return "null", nil
		}
		return inner(c)
	}
	return h
}

func never() bool { return false }

func TestMailClaimStatement(t *testing.T) {
	h := newMailHost(t, orderJSON(nil))
	if err := drainMail(never, 5); err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != 1 || h.calls[0].sql != sqlClaimMail {
		t.Fatalf("calls = %+v", h.calls)
	}
	// One statement: the lease moves next_at and skips what another drain holds.
	for _, w := range []string{"FOR UPDATE SKIP LOCKED", "UPDATE mail_queue", "RETURNING"} {
		if !strings.Contains(sqlClaimMail, w) {
			t.Errorf("claim lacks %q", w)
		}
	}
	if h.calls[0].args[0] != stamp(now()) || h.calls[0].args[1] != int64(120) {
		t.Errorf("args = %v", h.calls[0].args)
	}
	for _, s := range []string{sqlClaimMail, sqlMailDone, sqlMailRetry} {
		assertGuardWords(t, s)
	}
}

func TestMailSuccessDeletes(t *testing.T) {
	h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}),
		queuedMail{ID: 5, Kind: mailOrderConfirmed, OrderID: 7}, queuedMail{ID: 6, Kind: mailOwnerNewOrder, OrderID: 7})
	if err := drainMail(never, 10); err != nil {
		t.Fatal(err)
	}
	if len(h.mails) != 2 || len(h.done) != 2 || h.done[0] != 5 || h.done[1] != 6 {
		t.Errorf("%d mails, deleted %v", len(h.mails), h.done)
	}
}

func TestMailStopsAndBacksOff(t *testing.T) {
	for _, code := range []string{sdk.ErrRateLimited, sdk.ErrUnavailable} {
		h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}),
			queuedMail{ID: 5, Kind: mailOrderConfirmed, OrderID: 7}, queuedMail{ID: 6, Kind: mailOwnerNewOrder, OrderID: 7})
		h.fakeHost.t = t
		orig := callHost
		callHost = func(fn string, args, out any) error {
			if fn == sdk.FnMailSend {
				return &sdk.HostError{Code: code}
			}
			return orig(fn, args, out)
		}
		if err := drainMail(never, 10); err != nil {
			t.Fatal(err)
		}
		callHost = orig
		if len(h.done) != 0 || len(h.retry) != 0 || len(h.queue) != 1 {
			t.Errorf("%s: deleted %v, retried %d, %d left: the drain must stop and leave the lease", code, h.done, len(h.retry), len(h.queue))
		}
	}

	h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}),
		queuedMail{ID: 5, Kind: mailOrderConfirmed, OrderID: 7, Attempts: 2}, queuedMail{ID: 6, Kind: mailOrderConfirmed, OrderID: 7, Attempts: 9})
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnMailSend {
			return errors.New("refused")
		}
		return orig(fn, args, out)
	}
	defer func() { callHost = orig }()
	if err := drainMail(never, 10); err != nil {
		t.Fatal(err)
	}
	// 5 minutes doubled twice: 20 minutes; the tenth failure drops the entry.
	if len(h.retry) != 1 || h.retry[0].args[0] != int64(5) || h.retry[0].args[1] != "2027-01-01T12:20:00Z" {
		t.Errorf("retry = %+v", h.retry)
	}
	if len(h.done) != 1 || h.done[0] != 6 {
		t.Errorf("deleted %v", h.done)
	}
}

func TestMailDropsWhatCannotBeSent(t *testing.T) {
	// unknown kind, no customer email.
	h := newMailHost(t, orderJSON(nil),
		queuedMail{ID: 1, Kind: "order_unknown", OrderID: 7}, queuedMail{ID: 2, Kind: mailOrderConfirmed, OrderID: 7})
	if err := drainMail(never, 10); err != nil {
		t.Fatal(err)
	}
	if len(h.mails) != 0 || len(h.done) != 2 {
		t.Errorf("%d mails, deleted %v", len(h.mails), h.done)
	}
	if len(h.logs) == 0 || !strings.Contains(h.logs[0], "mail_kind") {
		t.Errorf("logs = %v", h.logs)
	}
	// D9: an owner mail without an owner email.
	h = newMailHost(t, orderJSON(nil), queuedMail{ID: 3, Kind: mailOwnerNewOrder, OrderID: 7})
	h.settings = `{"currency":"GBP"}`
	if err := drainMail(never, 10); err != nil {
		t.Fatal(err)
	}
	if len(h.mails) != 0 || len(h.done) != 1 {
		t.Errorf("%d mails, deleted %v", len(h.mails), h.done)
	}
	// An order that is gone.
	h = newMailHost(t, "null", queuedMail{ID: 4, Kind: mailOrderConfirmed, OrderID: 7})
	if err := drainMail(never, 10); err != nil || len(h.mails) != 0 || len(h.done) != 1 {
		t.Errorf("err %v, %d mails, deleted %v", err, len(h.mails), h.done)
	}
}

func TestMailHostErrorKeepsTheEntry(t *testing.T) {
	h := newMailHost(t, orderJSON(nil), queuedMail{ID: 4, Kind: mailOrderConfirmed, OrderID: 7})
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlOrderByID {
			return "", errors.New("down")
		}
		return inner(c)
	}
	_ = drainMail(never, 10)
	if len(h.done) != 0 || len(h.retry) != 1 {
		t.Errorf("deleted %v, retried %d", h.done, len(h.retry))
	}
}

// TestMailCronRateLimitedDrain: while the host limits order mail, the tick sends
// what the allowance covers and runs no recovery or review mail; the next tick,
// with the limit lifted, sends the rest and then runs recovery.
func TestMailCronRateLimitedDrain(t *testing.T) {
	var queue []queuedMail
	for id := int64(1); id <= 6; id++ {
		queue = append(queue, queuedMail{ID: id, Kind: mailOrderConfirmed, OrderID: 7})
	}
	h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}), queue...)
	orig := callHost
	defer func() { callHost = orig }()
	allowance, sent := 3, 0
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnMailSend {
			if sent >= allowance {
				return &sdk.HostError{Code: sdk.ErrRateLimited}
			}
			sent++
		}
		return orig(fn, args, out)
	}
	recoveryCalls := func() int {
		n := 0
		for _, c := range h.calls {
			if c.sql == sqlRecoveryCounts {
				n++
			}
		}
		return n
	}
	mailCron(mailBudget)
	if sent != 3 || len(h.done) != 3 || h.done[0] != 1 || h.done[1] != 2 || h.done[2] != 3 || len(h.retry) != 0 || len(h.queue) != 2 {
		t.Errorf("sent %d, deleted %v, retried %d, %d left", sent, h.done, len(h.retry), len(h.queue))
	}
	if n := recoveryCalls(); n != 0 {
		t.Errorf("recovery ran %d times while order mail was limited", n)
	}
	allowance = 100
	mailCron(mailBudget)
	if sent != 5 || len(h.done) != 5 || len(h.queue) != 0 {
		t.Errorf("second tick: sent %d, deleted %v, %d left", sent, h.done, len(h.queue))
	}
	if recoveryCalls() == 0 {
		t.Error("recovery did not run once the queue was drained")
	}
}

func TestMailCronFailsOpen(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret detail"}
	}
	mailCron(mailBudget)
	// The drain and the recovery step each log one line, both without the message.
	if len(h.logs) != 2 || !strings.Contains(h.logs[0], sdk.ErrUnavailable) || !strings.Contains(h.logs[1], sdk.ErrUnavailable) || strings.Contains(strings.Join(h.logs, " "), "secret") {
		t.Errorf("logs = %v", h.logs)
	}
}

func composeOne(t *testing.T, h *mailHostT, kind string) outMail {
	t.Helper()
	m, ok, err := compose(kind, 7, "")
	if err != nil || !ok {
		t.Fatalf("compose %s: ok %v err %v", kind, ok, err)
	}
	return m
}

func TestMailComposeDoublePaidNamesTheIntent(t *testing.T) {
	h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}))
	m, ok, err := compose(mailOwnerDoublePaid, 7, "pi_test_9")
	if err != nil || !ok {
		t.Fatalf("compose: ok %v err %v", ok, err)
	}
	_ = h
	if !strings.Contains(m.Subject, "HL-1042") || !strings.Contains(m.Text, "pi_test_9") || !strings.Contains(m.Text, "not refunded automatically") {
		t.Errorf("%q %q", m.Subject, m.Text)
	}
	if got := (queuedMail{Kind: mailOwnerDoublePaid, Dedupe: "owner_double_paid:7:pi_test_9"}).detail(); got != "pi_test_9" {
		t.Errorf("detail %q", got)
	}
}

func TestMailComposeConfirmed(t *testing.T) {
	h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}))
	m := composeOne(t, h, mailOrderConfirmed)
	if m.To != "sam@example.com" || m.Subject != "Your order HL-1042" {
		t.Errorf("to %q subject %q", m.To, m.Subject)
	}
	want := "Thank you, Sam. Your order is in.\n\nOrder HL-1042 is paid.\n\n" +
		"Waffle tea towel, Moss: £14.00\nSmoked sea salt × 2: £15.00\nTracked 48: £3.95\nPaid: £32.95\n\n" +
		"Going to 12 Elm Road, Leeds. We'll email the tracking link when it leaves the shop.\n\n" +
		"Thanks for supporting a small shop.\n\n" +
		"Your order: https://shop.example/order?t=" + testToken + "\n"
	if m.Text != want {
		t.Errorf("text:\n%s\nwant:\n%s", m.Text, want)
	}
	if !strings.Contains(m.HTML, `<a href="https://shop.example/order?t=`+testToken+`">`) {
		t.Errorf("html = %s", m.HTML)
	}
	for _, s := range []string{coKey, coHook} {
		if strings.Contains(m.Text+m.HTML+m.Subject, s) {
			t.Error("a secret is in the mail")
		}
	}
}

func TestMailComposePickup(t *testing.T) {
	h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com", "method": "collection", "shipping_total": 0, "total": 2900, "paid_amount": 2900,
		"pickup": map[string]any{"name": "Harrow Lane", "address": "14 Harrow Lane", "hours": "9-5", "instructions": "Ask at the till"}}))
	m := composeOne(t, h, mailOrderConfirmed)
	for _, w := range []string{"Collect from Harrow Lane: free\n", "Collect from: Harrow Lane, 14 Harrow Lane, 9-5, Ask at the till.\n", "Paid: £29.00\n"} {
		if !strings.Contains(m.Text, w) {
			t.Errorf("text lacks %q:\n%s", w, m.Text)
		}
	}
}

func TestMailComposeOwner(t *testing.T) {
	h := newMailHost(t, orderJSON(map[string]any{"name": "Sam Hill"}))
	m := composeOne(t, h, mailOwnerNewOrder)
	if m.To != "owner@example.com" || m.Subject != "New order HL-1042 from Sam Hill" || !strings.HasPrefix(m.Text, "Order HL-1042 is paid.\n\n") {
		t.Errorf("new order = %+v", m)
	}
	m = composeOne(t, h, mailOwnerPaidShort)
	if m.Text != "Order HL-1042 is paid, but stock ran out. Refund or back-order.\n\n"+
		"Waffle tea towel, Moss: £14.00\nSmoked sea salt × 2: £15.00\nTracked 48: £3.95\nPaid: £32.95\n\n" {
		t.Errorf("paid short text = %q", m.Text)
	}
	m = composeOne(t, h, mailOwnerAddressCheck)
	if m.Text != "Order HL-1042 is paid, but the delivery address is outside the regions this delivery zone serves. Refund it or offer collection.\n\n" {
		t.Errorf("address check text = %q", m.Text)
	}
}

func TestMailSubjectIsOneLine(t *testing.T) {
	h := newMailHost(t, orderJSON(map[string]any{"name": "Sam\r\nBcc: evil@example.com"}))
	m := composeOne(t, h, mailOwnerNewOrder)
	if strings.ContainsAny(m.Subject, "\r\n") {
		t.Errorf("subject = %q", m.Subject)
	}
	if err := sendMail(outMail{To: "owner@example.com", Subject: "a\nb\r\nc"}); err != nil {
		t.Fatal(err)
	}
	if got := h.mails[0]["subject"]; got != "a b  c" {
		t.Errorf("sent subject = %q", got)
	}
	long := strings.Repeat("é", 300)
	_ = sendMail(outMail{To: "owner@example.com", Subject: long})
	if n := len(h.mails[1]["subject"].(string)); n != maxSubject {
		t.Errorf("%d bytes", n)
	}
	// 3-byte runes: the cut falls inside a rune and walks back to its start
	_ = sendMail(outMail{To: "owner@example.com", Subject: strings.Repeat("日", 100)})
	if got := h.mails[2]["subject"].(string); len(got) != 198 || !utf8.ValidString(got) {
		t.Errorf("subject = %d bytes, valid %v", len(got), utf8.ValidString(got))
	}
}

// A5: the whole path with signed test-event fixtures: checkout, the session
// form, a signed completed event, the order page, the queued mail, a replay,
// and a wrong token.
type shopState struct {
	status string
	number int64
	email  string
	queue  []queuedMail
	sold   int
}

func TestA5CheckoutToPaidOrderAndMail(t *testing.T) {
	h := newCoHost(t, cl("p1", "moss", 1))
	st := &shopState{status: "pending"}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlOrderByToken:
			if c.args[0] != testToken {
				return "null", nil
			}
			fallthrough
		case sqlOrderByID:
			var o map[string]any
			_ = json.Unmarshal([]byte(coOrder(st.status, "held", "2027-01-01T12:31:00Z", 1)), &o)
			o["stripe_session_id"] = "cs_test_new"
			if st.status == "paid" {
				o["hold_state"] = "sold"
				o["number"], o["email"], o["name"] = st.number, st.email, "Pat Buyer"
				o["ship_line1"], o["ship_city"], o["paid_amount"] = "1 High St", "Leeds", 1795
			}
			b, _ := json.Marshal(o)
			return string(b), nil
		case sqlEventSeen:
			return strconv.FormatBool(st.sold > 0), nil
		case sqlZoneRegions:
			return `[]`, nil
		case sellSQL:
			if st.status == "paid" {
				return `{"outcome":null}`, nil
			}
			st.status, st.number, st.email = "paid", 1042, c.args[4].(string)
			st.sold++
			var kinds []string
			_ = json.Unmarshal([]byte(c.args[15].(string)), &kinds)
			for i, k := range kinds {
				st.queue = append(st.queue, queuedMail{ID: int64(i + 1), Kind: k, OrderID: 7})
			}
			return `{"outcome":"sold"}`, nil
		case sqlClaimMail:
			if len(st.queue) == 0 {
				return "null", nil
			}
			b, _ := json.Marshal(st.queue[0])
			st.queue = st.queue[1:]
			return string(b), nil
		}
		return inner(c)
	}
	h.settings = mailSettings

	// Checkout opens the payment session.
	res := postCheckout(t, payForm("confirm_0", "1", "price", "1", "total", "1"))
	if res.Status != 303 || len(h.fetches) != 1 {
		t.Fatalf("checkout: status %d, %d provider calls", res.Status, len(h.fetches))
	}
	form, _ := url.ParseQuery(h.fetches[0]["body"].(string))
	if form.Get("client_reference_id") != testToken || form.Get("success_url") != "https://shop.example/order?t="+testToken+"&new=1" {
		t.Fatalf("session form = %v", form)
	}

	// The order page before payment.
	if html := orderHTML(t, orderIn(testToken, "new", "1")); !strings.Contains(html, "We are confirming your payment") {
		t.Errorf("pending page:\n%s", html)
	}

	// The signed completed event books the payment.
	body := event("evt_a5", "checkout.session.completed", "paid", ship(shipNew, "", "LS1 1AA", "GB"))
	body = strings.ReplaceAll(body, "cs_test_new1", "cs_test_new")
	ts := strconv.FormatInt(now().Unix(), 10)
	req := hookRequest(body, "t="+ts+",v1="+sign(coHook, ts, body))
	if code, _ := postHook(t, req); code != 200 {
		t.Fatalf("webhook status %d", code)
	}
	if st.status != "paid" || st.email != "buyer@example.com" {
		t.Fatalf("state = %+v", st)
	}

	// The order page shows Paid; a wrong token is not found.
	html := orderHTML(t, orderIn(testToken, "new", "1"))
	wantAll(t, html, "Order HL-1042 · paid", "Thank you, Pat.", "Paid £17.95", "Going to 1 High St, Leeds.")
	bad := runFilter(t, orderIn(strings.Repeat("0", 32)))
	if len(bad.Blocks) != 1 || !strings.Contains(renderSection(t, bad.Blocks[0].Type, bad.Blocks[0].Content), "Order not found.") {
		t.Errorf("wrong token: %+v", bad.Blocks)
	}

	// A replay of the same event books nothing more.
	if code, _ := postHook(t, req); code != 200 || st.sold != 1 {
		t.Errorf("replay: status %d, %d sales", code, st.sold)
	}

	// The queue drains: the customer once, the owner once.
	if err := drainMail(never, 10); err != nil {
		t.Fatal(err)
	}
	if len(h.mails) != 2 || len(st.queue) != 0 {
		t.Fatalf("%d mails sent, %d queued", len(h.mails), len(st.queue))
	}
	if to := h.mails[0]["to"].([]string); len(to) != 1 || to[0] != "buyer@example.com" {
		t.Errorf("customer mail to %v", to)
	}
	if !strings.Contains(h.mails[0]["text"].(string), "https://shop.example/order?t="+testToken) {
		t.Errorf("customer mail has no order link: %v", h.mails[0]["text"])
	}
	if to := h.mails[1]["to"].([]string); to[0] != "owner@example.com" {
		t.Errorf("owner mail to %v", to)
	}
}

// withdrawalMailHost serves the order and a stored withdrawal row ("" none).
func withdrawalMailHost(t *testing.T, order map[string]any, row string) *mailHostT {
	h := newMailHost(t, orderJSON(order))
	h.settings = strings.Replace(mailSettings, `"currency":"GBP",`, `"currency":"GBP","return_address":"Returns, 9 Dock Road",`, 1)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlWithdrawalOf {
			if row == "" {
				return "null", nil
			}
			return row, nil
		}
		return inner(c)
	}
	return h
}

func TestMailComposeWithdrawalReceived(t *testing.T) {
	h := withdrawalMailHost(t, map[string]any{"email": "sam@example.com"}, withdrawRow)
	m := composeOne(t, h, mailWithdrawalReceived)
	want := "We received your withdrawal from order HL-1042 on 15 Dec 2026 at 14:03 UTC.\n\n" +
		"Waffle tea towel, Moss: £14.00\n\n" +
		"Please send the items back within 14 days to Returns, 9 Dock Road.\n\n" +
		"We refund within 14 days of receiving them, to your card.\n\n" +
		"Your order: https://shop.example/order?t=" + testToken + "&w=done\n"
	if m.To != "sam@example.com" || m.Subject != "Withdrawal received: order HL-1042" || m.Text != want {
		t.Errorf("mail = %+v\nwant text:\n%s", m, want)
	}
	// The page prints the same instant for the same row.
	var row withdrawal
	if err := jsonInto(withdrawRow, &row); err != nil || !strings.Contains(m.Text, receiptTime(row.RequestedAt)) {
		t.Errorf("row %+v: %v", row, err)
	}
}

func TestMailComposeOwnerWithdrawal(t *testing.T) {
	h := withdrawalMailHost(t, map[string]any{"email": "sam@example.com"}, withdrawRow)
	m := composeOne(t, h, mailOwnerWithdrawal)
	want := "A withdrawal for order HL-1042 was received on 15 Dec 2026 at 14:03 UTC. Refund it from the order once the items are back.\n\n" +
		"Waffle tea towel, Moss: £14.00\n\n"
	if m.To != "owner@example.com" || m.Subject != "Withdrawal received HL-1042" || m.Text != want {
		t.Errorf("mail = %+v", m)
	}
}

func TestMailComposeWithdrawalNoRow(t *testing.T) {
	h := withdrawalMailHost(t, map[string]any{"email": "sam@example.com"}, "")
	for _, kind := range []string{mailWithdrawalReceived, mailOwnerWithdrawal} {
		if _, ok, err := compose(kind, 7, ""); ok || err != nil {
			t.Errorf("%s without a row: ok %v err %v", kind, ok, err)
		}
	}
	_ = h
}

func TestMailComposeWithdrawalAnonymised(t *testing.T) {
	withdrawalMailHost(t, map[string]any{"email": "", "name": "", "anonymised_at": "2026-12-30T00:00:00Z"}, withdrawRow)
	if _, ok, err := compose(mailWithdrawalReceived, 7, ""); ok || err != nil {
		t.Errorf("customer mail of an anonymised order: ok %v err %v", ok, err)
	}
}

func TestMailComposeWithdrawalEscapesBuyerText(t *testing.T) {
	h := withdrawalMailHost(t, map[string]any{"email": "sam@example.com", "lines": []any{
		map[string]any{"pos": 1, "product_id": "p1", "name": "<b>Tea</b>", "unit_amount": 1400, "qty": 1}}}, withdrawRow)
	h.settings = strings.Replace(h.settings, "Returns, 9 Dock Road", "<i>Dock</i> Road", 1)
	m := composeOne(t, h, mailWithdrawalReceived)
	if strings.Contains(m.HTML, "<b>") || strings.Contains(m.HTML, "<i>") {
		t.Errorf("html = %s", m.HTML)
	}
}

func TestMailComposeWithdrawalReadError(t *testing.T) {
	h := withdrawalMailHost(t, nil, withdrawRow)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlWithdrawalOf {
			return "", errors.New("db down")
		}
		return inner(c)
	}
	if _, ok, err := compose(mailWithdrawalReceived, 7, ""); ok || err == nil {
		t.Errorf("a read error must retry: ok %v err %v", ok, err)
	}
}

var customerKinds = []string{mailOrderShipped, mailOrderReady, mailOrderCollected, mailOrderRefunded, mailOrderCancelled}

func TestMailComposeCustomerKinds(t *testing.T) {
	pickup := map[string]any{"name": "Test Shop", "address": "1 Test Street", "hours": "Tue to Sat 10-4", "ready_text": "Bring the order number."}
	wantSubject := map[string]string{
		mailOrderShipped:   "Your order HL-1042 is on its way",
		mailOrderReady:     "Your order HL-1042 is ready to collect",
		mailOrderCollected: "Your order HL-1042 was collected",
		mailOrderRefunded:  "Refund for your order HL-1042",
		mailOrderCancelled: "Your order HL-1042 is cancelled",
	}
	for _, kind := range customerKinds {
		h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com", "pickup": pickup, "tracking_url": "https://track.example/t/9"}))
		m, ok, err := compose(kind, 7, "1000")
		if err != nil || !ok {
			t.Fatalf("%s: ok %v err %v", kind, ok, err)
		}
		_ = h
		if m.To != "sam@example.com" || m.Subject != wantSubject[kind] {
			t.Errorf("%s: to %q subject %q", kind, m.To, m.Subject)
		}
		// The only link is the buyer's own order link (and the tracking link),
		// and no secret is in the text.
		if !strings.Contains(m.Text, "https://shop.example/order?t="+testToken) {
			t.Errorf("%s: no order link: %s", kind, m.Text)
		}
		for _, s := range []string{coKey, coHook, "owner@example.com"} {
			if strings.Contains(m.Text+m.HTML+m.Subject, s) {
				t.Errorf("%s: %q is in the mail", kind, s)
			}
		}
	}
}

func TestMailComposeCustomerDetails(t *testing.T) {
	pickup := map[string]any{"name": "Test Shop", "address": "1 Test Street", "hours": "Tue to Sat 10-4", "ready_text": "Bring the order number."}
	newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com", "pickup": pickup, "tracking_url": "https://track.example/t/9"}))
	m, _, _ := compose(mailOrderShipped, 7, "")
	if !strings.Contains(m.Text, "Track your parcel: https://track.example/t/9") || !strings.Contains(m.Text, "Going to 12 Elm Road, Leeds") {
		t.Errorf("shipped: %s", m.Text)
	}
	m, _, _ = compose(mailOrderReady, 7, "")
	if !strings.Contains(m.Text, "Collect from: Test Shop, 1 Test Street, Tue to Sat 10-4.") || !strings.Contains(m.Text, "Bring the order number.") {
		t.Errorf("ready: %s", m.Text)
	}
	m, _, _ = compose(mailOrderRefunded, 7, "1000")
	if !strings.Contains(m.Text, "Refunded so far: £10.00 of £32.95") {
		t.Errorf("refunded: %s", m.Text)
	}
	m, _, _ = compose(mailOrderRefunded, 7, "")
	if strings.Contains(m.Text, "Refunded so far") {
		t.Errorf("refunded without an amount: %s", m.Text)
	}
	// A tracking link that is not http(s) is left out of the mail.
	newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com", "tracking_url": "javascript:alert(1)"}))
	m, _, _ = compose(mailOrderShipped, 7, "")
	if strings.Contains(m.Text+m.HTML, "javascript") || strings.Contains(m.Text, "Track your parcel") {
		t.Errorf("unsafe tracking link in the mail: %s", m.Text)
	}
}

func TestMailComposeCustomerKindsNeedARecipient(t *testing.T) {
	for _, kind := range customerKinds {
		newMailHost(t, orderJSON(nil)) // no email
		if _, ok, err := compose(kind, 7, ""); ok || err != nil {
			t.Errorf("%s without an email: ok %v err %v", kind, ok, err)
		}
		newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com", "anonymised_at": "2027-01-01T00:00:00Z"}))
		if _, ok, err := compose(kind, 7, ""); ok || err != nil {
			t.Errorf("%s on an anonymised order: ok %v err %v", kind, ok, err)
		}
		newMailHost(t, orderJSON(map[string]any{"email": "not an address"}))
		if _, ok, _ := compose(kind, 7, ""); ok {
			t.Errorf("%s to a bad address", kind)
		}
	}
	h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}), queuedMail{ID: 1, Kind: "order_unknown", OrderID: 7})
	if err := drainMail(never, 5); err != nil || len(h.mails) != 0 || len(h.done) != 1 {
		t.Errorf("unknown kind: err %v, %d mails, deleted %v", err, len(h.mails), h.done)
	}
}

func TestValidTrackingURL(t *testing.T) {
	cases := []struct {
		s    string
		want bool
	}{
		{"", true}, {"https://track.example/t/9?x=1", true}, {"http://track.example", false}, {"https://u:p@track.example", false}, {"https://u@track.example/t", false},
		{"javascript:x", false}, {"ftp://track.example/a", false}, {"https://", false}, {"/relative", false},
		{"https://track.example/a b", false}, {"https://track.example/a\nb", false}, {"https://track.example/a\x00b", false},
		{"https://track.example/" + strings.Repeat("a", 500), false},
		{"https://track.example/" + strings.Repeat("a", 470), true},
	}
	for _, c := range cases {
		if got := validTrackingURL(c.s); got != c.want {
			t.Errorf("validTrackingURL(%.40q) = %v, want %v", c.s, got, c.want)
		}
	}
}

func TestMailComposeTaxRowOnlyWhenExclusive(t *testing.T) {
	h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com", "tax_included": 659, "total": 3954, "paid_amount": 3954}))
	m := composeOne(t, h, mailOrderConfirmed)
	if !strings.Contains(m.Text, "Tracked 48: £3.95\nTax: £6.59\nPaid: £39.54\n") {
		t.Errorf("text:\n%s", m.Text)
	}
	h = newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com", "tax_included": 549}))
	if m := composeOne(t, h, mailOrderConfirmed); strings.Contains(m.Text, "Tax:") {
		t.Errorf("an inclusive order lists a Tax row:\n%s", m.Text)
	}
}

// eventCalls are the timeline writes the host saw.
func (h *mailHostT) eventCalls() []call {
	var out []call
	for _, c := range h.calls {
		if c.sql == sqlMailEvent {
			out = append(out, c)
		}
	}
	return out
}

func TestDrainWritesMailEventForCustomerKind(t *testing.T) {
	h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}),
		queuedMail{ID: 5, Kind: mailOrderConfirmed, OrderID: 7})
	if err := drainMail(never, 10); err != nil {
		t.Fatal(err)
	}
	ev := h.eventCalls()
	if len(h.mails) != 1 || len(ev) != 1 {
		t.Fatalf("%d mails, %d events", len(h.mails), len(ev))
	}
	if ev[0].args[0] != int64(7) || ev[0].args[2] != mailOrderConfirmed {
		t.Errorf("event args = %v, want order 7 and the kind", ev[0].args)
	}
	for _, a := range ev[0].args {
		if s, _ := a.(string); strings.Contains(s, "@") {
			t.Errorf("an event argument holds an address: %q", s)
		}
	}
	assertGuardWords(t, sqlMailEvent)

	// A mail that was not sent (no recipient) or failed leaves no event.
	h = newMailHost(t, orderJSON(map[string]any{"email": ""}), queuedMail{ID: 5, Kind: mailOrderConfirmed, OrderID: 7})
	if err := drainMail(never, 10); err != nil || len(h.eventCalls()) != 0 {
		t.Errorf("a dropped entry wrote %d events (err %v)", len(h.eventCalls()), err)
	}
	h = newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}), queuedMail{ID: 5, Kind: mailOrderConfirmed, OrderID: 7})
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnMailSend {
			return errors.New("refused")
		}
		return orig(fn, args, out)
	}
	defer func() { callHost = orig }()
	if err := drainMail(never, 10); err != nil || len(h.eventCalls()) != 0 {
		t.Errorf("a failed send wrote %d events (err %v)", len(h.eventCalls()), err)
	}
}

func TestDrainSkipsOwnerKindEvent(t *testing.T) {
	h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}),
		queuedMail{ID: 6, Kind: mailOwnerNewOrder, OrderID: 7})
	if err := drainMail(never, 10); err != nil {
		t.Fatal(err)
	}
	if len(h.mails) != 1 || len(h.eventCalls()) != 0 {
		t.Errorf("%d mails, %d events; an owner mail is not on the buyer's timeline", len(h.mails), len(h.eventCalls()))
	}
}

func TestDrainMailEventPerKind(t *testing.T) {
	order := map[string]any{"email": "sam@example.com"}
	customer := append([]string{mailOrderConfirmed, mailWithdrawalReceived}, customerKinds...)
	owner := []string{mailOwnerNewOrder, mailOwnerPaidShort, mailOwnerAddressCheck, mailOwnerDoublePaid, mailOwnerWithdrawal}
	for _, kind := range append(append([]string{}, customer...), owner...) {
		h := withdrawalMailHost(t, order, withdrawRow)
		h.queue = []queuedMail{{ID: 5, Kind: kind, OrderID: 7}}
		if err := drainMail(never, 10); err != nil {
			t.Fatal(err)
		}
		ev := h.eventCalls()
		if len(h.mails) != 1 {
			t.Errorf("%s: %d mails", kind, len(h.mails))
		}
		if strings.HasPrefix(kind, ownerMailPrefix) {
			if len(ev) != 0 {
				t.Errorf("%s: %d events, want none", kind, len(ev))
			}
			continue
		}
		if len(ev) != 1 || ev[0].args[2] != kind {
			t.Errorf("%s: events = %v, want exactly one for the kind", kind, ev)
		}
	}
}

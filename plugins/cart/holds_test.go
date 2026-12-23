package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func sampleOrder() newOrder {
	return newOrder{
		CartID: liveID, Token: goodToken, Method: "delivery", Country: "GB", Currency: "GBP",
		Items: 3000, Shipping: 495, Total: 3495, HoldUntil: now().Add(31 * time.Minute),
		Lines: []holdLine{
			{ProductID: "p1", VariantKey: "moss", Name: "Tea towel", Unit: 1000, Qty: 2},
			{ProductID: "p1", VariantKey: "moss", Name: "Tea towel", Unit: 1000, Qty: 1},
			{ProductID: "p2", Name: "Mug", Unit: 750, Qty: 1, NoWithdrawal: true},
		},
	}
}

func hostErrText(msg string) error { return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: msg} }

const stockCheckMsg = `database: new row for relation "stock" violates check constraint "stock_check"`

// answerWith makes the fake host answer every db call with cell.
func answerWith(h *fakeHost, cell string) {
	h.answer = func(call) (string, error) { return cell, nil }
}

func TestHoldStatementsAreSingleGuardedStatements(t *testing.T) {
	for name, sql := range map[string]string{
		"reserve": reserveSQL, "release": releaseStmt, "releaseCart": releaseCartStmt, "expire": expireStmt,
		"sell": sellSQL, "paidShort": paidShortSQL, "reHold": reHoldSQL,
	} {
		assertGuardWords(t, sql)
		if strings.Contains(sql, ";") || strings.Contains(sql, "%") {
			t.Errorf("%s: not a finished single statement: %.60q", name, sql)
		}
	}
}

func TestHoldSaleAndRestockWriteTheirMoves(t *testing.T) {
	for name, tc := range map[string]struct{ sql, reason string }{"sell": {sellSQL, "'sale'"}, "settle": {settleSQL, "'restock'"}} {
		if !strings.Contains(tc.sql, "INSERT INTO stock_moves") || !strings.Contains(tc.sql, tc.reason) {
			t.Errorf("%s: no stock move with reason %s", name, tc.reason)
		}
		assertGuardWords(t, tc.sql)
		if strings.Contains(tc.sql, ";") || strings.Contains(tc.sql, "%") {
			t.Errorf("%s: not a single statement", name)
		}
	}
}

func TestHoldReserveIsOneStatement(t *testing.T) {
	h := newFakeHost(t)
	answerWith(h, `{"id":42,"lines":3}`)
	id, err := reserveOrder(sampleOrder())
	if err != nil || id != 42 {
		t.Fatalf("id=%d err=%v", id, err)
	}
	if len(h.calls) != 1 {
		t.Fatalf("%d db calls, want exactly one", len(h.calls))
	}
	c := h.calls[0]
	if c.sql != reserveSQL || len(c.args) != 28 {
		t.Fatalf("sql ok=%v args=%d", c.sql == reserveSQL, len(c.args))
	}
	for _, want := range []string{"GROUP BY product_id, variant_key", "ORDER BY s.product_id, s.variant_key FOR UPDATE OF s", "INSERT INTO orders", "INSERT INTO order_lines", "UPDATE stock", "no_withdrawal"} {
		if !strings.Contains(c.sql, want) {
			t.Errorf("statement lacks %q", want)
		}
	}
	lines, _ := c.args[19].(string)
	for _, want := range []string{`"pos":1`, `"pos":2`, `"pos":3`, `"qty":2`, `"no_withdrawal":true`} {
		if !strings.Contains(lines, want) {
			t.Errorf("lines %s lack %s", lines, want)
		}
	}
	if c.args[0] != goodToken || c.args[17] != stamp(now()) || c.args[16] != stamp(now().Add(31*time.Minute)) {
		t.Errorf("args = %v", c.args)
	}
	if got := stampsOf(c.args); got != 2 {
		t.Errorf("%d time arguments", got)
	}
}

func stampsOf(args []any) int {
	n := 0
	for _, a := range args {
		if s, ok := a.(string); ok && strings.HasSuffix(s, "Z") && strings.Contains(s, "T") {
			n++
		}
	}
	return n
}

func TestHoldReserveShort(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", hostErrText(stockCheckMsg) }
	if _, err := reserveOrder(sampleOrder()); err != errShort {
		t.Errorf("CHECK refusal = %v, want errShort", err)
	}
	answerWith(h, `{"id":null,"lines":0}`)
	if _, err := reserveOrder(sampleOrder()); err != errShort {
		t.Errorf("no order = %v, want errShort", err)
	}
	h.answer = func(call) (string, error) {
		return "", hostErrText(`database: duplicate key value violates unique constraint "orders_token_key"`)
	}
	if _, err := reserveOrder(sampleOrder()); err == nil || err == errShort {
		t.Errorf("another refusal = %v, must not read as sold out", err)
	}
}

func TestHoldDeadlockRetriesOnce(t *testing.T) {
	h := newFakeHost(t)
	n := 0
	h.answer = func(call) (string, error) {
		n++
		if n == 1 {
			return "", hostErrText("database: deadlock detected")
		}
		return `{"id":7,"lines":1}`, nil
	}
	if id, err := reserveOrder(sampleOrder()); err != nil || id != 7 || len(h.calls) != 2 {
		t.Errorf("id=%d err=%v calls=%d", id, err, len(h.calls))
	}
	h2 := newFakeHost(t)
	h2.answer = func(call) (string, error) { return "", hostErrText("database: deadlock detected") }
	if _, err := reserveOrder(sampleOrder()); !deadlocked(err) || len(h2.calls) != 2 {
		t.Errorf("err=%v calls=%d, want the error after one retry", err, len(h2.calls))
	}
}

func TestHoldReleaseSessionMatch(t *testing.T) {
	h := newFakeHost(t)
	answerWith(h, `{"released":false}`)
	got, err := releaseHold(5, "cs_old")
	if err != nil || got {
		t.Errorf("replaced session released = %v, %v", got, err)
	}
	c := h.calls[0]
	if c.args[0] != int64(5) || c.args[1] != "cs_old" {
		t.Errorf("args = %v", c.args)
	}
	if !strings.Contains(c.sql, "hold_state = 'held'") || !strings.Contains(c.sql, "stripe_session_id = $2") {
		t.Errorf("release is not guarded by state and session: %s", c.sql)
	}
	answerWith(h, `{"released":true}`)
	if got, _ := releaseHold(5, ""); !got {
		t.Error("release without a session should report true when it released")
	}
}

func TestHoldReleaseCartAndExpire(t *testing.T) {
	h := newFakeHost(t)
	answerWith(h, `{"count":2,"sessions":["cs_1"]}`)
	s, err := releaseCartPending(liveID)
	if err != nil || len(s) != 1 || s[0] != "cs_1" {
		t.Errorf("sessions = %v %v", s, err)
	}
	e, err := expireHolds(50)
	if err != nil || e.Count != 2 || len(e.Sessions) != 1 {
		t.Errorf("expired = %+v %v", e, err)
	}
	c := h.calls[1]
	if c.args[0] != stamp(now()) || c.args[1] != 50 {
		t.Errorf("expire args = %v", c.args)
	}
	if !strings.Contains(c.sql, "FOR UPDATE SKIP LOCKED") || !strings.Contains(c.sql, "hold_until <= $1") {
		t.Errorf("expire statement: %s", c.sql)
	}
}

func TestHoldSellOutcomes(t *testing.T) {
	p := paidIn{OrderID: 9, Intent: "pi_1", Amount: 3495, Email: "a@b.c", OwnerMail: true}
	h := newFakeHost(t)
	for cell, want := range map[string]string{
		`{"outcome":"sold"}`: outcomeSold, `{"outcome":"late_sold"}`: outcomeLateSold, `{"outcome":null}`: outcomeNoop,
	} {
		answerWith(h, cell)
		if got, err := sellOrder(p); err != nil || got != want {
			t.Errorf("%s -> %q %v, want %q", cell, got, err, want)
		}
	}
	h.answer = func(call) (string, error) { return "", hostErrText(stockCheckMsg) }
	if _, err := sellOrder(p); err != errShort {
		t.Errorf("late sale without units = %v, want errShort", err)
	}
}

func TestHoldSellQueuesMailInTheSameStatement(t *testing.T) {
	h := newFakeHost(t)
	answerWith(h, `{"outcome":"sold"}`)
	p := paidIn{OrderID: 9, OwnerMail: true, AddressCheck: true}
	if _, err := sellOrder(p); err != nil {
		t.Fatal(err)
	}
	c := h.calls[0]
	for _, want := range []string{"INSERT INTO mail_queue", "ON CONFLICT (dedupe) DO NOTHING", "nextval('order_no')", "DELETE FROM cart_lines"} {
		if !strings.Contains(c.sql, want) {
			t.Errorf("sell lacks %q", want)
		}
	}
	if kinds := c.args[15]; kinds != `["order_confirmed","owner_new_order","owner_address_check"]` {
		t.Errorf("kinds = %v", kinds)
	}
	if got := (paidIn{}).mailKinds(false); got != `["order_confirmed"]` {
		t.Errorf("no owner email: %s", got)
	}
	if got := (paidIn{OwnerMail: true}).mailKinds(true); got != `["order_confirmed","owner_paid_short"]` {
		t.Errorf("paid short: %s", got)
	}
}

func TestHoldPaidShortAndReHold(t *testing.T) {
	h := newFakeHost(t)
	answerWith(h, `{"changed":true}`)
	if ok, err := markPaidShort(paidIn{OrderID: 3, OwnerMail: true}); err != nil || !ok {
		t.Errorf("paid short = %v %v", ok, err)
	}
	if !strings.Contains(h.calls[0].sql, "'paid_short'") || h.calls[0].args[15] != `["order_confirmed","owner_paid_short"]` {
		t.Errorf("call = %+v", h.calls[0])
	}
	answerWith(h, `{"held":true,"moved":1}`)
	if err := reHold(3, now().Add(time.Hour), ""); err != nil {
		t.Errorf("reHold = %v", err)
	}
	answerWith(h, `{"held":false,"moved":0}`)
	if err := reHold(3, now(), ""); err != errState {
		t.Errorf("not released = %v, want errState", err)
	}
	h.answer = func(call) (string, error) { return "", hostErrText(stockCheckMsg) }
	if err := reHold(3, now(), ""); err != errShort {
		t.Errorf("no units = %v, want errShort", err)
	}
}

func TestHoldReserveCarriesTheContinueRule(t *testing.T) {
	for _, want := range []string{"(SELECT count(*) FROM lk) >= 0", "backordered", "oversell", "NOT need.cont OR s.on_hand - s.reserved >= need.q"} {
		if !strings.Contains(reserveSQL, want) {
			t.Errorf("reserveSQL lacks %q", want)
		}
	}
	for _, want := range []string{"LEFT JOIN variants va", "backordered", "s.on_hand - s.reserved >= n.q"} {
		if !strings.Contains(reHoldSQL, want) {
			t.Errorf("reHoldSQL lacks %q", want)
		}
	}
	h := newFakeHost(t)
	answerWith(h, `{"id":42,"lines":1}`)
	o := sampleOrder()
	o.Lines = []holdLine{{ProductID: "p1", VariantKey: "moss", Name: "Tea towel", Unit: 1000, Qty: 1, Oversell: "continue"}}
	if _, err := reserveOrder(o); err != nil {
		t.Fatal(err)
	}
	if lines, _ := h.calls[0].args[19].(string); !strings.Contains(lines, `"oversell":"continue"`) {
		t.Errorf("lines %s lack the oversell rule", lines)
	}
}

func TestHoldReserveWithDiscount(t *testing.T) {
	did := int64(9)
	o := sampleOrder()
	o.DiscountID, o.DiscountCode, o.DiscountTotal, o.CheckoutEmail, o.EmailHash = &did, "SPRING10", 300, "buyer@example.org", "ab"
	o.Lines[0].Discount = 300
	h := newFakeHost(t)
	answerWith(h, `{"id":42,"lines":3,"discount":true}`)
	if _, err := reserveOrder(o); err != nil {
		t.Fatal(err)
	}
	c := h.calls[0]
	if got, ok := c.args[20].(*int64); !ok || *got != 9 || c.args[21] != "SPRING10" || c.args[22] != int64(300) || c.args[23] != "buyer@example.org" || c.args[24] != "ab" {
		t.Errorf("discount args = %v", c.args[20:])
	}
	if lines, _ := c.args[19].(string); !strings.Contains(lines, `"discount":300`) {
		t.Errorf("lines %s lack the line discount", lines)
	}
}

func TestHoldDiscountRefusals(t *testing.T) {
	h := newFakeHost(t)
	answerWith(h, `{"id":null,"lines":0,"discount":false}`)
	if _, err := reserveOrder(sampleOrder()); err != errDiscountUsed {
		t.Errorf("used up = %v, want errDiscountUsed", err)
	}
	answerWith(h, `{"id":null,"lines":0,"discount":true}`)
	if _, err := reserveOrder(sampleOrder()); err != errShort {
		t.Errorf("no stock row = %v, want errShort", err)
	}
	h.answer = func(call) (string, error) {
		return "", hostErrText(`database: duplicate key value violates unique constraint "discount_uses_once"`)
	}
	if _, err := reserveOrder(sampleOrder()); err != errDiscountUsed {
		t.Errorf("once per email = %v, want errDiscountUsed", err)
	}
	if err := reHold(3, now(), "ab"); err != errDiscountUsed {
		t.Errorf("reHold once per email = %v, want errDiscountUsed", err)
	}
	answerWith(h, `{"held":false,"moved":0,"discount":false}`)
	if err := reHold(3, now(), ""); err != errDiscountUsed {
		t.Errorf("reHold used up = %v, want errDiscountUsed", err)
	}
	if got := h.calls[len(h.calls)-1].args; len(got) != 4 || got[3] != "" {
		t.Errorf("reHold args = %v", got)
	}
}

func TestHoldStatementsGuardTheDiscountUse(t *testing.T) {
	// The guard is a counter UPDATE that re-checks the row after its lock; a
	// count of discount_uses rows would not see a concurrent insert (plan D1).
	for _, want := range []string{"UPDATE discounts d SET uses = d.uses + 1", "d.max_uses = 0 OR d.uses < d.max_uses", "INSERT INTO discount_uses"} {
		if !strings.Contains(reserveSQL, want) {
			t.Errorf("reserveSQL lacks %q", want)
		}
		if !strings.Contains(reHoldSQL, want) {
			t.Errorf("reHoldSQL lacks %q", want)
		}
	}
	if strings.Contains(reserveSQL, "count(*) FROM discount_uses") || strings.Contains(reHoldSQL, "count(*) FROM discount_uses") {
		t.Error("the use guard must not count discount_uses rows")
	}
	for name, sql := range map[string]string{"release": releaseStmt, "cancel": cancelHeldStmt, "releaseCart": releaseCartStmt, "expire": expireStmt} {
		if !strings.Contains(sql, "DELETE FROM discount_uses") || !strings.Contains(sql, "uses = GREATEST(d.uses - c.n, 0)") {
			t.Errorf("%s does not give the use back", name)
		}
	}
	for name, sql := range map[string]string{"sell": sellSQL, "paidShort": paidShortSQL} {
		if !strings.Contains(sql, "INSERT INTO discount_uses") || !strings.Contains(sql, "ON CONFLICT DO NOTHING") || strings.Contains(sql, "d.uses < d.max_uses") {
			t.Errorf("%s must book the use without the cap", name)
		}
	}
}

func TestPaidInArgsCarryTheEmailHash(t *testing.T) {
	args := paidIn{OrderID: 3, EmailHash: "ab"}.args("[]")
	if len(args) != 20 || args[16] != "ab" {
		t.Errorf("args = %v", args)
	}
}

func TestHoldGiftLineJSON(t *testing.T) {
	h := newFakeHost(t)
	answerWith(h, `{"id":42,"lines":1}`)
	o := sampleOrder()
	o.Lines = []holdLine{{ProductID: "p1", VariantKey: "moss", Name: "Gift card", Unit: 5000, Qty: 2,
		Gift: true, GiftTo: "friend@example.org", GiftMsg: "Enjoy", GiftSendAt: "2027-01-11T08:00:00Z"}}
	if _, err := reserveOrder(o); err != nil {
		t.Fatal(err)
	}
	lines, _ := h.calls[0].args[19].(string)
	for _, want := range []string{`"gift":true`, `"gift_to":"friend@example.org"`, `"gift_msg":"Enjoy"`, `"gift_send_at":"2027-01-11T08:00:00Z"`} {
		if !strings.Contains(lines, want) {
			t.Errorf("lines %s lack %s", lines, want)
		}
	}
	for _, want := range []string{"INSERT INTO gift_cards", "generate_series(1, v.qty)", "gift_send_at text"} {
		if !strings.Contains(reserveSQL, want) {
			t.Errorf("reserveSQL lacks %q", want)
		}
	}
}

func TestGiftSendAt(t *testing.T) {
	at := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	for day, want := range map[string]string{
		"":           "",
		"junk":       "",
		"2027-01-01": "", // 08:00 has passed
		"2027-01-02": "2027-01-02T08:00:00Z",
	} {
		if got := giftSendAt(day, at); got != want {
			t.Errorf("giftSendAt(%q) = %q, want %q", day, got, want)
		}
	}
}

func TestGiftRefusedMatchesOnlyTheGiftCardCheck(t *testing.T) {
	if !giftRefused(hostErrText(`database: new row for relation "gift_cards" violates check constraint "gift_cards_check"`)) {
		t.Error("the gift_cards CHECK is not recognised")
	}
	if giftRefused(hostErrText(stockCheckMsg)) || giftRefused(nil) {
		t.Error("another error is taken for a gift card refusal")
	}
	if stockRefused(hostErrText(`database: new row for relation "gift_cards" violates check constraint "gift_cards_check"`)) {
		t.Error("a gift card CHECK is taken for a short line")
	}
}

func TestReserveMapsAGiftCardRefusal(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", hostErrText(`database: new row for relation "gift_cards" violates check constraint "gift_cards_check"`)
	}
	if _, err := reserveOrder(sampleOrder()); !errors.Is(err, errGiftUsed) {
		t.Errorf("err = %v, want errGiftUsed", err)
	}
}

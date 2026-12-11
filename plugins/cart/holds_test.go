package main

import (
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
	if c.sql != reserveSQL || len(c.args) != 20 {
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
	if err := reHold(3, now().Add(time.Hour)); err != nil {
		t.Errorf("reHold = %v", err)
	}
	answerWith(h, `{"held":false,"moved":0}`)
	if err := reHold(3, now()); err != errState {
		t.Errorf("not released = %v, want errState", err)
	}
	h.answer = func(call) (string, error) { return "", hostErrText(stockCheckMsg) }
	if err := reHold(3, now()); err != errShort {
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

package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// cancelHost fakes the cancel statement and the reads of the mail composer.
type cancelHost struct {
	answer string // answer of the cancel statement
	slot   string // answer of readSlotFacts
	order  string // answer of readOrderMail
	calls  []call
}

func newCancelHost(t *testing.T) *cancelHost {
	h := &cancelHost{
		answer: `{"done":true,"mails":2,"status":"cancelled","left":3}`,
		slot:   `{"starts_at":"2037-06-09T13:00:00Z","ends_at":"2037-06-09T14:00:00Z","status":"cancelled","reason":"storm warning","tz":"UTC"}`,
		order:  `{"event_id":"e1","name":"Ana","email":"ana@example.com","total_cents":2000,"currency":"EUR","status":"paid"}`,
	}
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		h.calls = append(h.calls, call{fn, sql, ar})
		cell := func(v string) error { return jsonInto(`{"rows":[[`+v+`]]}`, out) }
		switch {
		case fn == sdk.FnSettingsGet:
			return jsonInto(`{"sender_name":"Harbour Co","site_url":"https://example.org"}`, out)
		case fn == sdk.FnEntitiesGet:
			return jsonInto(`{"id":"e1","schema_slug":"page","name":"Harbour walk","status":"published","url":"/harbour"}`, out)
		case strings.HasPrefix(sql, "WITH s AS (UPDATE slots SET status = 'cancelled'"):
			return cell(h.answer)
		case strings.Contains(sql, "FROM schedules WHERE entity_id"):
			return cell(`true`)
		case strings.Contains(sql, "'reason'"):
			return cell(h.slot)
		case strings.Contains(sql, "jsonb_build_object('event_id'"):
			return cell(h.order)
		case strings.HasPrefix(sql, "DELETE FROM email_sends"):
			return nil
		}
		t.Errorf("unexpected host call %q %q", fn, sql)
		return nil
	}
	return h
}

func TestCancelTimeIsOwnerOnly(t *testing.T) {
	h := newCancelHost(t)
	if code, _ := post(t, "/admin/times/{id}/cancel", "4", editor, `{"reason":"storm"}`); code != 403 {
		t.Errorf("editor: %d", code)
	}
	if len(h.calls) != 0 {
		t.Errorf("editor reached the database: %+v", h.calls)
	}
}

func TestCancelTime(t *testing.T) {
	h := newCancelHost(t)
	code, body := post(t, "/admin/times/{id}/cancel", "4", owner, `{"reason":" storm warning "}`)
	if code != 200 || body["ok"] != true || body["status"] != "cancelled" || !same(body["mails"], 2) || !same(body["left"], 3) {
		t.Fatalf("%d %v", code, body)
	}
	var st *call
	for i := range h.calls {
		if strings.Contains(h.calls[i].sql, "'slot_cancelled'") {
			st = &h.calls[i]
		}
	}
	if st == nil || !strings.Contains(st.sql, "status <> 'cancelled'") || len(st.args) != 2 || !same(st.args[0], 4) || !same(st.args[1], "storm warning") {
		t.Fatalf("statement %+v", st)
	}
	if !strings.Contains(st.sql, "o.status IN ('paid', 'confirmed')") {
		t.Errorf("mail audience: %s", st.sql)
	}
}

func TestCancelTimeTwiceAndEdges(t *testing.T) {
	h := newCancelHost(t)
	h.answer = `{"done":false,"mails":0,"status":"cancelled","left":1}`
	code, body := post(t, "/admin/times/{id}/cancel", "4", owner, `{"reason":"storm"}`)
	if code != 200 || body["already"] != true || !same(body["left"], 1) || body["mails"] != nil {
		t.Errorf("repeat: %d %v", code, body)
	}
	h.answer = `{"done":false,"mails":0,"status":null,"left":0}`
	if code, _ := post(t, "/admin/times/{id}/cancel", "4", owner, `{"reason":"storm"}`); code != 404 {
		t.Errorf("gone: %d", code)
	}
	h.answer = `{"done":false,"mails":0,"status":"open","left":0}`
	if code, _ := post(t, "/admin/times/{id}/cancel", "4", owner, `{"reason":"storm"}`); code != 409 {
		t.Errorf("over: %d", code)
	}
	for _, b := range []string{`{"reason":""}`, `{"reason":"   "}`, `{"reason":"` + strings.Repeat("x", 501) + `"}`} {
		if code, _ := post(t, "/admin/times/{id}/cancel", "4", owner, b); code != 422 {
			t.Errorf("reason %.20s: %d", b, code)
		}
	}
	if code, _ := post(t, "/admin/times/{id}/cancel", "4", owner, `{"reason":"x","extra":1}`); code != 400 {
		t.Errorf("unknown key: %d", code)
	}
	if code, _ := post(t, "/admin/times/{id}/cancel", "x", owner, `{"reason":"x"}`); code != 400 {
		t.Errorf("bad id: %d", code)
	}
}

func TestComposeSlotCancelled(t *testing.T) {
	h := newCancelHost(t)
	m, ok, err := composeSlotCancelled(sendRow{ID: 9, Kind: "slot_cancelled", RefID: 4, OrderID: 7, EventID: "e1", Code: "c"})
	if err != nil || !ok {
		t.Fatalf("ok %v err %v", ok, err)
	}
	if m.To != "ana@example.com" || !strings.HasPrefix(m.Subject, "Cancelled: Harbour walk, ") {
		t.Errorf("mail %q %q", m.To, m.Subject)
	}
	for _, want := range []string{"Reason: storm warning", "https://example.org/harbour", "refunded in full", "Hello Ana,"} {
		if !strings.Contains(m.Text, want) || !strings.Contains(m.HTML, want) {
			t.Errorf("mail lacks %q:\n%s\n%s", want, m.Text, m.HTML)
		}
	}
	for _, bad := range []string{"/u/", "nsubscribe", "20.00", "€"} {
		if strings.Contains(m.Text, bad) || strings.Contains(m.HTML, bad) {
			t.Errorf("mail has %q", bad)
		}
	}

	h.order = `{"event_id":"e1","name":"Ana","email":"ana@example.com","total_cents":0}`
	m, _, _ = composeSlotCancelled(sendRow{ID: 9, RefID: 4, OrderID: 7, EventID: "e1"})
	if strings.Contains(m.Text, "refunded") {
		t.Errorf("a free booking mentions a refund: %s", m.Text)
	}

	h.slot = `{"starts_at":"2037-06-09T13:00:00Z","ends_at":"2037-06-09T14:00:00Z","status":"open"}`
	h.calls = nil
	if _, ok, err := composeSlotCancelled(sendRow{ID: 9, RefID: 4, OrderID: 7, EventID: "e1"}); ok || err != nil {
		t.Errorf("open time: ok %v err %v", ok, err)
	}
	last := h.calls[len(h.calls)-1]
	if !strings.HasPrefix(last.sql, "DELETE FROM email_sends") || !same(last.args[0], 9) {
		t.Errorf("queued row not deleted: %+v", last)
	}
}

const sweepSelectPart = "FROM orders o JOIN slots s ON s.id = o.slot_id"

// sweepHost is the order fake with the sweep select added.
func sweepHost(t *testing.T, rows string) *orderHost {
	h := newOrderHost(t)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		if sql, _ := a["sql"].(string); strings.Contains(sql, sweepSelectPart) {
			h.calls = append(h.calls, call{fn, sql, nil})
			return jsonInto(`{"rows":[[`+rows+`]]}`, out)
		}
		return inner(fn, args, out)
	}
	return h
}

const sweepRows = `[
 {"id":1,"slot_id":7,"status":"paid","provider":"stripe","pay_code":"pcs","payment_ref":"pi_1","total_cents":3000,"refunded_cents":0,"currency":"EUR"},
 {"id":2,"slot_id":7,"status":"paid","provider":"paypal","pay_code":"pcp","payment_ref":"CAP1","total_cents":2000,"refunded_cents":0,"currency":"USD"},
 {"id":3,"slot_id":7,"status":"confirmed","provider":"","pay_code":"","payment_ref":"","total_cents":0,"refunded_cents":0,"currency":""},
 {"id":5,"slot_id":7,"status":"paid","provider":"none","pay_code":"pcf","payment_ref":"","total_cents":0,"refunded_cents":0,"currency":"EUR"},
 {"id":4,"slot_id":7,"status":"pending","provider":"","pay_code":"","payment_ref":"","total_cents":3000,"refunded_cents":0,"currency":"EUR"}]`

func countStmts(h *orderHost, prefix string) (n int, last call) {
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, prefix) {
			n, last = n+1, c
		}
	}
	return
}

func TestSlotCancelStepSettlesEveryOrderOnce(t *testing.T) {
	h := sweepHost(t, sweepRows)
	slotCancelStep(10 * time.Second)
	var keys []string
	for _, f := range h.fetches {
		if k := f.headers["Idempotency-Key"] + f.headers["PayPal-Request-Id"]; k != "" {
			keys = append(keys, k)
		}
	}
	if len(keys) != 2 || keys[0] != "et-pcs-refund-0-3000" || keys[1] != "et-pcp-refund-0-2000" {
		t.Errorf("provider refunds %v", keys)
	}
	if n, st := countStmts(h, "WITH o AS (UPDATE orders SET refunded_cents"); n != 2 || !same(st.args[5], 7) || st.args[3] != true {
		t.Errorf("%d refund statements, last %+v", n, st)
	}
	if n, st := countStmts(h, "WITH o AS (UPDATE orders SET status = 'cancelled'"); n != 2 || !same(st.args[0], 5) || !same(st.args[1], 7) {
		t.Errorf("%d cancel statements, last %+v", n, st)
	}
	if n, st := countStmts(h, "WITH o AS (UPDATE orders SET status = $2"); n != 1 || !same(st.args[0], 4) || !same(st.args[1], "cancelled") {
		t.Errorf("%d release statements, last %+v", n, st)
	}
	if h.mails != 0 {
		t.Errorf("%d refund mails, the slot_cancelled mail says it", h.mails)
	}

	// The next run finds nothing left to settle.
	h.fetches = nil
	h.calls = nil
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		if sql, _ := a["sql"].(string); !strings.Contains(sql, sweepSelectPart) {
			t.Errorf("unexpected call %q", sql)
		}
		return jsonInto(`{"rows":[[[]]]}`, out)
	}
	slotCancelStep(10 * time.Second)
	if len(h.fetches) != 0 {
		t.Errorf("%d provider calls on the second sweep", len(h.fetches))
	}
}

func TestSlotCancelStepProviderFailureKeepsTheClaim(t *testing.T) {
	h := sweepHost(t, strings.SplitN(sweepRows, "},\n", 2)[0]+`}]`)
	delete(h.answers, "POST https://api.stripe.com/v1/refunds")
	slotCancelStep(10 * time.Second)
	if len(h.fetches) != 1 {
		t.Fatalf("%d provider calls", len(h.fetches))
	}
	if n, _ := countStmts(h, "WITH o AS (UPDATE orders SET refunded_cents"); n != 0 {
		t.Error("the order changed although the provider refused")
	}
	if n, _ := countStmts(h, "UPDATE orders SET refund_claimed_at = NULL"); n != 0 {
		t.Error("the claim was released: the retry would not wait")
	}
	if n, st := countStmts(h, "WITH f AS (INSERT INTO payment_events"); n != 1 || !same(st.args[0], 1) || !same(st.args[1], sweepMaxTries) {
		t.Errorf("%d failure notes, last %+v", n, st)
	}
}

func TestSlotCancelStepSkipsRefundsWithoutTime(t *testing.T) {
	h := sweepHost(t, sweepRows)
	slotCancelStep(2 * time.Second) // under minRefundTime
	if len(h.fetches) != 0 {
		t.Errorf("%d provider calls with 2 s left", len(h.fetches))
	}
	if n, _ := countStmts(h, "WITH o AS (UPDATE orders SET refund_claimed_at"); n != 0 {
		t.Error("an order was claimed with no time to refund it")
	}
}

func TestSlotCancelStepNotClaimedNoCall(t *testing.T) {
	h := sweepHost(t, strings.SplitN(sweepRows, "},\n", 2)[0]+`}]`)
	h.claim = `false`
	slotCancelStep(10 * time.Second)
	if len(h.fetches) != 0 {
		t.Errorf("%d provider calls without a claim", len(h.fetches))
	}
}

// The cron runs the sweep after the lapsed holds and before the mail drain.
func TestMailCronRunsTheSweepBetweenExpireAndDrain(t *testing.T) {
	var order []string
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		switch {
		case strings.Contains(sql, sweepSelectPart):
			order = append(order, "sweep")
		case strings.Contains(sql, "mail_queue"):
			order = append(order, "drain")
		default:
			order = append(order, "expire")
		}
		return jsonInto(`{"rows":[[null]]}`, out)
	}
	mailCron()
	got := strings.Join(order, ",")
	if !strings.HasPrefix(got, "expire") || strings.Index(got, "sweep") < 0 || strings.Index(got, "drain") < strings.Index(got, "sweep") {
		t.Errorf("order %s", got)
	}
}

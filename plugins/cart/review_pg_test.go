package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// These tests need a real Postgres (CART_TEST_DATABASE_URL, see pghost_test.go)
// and skip without one.

const reviewEntry = `{"id":"pp","schema_slug":"product","name":"Clay pot","status":"published","path":"/products/clay-pot","attributes":{"price":"10.00"}}`

// reviewHost serves the site address and the product entry and records the mails.
func reviewHost(t *testing.T, settings string) (*pgEnvT, *[]map[string]any) {
	t.Helper()
	e := openPG(t)
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'v', 'v')`)
	seedStock(t, e, "pp", "v", 50)
	e.settings = settings
	e.entities = func(args map[string]any) (string, error) {
		if _, ok := args["path"]; ok {
			return `{"url":"https://shop.example.test/checkout"}`, nil
		}
		return reviewEntry, nil
	}
	var sent []map[string]any
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == "mail.send" {
			sent = append(sent, args.(map[string]any))
			return nil
		}
		return orig(fn, args, out)
	}
	t.Cleanup(func() { callHost = orig })
	return e, &sent
}

// reviewOrder is a paid order of one product that then ships (or is collected)
// ago before the pinned clock; ticked sets the review consent.
func reviewOrder(t *testing.T, e *pgEnvT, status string, ago time.Duration, ticked bool) int64 {
	t.Helper()
	o := orderFor(t, line("pp", "v", 1))
	o.ReviewConsent = ticked
	id, err := reserveOrder(o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sellOrder(paidFor(id)); err != nil {
		t.Fatal(err)
	}
	at := stamp(now().Add(-ago))
	if status == "collected" {
		seed(t, e, `UPDATE orders SET status = 'collected', collected_at = $2::timestamptz WHERE id = $1`, id, at)
	} else {
		seed(t, e, `UPDATE orders SET status = 'shipped', shipped_at = $2::timestamptz WHERE id = $1`, id, at)
	}
	return id
}

func TestPGReviewMailOffOrWithoutTick(t *testing.T) {
	e, sent := reviewHost(t, `{"review_requests":"off"}`)
	reviewOrder(t, e, "shipped", 30*day, true)
	recoverMail(never)
	if len(*sent) != 0 || count(t, e, `SELECT count(*) FROM review_requests`) != 0 {
		t.Errorf("mails with the setting off: %d", len(*sent))
	}
	e.settings = `{"review_requests":"opt_in"}`
	seed(t, e, `UPDATE orders SET review_consent_at = NULL`)
	recoverMail(never)
	if len(*sent) != 0 {
		t.Errorf("mails without the tick: %d", len(*sent))
	}
	if n := count(t, e, `SELECT count(*) FROM event_queue WHERE name = 'cart.review_requested'`); n != 0 {
		t.Errorf("%d review events without a mail", n)
	}
}

// reviewEvents are the cart.review_requested emits so far.
func reviewEvents(e *pgEnvT) []sdk.EventEmitArgs {
	var out []sdk.EventEmitArgs
	for _, m := range e.emitted() {
		if m.Name == evReviewRequested {
			out = append(out, m)
		}
	}
	return out
}

func TestPGReviewMailQueuesOneEvent(t *testing.T) {
	e, sent := reviewHost(t, `{"review_requests":"opt_in"}`)
	id := reviewOrder(t, e, "shipped", 30*day, true)
	recoverMail(never)
	if len(*sent) != 1 {
		t.Fatalf("%d mails, want 1", len(*sent))
	}
	key := fmt.Sprintf("cart.review_requested-%d-1", id)
	if n := count(t, e, `SELECT count(*) FROM event_queue WHERE name = 'cart.review_requested' AND ref_id = 1 AND key = $1`, key); n != 1 {
		t.Fatalf("%d queued review events, want 1", n)
	}
	drainEvents(drainCron)
	got := reviewEvents(e)
	if len(got) != 1 || got[0].Key != key {
		t.Fatalf("emits %+v", got)
	}
	raw := string(got[0].Payload)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(got[0].Payload, &fields); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if fmt.Sprint(keys) != "[event_key expires_at items order_ref]" {
		t.Errorf("payload keys %v", keys)
	}
	var p reviewRequestedPayload
	if err := json.Unmarshal(got[0].Payload, &p); err != nil {
		t.Fatal(err)
	}
	text, _ := (*sent)[0]["text"].(string)
	const link = "https://shop.example.test/products/clay-pot?rate="
	i := strings.Index(text, link)
	if i < 0 {
		t.Fatalf("no review link in:\n%s", text)
	}
	token := text[i+len(link) : i+len(link)+32]
	if len(p.Items) != 1 || p.Items[0].ProductID != "pp" || p.Items[0].TokenHash != tokenHash(token) {
		t.Errorf("items %+v", p.Items)
	}
	if n := count(t, e, `SELECT count(*) FROM review_tokens WHERE order_id = $1 AND token_hash = $2`, id, p.Items[0].TokenHash); n != 1 {
		t.Error("the event hash is not the stored token hash")
	}
	if p.ExpiresAt != stamp(now().AddDate(0, 0, 60)) {
		t.Errorf("expires_at %q", p.ExpiresAt)
	}
	hdr, _ := (*sent)[0]["headers"].(map[string]string)
	u, err := url.Parse(strings.Trim(hdr["List-Unsubscribe"], "<>"))
	if err != nil {
		t.Fatal(err)
	}
	unsub := u.Query().Get("t")
	for _, bad := range []string{"@example", token, "Clay pot", unsub, tokenHash(unsub)} {
		if strings.Contains(raw, bad) {
			t.Errorf("payload holds %q: %s", bad, raw)
		}
	}
}

func TestPGReviewEventOnce(t *testing.T) {
	e, _ := reviewHost(t, `{"review_requests":"opt_in"}`)
	id := reviewOrder(t, e, "shipped", 30*day, true)
	recoverMail(never)
	drainEvents(drainCron)
	recoverMail(never)
	if err := dbExec(sqlQueueReviewEvent, id, stamp(now())); err != nil {
		t.Fatal(err)
	}
	drainEvents(drainCron)
	drainEvents(drainCron)
	if n := count(t, e, `SELECT count(*) FROM event_queue WHERE name = 'cart.review_requested'`); n != 1 {
		t.Errorf("%d queued review events, want 1", n)
	}
	if n := len(reviewEvents(e)); n != 1 {
		t.Errorf("%d review emits, want 1", n)
	}
}

// A mail the host did not take queues no event; a later send queues exactly one.
func TestPGReviewEventNotWithoutMail(t *testing.T) {
	e, sent := reviewHost(t, `{"review_requests":"opt_in"}`)
	var fail error
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == "mail.send" && fail != nil {
			return fail
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	queued := func() int64 {
		return count(t, e, `SELECT count(*) FROM event_queue WHERE name = 'cart.review_requested'`)
	}
	reviewOrder(t, e, "shipped", 30*day, true)

	fail = &sdk.HostError{Code: sdk.ErrRateLimited} // the claim is undone
	recoverMail(never)
	if queued() != 0 || len(*sent) != 0 {
		t.Fatalf("event after a refused mail: %d queued, %d sent", queued(), len(*sent))
	}
	fail = nil
	recoverMail(never)
	if queued() != 1 || len(*sent) != 1 {
		t.Fatalf("after the resend: %d queued, %d sent", queued(), len(*sent))
	}

	reviewOrder(t, e, "shipped", 30*day, true)
	fail = &sdk.HostError{Code: sdk.ErrInvalidArgument} // marked, never sent
	recoverMail(never)
	if queued() != 1 {
		t.Errorf("event after a failed send: %d queued", queued())
	}
}

func TestPGReviewMailDueDates(t *testing.T) {
	e, sent := reviewHost(t, `{"review_requests":"opt_in","review_after_days":7,"withdrawal_grace_days":7}`)
	reviewOrder(t, e, "shipped", 13*day, true)  // due after 14 days
	reviewOrder(t, e, "collected", 6*day, true) // due after 7 days
	recoverMail(never)
	if len(*sent) != 0 {
		t.Fatalf("%d mails before the due dates", len(*sent))
	}
	reviewOrder(t, e, "shipped", 15*day, true)
	reviewOrder(t, e, "collected", 8*day, true)
	recoverMail(never)
	if len(*sent) != 2 {
		t.Fatalf("%d mails, want 2 (shipped after grace, collected)", len(*sent))
	}
	recoverMail(never)
	if len(*sent) != 2 {
		t.Errorf("a second run sent %d mails in total", len(*sent))
	}
}

func TestPGReviewMailTokensAndUnsubscribe(t *testing.T) {
	e, sent := reviewHost(t, `{"review_requests":"opt_in"}`)
	id := reviewOrder(t, e, "collected", 8*day, true)
	recoverMail(never)
	if len(*sent) != 1 {
		t.Fatalf("%d mails, want 1", len(*sent))
	}
	m := (*sent)[0]
	text, _ := m["text"].(string)
	hdr, _ := m["headers"].(map[string]string)
	if hdr["List-Unsubscribe"] == "" || hdr["List-Unsubscribe-Post"] == "" {
		t.Errorf("headers = %v", hdr)
	}
	const link = "https://shop.example.test/products/clay-pot?rate="
	i := strings.Index(text, link)
	if i < 0 {
		t.Fatalf("no review link in:\n%s", text)
	}
	token := text[i+len(link) : i+len(link)+32]
	if !validToken(token) {
		t.Fatalf("token %q", token)
	}
	if n := count(t, e, `SELECT count(*) FROM review_tokens WHERE order_id = $1 AND product_id = 'pp' AND token_hash = $2 AND used_at IS NULL AND expires_at = $3::timestamptz`,
		id, tokenHash(token), stamp(now().AddDate(0, 0, 60))); n != 1 {
		t.Errorf("token row missing or wrong expiry")
	}
	if n := count(t, e, `SELECT count(*) FROM review_tokens WHERE token_hash = $1`, token); n != 0 {
		t.Error("a raw token is stored")
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE kind = 'mail' AND text = 'review_request'`); n != 1 {
		t.Errorf("timeline events = %d", n)
	}

	// The unsubscribe link of the header stamps the row.
	u, err := url.Parse(strings.Trim(hdr["List-Unsubscribe"], "<>"))
	if err != nil {
		t.Fatal(err)
	}
	if err := dbExec(sqlUnsubscribe, tokenHash(u.Query().Get("t")), stamp(now())); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM review_requests WHERE order_id = $1 AND unsubscribed_at IS NOT NULL`, id); n != 1 {
		t.Error("the unsubscribe token did not mark the review request")
	}
}

func TestPGReviewMailSkipsAnUnsubscribedOrAnonymisedOrder(t *testing.T) {
	e, sent := reviewHost(t, `{"review_requests":"opt_in"}`)
	a := reviewOrder(t, e, "collected", 8*day, true)
	b := reviewOrder(t, e, "collected", 8*day, true)
	if err := queueReviews(flow{ReviewAfterDays: 7, GraceDays: 7}); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE review_requests SET unsubscribed_at = now() WHERE order_id = $1`, a)
	seed(t, e, `UPDATE orders SET anonymised_at = now() WHERE id = $1`, b)
	recoverMail(never)
	if len(*sent) != 0 {
		t.Errorf("%d mails, want 0", len(*sent))
	}
}

func TestPGRetentionDeletesReviewRows(t *testing.T) {
	e, _ := reviewHost(t, `{"review_requests":"opt_in"}`)
	id := reviewOrder(t, e, "collected", 8*day, true)
	recoverMail(never)
	if count(t, e, `SELECT count(*) FROM review_requests`) != 1 || count(t, e, `SELECT count(*) FROM review_tokens`) != 1 {
		t.Fatal("no review rows to retain")
	}
	seed(t, e, `UPDATE orders SET created_at = $2::timestamptz WHERE id = $1`, id, stamp(now().AddDate(-10, 0, 0)))
	var res struct {
		Count int `json:"count"`
	}
	if err := dbJSON(sqlRetainOrders, &res, stamp(now().AddDate(-6, 0, 0)), stamp(now())); err != nil || res.Count != 1 {
		t.Fatalf("retain = %+v %v", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM review_requests`) + count(t, e, `SELECT count(*) FROM review_tokens`); n != 0 {
		t.Errorf("review rows after retention = %d", n)
	}
}

// Every run queues the next batch: orders that already have a row are skipped.
func TestPGQueueReviewsReachesPastTheFirstBatch(t *testing.T) {
	e, _ := reviewHost(t, `{"review_requests":"opt_in"}`)
	total := reviewBatch + 5
	seed(t, e, `UPDATE stock SET on_hand = $1`, total)
	for i := 0; i < total; i++ {
		reviewOrder(t, e, "shipped", 30*day, true)
	}
	f := flow{ReviewAfterDays: 7, GraceDays: 7}
	for run, want := range []int64{reviewBatch, int64(total)} {
		if err := queueReviews(f); err != nil {
			t.Fatal(err)
		}
		if n := count(t, e, `SELECT count(*) FROM review_requests`); n != want {
			t.Fatalf("run %d: %d rows, want %d", run+1, n, want)
		}
	}
}

package main

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// seedErr runs one statement in the test schema and returns its error.
func seedErr(t *testing.T, e *pgEnvT, sql string, args ...any) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// sentQuote seeds a request with one quote whose version 1 is frozen and sent.
func sentQuote(t *testing.T, e *pgEnvT) int64 {
	t.Helper()
	reqID := seedRequest(t, e, "new")
	id, err := createQuote(reqID, "Q-")
	if err != nil {
		t.Fatal(err)
	}
	draft := draftInput{ValidUntil: "2027-01-07", Lines: []quoteLine{{Description: "Blueprint", QtyH: 100, UnitPriceMinor: 1000}}}
	if ok, err := saveDraft(id, 1, draft); err != nil || !ok {
		t.Fatalf("save = %v, %v", ok, err)
	}
	if ok, err := freezeDraft(pgFreeze(id, 2, "new", 1, newToken())); err != nil || !ok {
		t.Fatalf("freeze = %v, %v", ok, err)
	}
	return id
}

func TestPGAcceptanceConstraints(t *testing.T) {
	e := openPG(t)
	id := sentQuote(t, e)
	hash := strings.Repeat("a", 64)

	// A pending acceptance needs the time, the name and the hash.
	err := seedErr(t, e, `INSERT INTO acceptances (quote_id, version, state) VALUES ($1::bigint, 1, 'pending')`, id)
	if err == nil {
		t.Error("a pending acceptance without accepted_at was stored")
	}
	// An acceptance of a version that does not exist is refused.
	if err := seedErr(t, e, `INSERT INTO acceptances (quote_id, version) VALUES ($1::bigint, 9)`, id); err == nil {
		t.Error("an acceptance of an unknown version was stored")
	}
	seed(t, e, `INSERT INTO acceptances (quote_id, version, state, typed_name, version_hash, accepted_at)
		VALUES ($1::bigint, 1, 'pending', 'Priya Shah', $2::text, $3::timestamptz)`, id, hash, time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC))
	if err := seedErr(t, e, `INSERT INTO acceptances (quote_id, version) VALUES ($1::bigint, 1)`, id); err == nil {
		t.Error("a second acceptance for one version was stored")
	}
	accID := count(t, e, `SELECT id FROM acceptances`)

	pay := `INSERT INTO payments (acceptance_id, attempt, session_id, amount_minor, currency, expires_at)
		VALUES ($1::bigint, $2::int, $3::text, 240, 'GBP', $4::timestamptz)`
	at := time.Date(2027, 1, 2, 11, 0, 0, 0, time.UTC)
	if err := seedErr(t, e, pay, accID, 0, "bad", at); err == nil {
		t.Error("a payment with session \"bad\" was stored")
	}
	seed(t, e, pay, accID, 0, "cs_test_1", at)
	if err := seedErr(t, e, pay, accID, 1, "cs_test_1", at); err == nil {
		t.Error("a session id was stored twice")
	}
	if err := seedErr(t, e, pay, accID, 0, "cs_test_2", at); err == nil {
		t.Error("an attempt number was stored twice")
	}

	ev := `INSERT INTO webhook_events (event_id, type) VALUES ($1::text, 'checkout.session.completed')`
	seed(t, e, ev, "evt_1")
	if err := seedErr(t, e, ev, "evt_1"); err == nil {
		t.Error("an event id was stored twice")
	}
	if err := seedErr(t, e, ev, "bad"); err == nil {
		t.Error("an event id without the evt_ prefix was stored")
	}

	fu := `INSERT INTO followups (quote_id, version, kind, day, sent_at) VALUES ($1::bigint, 1, 'followup', 3, $2::timestamptz)`
	seed(t, e, fu, id, at)
	if err := seedErr(t, e, fu, id, at); err == nil {
		t.Error("a follow-up was claimed twice")
	}
}

// pgSendV2 seeds a second sent version for a quote that has a sent version 1.
func pgSendV2(t *testing.T, e *pgEnvT, id int64) {
	t.Helper()
	if ok, err := saveDraft(id, 0, draftInput{ValidUntil: "2027-01-14", Lines: []quoteLine{{Description: "Blueprint", QtyH: 100, UnitPriceMinor: 1200}}}); err != nil || !ok {
		t.Fatalf("save v2 = %v, %v", ok, err)
	}
	if ok, err := freezeDraft(pgFreeze(id, 1, "quoted", 2, newToken())); err != nil || !ok {
		t.Fatalf("freeze v2 = %v, %v", ok, err)
	}
}

func versionHashOf(t *testing.T, id int64, version int) string {
	t.Helper()
	var v *quoteVersion
	if err := dbJSON(sentVersionSQL, &v, id, version); err != nil || v == nil {
		t.Fatalf("sent version = %v, %v", v, err)
	}
	return v.Hash
}

func pgAcceptIn(t *testing.T, id int64, state string, deposit int64) acceptIn {
	return acceptIn{QuoteID: id, Version: 1, VersionHash: versionHashOf(t, id, 1), State: state, Ticked: []int{}, TypedName: "Priya Shah",
		NoticeText: "notice", TotalMinor: 1200, DepositMinor: deposit, Currency: "GBP",
		At: time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)}
}

func TestPGAcceptFlow(t *testing.T) {
	e := openPG(t)
	id := sentQuote(t, e)
	at := time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)

	// Ticks are saved on a draft; a later save replaces them.
	if ok, err := saveTicks(id, 1, []int{}, at); err != nil || !ok {
		t.Fatalf("saveTicks = %v, %v", ok, err)
	}
	if ok, err := saveTicks(id, 1, []int{}, at); err != nil || !ok {
		t.Fatalf("saveTicks again = %v, %v", ok, err)
	}
	if ok, _ := saveTicks(id, 2, []int{}, at); ok {
		t.Error("ticks were saved for a version that is not sent")
	}
	token := newToken()
	if ok, err := setToken(id, hashToken(token)); err != nil || !ok {
		t.Fatalf("setToken = %v, %v", ok, err)
	}
	cq, err := loadClient(token)
	if err != nil || cq == nil || cq.Latest == nil || cq.Latest.Version != 1 || cq.Acceptance == nil ||
		cq.Acceptance.State != "draft" || cq.Payment != nil || cq.RequestStatus != "quoted" || cq.CustomerEmail != "priya@example.com" {
		t.Fatalf("loadClient = %+v, %v", cq, err)
	}

	// A wrong hash changes nothing.
	bad := pgAcceptIn(t, id, "pending", 240)
	bad.VersionHash = strings.Repeat("b", 64)
	if ok, err := recordAcceptance(bad); err != nil || ok {
		t.Errorf("accept with a wrong hash = %v, %v", ok, err)
	}

	// Pending: the status stays quoted and a customer event is added.
	pend := pgAcceptIn(t, id, "pending", 240)
	if ok, err := recordAcceptance(pend); err != nil || !ok {
		t.Fatalf("accept = %v, %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM requests WHERE status = 'quoted'`); n != 1 {
		t.Errorf("request status changed on a pending acceptance")
	}
	if n := count(t, e, `SELECT count(*) FROM request_events WHERE actor = 'customer' AND from_status = 'quoted' AND to_status = 'quoted' AND reason = 'Accepted, deposit pending'`); n != 1 {
		t.Errorf("pending events = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM acceptances WHERE state = 'pending' AND typed_name = 'Priya Shah' AND accepted_at = $1::timestamptz AND notice_text = 'notice'`, pend.At); n != 1 {
		t.Errorf("stored acceptance rows = %d, want 1", n)
	}
	if ok, err := recordAcceptance(pend); err != nil || ok {
		t.Errorf("second accept = %v, %v", ok, err)
	}
	if ok, _ := saveTicks(id, 1, []int{}, at); ok {
		t.Error("ticks changed after accepting")
	}
	cq, err = loadClient(token)
	if err != nil || cq.Acceptance == nil || cq.Acceptance.State != "pending" || cq.Acceptance.AcceptedAt == "" {
		t.Errorf("loadClient after accepting = %+v, %v", cq, err)
	}
}

func TestPGAcceptWithoutDepositMovesRequest(t *testing.T) {
	e := openPG(t)
	id := sentQuote(t, e)
	in := pgAcceptIn(t, id, "accepted", 0)
	if ok, err := recordAcceptance(in); err != nil || !ok {
		t.Fatalf("accept = %v, %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM requests WHERE status = 'accepted' AND updated_at = $1::timestamptz`, in.At); n != 1 {
		t.Errorf("request not accepted at the clock time")
	}
	if n := count(t, e, `SELECT count(*) FROM request_events WHERE actor = 'customer' AND to_status = 'accepted'`); n != 1 {
		t.Errorf("accepted events = %d, want 1", n)
	}
}

func TestPGAcceptStaleVersionWritesNothing(t *testing.T) {
	e := openPG(t)
	id := sentQuote(t, e)
	in := pgAcceptIn(t, id, "pending", 240) // version 1 hash, taken before v2 exists
	pgSendV2(t, e, id)
	if ok, err := recordAcceptance(in); err != nil || ok {
		t.Fatalf("accept of a superseded version = %v, %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM acceptances`); n != 0 {
		t.Errorf("acceptances = %d, want 0", n)
	}
	if ok, _ := saveTicks(id, 1, []int{}, in.At); ok {
		t.Error("ticks saved for a superseded version")
	}
}

func TestPGDeclineAsk(t *testing.T) {
	e := openPG(t)
	id := sentQuote(t, e)
	at := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	if ok, err := recordAsk(id, askReason("Can you start in March?"), at); err != nil || !ok {
		t.Fatalf("ask = %v, %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM requests WHERE status = 'quoted'`); n != 1 {
		t.Error("an ask changed the status")
	}
	if n := count(t, e, `SELECT count(*) FROM request_events WHERE actor = 'customer' AND reason LIKE 'Asked for a change: %'`); n != 1 {
		t.Errorf("ask events = %d, want 1", n)
	}
	reason, _ := declineText("price", "too much")
	if ok, err := recordDecline(id, reason, at); err != nil || !ok {
		t.Fatalf("decline = %v, %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM requests WHERE status = 'lost' AND lost_reason = $1::text`, reason); n != 1 {
		t.Error("request not lost with the reason")
	}
	if ok, err := recordDecline(id, reason, at); err != nil || ok {
		t.Errorf("second decline = %v, %v", ok, err)
	}
	if ok, _ := recordAsk(id, "again", at); ok {
		t.Error("a question was recorded on a lost request")
	}
}

func TestPGPaymentAttempts(t *testing.T) {
	e := openPG(t)
	id := sentQuote(t, e)
	in := pgAcceptIn(t, id, "pending", 240)
	pay := paymentIn{AcceptanceID: 0, Attempt: 0, SessionID: "cs_test_1", CheckoutURL: "https://checkout.stripe.com/c/pay/cs_test_1",
		AmountMinor: 240, Currency: "GBP", ExpiresAt: in.At.Add(time.Hour), At: in.At}

	// A draft acceptance takes no payment.
	if ok, err := saveTicks(id, 1, []int{}, in.At); err != nil || !ok {
		t.Fatal(ok, err)
	}
	pay.AcceptanceID = count(t, e, `SELECT id FROM acceptances`)
	if ok, err := recordPayment(pay); err != nil || ok {
		t.Errorf("payment on a draft = %v, %v", ok, err)
	}
	if ok, err := recordAcceptance(in); err != nil || !ok {
		t.Fatalf("accept = %v, %v", ok, err)
	}
	if n, err := paymentAttempts(pay.AcceptanceID); err != nil || n != 0 {
		t.Fatalf("attempts = %d, %v", n, err)
	}
	if ok, err := recordPayment(pay); err != nil || !ok {
		t.Fatalf("payment = %v, %v", ok, err)
	}
	if ok, err := recordPayment(pay); err != nil || ok {
		t.Errorf("same attempt twice = %v, %v", ok, err)
	}
	pay.Attempt, pay.SessionID = 1, "cs_test_2"
	if ok, err := recordPayment(pay); err != nil || !ok {
		t.Errorf("attempt 1 = %v, %v", ok, err)
	}
	if n, _ := paymentAttempts(pay.AcceptanceID); n != 2 {
		t.Errorf("attempts = %d, want 2", n)
	}
}

// pgPendingPayment seeds a pending acceptance with a pending session and
// returns the settings the webhook needs.
func pgPendingPayment(t *testing.T, e *pgEnvT, deposit int64) int64 {
	t.Helper()
	id := sentQuote(t, e)
	in := pgAcceptIn(t, id, "pending", deposit)
	if ok, err := recordAcceptance(in); err != nil || !ok {
		t.Fatalf("accept = %v, %v", ok, err)
	}
	accID := count(t, e, `SELECT id FROM acceptances`)
	pay := paymentIn{AcceptanceID: accID, SessionID: "cs_test_1", CheckoutURL: "https://checkout.stripe.com/c/pay/cs_test_1",
		AmountMinor: deposit, Currency: "GBP", ExpiresAt: in.At.Add(time.Hour), At: in.At}
	if ok, err := recordPayment(pay); err != nil || !ok {
		t.Fatalf("payment = %v, %v", ok, err)
	}
	e.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testWebhookSecret + `","notify_email":"owner@example.com"}`
	fixedNow(t, webhookAt)
	return id
}

func pgEvent(eventID, typ, session string, amount int64) sdk.HTTPResponse {
	body := `{"id":"` + eventID + `","type":"` + typ + `","data":{"object":{"id":"` + session + `","payment_status":"paid",` +
		`"amount_total":` + strconv.FormatInt(amount, 10) + `,"currency":"gbp","payment_intent":"pi_123",` +
		`"metadata":{"hm_plugin":"quotes"}}}}`
	return serveStripeWebhook(signed(body))
}

func TestPGWebhookSameEventTwice(t *testing.T) {
	e := openPG(t)
	pgPendingPayment(t, e, 171360)

	if resp := pgEvent("evt_1", "checkout.session.completed", "cs_test_1", 171360); resp.Status != 200 || !strings.Contains(resp.Body, `"paid"`) {
		t.Fatalf("first delivery: %d %q", resp.Status, resp.Body)
	}
	if resp := pgEvent("evt_1", "checkout.session.completed", "cs_test_1", 171360); resp.Status != 200 || !strings.Contains(resp.Body, `"duplicate"`) {
		t.Fatalf("second delivery: %d %q", resp.Status, resp.Body)
	}
	if n := count(t, e, `SELECT count(*) FROM payments WHERE status = 'paid' AND payment_intent = 'pi_123' AND paid_at = $1::timestamptz`, webhookAt); n != 1 {
		t.Errorf("paid payments = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM webhook_events`); n != 1 {
		t.Errorf("webhook events = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM acceptances WHERE state = 'accepted' AND paid_at = $1::timestamptz`, webhookAt); n != 1 {
		t.Errorf("accepted acceptances = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM requests WHERE status = 'accepted'`); n != 1 {
		t.Errorf("accepted requests = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM request_events WHERE actor = 'webhook' AND to_status = 'accepted'`); n != 1 {
		t.Errorf("accepted events = %d, want 1", n)
	}
	if len(e.mails) != 1 {
		t.Errorf("owner mails = %d, want 1", len(e.mails))
	}

	// Another event for the same session changes nothing.
	if resp := pgEvent("evt_2", "checkout.session.completed", "cs_test_1", 171360); !strings.Contains(resp.Body, `"ignored"`) {
		t.Errorf("second event: %q", resp.Body)
	}
	if n := count(t, e, `SELECT count(*) FROM payments WHERE status = 'paid'`); n != 1 {
		t.Errorf("paid payments = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM webhook_events WHERE outcome = 'ignored'`); n != 1 {
		t.Errorf("ignored events = %d, want 1", n)
	}
	if len(e.mails) != 1 {
		t.Errorf("owner mails = %d, want still 1", len(e.mails))
	}
}

func TestPGWebhookAmountMismatchAndExpiry(t *testing.T) {
	e := openPG(t)
	pgPendingPayment(t, e, 171360)

	if resp := pgEvent("evt_1", "checkout.session.completed", "cs_test_1", 100); !strings.Contains(resp.Body, `"ignored"`) {
		t.Fatalf("mismatch: %q", resp.Body)
	}
	if n := count(t, e, `SELECT count(*) FROM payments WHERE status = 'pending'`); n != 1 {
		t.Errorf("a payment of the wrong amount left pending = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM requests WHERE status = 'quoted'`); n != 1 || len(e.mails) != 0 {
		t.Errorf("the request moved or a mail went out on a mismatch")
	}

	// An expired session closes once; a later payment event may still pay it.
	if resp := pgEvent("evt_2", "checkout.session.expired", "cs_test_1", 171360); !strings.Contains(resp.Body, `"expired"`) {
		t.Fatalf("expired: %q", resp.Body)
	}
	if n := count(t, e, `SELECT count(*) FROM payments WHERE status = 'expired'`); n != 1 {
		t.Errorf("expired payments = %d, want 1", n)
	}
	if resp := pgEvent("evt_3", "checkout.session.completed", "cs_test_1", 171360); !strings.Contains(resp.Body, `"paid"`) {
		t.Errorf("late payment: %q", resp.Body)
	}
}

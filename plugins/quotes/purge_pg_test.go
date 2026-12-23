package main

import (
	"strconv"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// pgPurgeRequest seeds a customer with one request and returns the request id.
// The caller sets the status and the timestamps afterwards.
func pgPurgeRequest(t *testing.T, e *pgEnvT, key string) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO customers (name, email, email_key) VALUES ($1::text, $1::text||'@example.com', $1::text||'@example.com')`, key)
	seed(t, e, `INSERT INTO requests (form_id, form_slug, submission_id, customer_id, status, submitted_at)
		SELECT 'f', 'quote-request', $1::text, id, 'new', now() FROM customers WHERE email_key = $1::text||'@example.com'`, key)
	return count(t, e, `SELECT id FROM requests WHERE submission_id = $1::text`, key)
}

// pgPurgeAge sets the status and the plugin-clock times of a request and its customer.
func pgPurgeAge(t *testing.T, e *pgEnvT, id int64, status string, updated time.Time) {
	t.Helper()
	seed(t, e, `UPDATE requests SET status = $2::text, updated_at = $3::timestamptz WHERE id = $1::bigint`, id, status, updated)
	seed(t, e, `UPDATE customers SET last_request_at = $2::timestamptz WHERE id = (SELECT customer_id FROM requests WHERE id = $1::bigint)`,
		id, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
}

func pgIDs(t *testing.T, e *pgEnvT, sql string) string {
	t.Helper()
	var out string
	for _, id := range pgIDList(t, e, sql) {
		out += strconv.FormatInt(id, 10) + ","
	}
	return out
}

func pgIDList(t *testing.T, e *pgEnvT, sql string) []int64 {
	t.Helper()
	n := count(t, e, `SELECT count(*) FROM (`+sql+`) x`)
	ids := make([]int64, 0, n)
	for i := int64(0); i < n; i++ {
		ids = append(ids, count(t, e, `SELECT id FROM (`+sql+`) x OFFSET $1::int LIMIT 1`, i))
	}
	return ids
}

func TestPGPurge(t *testing.T) {
	e := openPG(t)
	e.settings = `{"retention_open_months":12,"retention_accepted_years":6}`
	at := time.Date(2027, 6, 15, 10, 0, 0, 0, time.UTC)
	fixedNow(t, at)

	a := pgPurgeRequest(t, e, "a")
	b := pgPurgeRequest(t, e, "b")
	c := pgPurgeRequest(t, e, "c")
	d := pgPurgeRequest(t, e, "d")
	ee := pgPurgeRequest(t, e, "e")
	f := pgPurgeRequest(t, e, "f")

	// C has a quote with a follow-up; D has a quote with an acceptance and a payment.
	cQuote := sentQuoteFor(t, e, c)
	seed(t, e, `INSERT INTO followups (quote_id, version, kind, day, sent_at) VALUES ($1::bigint, 1, 'followup', 3, $2::timestamptz)`, cQuote, at)
	dQuote := sentQuoteFor(t, e, d)
	in := pgAcceptIn(t, dQuote, "pending", 240)
	if ok, err := recordAcceptance(in); err != nil || !ok {
		t.Fatalf("accept = %v, %v", ok, err)
	}
	pay := paymentIn{AcceptanceID: count(t, e, `SELECT id FROM acceptances`), SessionID: "cs_test_1", CheckoutURL: "https://checkout.stripe.com/c/pay/cs_test_1",
		AmountMinor: 240, Currency: "GBP", ExpiresAt: in.At.Add(time.Hour), At: in.At}
	if ok, err := recordPayment(pay); err != nil || !ok {
		t.Fatalf("payment = %v, %v", ok, err)
	}
	// F was asked for a review.
	seed(t, e, `INSERT INTO review_requests (request_id, optout_hash, sent_at) VALUES ($1::bigint, $2::text, $3::timestamptz)`, f, hashToken("f"), at)

	pgPurgeAge(t, e, a, "new", time.Date(2026, 6, 15, 9, 59, 0, 0, time.UTC))
	pgPurgeAge(t, e, b, "lost", time.Date(2026, 6, 15, 10, 1, 0, 0, time.UTC))
	pgPurgeAge(t, e, c, "quoted", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	pgPurgeAge(t, e, d, "accepted", time.Date(2021, 6, 15, 9, 59, 0, 0, time.UTC))
	pgPurgeAge(t, e, ee, "done", time.Date(2021, 6, 16, 0, 0, 0, 0, time.UTC))
	pgPurgeAge(t, e, f, "done", time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC))

	// G and H have no request: G was last seen over a day ago, H less.
	seed(t, e, `INSERT INTO customers (name, email, email_key, last_request_at) VALUES ('g', 'g@example.com', 'g@example.com', $1::timestamptz)`,
		time.Date(2027, 6, 14, 9, 0, 0, 0, time.UTC))
	seed(t, e, `INSERT INTO customers (name, email, email_key, last_request_at) VALUES ('h', 'h@example.com', 'h@example.com', $1::timestamptz)`,
		time.Date(2027, 6, 15, 9, 30, 0, 0, time.UTC))

	seed(t, e, `INSERT INTO webhook_events (event_id, type, received_at) VALUES ('evt_old', 'x', $1::timestamptz), ('evt_new', 'x', $2::timestamptz)`,
		at.AddDate(0, 0, -40), at.AddDate(0, 0, -10))

	run := func() {
		t.Helper()
		if err := onCronPurge(sdk.CronEvent{Name: "purge"}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func() string {
		return pgIDs(t, e, `SELECT id FROM requests ORDER BY id`) + "|" + pgIDs(t, e, `SELECT id FROM customers ORDER BY id`)
	}

	run()
	if got, want := pgIDs(t, e, `SELECT id FROM requests ORDER BY id`), strconv.FormatInt(b, 10)+","+strconv.FormatInt(ee, 10)+","; got != want {
		t.Errorf("requests left = %q, want %q", got, want)
	}
	if got := count(t, e, `SELECT count(*) FROM customers`); got != 3 {
		t.Errorf("customers left = %d, want 3 (b, e, h)", got)
	}
	if n := count(t, e, `SELECT count(*) FROM customers WHERE email_key IN ('b@example.com', 'e@example.com', 'h@example.com')`); n != 3 {
		t.Errorf("the wrong customers were kept")
	}
	for _, tbl := range []string{"quotes", "quote_versions", "quote_lines", "acceptances", "payments", "followups", "review_requests"} {
		if n := count(t, e, `SELECT count(*) FROM `+tbl); n != 0 {
			t.Errorf("%s left %d rows", tbl, n)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM request_events WHERE request_id NOT IN (SELECT id FROM requests)`); n != 0 {
		t.Errorf("orphan events = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM webhook_events WHERE event_id = 'evt_new'`); n != 1 {
		t.Errorf("the recent webhook event was deleted")
	}
	if n := count(t, e, `SELECT count(*) FROM webhook_events`); n != 1 {
		t.Errorf("webhook events left = %d, want 1", n)
	}

	// A second run finds nothing to delete.
	before := snapshot()
	run()
	if after := snapshot(); after != before {
		t.Errorf("second run changed data: %q -> %q", before, after)
	}
}

func TestPGPurgeKeepsOptedOutCustomers(t *testing.T) {
	e := openPG(t)
	e.settings = `{"retention_open_months":12,"retention_accepted_years":6}`
	fixedNow(t, time.Date(2027, 6, 15, 10, 0, 0, 0, time.UTC))
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	seed(t, e, `INSERT INTO customers (name, email, email_key, last_request_at, opted_out_at) VALUES ('o', 'o@example.com', 'o@example.com', $1::timestamptz, $1::timestamptz)`, old)
	seed(t, e, `INSERT INTO customers (name, email, email_key, last_request_at) VALUES ('p', 'p@example.com', 'p@example.com', $1::timestamptz)`, old)
	if err := onCronPurge(sdk.CronEvent{Name: "purge"}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM customers WHERE email_key = 'o@example.com'`); n != 1 {
		t.Errorf("the opted-out customer was deleted")
	}
	if n := count(t, e, `SELECT count(*) FROM customers WHERE email_key = 'p@example.com'`); n != 0 {
		t.Errorf("the plain orphan was kept")
	}
}

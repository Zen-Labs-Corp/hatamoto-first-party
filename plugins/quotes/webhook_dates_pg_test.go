package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// datesQuote is a quote with a pending deposit session cs_test_<n>.
type datesQuote struct {
	req, quote, acc int64
	session         string
}

const datesDeposit = 5000

func seedDatesQuote(t *testing.T, e *pgEnvT, n int) datesQuote {
	t.Helper()
	seed(t, e, fmt.Sprintf(`INSERT INTO customers (name, email, email_key) VALUES ('Customer %[1]d', 'c%[1]d@example.com', 'c%[1]d@example.com')`, n))
	seed(t, e, fmt.Sprintf(`INSERT INTO requests (form_id, form_slug, submission_id, customer_id, status, submitted_at)
		SELECT 'f', 'quote-request', 's%[1]d', id, 'quoted', now() FROM customers WHERE email_key = 'c%[1]d@example.com'`, n))
	req := count(t, e, fmt.Sprintf(`SELECT id FROM requests WHERE submission_id = 's%d'`, n))
	seed(t, e, `INSERT INTO quotes (request_id, number, prefix) VALUES ($1, $2, 'Q-')`, req, 1000+n)
	quote := count(t, e, `SELECT id FROM quotes WHERE request_id = $1`, req)
	seed(t, e, `INSERT INTO quote_versions (quote_id, version, rev, currency, sent_at, hash) VALUES ($1, 1, 1, 'GBP', now(), $2)`, quote, strings.Repeat("a", 64))
	seed(t, e, `INSERT INTO acceptances (quote_id, version, state, typed_name, version_hash, accepted_at)
		VALUES ($1, 1, 'pending', 'A', $2, now())`, quote, strings.Repeat("a", 64))
	acc := count(t, e, `SELECT id FROM acceptances WHERE quote_id = $1`, quote)
	session := "cs_test_" + strconv.Itoa(n)
	seed(t, e, `INSERT INTO payments (acceptance_id, attempt, session_id, amount_minor, currency, status, expires_at)
		VALUES ($1, 0, $2, $3, 'GBP', 'pending', now() + interval '1 hour')`, acc, session, int64(datesDeposit))
	return datesQuote{req, quote, acc, session}
}

// datesWebhookEnv is a database with the resources and the webhook settings.
func datesWebhookEnv(t *testing.T, resourceType string) *pgEnvT {
	t.Helper()
	e := openPG(t)
	rt := ""
	if resourceType != "" {
		rt = `"resource_type":"` + resourceType + `",`
	}
	e.settings = `{` + rt + `"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testWebhookSecret + `","notify_email":"owner@example.com"}`
	seedResources(t, e)
	fixedNow(t, webhookAt)
	return e
}

// paidEvent delivers a paid event; metadata is extra metadata JSON members.
func paidEvent(eventID, session, metadata string) (int, string) {
	md := `"hm_plugin":"quotes"`
	if metadata != "" {
		md += "," + metadata
	}
	body := `{"id":"` + eventID + `","type":"checkout.session.completed","data":{"object":{"id":"` + session + `","payment_status":"paid",` +
		`"amount_total":` + strconv.Itoa(datesDeposit) + `,"currency":"gbp","payment_intent":"pi_123","metadata":{` + md + `}}}}`
	resp := serveStripeWebhook(signed(body))
	return resp.Status, resp.Body
}

// seedHold writes a held row (and, for the hall, its covered rows) for a quote.
func seedHold(t *testing.T, e *pgEnvT, resource, day string, q datesQuote, version int) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO dates (resource, date, state, request_id, quote_id, hold_version, expires_at)
		VALUES ($1, $2::date, 'held', $3, $4, $5, now() + interval '3 days')`, resource, day, q.req, q.quote, version)
	id := count(t, e, `SELECT id FROM dates WHERE resource = $1 AND date = $2::date`, resource, day)
	if resource == "hall" {
		seed(t, e, `INSERT INTO dates (resource, date, state, parent_id) VALUES ('lawn', $1::date, 'covered', $2), ('bar', $1::date, 'covered', $2)`, day, id)
	}
	seed(t, e, `UPDATE quotes SET date_resource = $2, date_on = $3::date WHERE id = $1`, q.quote, resource, day)
	seed(t, e, `UPDATE payments SET date_id = $2 WHERE session_id = $1`, q.session, id)
	return id
}

func outcomeOf(t *testing.T, e *pgEnvT, event string) string {
	t.Helper()
	var got struct {
		O string `json:"o"`
	}
	if err := dbJSON(`SELECT jsonb_build_object('o', outcome) FROM webhook_events WHERE event_id = $1::text`, &got, event); err != nil {
		t.Fatal(err)
	}
	return got.O
}

// ISC-6: the paid event books the held date, once.
func TestPGWebhookDatesBooksTheHold(t *testing.T) {
	e := datesWebhookEnv(t, "room")
	q := seedDatesQuote(t, e, 1)
	day := guardDay(3)
	hold := seedHold(t, e, "hall", day, q, 1)
	md := `"date_id":"` + strconv.FormatInt(hold, 10) + `","hold_version":"1"`
	if code, body := paidEvent("evt_1", q.session, md); code != 200 || !strings.Contains(body, `"paid"`) {
		t.Fatalf("event = %d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE id = $1 AND state = 'booked' AND expires_at IS NULL`, hold); n != 1 {
		t.Fatal("the hold is not booked")
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date AND state = 'covered'`, day); n != 2 {
		t.Error("the covered rows changed")
	}
	if n := count(t, e, `SELECT count(*) FROM payments WHERE session_id = $1 AND status = 'paid' AND lost_date_at IS NULL`, q.session); n != 1 {
		t.Error("the payment is not plainly paid")
	}
	if code, body := paidEvent("evt_1", q.session, md); code != 200 || !strings.Contains(body, "duplicate") {
		t.Errorf("replay = %d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date`, day); n != 3 {
		t.Errorf("rows = %d after the replay", n)
	}
}

// ISC-7: no hold: pay still works and books the date when it is free.
func TestPGWebhookDatesFreePathBooksAndCovers(t *testing.T) {
	e := datesWebhookEnv(t, "room")
	q := seedDatesQuote(t, e, 1)
	day := guardDay(3)
	seed(t, e, `UPDATE quotes SET date_resource = 'hall', date_on = $2::date WHERE id = $1`, q.quote, day)
	if code, body := paidEvent("evt_1", q.session, ""); code != 200 || !strings.Contains(body, `"paid"`) {
		t.Fatalf("event = %d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE resource = 'hall' AND date = $1::date AND state = 'booked' AND request_id = $2 AND quote_id = $3`, day, q.req, q.quote); n != 1 {
		t.Error("the hall is not booked")
	}
	if n := count(t, e, `SELECT count(*) FROM dates c JOIN dates h ON h.id = c.parent_id WHERE c.state = 'covered' AND h.resource = 'hall'`); n != 2 {
		t.Error("the covered rows are missing")
	}
}

// ISC-8: a date that is gone means the money is kept, the date is not booked,
// the owner is told and the payment is marked.
func TestPGWebhookDatesLostDate(t *testing.T) {
	e := datesWebhookEnv(t, "room")
	q1, q2 := seedDatesQuote(t, e, 1), seedDatesQuote(t, e, 2)
	day := guardDay(3)
	seed(t, e, `UPDATE quotes SET date_resource = 'lawn', date_on = $2::date WHERE id = $1`, q1.quote, day)
	seed(t, e, `UPDATE quotes SET date_resource = 'hall', date_on = $2::date WHERE id = $1`, q2.quote, day)
	if _, body := paidEvent("evt_1", q1.session, ""); !strings.Contains(body, `"paid"`) {
		t.Fatalf("first = %s", body)
	}
	before := len(e.mails)
	code, body := paidEvent("evt_2", q2.session, "")
	if code != 200 || !strings.Contains(body, `"lost_date"`) {
		t.Fatalf("second = %d %s", code, body)
	}
	if outcomeOf(t, e, "evt_2") != "lost_date" {
		t.Error("the event outcome is not lost_date")
	}
	if n := count(t, e, `SELECT count(*) FROM payments WHERE session_id = $1 AND status = 'paid' AND lost_date_at IS NOT NULL`, q2.session); n != 1 {
		t.Error("the payment is not marked lost-date")
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date`, day); n != 1 {
		t.Errorf("rows = %d, the lost booking wrote something", n)
	}
	if n := count(t, e, `SELECT count(*) FROM requests WHERE id = $1 AND status = 'accepted'`, q2.req); n != 1 {
		t.Error("the accepted quote did not stay accepted")
	}
	joined := ""
	for _, m := range e.mails[before:] {
		joined += m["subject"].(string) + "|"
	}
	if !strings.Contains(joined, "no longer free") || !strings.Contains(joined, "Deposit paid") {
		t.Errorf("owner mails = %s", joined)
	}
}

func TestPGWebhookDatesHoldVersionMismatchLosesTheDate(t *testing.T) {
	e := datesWebhookEnv(t, "room")
	q := seedDatesQuote(t, e, 1)
	hold := seedHold(t, e, "lawn", guardDay(3), q, 2)
	md := `"date_id":"` + strconv.FormatInt(hold, 10) + `","hold_version":"1"`
	if _, body := paidEvent("evt_1", q.session, md); !strings.Contains(body, `"lost_date"`) {
		t.Fatalf("body = %s", body)
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE id = $1 AND state = 'held'`, hold); n != 1 {
		t.Error("a mismatched version booked the hold")
	}
}

// F1: a site without dates takes the paid event exactly as before, whatever
// the metadata says.
func TestPGWebhookDatesOffIsTheTradesFlow(t *testing.T) {
	e := datesWebhookEnv(t, "")
	q := seedDatesQuote(t, e, 1)
	hold := seedHold(t, e, "lawn", guardDay(3), q, 1)
	md := `"date_id":"` + strconv.FormatInt(hold, 10) + `","hold_version":"1"`
	if code, body := paidEvent("evt_1", q.session, md); code != http.StatusOK || !strings.Contains(body, `"paid"`) {
		t.Fatalf("event = %d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE state = 'booked'`); n != 0 {
		t.Error("dates were touched with dates off")
	}
	if n := count(t, e, `SELECT count(*) FROM payments WHERE status = 'paid' AND lost_date_at IS NULL`); n != 1 {
		t.Error("payment not plainly paid")
	}
}

func TestHoldMetadata(t *testing.T) {
	for name, c := range map[string]struct {
		md  map[string]string
		id  string
		ver int
	}{
		"both":        {map[string]string{"date_id": "42", "hold_version": "3"}, "42", 3},
		"none":        {nil, "", 0},
		"not digits":  {map[string]string{"date_id": "4;2", "hold_version": "x"}, "", 0},
		"too long":    {map[string]string{"date_id": "1234567890123456789"}, "", 0},
		"negative":    {map[string]string{"date_id": "-1", "hold_version": "-2"}, "", 0},
		"no version":  {map[string]string{"date_id": "7"}, "7", 0},
		"empty value": {map[string]string{"date_id": ""}, "", 0},
	} {
		if id, v := holdMetadata(c.md); id != c.id || v != c.ver {
			t.Errorf("%s: %q %d, want %q %d", name, id, v, c.id, c.ver)
		}
	}
}

// A lost-date payment is listed by the calendar, can be loaded for a refund
// and is marked once; a payment that booked its date is not refundable.
func TestPGLostDatePaymentRefundable(t *testing.T) {
	e := datesWebhookEnv(t, "room")
	q1, q2 := seedDatesQuote(t, e, 1), seedDatesQuote(t, e, 2)
	day := guardDay(3)
	seed(t, e, `UPDATE quotes SET date_resource = 'lawn', date_on = $2::date WHERE id = $1`, q1.quote, day)
	seed(t, e, `UPDATE quotes SET date_resource = 'lawn', date_on = $2::date WHERE id = $1`, q2.quote, day)
	paidEvent("evt_1", q1.session, "")
	paidEvent("evt_2", q2.session, "")
	pay := func(q datesQuote) int64 {
		return count(t, e, `SELECT id FROM payments WHERE session_id = $1`, q.session)
	}

	var got *struct {
		PaymentIntent string `json:"payment_intent"`
		AmountMinor   int64  `json:"amount_minor"`
		Refunded      bool   `json:"refunded"`
	}
	if err := dbJSON(refundablePaymentSQL, &got, pay(q1)); err != nil || got != nil {
		t.Fatalf("a booked payment is refundable: %+v, %v", got, err)
	}
	if err := dbJSON(refundablePaymentSQL, &got, pay(q2)); err != nil || got == nil || got.PaymentIntent != "pi_123" || got.AmountMinor != datesDeposit || got.Refunded {
		t.Fatalf("lost-date payment = %+v, %v", got, err)
	}
	cal := adminJSON(t, "GET", "/admin/calendar", "", nil, "month="+day[:7], http.StatusOK)
	lost, _ := cal["lost_dates"].([]any)
	if len(lost) != 1 || lost[0].(map[string]any)["refunded"] != false || lost[0].(map[string]any)["ref"] != "Q-1002" {
		t.Fatalf("lost_dates = %v", cal["lost_dates"])
	}
	for i := 0; i < 2; i++ {
		n, err := dbExecN(markRefundedSQL, pay(q2), webhookAt, "re_1Abc")
		if err != nil || (i == 0) != (n == 1) {
			t.Errorf("mark %d = %d, %v", i, n, err)
		}
	}
	if err := dbJSON(refundablePaymentSQL, &got, pay(q2)); err != nil || got == nil || !got.Refunded {
		t.Errorf("after the refund = %+v, %v", got, err)
	}
	// The open sessions of a hold are read before the hold goes.
	q3 := seedDatesQuote(t, e, 3)
	hold := seedHold(t, e, "bar", guardDay(5), q3, 1)
	if ids := pendingSessions(hold); len(ids) != 1 || ids[0] != q3.session {
		t.Errorf("pending sessions = %v", ids)
	}
}

// A session made before the request got its hold carries no date_id; the
// request's own hold on the date is then the date it pays for.
func TestPGWebhookDatesOwnHoldAfterTheSession(t *testing.T) {
	e := datesWebhookEnv(t, "room")
	q := seedDatesQuote(t, e, 1)
	day := guardDay(3)
	seed(t, e, `INSERT INTO dates (resource, date, state, request_id, quote_id, hold_version, expires_at)
		VALUES ('hall', $1::date, 'held', $2, $3, 1, now() + interval '3 days')`, day, q.req, q.quote)
	seed(t, e, `UPDATE quotes SET date_resource = 'hall', date_on = $2::date WHERE id = $1`, q.quote, day)
	if code, body := paidEvent("evt_1", q.session, ""); code != 200 || !strings.Contains(body, `"paid"`) {
		t.Fatalf("event = %d %s", code, body)
	}
	if got := outcomeOf(t, e, "evt_1"); got != "paid" {
		t.Errorf("outcome = %s", got)
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE resource = 'hall' AND date = $1::date AND state = 'booked' AND expires_at IS NULL AND request_id = $2`, day, q.req); n != 1 {
		t.Error("the own hold is not booked")
	}
	if n := count(t, e, `SELECT count(*) FROM payments WHERE session_id = $1 AND status = 'paid' AND lost_date_at IS NULL`, q.session); n != 1 {
		t.Error("the payment is not plainly paid")
	}
}

func TestPGDateTakenSQL(t *testing.T) {
	e := datesWebhookEnv(t, "room")
	other := seedDatesQuote(t, e, 1)
	mine := seedDatesQuote(t, e, 2)
	day := guardDay(3)
	taken := func() bool {
		var got bool
		if err := dbJSON(dateTakenSQL, &got, mine.quote); err != nil {
			t.Fatal(err)
		}
		return got
	}
	seed(t, e, `UPDATE quotes SET date_resource = 'lawn', date_on = $2::date WHERE id = $1`, mine.quote, day)
	if taken() {
		t.Error("a free date is taken")
	}
	seedHold(t, e, "hall", day, other, 1) // the hall covers the lawn
	seed(t, e, `UPDATE quotes SET date_resource = 'lawn', date_on = $2::date WHERE id = $1`, mine.quote, day)
	if !taken() {
		t.Error("a date held through a covering resource is free")
	}
	seed(t, e, `UPDATE quotes SET date_on = NULL WHERE id = $1`, mine.quote)
	if taken() {
		t.Error("a quote without a date is taken")
	}
}

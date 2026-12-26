package main

import (
	"encoding/json"
	"time"
)

// The customer's writes. Each is one db.exec with guards, so rows_affected 1
// says it worked and 0 says the quote moved on (answered, superseded or no
// longer quoted). Times are the Go clock, never the database's.

const (
	// acceptSQL records the acceptance of the latest sent version while the
	// request is quoted and the hash is the one the customer saw. It writes a
	// draft row over or inserts a new one, moves the request to accepted when
	// nothing is due and always adds the request event (the one row it changes).
	acceptSQL = `WITH cur AS (
  SELECT q.id AS quote_id, r.id AS request_id, v.version
  FROM quotes q JOIN requests r ON r.id = q.request_id
  JOIN quote_versions v ON v.quote_id = q.id AND v.sent_at IS NOT NULL
  WHERE q.id = $1::bigint AND r.status = 'quoted' AND v.version = $2::int AND v.hash = $3::text
    AND v.version = (SELECT max(version) FROM quote_versions WHERE quote_id = q.id AND sent_at IS NOT NULL)),
a AS (
  INSERT INTO acceptances (quote_id, version, state, ticked, typed_name, terms_ticked, early_start, early_start_text,
    notice_text, version_hash, total_minor, deposit_minor, currency, accepted_at, created_at, updated_at)
  SELECT quote_id, version, $4::text, $5::text::jsonb, $6::text, true, $7::boolean, $8::text,
    $9::text, $3::text, $10::bigint, $11::bigint, $12::text, $13::timestamptz, $13::timestamptz, $13::timestamptz
  FROM cur
  ON CONFLICT (quote_id, version) DO UPDATE SET state = EXCLUDED.state, ticked = EXCLUDED.ticked,
    typed_name = EXCLUDED.typed_name, terms_ticked = true, early_start = EXCLUDED.early_start,
    early_start_text = EXCLUDED.early_start_text, notice_text = EXCLUDED.notice_text,
    version_hash = EXCLUDED.version_hash, total_minor = EXCLUDED.total_minor, deposit_minor = EXCLUDED.deposit_minor,
    currency = EXCLUDED.currency, accepted_at = EXCLUDED.accepted_at, updated_at = EXCLUDED.updated_at
  WHERE acceptances.state = 'draft' RETURNING id),
m AS (
  UPDATE requests SET status = 'accepted', updated_at = $13::timestamptz
  WHERE id IN (SELECT request_id FROM cur) AND $4::text = 'accepted' AND EXISTS (SELECT 1 FROM a) AND status = 'quoted'
  RETURNING id)
INSERT INTO request_events (request_id, from_status, to_status, actor, reason, created_at)
SELECT request_id, 'quoted', CASE WHEN $4::text = 'accepted' THEN 'accepted' ELSE 'quoted' END, 'customer',
  CASE WHEN $4::text = 'accepted' THEN '' ELSE 'Accepted, deposit pending' END, $13::timestamptz
FROM cur WHERE EXISTS (SELECT 1 FROM a)`

	// declineSQL moves a quoted request to lost and records why.
	declineSQL = `WITH m AS (
  UPDATE requests r SET status = 'lost', lost_reason = $2::text, updated_at = $3::timestamptz
  FROM quotes q WHERE q.id = $1::bigint AND r.id = q.request_id AND r.status = 'quoted' RETURNING r.id)
INSERT INTO request_events (request_id, from_status, to_status, actor, reason, created_at)
SELECT id, 'quoted', 'lost', 'customer', $2::text, $3::timestamptz FROM m`

	// askSQL records a question; the request stays quoted.
	askSQL = `INSERT INTO request_events (request_id, from_status, to_status, actor, reason, created_at)
SELECT r.id, 'quoted', 'quoted', 'customer', $2::text, $3::timestamptz
FROM quotes q JOIN requests r ON r.id = q.request_id WHERE q.id = $1::bigint AND r.status = 'quoted'`

	paymentAttemptsSQL = `SELECT to_jsonb(count(*)) FROM payments WHERE acceptance_id = $1::bigint`

	// insertPaymentSQL stores a new session of a pending acceptance; the same
	// attempt or session twice changes nothing.
	insertPaymentSQL = `INSERT INTO payments (acceptance_id, attempt, session_id, checkout_url, amount_minor, currency,
  status, expires_at, created_at, updated_at, date_id)
SELECT $1::bigint, $2::int, $3::text, $4::text, $5::bigint, $6::text, 'pending', $7::timestamptz, $8::timestamptz, $8::timestamptz,
  (SELECT id FROM dates WHERE id = NULLIF($9::bigint, 0))
WHERE EXISTS (SELECT 1 FROM acceptances WHERE id = $1::bigint AND state = 'pending')
ON CONFLICT DO NOTHING`
)

// acceptIn is one acceptance. State is accepted when nothing is due, pending
// when a deposit is.
type acceptIn struct {
	QuoteID        int64
	Version        int
	VersionHash    string
	State          string
	Ticked         []int
	TypedName      string
	EarlyStart     bool
	EarlyStartText string
	NoticeText     string
	TotalMinor     int64
	DepositMinor   int64
	Currency       string
	At             time.Time
}

// recordAcceptance stores an acceptance; false when the quote moved on.
func recordAcceptance(in acceptIn) (bool, error) {
	ticked, err := json.Marshal(append([]int{}, in.Ticked...))
	if err != nil {
		return false, err
	}
	n, err := dbExecN(acceptSQL, in.QuoteID, in.Version, in.VersionHash, in.State, string(ticked), in.TypedName,
		in.EarlyStart, in.EarlyStartText, in.NoticeText, in.TotalMinor, in.DepositMinor, in.Currency, in.At)
	return n == 1, err
}

// recordDecline moves the request to lost with the reason; false when it is no longer quoted.
func recordDecline(quoteID int64, reason string, at time.Time) (bool, error) {
	n, err := dbExecN(declineSQL, quoteID, reason, at)
	return n == 1, err
}

// Owner mail limits for customer questions: the questions are always stored,
// only the mail is held back.
const (
	askMailGap      = 10 * time.Minute // one owner mail per quote per gap
	askMailsPerHour = 20               // site-wide; the rest wait in the Inbox

	// askMailDueSQL counts the customer questions on this quote since $2 and the
	// quotes with a question since $3 (one quote's flood counts once).
	askMailDueSQL = `SELECT jsonb_build_object(
  'quote', (SELECT count(*) FROM request_events e JOIN quotes q ON q.request_id = e.request_id
     WHERE q.id = $1::bigint AND e.actor = 'customer' AND e.reason LIKE 'Asked for a change:%' AND e.created_at > $2::timestamptz),
  'all', (SELECT count(DISTINCT e.request_id) FROM request_events e WHERE e.actor = 'customer' AND e.reason LIKE 'Asked for a change:%' AND e.created_at > $3::timestamptz))`
)

// askMailDue reports whether the question just stored (at) should be mailed: it
// is the only one on the quote in the last askMailGap and at most askMailsPerHour
// quotes were asked about in the last hour. A read error means no mail.
func askMailDue(quoteID int64, at time.Time) bool {
	var n struct{ Quote, All int }
	if err := dbJSON(askMailDueSQL, &n, quoteID, at.Add(-askMailGap), at.Add(-time.Hour)); err != nil {
		logf("warn", "quotes: question mail limit unreadable")
		return false
	}
	return n.Quote <= 1 && n.All <= askMailsPerHour
}

// recordAsk adds a customer question to the request timeline.
func recordAsk(quoteID int64, reason string, at time.Time) (bool, error) {
	n, err := dbExecN(askSQL, quoteID, reason, at)
	return n == 1, err
}

// paymentAttempts counts the sessions already made for an acceptance.
func paymentAttempts(acceptanceID int64) (int, error) {
	var n int
	err := dbJSON(paymentAttemptsSQL, &n, acceptanceID)
	return n, err
}

// paymentIn is a new Checkout session.
type paymentIn struct {
	AcceptanceID int64
	Attempt      int
	SessionID    string
	CheckoutURL  string
	AmountMinor  int64
	Currency     string
	ExpiresAt    time.Time
	At           time.Time
	DateID       int64 // the date hold this deposit books, 0 for none
}

// recordPayment stores a pending session; false when the acceptance is not
// pending or the attempt or session is already stored.
func recordPayment(p paymentIn) (bool, error) {
	n, err := dbExecN(insertPaymentSQL, p.AcceptanceID, p.Attempt, p.SessionID, p.CheckoutURL, p.AmountMinor,
		p.Currency, p.ExpiresAt, p.At, p.DateID)
	return n == 1, err
}

// declineReasons are the closed list the decline form offers.
var declineReasons = []struct{ Value, Label string }{
	{"price", "The price"},
	{"timing", "The timing"},
	{"elsewhere", "I went with someone else"},
	{"not_needed", "I no longer need the work"},
	{"other", "Another reason"},
}

// declineText is the lost reason for a posted choice and detail: "Declined:
// <label>[: detail]", at most 200 characters. False for a value off the list.
func declineText(value, detail string) (string, bool) {
	for _, r := range declineReasons {
		if r.Value == value {
			text := "Declined: " + r.Label
			if detail != "" {
				text += ": " + detail
			}
			return capRunes(text, 200), true
		}
	}
	return "", false
}

// askReason is the timeline reason of a question, at most 200 characters.
func askReason(text string) string {
	return capRunes("Asked for a change: "+oneLine(text), 200)
}

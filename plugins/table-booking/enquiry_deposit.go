package main

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("POST /admin/enquiries/{id}/deposit", serveEnquiryDeposit) }

const (
	minDepositCents  = 50
	depositLinkLife  = 23 * time.Hour
	depositCallsLife = 8 * time.Second
)

// depositIn is the body of the deposit route. The amount is the owner's own
// number and the only source of it.
type depositIn struct {
	AmountCents int64 `json:"amount_cents"`
	AreaID      int64 `json:"area_id,omitempty"` // optional hold override
}

// startEnquiryDepositSQL ($1 enquiry id, $2 amount, $3 currency, $4 area id or
// 0) asks for a deposit in one statement: the enquiry (open, not anonymised,
// date not past) takes the amount and the hold scope (as markBookedSQL) and
// becomes deposit_requested; its earlier pending payment rows are expired and
// their sessions returned; a new pending row is inserted. open is false when
// the enquiry is not open, area_ok when $4 names no online area.
const startEnquiryDepositSQL = `WITH x AS (SELECT id, status FROM tb_enquiries WHERE id = $1::bigint AND anonymised_at IS NULL),
 e AS (SELECT id, exclusive, area_code, email, day, party, space_name FROM tb_enquiries
   WHERE id IN (SELECT id FROM x WHERE status IN ('new', 'replied', 'deposit_requested')) AND day >= current_date),
 a AS (SELECT id FROM tb_areas WHERE online AND CASE WHEN $4::bigint > 0 THEN id = $4::bigint ELSE code = (SELECT area_code FROM e) END),
 u AS (UPDATE tb_enquiries t SET deposit_cents = $2::bigint, currency = upper($3::text), status = 'deposit_requested', hold_all = e.exclusive,
     hold_area_id = CASE WHEN e.exclusive THEN NULL ELSE (SELECT id FROM a) END, updated_at = now()
   FROM e WHERE t.id = e.id AND ($4::bigint = 0 OR EXISTS (SELECT 1 FROM a)) RETURNING t.id),
 old AS (UPDATE tb_payments SET status = 'expired', updated_at = now()
   WHERE enquiry_id IN (SELECT id FROM u) AND kind = 'enquiry' AND status = 'pending' RETURNING stripe_session_id),
 n AS (INSERT INTO tb_payments (booking_id, enquiry_id, kind, amount_cents, currency, status)
   SELECT NULL, id, 'enquiry', $2::bigint, upper($3::text), 'pending' FROM u RETURNING id)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM x), 'open', EXISTS (SELECT 1 FROM e), 'area_ok', $4::bigint = 0 OR EXISTS (SELECT 1 FROM a),
  'row', (SELECT id FROM n), 'old_sessions', COALESCE((SELECT jsonb_agg(stripe_session_id) FROM old WHERE stripe_session_id IS NOT NULL), '[]'::jsonb),
  'email', (SELECT email FROM e), 'day', (SELECT day::text FROM e), 'party', (SELECT party FROM e), 'space_name', (SELECT space_name FROM e))`

// enquirySessionSQL ($1 row, $2 session, $3 link, $4 when it lapses) stores the
// Checkout session on the pending row of an enquiry deposit.
const enquirySessionSQL = `UPDATE tb_payments SET stripe_session_id = $2::text, checkout_url = $3::text, session_expires_at = $4::timestamptz, updated_at = now()
 WHERE id = $1::bigint AND kind = 'enquiry' AND status = 'pending'`

// expireSessions closes sessions of rows that no longer wait for money, best
// effort: a session that is paid anyway finds its row expired and is refunded.
func expireSessions(keys stripeKeys, sessions []string, dl deadline) {
	for _, id := range sessions {
		if err := stripeExpireSession(keys, id, dl); err != nil {
			logStep("enquiry expire", err)
		}
	}
}

// serveEnquiryDeposit is POST /admin/enquiries/{id}/deposit: a Checkout
// payment session for the owner's amount and a mail with its link.
func serveEnquiryDeposit(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var body depositIn
	if !decodeBody(r, &body) || body.AmountCents < minDepositCents || body.AmountCents > maxTotalCents || body.AreaID < 0 || body.AreaID > maxID {
		return badRequest()
	}
	origin := siteOrigin()
	if origin == "" {
		return unavailable()
	}
	keys := loadStripeKeys()
	if !keys.ready() {
		return failReply(http.StatusConflict, "payments not set up")
	}
	s, err := readEngineSettings()
	if err != nil {
		logStep("deposit settings", err)
		return unavailable()
	}
	var start struct {
		Found       bool     `json:"found"`
		Open        bool     `json:"open"`
		AreaOK      bool     `json:"area_ok"`
		Row         int64    `json:"row"`
		OldSessions []string `json:"old_sessions"`
		Email       string   `json:"email"`
		Day         string   `json:"day"`
		Party       int      `json:"party"`
		SpaceName   string   `json:"space_name"`
	}
	if err := dbJSON(startEnquiryDepositSQL, &start, id, body.AmountCents, s.Currency, body.AreaID); err != nil {
		logStep("deposit start", err)
		return unavailable()
	}
	switch {
	case !start.Found:
		return failReply(http.StatusNotFound, "not found")
	case !start.Open:
		return failReply(http.StatusConflict, "not open")
	case !start.AreaOK:
		return badRequest()
	}
	day, _ := parseDate(start.Day)
	dl := newDeadline(depositCallsLife)
	expireSessions(keys, start.OldSessions, dl)

	idem, err := idemKey("enquiry", start.Row, 0)
	if err != nil {
		logStep("deposit install", err)
		_, _ = markSessionExpired(start.Row)
		return unavailable()
	}
	what := start.SpaceName
	if what == "" {
		what = guestCount(start.Party)
	}
	expires := now().Add(depositLinkLife)
	sessionID, pageURL, err := stripeCreateSession(keys, sessionIn{
		Mode: "payment", Kind: "enquiry", Enquiry: id, Amount: body.AmountCents, Currency: s.Currency,
		Label:   "Deposit: " + plainText(what, false) + ", " + enquiryDay(day, "Mon 2 Jan"),
		Success: origin + pathEnquireSent + "?step=paid", Cancel: origin + pathEnquireSent + "?step=unpaid",
		ExpiresAt: expires, Idem: idem,
	}, dl)
	if err != nil || !checkoutURLOK(pageURL) {
		logStep("deposit session", err)
		_, _ = markSessionExpired(start.Row)
		return failReply(http.StatusBadGateway, "payment provider unavailable")
	}
	n, err := dbExecN(enquirySessionSQL, start.Row, sessionID, pageURL, expires.UTC().Format(time.RFC3339))
	if err != nil || n == 0 {
		logStep("deposit record", err)
		_ = stripeExpireSession(keys, sessionID, dl)
		_, _ = markSessionExpired(start.Row)
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{
		"status": "deposit_requested", "checkout_url": pageURL,
		"mailed": depositMail(start.Email, day, body.AmountCents, s, pageURL),
	})
}

// guestCount is "12 guests".
func guestCount(n int) string {
	if n == 1 {
		return "1 guest"
	}
	return strconv.Itoa(n) + " guests"
}

// depositMail sends the payment link to the guest and reports whether it went.
func depositMail(to string, day civilDate, cents int64, s engineSettings, link string) bool {
	lines := []string{
		"The deposit for your date on " + enquiryDay(day, "Monday 2 January 2006") + " is " + amountText(cents, s.Currency) + ".",
		"Pay securely here: " + link,
		"The link works for 23 hours. Once it is paid the space is held for you.",
	}
	if c := contactLine(s); c != "" {
		lines = append(lines, "", c)
	}
	if err := sendMail(to, "Deposit for your date on "+enquiryDay(day, "2 January 2006"), strings.Join(lines, "\n"), htmlOf(lines)); err != nil {
		logStep("deposit mail", err)
		return false
	}
	return true
}

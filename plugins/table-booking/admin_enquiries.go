package main

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("GET /admin/enquiries", serveEnquiries)
	adminRoute("POST /admin/enquiries/{id}/reply", serveEnquiryReply)
	adminRoute("POST /admin/enquiries/{id}/status", serveEnquiryStatus)
}

const (
	maxReplyRunes = 4000
	maxReplies    = 20
)

// listEnquiriesSQL is the pipeline: open enquiries, the bookings of the last
// week, the losses of this month (at most 300 cards, by date) and the areas a
// hold may name. An anonymised enquiry is never listed.
const listEnquiriesSQL = `SELECT jsonb_build_object(
  'enquiries', COALESCE((SELECT jsonb_agg(to_jsonb(r) ORDER BY r.day, r.id) FROM (
    SELECT e.id, e.status, e.day::text AS day, e.at_time, e.party, e.space_name, e.exclusive, e.occasion, e.budget, e.name, e.email, e.phone,
      e.notes, e.replies, e.deposit_cents, e.currency, EXISTS (SELECT 1 FROM tb_area_holds h WHERE h.enquiry_id = e.id) AS hold,
      e.owner_mailed, e.guest_mailed, e.created_at,
      CASE WHEN p.status IS NULL THEN NULL ELSE jsonb_build_object('status', p.status, 'amount_cents', p.amount_cents, 'refunded_cents', p.refunded_cents) END AS payment
    FROM tb_enquiries e
    LEFT JOIN LATERAL (SELECT status, amount_cents, refunded_cents FROM tb_payments WHERE enquiry_id = e.id AND kind = 'enquiry' ORDER BY id DESC LIMIT 1) p ON true
    WHERE e.anonymised_at IS NULL AND (e.status IN ('new', 'replied', 'deposit_requested')
      OR (e.status = 'booked' AND e.day >= current_date - 7)
      OR (e.status = 'lost' AND e.updated_at >= date_trunc('month', now())))
    ORDER BY e.day, e.id LIMIT 300) r), '[]'::jsonb),
  'lost_this_month', (SELECT count(*) FROM tb_enquiries WHERE anonymised_at IS NULL AND status = 'lost' AND updated_at >= date_trunc('month', now())),
  'areas', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', a.id, 'name', a.name) ORDER BY a.name) FROM tb_areas a WHERE a.online), '[]'::jsonb))`

// serveEnquiries is GET /admin/enquiries. deposits_ready tells whether the
// Stripe keys are set, so the page can offer the deposit.
func serveEnquiries(r sdk.HTTPRequest) sdk.HTTPResponse {
	var out map[string]any
	if err := dbJSON(listEnquiriesSQL, &out); err != nil {
		logStep("enquiries list", err)
		return unavailable()
	}
	out["deposits_ready"] = loadStripeKeys().ready()
	return jsonReply(http.StatusOK, out)
}

// replyTargetSQL ($1 id) tells whether the enquiry exists (and is not
// anonymised), where to write and how many replies it holds.
const replyTargetSQL = `SELECT COALESCE((SELECT jsonb_build_object('email', email, 'day', day::text, 'replies', jsonb_array_length(replies))
  FROM tb_enquiries WHERE id = $1::bigint AND anonymised_at IS NULL), '{}'::jsonb)`

// appendReplySQL ($1 id, $2 role, $3 text) stores a sent reply; the first one
// moves a new enquiry to replied. n is 0 when the enquiry is gone or full.
const appendReplySQL = `WITH u AS (UPDATE tb_enquiries SET replies = replies || jsonb_build_array(jsonb_build_object('at', now(), 'role', $2::text, 'text', $3::text)),
  status = CASE WHEN status = 'new' THEN 'replied' ELSE status END, updated_at = now()
  WHERE id = $1::bigint AND anonymised_at IS NULL AND jsonb_array_length(replies) < 20 RETURNING status)
SELECT jsonb_build_object('n', (SELECT count(*) FROM u), 'status', (SELECT status FROM u))`

// serveEnquiryReply is POST /admin/enquiries/{id}/reply. The mail goes first:
// a reply that was not mailed is not stored.
func serveEnquiryReply(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var body struct {
		Text string `json:"text"`
	}
	if !decodeBody(r, &body) {
		return badRequest()
	}
	text := strings.TrimSpace(strings.ReplaceAll(body.Text, "\r\n", "\n"))
	if text == "" || utf8.RuneCountInString(text) > maxReplyRunes || !freeText(text, maxReplyRunes, true) {
		return badRequest()
	}
	var target struct {
		Email   string `json:"email"`
		Day     string `json:"day"`
		Replies int    `json:"replies"`
	}
	if err := dbJSON(replyTargetSQL, &target, id); err != nil {
		logStep("enquiry reply", err)
		return unavailable()
	}
	day, dayOK := parseDate(target.Day)
	if target.Email == "" || !dayOK {
		return failReply(http.StatusNotFound, "not found")
	}
	if target.Replies >= maxReplies {
		return failReply(http.StatusConflict, "too many replies")
	}
	s, err := readEngineSettings()
	if err != nil {
		logStep("enquiry settings", err)
		return unavailable()
	}
	lines := strings.Split(text, "\n")
	if c := contactLine(s); c != "" {
		lines = append(lines, "", c)
	}
	if err := sendMail(target.Email, "Re: your enquiry for "+enquiryDay(day, "2 January 2006"), strings.Join(lines, "\n"), htmlOf(lines)); err != nil {
		logStep("enquiry reply mail", err)
		return failReply(http.StatusBadGateway, "mail not sent")
	}
	var stored struct {
		N      int64  `json:"n"`
		Status string `json:"status"`
	}
	if err := dbJSON(appendReplySQL, &stored, id, r.User.Role, text); err != nil {
		logStep("enquiry reply store", err)
		return unavailable()
	}
	if stored.N == 0 {
		return failReply(http.StatusConflict, "too many replies")
	}
	return jsonReply(http.StatusOK, map[string]any{"status": stored.Status})
}

// markBookedSQL ($1 id, $2 area id or 0) books an open enquiry and places its
// hold in one statement. The scope: an exclusive space holds every area;
// otherwise the area named by $2, else the area of the enquiry's area code.
// open is false when the enquiry is not new, replied or deposit_requested;
// area_ok is false when $2 names no online area.
const markBookedSQL = `WITH x AS (SELECT id, status FROM tb_enquiries WHERE id = $1::bigint AND anonymised_at IS NULL),
 e AS (SELECT id, exclusive, area_code FROM tb_enquiries WHERE id IN (SELECT id FROM x WHERE status IN ('new', 'replied', 'deposit_requested'))),
 a AS (SELECT id FROM tb_areas WHERE online AND CASE WHEN $2::bigint > 0 THEN id = $2::bigint ELSE code = (SELECT area_code FROM e) END),
 u AS (UPDATE tb_enquiries t SET status = 'booked', hold_all = e.exclusive, hold_area_id = CASE WHEN e.exclusive THEN NULL ELSE (SELECT id FROM a) END, updated_at = now()
   FROM e WHERE t.id = e.id AND ($2::bigint = 0 OR EXISTS (SELECT 1 FROM a)) RETURNING t.id, t.day, t.hold_area_id, t.hold_all),
 h AS (INSERT INTO tb_area_holds (enquiry_id, day, area_id, all_areas)
   SELECT id, day, CASE WHEN hold_all THEN NULL ELSE hold_area_id END, hold_all FROM u WHERE hold_all OR hold_area_id IS NOT NULL
   ON CONFLICT ON CONSTRAINT tb_area_holds_enquiry_key DO NOTHING RETURNING 1)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM x), 'open', EXISTS (SELECT 1 FROM e), 'area_ok', $2::bigint = 0 OR EXISTS (SELECT 1 FROM a),
  'booked', (SELECT count(*) FROM u), 'hold', (SELECT count(*) FROM h))`

// markLostSQL ($1 id, $2 refund) closes an enquiry that is not lost yet,
// releases its hold and expires its pending payment row in one statement. With
// $2 the paid deposit becomes a refund to give back (a refund_failed row gets
// a fresh start). It returns the sessions of the expired rows.
const markLostSQL = `WITH x AS (SELECT id, status FROM tb_enquiries WHERE id = $1::bigint AND anonymised_at IS NULL),
 u AS (UPDATE tb_enquiries SET status = 'lost', updated_at = now() WHERE id IN (SELECT id FROM x WHERE status <> 'lost') RETURNING id),
 d AS (DELETE FROM tb_area_holds WHERE enquiry_id IN (SELECT id FROM u) RETURNING 1),
 p AS (UPDATE tb_payments SET status = 'expired', updated_at = now()
   WHERE enquiry_id IN (SELECT id FROM u) AND kind = 'enquiry' AND status = 'pending' RETURNING stripe_session_id),
 r AS (UPDATE tb_payments SET status = 'refund_due', refund_attempts = 0, refund_next_at = NULL, refund_error = NULL, updated_at = now()
   WHERE $2::bool AND enquiry_id IN (SELECT id FROM x) AND kind = 'enquiry' AND status IN ('paid', 'refund_failed') AND stripe_intent_id IS NOT NULL RETURNING id)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM x), 'lost', (SELECT count(*) FROM u), 'released', (SELECT count(*) FROM d), 'refund_due', (SELECT count(*) FROM r),
  'sessions', COALESCE((SELECT jsonb_agg(stripe_session_id) FROM p WHERE stripe_session_id IS NOT NULL), '[]'::jsonb))`

// serveEnquiryStatus is POST /admin/enquiries/{id}/status.
func serveEnquiryStatus(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var body struct {
		Status string `json:"status"`
		AreaID int64  `json:"area_id,omitempty"`
		Refund bool   `json:"refund,omitempty"`
	}
	if !decodeBody(r, &body) || body.AreaID < 0 || body.AreaID > maxID {
		return badRequest()
	}
	switch body.Status {
	case "booked":
		if body.Refund {
			return badRequest()
		}
		return bookEnquiry(id, body.AreaID)
	case "lost":
		if body.AreaID != 0 {
			return badRequest()
		}
		if body.Refund && !isOwner(r.User) { // before any change: giving money back is the owner's
			return forbidden()
		}
		return loseEnquiry(id, body.Refund)
	}
	return badRequest()
}

func bookEnquiry(id, areaID int64) sdk.HTTPResponse {
	var res struct {
		Found  bool  `json:"found"`
		Open   bool  `json:"open"`
		AreaOK bool  `json:"area_ok"`
		Booked int64 `json:"booked"`
		Hold   int64 `json:"hold"`
	}
	if err := dbJSON(markBookedSQL, &res, id, areaID); err != nil {
		logStep("enquiry book", err)
		return unavailable()
	}
	switch {
	case !res.Found:
		return failReply(http.StatusNotFound, "not found")
	case !res.Open:
		return failReply(http.StatusConflict, "not open")
	case !res.AreaOK:
		return badRequest()
	}
	return jsonReply(http.StatusOK, map[string]any{"status": "booked", "hold": res.Hold > 0})
}

func loseEnquiry(id int64, refund bool) sdk.HTTPResponse {
	var res struct {
		Found     bool     `json:"found"`
		Lost      int64    `json:"lost"`
		RefundDue int64    `json:"refund_due"`
		Sessions  []string `json:"sessions"`
	}
	if err := dbJSON(markLostSQL, &res, id, refund); err != nil {
		logStep("enquiry lose", err)
		return unavailable()
	}
	if !res.Found {
		return failReply(http.StatusNotFound, "not found")
	}
	if len(res.Sessions) > 0 {
		if keys := loadStripeKeys(); keys.ready() {
			expireSessions(keys, res.Sessions, newDeadline(depositCallsLife))
		}
	}
	if res.RefundDue > 0 { // committed as refund_due; a failed call is retried by the hourly run
		_ = refundNow(0)
	}
	return jsonReply(http.StatusOK, map[string]any{"status": "lost", "refund": res.RefundDue > 0})
}

package main

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// placementsAdminSQL answers one page of placements as a jsonb document. Args:
// $1 filter (active, ending, held, past or all), $2 offset, $3 the clock,
// $4 reminder days, $5 start of this month, $6 start of next month. No
// payment intent, session or contributor leaves the database.
const placementsAdminSQL = `WITH k AS (SELECT x.*, p.title AS plan_title, p.spots, coalesce(e.name, x.entity_id) AS entry
  FROM lst_placements x JOIN lst_plans p ON p.id = x.plan_id LEFT JOIN lst_entries e ON e.entity_id = x.entity_id
  WHERE $1::text = 'all'
   OR ($1::text = 'active' AND x.status = 'active')
   OR ($1::text = 'ending' AND x.status = 'active' AND x.ends_at <= $3::timestamptz + make_interval(days => $4::int))
   OR ($1::text = 'held' AND x.status = 'held' AND x.hold_until > $3::timestamptz)
   OR ($1::text = 'past' AND x.status IN ('ended', 'refunded', 'cancelled')))
SELECT jsonb_build_object(
 'rows', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', y.id, 'entry', y.entry, 'entity_id', y.entity_id, 'plan', y.plan_title,
    'scope_id', y.scope_id, 'slot', y.slot, 'spots', y.spots, 'status', y.status, 'comp', y.comp, 'hold_until', y.hold_until,
    'starts_at', y.starts_at, 'ends_at', y.ends_at, 'amount_minor', y.amount_minor, 'currency', y.currency,
    'paid_not_placed', (y.status = 'cancelled' AND y.payment_intent <> '' AND y.starts_at IS NULL AND y.refund_id = ''),
    'refundable', (NOT y.comp AND y.payment_intent <> '' AND y.refund_id = '' AND y.status IN ('active', 'ended', 'cancelled')))
    ORDER BY y.created_at DESC, y.id DESC)
  FROM (SELECT * FROM k ORDER BY created_at DESC, id DESC LIMIT 50 OFFSET $2::int) y), '[]'::jsonb),
 'total', (SELECT count(*) FROM k),
 'counts', jsonb_build_object(
   'active', (SELECT count(*) FROM lst_placements WHERE status = 'active'),
   'ending', (SELECT count(*) FROM lst_placements WHERE status = 'active' AND ends_at <= $3::timestamptz + make_interval(days => $4::int)),
   'held', (SELECT count(*) FROM lst_placements WHERE status = 'held' AND hold_until > $3::timestamptz)),
 'revenue', COALESCE((SELECT jsonb_agg(jsonb_build_object('currency', r.currency, 'amount_minor', r.total, 'count', r.n))
   FROM (SELECT currency, sum(amount_minor) AS total, count(*) AS n FROM lst_placements
     WHERE payment_intent <> '' AND status <> 'refunded' AND starts_at >= $5::timestamptz AND starts_at < $6::timestamptz
     GROUP BY currency ORDER BY currency) r), '[]'::jsonb))`

// servePlacementsAdmin is GET /admin/placements, owner only (checked by the
// dispatcher): one page of placements, the counts, this month's takings per
// currency and two booleans about Stripe. The keys never leave Go.
func servePlacementsAdmin(r sdk.HTTPRequest) sdk.HTTPResponse {
	filter := queryValue(r, "status")
	switch filter {
	case "":
		filter = "active"
	case "active", "ending", "held", "past", "all":
	default:
		return failReply(http.StatusBadRequest, "status must be active, ending, held, past or all")
	}
	page, msg := pageArg(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	s := loadSettings()
	at := now().UTC()
	month := time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, time.UTC)
	var out struct {
		Rows    []map[string]any `json:"rows"`
		Total   int              `json:"total"`
		Counts  map[string]int   `json:"counts"`
		Revenue []map[string]any `json:"revenue"`
	}
	if err := dbJSON(placementsAdminSQL, &out, filter, (page-1)*perPage, stamp(at), s.Place.ReminderDays, stamp(month), stamp(month.AddDate(0, 1, 0))); err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{
		"rows": out.Rows, "total": out.Total, "counts": out.Counts, "revenue": out.Revenue, "page": page, "per_page": perPage,
		"test_mode": s.Place.TestModeNote && s.Place.testMode(), "stripe_ready": s.Place.stripeReady(),
	})
}

// servePlacementComp is POST /admin/placements {plan_id, scope_id, entity_id}:
// the owner gives an entry a free spot. It takes a slot through the same SQL
// as a hold, so the cap and the one-spot-per-entry rule hold.
func servePlacementComp(r sdk.HTTPRequest) sdk.HTTPResponse {
	var body struct {
		PlanID   int64  `json:"plan_id"`
		ScopeID  string `json:"scope_id"`
		EntityID string `json:"entity_id"`
	}
	if msg := decodeBody(r, &body); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	if body.PlanID < 1 || !entryIDRe.MatchString(body.ScopeID) || !entryIDRe.MatchString(body.EntityID) {
		return failReply(http.StatusBadRequest, "send plan_id, scope_id and entity_id")
	}
	target, err := loadPlacementTarget(body.PlanID, body.EntityID)
	switch {
	case err != nil:
		return unavailable()
	case target == nil:
		return plain(http.StatusNotFound, "not found")
	case !target.allowed(body.ScopeID):
		return failReply(http.StatusBadRequest, "the entry does not fit this plan and scope")
	}
	got, err := takeSlot(body.PlanID, body.ScopeID, body.EntityID, nil, true, time.Time{}, now())
	switch {
	case errors.Is(err, errJustTaken):
		return failReply(http.StatusConflict, "no free spot in this plan and scope")
	case errors.Is(err, errAlreadyLive):
		return failReply(http.StatusConflict, "this entry already has a spot in this plan and scope")
	case err != nil:
		return unavailable()
	}
	if target.Kind == "site" {
		dropPlacedCache()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": got.ID})
}

// placementActionSQL reads what refund and cancel decide on.
const placementActionSQL = `SELECT jsonb_build_object('status', x.status, 'comp', x.comp, 'payment_intent', x.payment_intent,
 'refund_id', x.refund_id, 'amount_minor', x.amount_minor, 'session_id', x.session_id, 'kind', p.scope_kind)
FROM lst_placements x JOIN lst_plans p ON p.id = x.plan_id WHERE x.id = $1::bigint`

const placementRefundedSQL = `UPDATE lst_placements SET status = 'refunded', refund_id = $2::text,
 ends_at = least(ends_at, $3::timestamptz), updated_at = $3::timestamptz WHERE id = $1::bigint AND refund_id = ''`

const placementCancelSQL = `UPDATE lst_placements SET status = 'cancelled',
 ends_at = CASE WHEN status = 'active' THEN $2::timestamptz ELSE ends_at END, updated_at = $2::timestamptz
 WHERE id = $1::bigint AND status IN ('held', 'active')`

func placementChanged() sdk.HTTPResponse {
	return failReply(http.StatusConflict, "This placement changed; reload.")
}

// servePlacementAction is POST /admin/placements/{id}/{action}: refund (the
// whole payment, on the owner's click only) or cancel.
func servePlacementAction(r sdk.HTTPRequest) sdk.HTTPResponse {
	action := r.PathValues["action"]
	if !alertIDRe.MatchString(r.PathValues["id"]) || !slices.Contains([]string{"refund", "cancel"}, action) {
		return plain(http.StatusNotFound, "not found")
	}
	id, _ := strconv.ParseInt(r.PathValues["id"], 10, 64)
	var row struct {
		Status        string `json:"status"`
		Comp          bool   `json:"comp"`
		PaymentIntent string `json:"payment_intent"`
		RefundID      string `json:"refund_id"`
		AmountMinor   int64  `json:"amount_minor"`
		SessionID     string `json:"session_id"`
		Kind          string `json:"kind"`
	}
	switch err := dbJSON(placementActionSQL, &row, id); {
	case err == errNoRows:
		return plain(http.StatusNotFound, "not found")
	case err != nil:
		return unavailable()
	}
	s := loadSettings()
	dl := stripeDeadline(now().Add(checkoutBudget))
	switch action {
	case "refund":
		if row.Comp || row.PaymentIntent == "" || row.RefundID != "" || !slices.Contains([]string{"active", "ended", "cancelled"}, row.Status) {
			return failReply(http.StatusConflict, "This placement cannot be refunded.")
		}
		if !s.Place.stripeReady() {
			return failReply(http.StatusConflict, "Stripe is not set up.")
		}
		refund, err := stripeRefund(s.Place.StripeKey, row.PaymentIntent, row.AmountMinor, "lst-refund-"+strconv.FormatInt(id, 10), dl)
		switch {
		case errors.Is(err, errStripeDown):
			return failReply(http.StatusServiceUnavailable, "Stripe is unavailable; try again.")
		case err != nil:
			return failReply(http.StatusBadGateway, "refund refused")
		}
		n, err := dbExecN(placementRefundedSQL, id, refund, stamp(now()))
		switch {
		case err != nil:
			// The refund went through; say so in the log and let the retry
			// (same idempotency key) finish the books.
			logID("placement refunded at Stripe, row not updated", strconv.FormatInt(id, 10))
			return unavailable()
		case n == 0:
			return placementChanged()
		}
	case "cancel":
		if row.Status != "held" && row.Status != "active" {
			return placementChanged()
		}
		if row.Status == "held" && row.SessionID != "" && s.Place.stripeReady() {
			// A session Stripe already closed answers a refusal: the hold goes anyway.
			if err := stripeExpireSession(s.Place.StripeKey, row.SessionID, dl); errors.Is(err, errStripeDown) {
				return failReply(http.StatusServiceUnavailable, "Stripe is unavailable; try again.")
			}
		}
		n, err := dbExecN(placementCancelSQL, id, stamp(now()))
		switch {
		case err != nil:
			return unavailable()
		case n == 0:
			return placementChanged()
		}
	}
	if row.Kind == "site" {
		dropPlacedCache()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

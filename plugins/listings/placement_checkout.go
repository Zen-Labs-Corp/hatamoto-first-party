package main

import (
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

const (
	siteScope      = "site" // scope id of a plan of kind site
	holdsPerDay    = 10
	checkoutBudget = 8 * time.Second
)

var placementIDRe = regexp.MustCompile(`^[0-9]{1,18}$`)

// placementTargetSQL reads the plan and the published entry a hold is for.
// The answer is null when either is missing, inactive or deleted.
const placementTargetSQL = `SELECT coalesce((SELECT jsonb_build_object('title', p.title, 'kind', p.scope_kind,
 'scope_ids', to_jsonb(p.scope_ids), 'area_id', coalesce(e.area_id, ''), 'refs', to_jsonb(e.refs))
 FROM lst_plans p, lst_entries e
 WHERE p.id = $1::bigint AND p.active AND p.deleted_at IS NULL AND e.entity_id = $2::text AND e.published), 'null'::jsonb)`

// placementTarget is the answer of placementTargetSQL.
type placementTarget struct {
	Title    string   `json:"title"`
	Kind     string   `json:"kind"`
	ScopeIDs []string `json:"scope_ids"`
	AreaID   string   `json:"area_id"`
	Refs     []string `json:"refs"`
}

// allowed reports whether the entry may take a spot of this plan in scope:
// a site plan has the one scope "site"; an area plan the entry's own area; a
// category plan one of the entry's own categories (an ancestor never counts).
func (t placementTarget) allowed(scope string) bool {
	inPlan := len(t.ScopeIDs) == 0 || slices.Contains(t.ScopeIDs, scope)
	switch t.Kind {
	case "site":
		return scope == siteScope
	case "area":
		return t.AreaID != "" && scope == t.AreaID && inPlan
	case "category":
		return scope != t.AreaID && slices.Contains(t.Refs, scope) && inPlan
	}
	return false
}

// loadPlacementTarget returns the plan/entry pair, nil when there is none.
func loadPlacementTarget(planID int64, entity string) (*placementTarget, error) {
	var t *placementTarget
	if err := dbJSON(placementTargetSQL, &t, planID, entity); err != nil {
		return nil, err
	}
	return t, nil
}

// buyPlacement holds a slot for a manager's entry and opens a Stripe Checkout
// session. Amount, currency and plan come from the plan row, never from the
// form: only the plan id, the entry and the scope are read.
func buyPlacement(key []byte, b back, c *contributor, form url.Values) sdk.HTTPResponse {
	s := loadSettings()
	origin := siteOrigin(s)
	if !s.Place.stripeReady() || origin == "" {
		return msgBack(key, b, "pay_off")
	}
	entity, scope := form.Get("e"), form.Get("s")
	planID, perr := strconv.ParseInt(form.Get("plan"), 10, 64)
	if !entryIDRe.MatchString(entity) || !entryIDRe.MatchString(scope) || perr != nil || planID < 1 {
		return msgBack(key, b, "gone")
	}
	var manager bool
	err := dbJSON(`SELECT to_jsonb(EXISTS (SELECT 1 FROM lst_claims WHERE entity_id = $1::text AND contributor_id = $2::bigint AND status = 'approved'))`, &manager, entity, c.ID)
	switch {
	case err != nil:
		return unavailableReply()
	case !manager:
		return msgBack(key, b, "not_manager")
	}
	target, err := loadPlacementTarget(planID, entity)
	switch {
	case err != nil:
		return unavailableReply()
	case target == nil || !target.allowed(scope):
		return msgBack(key, b, "gone")
	}
	under, err := limitHit("glob", keyedHash(key, "hold", strconv.FormatInt(c.ID, 10)), holdsPerDay)
	switch {
	case err != nil:
		return unavailableReply()
	case !under:
		return msgBack(key, b, "slow_down")
	}
	at := now()
	expires := at.Add(time.Duration(s.Place.HoldMinutes)*time.Minute + time.Minute)
	// The row outlives the Stripe session by five minutes, so the cron never
	// frees a slot while Stripe can still complete the payment.
	holdUntil := expires.Add(5 * time.Minute)
	taken, err := takeSlot(planID, scope, entity, &c.ID, false, holdUntil, at)
	switch err {
	case nil:
	case errJustTaken:
		return msgBack(key, b, "just_taken")
	case errAlreadyLive:
		return msgBack(key, b, "already_live")
	default:
		return unavailableReply()
	}
	id := strconv.FormatInt(taken.ID, 10)
	bk := signBack(key, b)
	if bk == "" {
		cancelHeld(taken.ID)
		return unavailableReply()
	}
	ret := origin + "/p/listings/checkout/return?b=" + url.QueryEscape(bk) + "&p=" + id
	dl := stripeDeadline(now().Add(checkoutBudget))
	sid, page, err := stripeCreateSession(s.Place.StripeKey, sessionIn{
		PlacementID: taken.ID, Title: target.Title, AmountMinor: taken.AmountMinor, Currency: taken.Currency,
		SuccessURL: ret, CancelURL: ret + "&x=1", Email: c.Email, ExpiresAt: expires,
	}, dl)
	if err != nil {
		cancelHeld(taken.ID)
		logID("placement checkout failed", id)
		return msgBack(key, b, "pay_down")
	}
	n, err := dbExecN(`UPDATE lst_placements SET session_id = $2::text, checkout_url = $3::text, updated_at = $4::timestamptz WHERE id = $1::bigint AND status = 'held'`,
		taken.ID, sid, page, stamp(now()))
	if err != nil || n == 0 {
		_ = stripeExpireSession(s.Place.StripeKey, sid, dl)
		cancelHeld(taken.ID)
		return unavailableReply()
	}
	return seeOther(backURL(b, signView(key, view{K: "leave", M: id, X: now().Add(viewMsgTTL).Unix()})))
}

// cancelHeld frees the slot of a hold that never got a session. A failure is
// left to the cron, which cancels the row when its hold runs out.
func cancelHeld(id int64) {
	if err := dbExec(`UPDATE lst_placements SET status = 'cancelled', updated_at = $2::timestamptz WHERE id = $1::bigint AND status = 'held'`, id, stamp(now())); err != nil {
		logID("placement hold not cancelled", strconv.FormatInt(id, 10))
	}
}

// serveCheckoutReturn sends the visitor back to the page they bought from. It
// changes nothing (it is a GET): only the webhook activates a placement.
func serveCheckoutReturn(r sdk.HTTPRequest) sdk.HTTPResponse {
	key, err := hmacSecret()
	if err != nil {
		return unavailableReply()
	}
	first := func(name string) string {
		if v := r.Query[name]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	b, ok := readBack(key, first("b"))
	if !ok {
		return seeOther("/")
	}
	id := first("p")
	if !placementIDRe.MatchString(id) {
		return seeOther(b.P)
	}
	kind := "paid"
	if first("x") == "1" {
		kind = "cancel"
	}
	return seeOther(backURL(b, signView(key, view{K: kind, M: id, X: now().Add(viewMsgTTL).Unix()})))
}

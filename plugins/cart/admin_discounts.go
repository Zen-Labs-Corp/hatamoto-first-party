package main

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// The Discounts screen: list, create, edit and delete discount codes and
// automatic offers. Owner only.

// maxDiscounts bounds the table: the screen lists them all.
const maxDiscounts = 200

const (
	maxDiscountScopeProducts    = 100
	maxDiscountScopeCollections = 20
	maxDiscountUses             = 1_000_000
	maxDiscountMinQty           = 9999
	maxDiscountTiers            = 16
	discountChangedNotice       = "Changed elsewhere, reload."
)

var discountCodeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{3,32}$`)

// sqlDiscountList reads every discount with its uses: used counts the orders
// that bought it, held those still in checkout, amount_off what the bought
// ones took off. The collections are the choices of a collection scope.
const sqlDiscountList = `SELECT jsonb_build_object(
  'discounts', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', d.id, 'code', d.code, 'title', d.title, 'type', d.type,
      'value', d.value, 'scope', d.scope, 'scope_ids', d.scope_ids, 'min_spend', d.min_spend, 'min_qty', d.min_qty,
      'starts_at', d.starts_at, 'ends_at', d.ends_at, 'max_uses', d.max_uses, 'once_per_email', d.once_per_email,
      'active', d.active, 'access_level', d.access_level, 'access_tiers', d.access_tiers, 'used', COALESCE(s.used, 0), 'held', COALESCE(s.held, 0), 'amount_off', COALESCE(s.off, 0),
      'updated_at', d.updated_at) ORDER BY d.id)
    FROM discounts d LEFT JOIN (
      SELECT u.discount_id, count(*) FILTER (WHERE o.status <> 'pending') AS used,
        count(*) FILTER (WHERE o.status = 'pending') AS held,
        COALESCE(sum(o.discount_total) FILTER (WHERE o.status <> 'pending'), 0) AS off
      FROM discount_uses u JOIN orders o ON o.id = u.order_id GROUP BY u.discount_id) s ON s.discount_id = d.id), '[]'::jsonb),
  'collections', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', c.id, 'title', c.title) ORDER BY c.id) FROM collections c), '[]'::jsonb))`

// sqlDiscountInsert adds a discount unless there are 200 already: {id} is
// null then and {full} says so. A taken code is the unique index's error.
const sqlDiscountInsert = `WITH n AS (SELECT count(*) AS c FROM discounts),
ins AS (INSERT INTO discounts (code, title, type, value, scope, scope_ids, min_spend, min_qty, starts_at, ends_at,
    max_uses, once_per_email, active, created_at, updated_at, access_level, access_tiers)
  SELECT NULLIF($1::text, ''), $2, $3, $4::bigint, $5, $6::jsonb, $7::bigint, $8::int, NULLIF($9::text, '')::timestamptz,
    NULLIF($10::text, '')::timestamptz, $11::int, $12::boolean, $13::boolean, $14::timestamptz, $14::timestamptz, $15, $16::jsonb
  WHERE (SELECT c FROM n) < 200 RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM ins), 'full', (SELECT c FROM n) >= 200)`

// sqlDiscountUpdate saves discount $1 while its updated_at is still $15.
// $17 and $18 are the member scope.
// uses is never written here.
const sqlDiscountUpdate = `WITH up AS (UPDATE discounts SET code = NULLIF($2::text, ''), title = $3, type = $4, value = $5::bigint,
    scope = $6, scope_ids = $7::jsonb, min_spend = $8::bigint, min_qty = $9::int, starts_at = NULLIF($10::text, '')::timestamptz,
    ends_at = NULLIF($11::text, '')::timestamptz, max_uses = $12::int, once_per_email = $13::boolean, active = $14::boolean,
    updated_at = $16::timestamptz, access_level = $17, access_tiers = $18::jsonb
  WHERE id = $1 AND updated_at = $15::timestamptz RETURNING id)
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM up))`

// sqlDiscountDelete removes discount $1 unless an order holds, bought or
// recorded it: {used} tells that from a discount that is gone.
const sqlDiscountDelete = `WITH busy AS (SELECT 1 WHERE EXISTS (SELECT 1 FROM discount_uses WHERE discount_id = $1)
  OR EXISTS (SELECT 1 FROM orders WHERE discount_id = $1)),
d AS (DELETE FROM discounts WHERE id = $1 AND NOT EXISTS (SELECT 1 FROM busy) RETURNING id)
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM d), 'used', EXISTS (SELECT 1 FROM busy))`

// sqlCollectionsExist counts how many of the ids in $1 (a jsonb array of
// numbers) are collections.
const sqlCollectionsExist = `SELECT jsonb_build_object('n', count(*)) FROM collections WHERE id IN (SELECT (j)::bigint FROM jsonb_array_elements_text($1::jsonb) j)`

// discountInput is the discount of a save. Uses is not accepted.
type discountInput struct {
	ID           int64    `json:"id"`
	Code         string   `json:"code"`
	Title        string   `json:"title"`
	Type         string   `json:"type"`
	Value        int64    `json:"value"`
	Scope        string   `json:"scope"`
	ScopeIDs     []string `json:"scope_ids"`
	MinSpend     int64    `json:"min_spend"`
	MinQty       int      `json:"min_qty"`
	StartsAt     string   `json:"starts_at"`
	EndsAt       string   `json:"ends_at"`
	MaxUses      int      `json:"max_uses"`
	OncePerEmail bool     `json:"once_per_email"`
	Active       bool     `json:"active"`
	AccessLevel  string   `json:"access_level"`
	AccessTiers  []string `json:"access_tiers"`
}

// discountPost is the body of POST /admin/discounts. UpdatedAt is the token
// of the saved discount.
type discountPost struct {
	Action    string        `json:"action"`
	Discount  discountInput `json:"discount"`
	UpdatedAt string        `json:"updated_at"`
}

// serveDiscounts answers GET /admin/discounts.
func serveDiscounts(sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := readSettings()
	if err != nil {
		logStep("discounts settings", err)
		return unavailable()
	}
	var out struct {
		Discounts   json.RawMessage `json:"discounts"`
		Collections json.RawMessage `json:"collections"`
	}
	if err := dbJSON(sqlDiscountList, &out); err != nil {
		logStep("discounts list", err)
		return unavailable()
	}
	return jsonReply(200, map[string]any{"ok": true, "discounts": out.Discounts, "collections": out.Collections,
		"currency": s.Currency})
}

// serveDiscountsPost answers POST /admin/discounts.
func serveDiscountsPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in discountPost
	if decodeBody(r, &in) != "" || (in.Action != "save" && in.Action != "delete") {
		return failReply(400, "bad request")
	}
	if in.Discount.ID < 0 || in.Discount.ID > maxPathID {
		return failReply(400, "bad request")
	}
	if in.Action == "delete" {
		return deleteDiscount(in.Discount.ID)
	}
	return saveDiscount(in)
}

func deleteDiscount(id int64) sdk.HTTPResponse {
	if id == 0 {
		return failReply(400, "bad request")
	}
	var res struct {
		Done bool `json:"done"`
		Used bool `json:"used"`
	}
	if err := dbJSON(sqlDiscountDelete, &res, id); err != nil {
		logStep("discount delete", err)
		return unavailable()
	}
	switch {
	case res.Used:
		return failReply(409, "Used by orders. Turn it off instead.")
	case !res.Done:
		return failReply(409, discountChangedNotice)
	}
	return jsonReply(200, map[string]any{"ok": true})
}

func saveDiscount(in discountPost) sdk.HTTPResponse {
	d := in.Discount
	d.Code = strings.TrimSpace(d.Code)
	d.Title = strings.TrimSpace(d.Title)
	if msg := validateDiscount(&d); msg != "" {
		return failReply(400, msg)
	}
	if d.Scope == "collections" {
		ids, _ := json.Marshal(d.ScopeIDs)
		var res struct {
			N int `json:"n"`
		}
		if err := dbJSON(sqlCollectionsExist, &res, string(ids)); err != nil {
			logStep("discount collections", err)
			return unavailable()
		}
		if res.N != len(d.ScopeIDs) {
			return failReply(400, "Pick collections that exist.")
		}
	}
	if d.ID > 0 {
		if _, err := time.Parse(time.RFC3339Nano, in.UpdatedAt); err != nil {
			return failReply(400, "bad request")
		}
	}
	ids, err := json.Marshal(d.ScopeIDs)
	if err != nil {
		return unavailable()
	}
	tiers, err := json.Marshal(d.AccessTiers)
	if err != nil {
		return unavailable()
	}
	at := now().UTC().Format("2006-01-02T15:04:05.000000Z")
	if d.ID == 0 {
		var res struct {
			ID   *int64 `json:"id"`
			Full bool   `json:"full"`
		}
		err := dbJSON(sqlDiscountInsert, &res, d.Code, d.Title, d.Type, d.Value, d.Scope, string(ids), d.MinSpend, d.MinQty,
			d.StartsAt, d.EndsAt, d.MaxUses, d.OncePerEmail, d.Active, at, d.AccessLevel, string(tiers))
		if err != nil {
			return discountSaveError(err)
		}
		if res.Full || res.ID == nil {
			return failReply(400, "A shop takes up to "+strconv.Itoa(maxDiscounts)+" discounts.")
		}
		d.ID = *res.ID
	} else {
		var res struct {
			Done bool `json:"done"`
		}
		err := dbJSON(sqlDiscountUpdate, &res, d.ID, d.Code, d.Title, d.Type, d.Value, d.Scope, string(ids), d.MinSpend, d.MinQty,
			d.StartsAt, d.EndsAt, d.MaxUses, d.OncePerEmail, d.Active, in.UpdatedAt, at, d.AccessLevel, string(tiers))
		if err != nil {
			return discountSaveError(err)
		}
		if !res.Done {
			return failReply(409, discountChangedNotice)
		}
	}
	return jsonReply(200, map[string]any{"ok": true, "id": d.ID, "updated_at": at})
}

// discountSaveError is the answer to a failed save: a taken code is the
// owner's to fix, anything else is the host's.
func discountSaveError(err error) sdk.HTTPResponse {
	if m := hostText(err); strings.Contains(m, "duplicate key") && strings.Contains(m, "discounts_code") {
		return failReply(409, "That code is already used.")
	}
	logStep("discount save", err)
	return unavailable()
}

// validateDiscount returns the owner's message for the first thing wrong
// with d, empty when it is fine. It normalises the dates to RFC 3339 UTC and
// the lists to non-null.
func validateDiscount(d *discountInput) string {
	if d.Code != "" && !discountCodeRe.MatchString(d.Code) {
		return "A code is 3 to 32 letters, digits, - or _."
	}
	if n := utf8.RuneCountInString(d.Title); n > 80 || (d.Code == "" && n == 0) {
		return "Give the offer a title of up to 80 characters."
	}
	switch d.Type {
	case "percent":
		if d.Value < 1 || d.Value > 10000 {
			return "A percentage is between 0.01 and 100."
		}
	case "fixed":
		if d.Value < 1 || d.Value > maxRefundAmount {
			return "Enter an amount off above zero."
		}
	case "free_shipping":
		if d.Value != 0 || d.Scope != "order" {
			return "Free delivery takes the whole order and no value."
		}
	default:
		return "Choose a type."
	}
	if d.ScopeIDs == nil {
		d.ScopeIDs = []string{}
	}
	if msg := validateDiscountScope(d); msg != "" {
		return msg
	}
	if d.MinSpend < 0 || d.MinSpend > maxRefundAmount {
		return "The minimum spend cannot be negative."
	}
	if d.MinQty < 0 || d.MinQty > maxDiscountMinQty {
		return "The minimum quantity is 0 to " + strconv.Itoa(maxDiscountMinQty) + "."
	}
	if d.MaxUses < 0 || d.MaxUses > maxDiscountUses {
		return "Total uses is 0 (no limit) to " + strconv.Itoa(maxDiscountUses) + "."
	}
	if d.OncePerEmail && d.Code == "" {
		return "Once per email needs a code."
	}
	if msg := validateDiscountAccess(d); msg != "" {
		return msg
	}
	return validateDiscountDates(d)
}

// validateDiscountAccess checks the member scope and normalises the tiers to
// a deduplicated, non-null list.
func validateDiscountAccess(d *discountInput) string {
	switch d.AccessLevel {
	case "", "members", "paid":
	default:
		return "Choose who can use this discount."
	}
	if len(d.AccessTiers) > maxDiscountTiers {
		return "A discount takes up to " + strconv.Itoa(maxDiscountTiers) + " tiers."
	}
	tiers := []string{}
	for _, t := range d.AccessTiers {
		if !tierSlugRe.MatchString(t) {
			return "Tiers are lower-case slugs, for example friends."
		}
		if !slices.Contains(tiers, t) {
			tiers = append(tiers, t)
		}
	}
	d.AccessTiers = tiers
	return ""
}

func validateDiscountScope(d *discountInput) string {
	n := len(d.ScopeIDs)
	switch d.Scope {
	case "order":
		if n != 0 {
			return "A whole-order discount has no products or collections."
		}
	case "products":
		if n < 1 || n > maxDiscountScopeProducts {
			return "Pick 1 to " + strconv.Itoa(maxDiscountScopeProducts) + " products."
		}
		for _, id := range d.ScopeIDs {
			if id == "" || len(id) > 64 {
				return "A product id is 1 to 64 characters."
			}
		}
	case "collections":
		if n < 1 || n > maxDiscountScopeCollections {
			return "Pick 1 to " + strconv.Itoa(maxDiscountScopeCollections) + " collections."
		}
		seen := map[int64]bool{}
		for i, id := range d.ScopeIDs {
			v, err := strconv.ParseInt(id, 10, 64)
			if err != nil || v < 1 || v > maxPathID || seen[v] {
				return "Pick collections that exist."
			}
			seen[v] = true
			d.ScopeIDs[i] = strconv.FormatInt(v, 10)
		}
	default:
		return "Choose what it applies to."
	}
	return ""
}

func validateDiscountDates(d *discountInput) string {
	var start, end time.Time
	var err error
	if d.StartsAt != "" {
		if start, err = time.Parse(time.RFC3339, d.StartsAt); err != nil {
			return "Enter the start date and time."
		}
		d.StartsAt = start.UTC().Format(time.RFC3339)
	}
	if d.EndsAt != "" {
		if end, err = time.Parse(time.RFC3339, d.EndsAt); err != nil {
			return "Enter the end date and time."
		}
		d.EndsAt = end.UTC().Format(time.RFC3339)
	}
	if d.StartsAt != "" && d.EndsAt != "" && !end.After(start) {
		return "The end must be after the start."
	}
	return ""
}

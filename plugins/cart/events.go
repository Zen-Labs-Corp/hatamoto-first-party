package main

import (
	"encoding/json"
	"strconv"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// The cart events. A statement that books a payment, adds a parcel or adds a
// refund queues one event_queue row in the same statement; drainEvents then
// builds the payload from the stored order and publishes it. The queue holds
// no personal data, and a row stays unsent until the host took it, so a refusal
// loses nothing: the maintain cron drains what is left. A drain is the last
// host call of a request, because the host drops the emits of a call that
// fails afterwards while the rows would already be marked sent. The host
// drops a repeated key, so two drains racing never deliver twice.
//
// A review request mail that the host took queues its row right after the
// send; the payload reads the token hashes stored for that mail, never a token.

// evLine is one order line in a payload. Title is the name copied to the order.
type evLine struct {
	ProductID  string `json:"product_id"`
	VariantKey string `json:"variant_key"`
	SKU        string `json:"sku,omitempty"`
	Title      string `json:"title,omitempty"`
	Qty        int    `json:"qty"`
	Unit       int64  `json:"unit"`
}

type purchasePayload struct {
	EventKey          string   `json:"event_key"`
	OrderRef          string   `json:"order_ref"`
	Currency          string   `json:"currency"`
	Total             int64    `json:"total"`
	DiscountTotal     int64    `json:"discount_total"`
	ShippingTotal     int64    `json:"shipping_total"`
	TaxTotal          int64    `json:"tax_total"`
	Lines             []evLine `json:"lines"`
	Email             string   `json:"email,omitempty"`
	NewsletterConsent bool     `json:"newsletter_consent"`
}

type shippedPayload struct {
	EventKey    string   `json:"event_key"`
	OrderRef    string   `json:"order_ref"`
	Lines       []evLine `json:"lines"`
	TrackingURL string   `json:"tracking_url,omitempty"`
}

type refundedPayload struct {
	EventKey string   `json:"event_key"`
	OrderRef string   `json:"order_ref"`
	Currency string   `json:"currency"`
	Amount   int64    `json:"amount"`
	Lines    []evLine `json:"lines"`
	Source   string   `json:"source"`
}

// eventKey is the emit key and the payload's event_key: the event name, the
// order id and the row that caused it (1 for a purchase). It names no person.
func eventKey(name string, orderID, ref int64) string {
	return name + "-" + strconv.FormatInt(orderID, 10) + "-" + strconv.FormatInt(ref, 10)
}

type pendingEvent struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	OrderID int64  `json:"order_id"`
	RefID   int64  `json:"ref_id"`
	Key     string `json:"key"`
}

const sqlPendingEvents = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'name', name, 'order_id', order_id, 'ref_id', ref_id, 'key', key) ORDER BY id), '[]'::jsonb)
FROM (SELECT * FROM event_queue WHERE emitted_at IS NULL ORDER BY id LIMIT $1) q`

const sqlEventFulfilment = `SELECT COALESCE((SELECT jsonb_build_object('lines', lines, 'tracking_url', tracking_url) FROM fulfilments WHERE id = $1 AND order_id = $2), 'null'::jsonb)`

const sqlEventRefund = `SELECT COALESCE((SELECT jsonb_build_object('amount', amount, 'source', source, 'lines', lines) FROM refunds WHERE id = $1 AND order_id = $2), 'null'::jsonb)`

const sqlEventReview = `SELECT COALESCE((SELECT jsonb_build_object('items', jsonb_agg(jsonb_build_object('product_id', product_id, 'token_hash', token_hash) ORDER BY product_id), 'expires_at', max(expires_at)) FROM review_tokens WHERE order_id = $1 HAVING count(*) > 0), 'null'::jsonb)`

const sqlMarkEmitted = `UPDATE event_queue SET emitted_at = $2::timestamptz WHERE id IN (SELECT (j)::bigint FROM jsonb_array_elements_text($1::jsonb) j)`

// reviewItem is one product of a review request: the hex sha-256 of its link token.
type reviewItem struct {
	ProductID string `json:"product_id"`
	TokenHash string `json:"token_hash"`
}

type reviewRequestedPayload struct {
	EventKey  string       `json:"event_key"`
	OrderRef  string       `json:"order_ref"`
	Items     []reviewItem `json:"items"`
	ExpiresAt string       `json:"expires_at"`
}

// posQty is a {"pos","qty"} entry of a fulfilment or a refund.
type posQty struct {
	Pos int `json:"pos"`
	Qty int `json:"qty"`
}

// evLines maps the {"pos","qty"} entries to the order's lines with that qty;
// an entry naming no line is dropped.
func evLines(o *orderView, parts []posQty) []evLine {
	out := []evLine{}
	for _, p := range parts {
		for _, l := range o.Lines {
			if l.Pos == p.Pos {
				out = append(out, evLine{l.ProductID, l.VariantKey, l.SKU, clip(l.Name, 300), p.Qty, l.Unit})
			}
		}
	}
	return out
}

// clip cuts s to at most n bytes at a character boundary.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// eventPayload builds the payload of one queued event; ok is false when the
// order or the row it names is gone.
func eventPayload(e pendingEvent, prefix string) (payload any, ok bool, err error) {
	o, err := loadOrder(e.OrderID)
	if err != nil || o == nil {
		return nil, false, err
	}
	ref := orderRef(prefix, o.Number)
	switch e.Name {
	case evPurchase:
		p := purchasePayload{
			EventKey: e.Key, OrderRef: ref, Currency: o.Currency, Total: o.Total,
			DiscountTotal: o.DiscountTotal, ShippingTotal: o.ShippingTotal, TaxTotal: o.TaxIncluded,
			Lines: []evLine{}, NewsletterConsent: o.NewsConsentAt != nil,
		}
		for _, l := range o.Lines {
			p.Lines = append(p.Lines, evLine{l.ProductID, l.VariantKey, l.SKU, clip(l.Name, 300), l.Qty, l.Unit})
		}
		if o.AnonymisedAt == nil && len(o.Email) <= 254 {
			p.Email = o.Email
		}
		return p, true, nil
	case evShipped:
		var f *struct {
			Lines       []posQty `json:"lines"`
			TrackingURL string   `json:"tracking_url"`
		}
		if err := dbJSON(sqlEventFulfilment, &f, e.RefID, e.OrderID); err != nil || f == nil {
			return nil, false, err
		}
		return shippedPayload{EventKey: e.Key, OrderRef: ref, Lines: evLines(o, f.Lines), TrackingURL: clip(f.TrackingURL, 2048)}, true, nil
	case evRefunded:
		var r *struct {
			Amount int64    `json:"amount"`
			Source string   `json:"source"`
			Lines  []posQty `json:"lines"`
		}
		if err := dbJSON(sqlEventRefund, &r, e.RefID, e.OrderID); err != nil || r == nil {
			return nil, false, err
		}
		return refundedPayload{EventKey: e.Key, OrderRef: ref, Currency: o.Currency, Amount: r.Amount, Lines: evLines(o, r.Lines), Source: r.Source}, true, nil
	case evReviewRequested:
		var r *struct {
			Items     []reviewItem `json:"items"`
			ExpiresAt time.Time    `json:"expires_at"`
		}
		if err := dbJSON(sqlEventReview, &r, e.OrderID); err != nil || r == nil || len(r.Items) == 0 {
			return nil, false, err // no tokens left (retention or erase): nothing to publish
		}
		return reviewRequestedPayload{EventKey: e.Key, OrderRef: ref, Items: r.Items, ExpiresAt: stamp(r.ExpiresAt)}, true, nil
	}
	return nil, false, nil
}

// drainEvents publishes up to max queued events, oldest first, and marks them
// emitted. It never fails the caller: an error is logged and the row stays for
// the cron, except a payload the host refuses for good, which is marked and
// logged because it would never pass.
func drainEvents(max int) {
	var rows []pendingEvent
	if err := dbJSON(sqlPendingEvents, &rows, max); err != nil {
		logLine("cart events read failed: " + hostCode(err))
		return
	}
	if len(rows) == 0 {
		return
	}
	prefix := ""
	if f, err := readFlow(); err == nil {
		prefix = f.OrderPrefix
	}
	var done []int64
	for _, e := range rows {
		payload, ok, err := eventPayload(e, prefix)
		if err != nil {
			logLine("cart event " + e.Name + " failed: " + hostCode(err))
			break
		}
		if !ok { // the order or its row is gone: nothing to publish
			done = append(done, e.ID)
			continue
		}
		raw, err := json.Marshal(payload)
		if err == nil {
			err = callHost(sdk.FnEventsEmit, sdk.EventEmitArgs{Name: e.Name, Payload: raw, Key: e.Key}, &sdk.EventEmitResult{})
		}
		if err == nil {
			done = append(done, e.ID)
			continue
		}
		code := hostCode(err)
		logLine("cart event " + e.Name + " failed: " + code)
		if code == sdk.ErrInvalidArgument {
			done = append(done, e.ID)
			continue
		}
		if code == sdk.ErrRateLimited {
			break
		}
	}
	if len(done) > 0 {
		if err := dbExec(sqlMarkEmitted, done, stamp(now())); err != nil {
			logLine("cart events mark failed: " + hostCode(err))
		}
	}
}

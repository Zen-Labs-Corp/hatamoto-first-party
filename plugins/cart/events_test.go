package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const evOrderJSON = `{"id":7,"number":1042,"currency":"GBP","total":3300,"discount_total":200,"shipping_total":400,"tax_included":550,"email":"sam@example.test",` +
	`"lines":[{"pos":1,"product_id":"p001","variant_key":"a","name":"Tee","sku":"TEE-A","unit_amount":1500,"qty":2},{"pos":2,"product_id":"p002","variant_key":"","name":"Mug","unit_amount":700,"qty":1}]}`

// eventsHost answers the queue read with rows, the order, and the fulfilment
// and refund rows; the order's email goes when anonymised is true.
func eventsHost(t *testing.T, rows []pendingEvent, anonymised bool) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"order_prefix":"SH-"}`
	order := evOrderJSON
	if anonymised {
		order = strings.Replace(order, `"email":"sam@example.test"`, `"email":"","anonymised_at":"2026-01-01T00:00:00Z"`, 1)
	}
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlPendingEvents:
			n, _ := c.args[0].(int)
			if n < len(rows) {
				rows = rows[:n]
			}
			raw, _ := json.Marshal(rows)
			return string(raw), nil
		case sqlOrderByID:
			return order, nil
		case sqlEventFulfilment:
			return `{"lines":[{"pos":1,"qty":1}],"tracking_url":"https://track.example.test/x"}`, nil
		case sqlEventRefund:
			return `{"amount":1500,"source":"admin","lines":[{"pos":2,"qty":1}]}`, nil
		case sqlEventReview:
			return `{"items":[{"product_id":"p001","token_hash":"` + strings.Repeat("ab", 32) + `"}],"expires_at":"2027-02-22T09:00:00+00:00"}`, nil
		}
		return "null", nil
	}
	return h
}

func pendingRows(n int) []pendingEvent {
	out := make([]pendingEvent, n)
	for i := range out {
		id := int64(i + 1)
		out[i] = pendingEvent{ID: id, Name: evPurchase, OrderID: 7, RefID: 1, Key: eventKey(evPurchase, 7, 1)}
	}
	return out
}

func TestEventKey(t *testing.T) {
	if got := eventKey(evShipped, 7, 12); got != "cart.shipped-7-12" {
		t.Fatalf("key %q", got)
	}
}

// Each payload carries exactly the properties plugin.json declares for it.
func TestEventPayloadsMatchSchemas(t *testing.T) {
	m := loadManifest(t, "plugin.json")
	props := map[string][]string{}
	for _, e := range m.Emits {
		raw, _ := json.Marshal(e.Schema)
		var s struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		_ = json.Unmarshal(raw, &s)
		for k := range s.Properties {
			props[e.Name] = append(props[e.Name], k)
		}
		sort.Strings(props[e.Name])
	}
	rows := []pendingEvent{
		{ID: 1, Name: evPurchase, OrderID: 7, RefID: 1, Key: eventKey(evPurchase, 7, 1)},
		{ID: 2, Name: evShipped, OrderID: 7, RefID: 3, Key: eventKey(evShipped, 7, 3)},
		{ID: 3, Name: evRefunded, OrderID: 7, RefID: 4, Key: eventKey(evRefunded, 7, 4)},
		{ID: 4, Name: evReviewRequested, OrderID: 7, RefID: 1, Key: eventKey(evReviewRequested, 7, 1)},
	}
	h := eventsHost(t, rows, false)
	drainEvents(16)
	if len(h.emits) != 4 {
		t.Fatalf("%d emits, logs %v", len(h.emits), h.logs)
	}
	for _, e := range h.emits {
		var got map[string]json.RawMessage
		if err := json.Unmarshal(e.Payload, &got); err != nil {
			t.Fatal(err)
		}
		var keys []string
		for k := range got {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if fmt.Sprint(keys) != fmt.Sprint(props[e.Name]) {
			t.Errorf("%s payload fields %v, schema %v", e.Name, keys, props[e.Name])
		}
		var key string
		_ = json.Unmarshal(got["event_key"], &key)
		if key != e.Key {
			t.Errorf("%s: event_key %q, emit key %q", e.Name, key, e.Key)
		}
	}
	var p purchasePayload
	_ = json.Unmarshal(h.emits[0].Payload, &p)
	if p.OrderRef != "SH-1042" || p.Total != 3300 || p.TaxTotal != 550 || len(p.Lines) != 2 || p.Lines[0].Title != "Tee" || p.Lines[0].Unit != 1500 || p.Email != "sam@example.test" {
		t.Errorf("purchase payload %+v", p)
	}
	var s shippedPayload
	_ = json.Unmarshal(h.emits[1].Payload, &s)
	if len(s.Lines) != 1 || s.Lines[0].Qty != 1 || s.Lines[0].ProductID != "p001" || s.TrackingURL == "" {
		t.Errorf("shipped payload %+v", s)
	}
	var r refundedPayload
	_ = json.Unmarshal(h.emits[2].Payload, &r)
	if r.Amount != 1500 || r.Source != "admin" || len(r.Lines) != 1 || r.Lines[0].ProductID != "p002" {
		t.Errorf("refunded payload %+v", r)
	}
	var q reviewRequestedPayload
	_ = json.Unmarshal(h.emits[3].Payload, &q)
	if q.OrderRef != "SH-1042" || len(q.Items) != 1 || q.Items[0].ProductID != "p001" || q.Items[0].TokenHash != strings.Repeat("ab", 32) || q.ExpiresAt != "2027-02-22T09:00:00Z" {
		t.Errorf("review payload %+v", q)
	}
	for _, bad := range []string{"sam@example.test", "Tee"} {
		if strings.Contains(string(h.emits[3].Payload), bad) {
			t.Errorf("review payload holds %q: %s", bad, h.emits[3].Payload)
		}
	}
	if n := len(h.execArgs(sqlMarkEmitted)); n != 1 {
		t.Errorf("%d mark calls", n)
	}
}

// No tokens left (retention or erase): the row is marked, nothing is published.
func TestEventReviewWithoutTokensIsMarked(t *testing.T) {
	rows := []pendingEvent{{ID: 1, Name: evReviewRequested, OrderID: 7, RefID: 1, Key: eventKey(evReviewRequested, 7, 1)}}
	h := eventsHost(t, rows, false)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlEventReview {
			return "null", nil
		}
		return inner(c)
	}
	drainEvents(8)
	if len(h.emits) != 0 || len(h.execArgs(sqlMarkEmitted)) != 1 {
		t.Fatalf("emits %d, marks %d", len(h.emits), len(h.execArgs(sqlMarkEmitted)))
	}
}

func TestEventPurchaseAnonymisedHasNoEmail(t *testing.T) {
	h := eventsHost(t, pendingRows(1), true)
	drainEvents(8)
	if len(h.emits) != 1 || strings.Contains(string(h.emits[0].Payload), `"email"`) {
		t.Fatalf("emits %d: %s", len(h.emits), h.emits)
	}
}

func TestDrainEventsStopsAtMax(t *testing.T) {
	h := eventsHost(t, pendingRows(17), false)
	drainEvents(drainCron)
	if len(h.emits) != 16 {
		t.Fatalf("%d emits, want 16", len(h.emits))
	}
}

func TestDrainEventsRateLimitedStops(t *testing.T) {
	h := eventsHost(t, pendingRows(3), false)
	h.emitErr = func(sdk.EventEmitArgs) error { return &sdk.HostError{Code: sdk.ErrRateLimited} }
	drainEvents(8)
	if len(h.emits) != 0 || len(h.execArgs(sqlMarkEmitted)) != 0 {
		t.Fatalf("emits %d, marks %d", len(h.emits), len(h.execArgs(sqlMarkEmitted)))
	}
	if n := len(h.logs); n != 1 {
		t.Fatalf("%d log lines, want 1 (the loop stops): %v", n, h.logs)
	}
}

func TestDrainEventsInvalidArgumentIsMarked(t *testing.T) {
	h := eventsHost(t, pendingRows(2), false)
	h.emitErr = func(sdk.EventEmitArgs) error { return &sdk.HostError{Code: sdk.ErrInvalidArgument} }
	drainEvents(8)
	marks := h.execArgs(sqlMarkEmitted)
	if len(marks) != 1 || len(h.logs) != 2 {
		t.Fatalf("marks %d, logs %v", len(marks), h.logs)
	}
	if ids, _ := marks[0][0].([]int64); len(ids) != 2 {
		t.Fatalf("marked %v", marks[0][0])
	}
}

func TestDrainEventsOtherErrorKeepsRow(t *testing.T) {
	h := eventsHost(t, pendingRows(2), false)
	h.emitErr = func(sdk.EventEmitArgs) error { return &sdk.HostError{Code: sdk.ErrUnavailable} }
	drainEvents(8)
	if len(h.execArgs(sqlMarkEmitted)) != 0 || len(h.logs) != 2 {
		t.Fatalf("marks %d, logs %v", len(h.execArgs(sqlMarkEmitted)), h.logs)
	}
}

func TestClipKeepsCharacters(t *testing.T) {
	if got := clip("aéb", 2); got != "a" {
		t.Fatalf("clip %q", got)
	}
}

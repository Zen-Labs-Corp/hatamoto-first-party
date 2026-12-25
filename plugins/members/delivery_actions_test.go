package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

type fakeItem struct {
	state, method, email, line1, city string
	mailed, ready                     bool
}

// markRig is the delivery rig with items whose states the guarded UPDATEs change.
type markRig struct {
	*deliveryRig
	items map[int64]*fakeItem
}

func useMarkHost(t *testing.T) *markRig {
	g := useDeliveryHost(t)
	r := &markRig{deliveryRig: g, items: map[int64]*fakeItem{}}
	row := func(id int64, it *fakeItem) markItem {
		return markItem{Member: id, Email: it.email, Method: it.method, State: it.state, Line1: it.line1, City: it.city,
			RunName: "Spring", TierName: "Box", PickupTxt: "Open Saturdays."}
	}
	item := func(a []any) *fakeItem { return r.items[int64(a[1].(float64))] }
	h := g.h
	h.db[sqlDeliveryItem] = func(a []any) (string, int64, error) {
		it := item(a)
		if it == nil {
			return "[]", 0, nil
		}
		return mustJSON([]markItem{row(int64(a[1].(float64)), it)}), 0, nil
	}
	pending := func(want func(*fakeItem) bool) func([]any) (string, int64, error) {
		return func(a []any) (string, int64, error) {
			var ids []int64
			for id, it := range r.items {
				if want(it) {
					ids = append(ids, id)
				}
			}
			slices.Sort(ids)
			p := pendingItems{Total: len(ids), Rows: []markItem{}}
			for _, id := range ids[:min(len(ids), int(a[1].(float64)))] {
				p.Rows = append(p.Rows, row(id, r.items[id]))
			}
			return mustJSON(p), 0, nil
		}
	}
	h.db[sqlPendingSent] = pending(func(it *fakeItem) bool { return it.state == itemToSend || it.state == itemSent && !it.mailed })
	h.db[sqlPendingReady] = pending(func(it *fakeItem) bool { return it.state == itemToCollect && !it.ready })
	guard := func(ok func(*fakeItem) bool, change func(*fakeItem)) func([]any) (string, int64, error) {
		return func(a []any) (string, int64, error) {
			if it := item(a); it != nil && ok(it) {
				change(it)
				return "", 1, nil
			}
			return "", 0, nil
		}
	}
	h.db[sqlMarkSent] = guard(func(i *fakeItem) bool { return i.state == itemToSend }, func(i *fakeItem) { i.state = itemSent })
	h.db[sqlMarkCollected] = guard(func(i *fakeItem) bool { return i.state == itemToCollect }, func(i *fakeItem) { i.state = itemCollected })
	h.db[sqlClaimSentMail] = guard(func(i *fakeItem) bool { return i.state == itemSent && !i.mailed }, func(i *fakeItem) { i.mailed = true })
	h.db[sqlClaimReadyMail] = guard(func(i *fakeItem) bool { return i.state == itemToCollect && !i.ready }, func(i *fakeItem) { i.ready = true })
	h.db[sqlUnclaimSentMail] = guard(func(*fakeItem) bool { return true }, func(i *fakeItem) { i.mailed = false })
	h.db[sqlUnclaimReadyMail] = guard(func(*fakeItem) bool { return true }, func(i *fakeItem) { i.ready = false })
	return r
}

func (r *markRig) add(id int64, state, method string) {
	r.items[id] = &fakeItem{state: state, method: method, email: fmt.Sprintf("m%d@example.com", id), line1: "1 High St", city: "Town"}
}

func (r *markRig) subjects() []string {
	var out []string
	for _, m := range r.h.mails {
		out = append(out, m["subject"].(string))
	}
	return out
}

func TestDeliverySentMailsOnce(t *testing.T) {
	r := useMarkHost(t)
	r.add(1, itemToSend, "delivery")
	for i := 0; i < 2; i++ {
		code, body := deliveryPost(t, asEditor, `{"op":"sent","run":7,"member":1}`)
		want := float64(1 - i)
		if code != 200 || body["done"] != want {
			t.Fatalf("call %d: %d %v", i, code, body)
		}
	}
	if r.items[1].state != itemSent || !slices.Equal(r.subjects(), []string{"Spring: on its way"}) {
		t.Fatalf("state %s mails %v", r.items[1].state, r.subjects())
	}
	if text := r.h.mails[0]["text"].(string); !strings.Contains(text, "to 1 High St, Town.") || r.h.mails[0]["to"].([]any)[0] != "m1@example.com" {
		t.Fatalf("mail %v", r.h.mails[0])
	}
}

func TestDeliveryReadyThenCollected(t *testing.T) {
	r := useMarkHost(t)
	r.add(2, itemToCollect, "pickup")
	for i := 0; i < 2; i++ {
		if code, _ := deliveryPost(t, asOwner, `{"op":"ready","run":7,"member":2}`); code != 200 {
			t.Fatalf("ready: %d", code)
		}
	}
	if len(r.h.mails) != 1 || !strings.Contains(r.h.mails[0]["text"].(string), "Open Saturdays.") || r.h.mails[0]["subject"] != "Spring: ready to collect" {
		t.Fatalf("mails %v", r.h.mails)
	}
	code, body := deliveryPost(t, asOwner, `{"op":"collected","run":7,"member":2}`)
	if code != 200 || body["done"] != float64(1) || r.items[2].state != itemCollected || len(r.h.mails) != 1 {
		t.Fatalf("collected: %d %v mails %d", code, body, len(r.h.mails))
	}
	// Collected again, or ready after collection: nothing happens.
	for _, op := range []string{"collected", "ready"} {
		code, body = deliveryPost(t, asOwner, `{"op":"`+op+`","run":7,"member":2}`)
		if code != 200 || body["done"] != float64(0) || len(r.h.mails) != 1 {
			t.Fatalf("%s again: %d %v", op, code, body)
		}
	}
	// Collected without a ready mail sends none.
	r.add(3, itemToCollect, "pickup")
	if code, _ := deliveryPost(t, asOwner, `{"op":"collected","run":7,"member":3}`); code != 200 || len(r.h.mails) != 1 {
		t.Fatalf("collected only: %d mails %d", code, len(r.h.mails))
	}
}

func TestDeliveryBulkBatches(t *testing.T) {
	r := useMarkHost(t)
	for i := int64(1); i <= 45; i++ {
		r.add(i, itemToSend, "delivery")
	}
	for _, want := range [][2]float64{{20, 25}, {20, 5}, {5, 0}, {0, 0}} {
		code, body := deliveryPost(t, asEditor, `{"op":"sent_all","run":7}`)
		if code != 200 || body["done"] != want[0] || body["remaining"] != want[1] {
			t.Fatalf("want %v: %d %v", want, code, body)
		}
	}
	if len(r.h.mails) != 45 {
		t.Fatalf("%d mails", len(r.h.mails))
	}
	r.add(100, itemToCollect, "pickup")
	r.add(101, itemToCollect, "pickup")
	if _, body := deliveryPost(t, asEditor, `{"op":"ready_all","run":7}`); body["done"] != float64(2) || body["remaining"] != float64(0) {
		t.Fatalf("ready_all %v", body)
	}
}

// A slow mail service stops the batch at the budget and the rest is answered
// as remaining, so no item is started that the 10 s limit could cut off.
func TestDeliveryBulkStopsAtTheTimeBudget(t *testing.T) {
	r := useMarkHost(t)
	clock := useClock(t, t0)
	r.h.mailErr = func(map[string]any) error { *clock = clock.Add(2 * time.Second); return nil }
	for i := int64(1); i <= 10; i++ {
		r.add(i, itemToSend, "delivery")
	}
	code, body := deliveryPost(t, asEditor, `{"op":"sent_all","run":7}`)
	if code != 200 || body["done"] != float64(3) || body["remaining"] != float64(7) || len(r.h.mails) != 3 {
		t.Fatalf("%d %v mails %d", code, body, len(r.h.mails))
	}
	*clock = t0
	r.h.mailErr = nil
	if _, body := deliveryPost(t, asEditor, `{"op":"sent_all","run":7}`); body["done"] != float64(7) || body["remaining"] != float64(0) {
		t.Fatalf("next call %v", body)
	}
}

func TestDeliveryMailFailureReleasesTheClaim(t *testing.T) {
	r := useMarkHost(t)
	r.add(1, itemToSend, "delivery")
	r.h.mailErr = func(map[string]any) error {
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "smtp down for m1@example.com 1 High St"}
	}
	code, body := deliveryPost(t, asEditor, `{"op":"sent","run":7,"member":1}`)
	if code != 503 || r.items[1].mailed || r.items[1].state != itemSent {
		t.Fatalf("%d %v %+v", code, body, r.items[1])
	}
	for _, l := range r.h.logs {
		if strings.Contains(l, "example.com") || strings.Contains(l, "High St") {
			t.Fatalf("log carries the address: %q", l)
		}
	}
	if strings.Contains(mustJSON(body), "smtp") {
		t.Fatalf("host text in the answer: %v", body)
	}
	r.h.mailErr = nil
	if code, body := deliveryPost(t, asEditor, `{"op":"sent_all","run":7}`); code != 200 || body["done"] != float64(1) || len(r.h.mails) != 1 {
		t.Fatalf("retry: %d %v", code, body)
	}
	r.add(2, itemToCollect, "pickup")
	r.h.mailErr = func(map[string]any) error { return errors.New("down") }
	if code, _ := deliveryPost(t, asEditor, `{"op":"ready","run":7,"member":2}`); code != 503 || r.items[2].ready {
		t.Fatalf("ready failure kept the claim: %+v", r.items[2])
	}
}

func TestDeliveryMarkRefusals(t *testing.T) {
	r := useMarkHost(t)
	r.add(1, itemHold, "delivery")
	r.add(2, itemProblem, "delivery")
	r.add(3, itemToCollect, "pickup")
	r.add(4, itemToSend, "delivery")
	for _, c := range []struct{ body string }{
		{`{"op":"sent","run":7,"member":1}`},
		{`{"op":"sent","run":7,"member":2}`},
		{`{"op":"collected","run":7,"member":2}`},
		{`{"op":"ready","run":7,"member":4}`},
		{`{"op":"sent","run":7,"member":3}`}, // a pickup item is never "sent"
	} {
		if code, body := deliveryPost(t, asOwner, c.body); code != 409 || body["error"] != "Not ready to send." {
			t.Errorf("%s: %d %v", c.body, code, body)
		}
	}
	if code, _ := deliveryPost(t, asOwner, `{"op":"sent","run":7,"member":9}`); code != 404 {
		t.Errorf("unknown item: %d", code)
	}
	if code, _ := deliveryPost(t, asOwner, `{"op":"sent","run":7}`); code != 400 {
		t.Errorf("no member: %d", code)
	}
	r.state = runClosed
	for _, op := range []string{"sent", "ready", "collected"} {
		code, body := deliveryPost(t, asOwner, `{"op":"`+op+`","run":7,"member":4}`)
		if code != 409 || body["error"] != "This run is closed." {
			t.Errorf("%s on a closed run: %d %v", op, code, body)
		}
	}
	for _, op := range []string{"sent_all", "ready_all"} {
		if code, _ := deliveryPost(t, asOwner, `{"op":"`+op+`","run":7}`); code != 409 {
			t.Errorf("%s on a closed run: %d", op, code)
		}
	}
	if len(r.h.mails) != 0 || r.items[4].state != itemToSend {
		t.Fatalf("a refused op changed something: mails %d %+v", len(r.h.mails), r.items[4])
	}
}

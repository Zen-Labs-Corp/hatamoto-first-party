package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// The cancel, the sweep, the size and the schedule edit on a real database.
// (The minimum alert once per time is proven by TestPGMinimumJudgedOnce.)

var freeType = typeSpec{"free", 0, 1, false}

// pgRefunds stubs the providers on top of the Postgres harness and counts the
// refund calls; the entry reads answer a published entry e-slot.
type pgRefunds struct {
	mu             sync.Mutex
	stripe, paypal int
}

func stubProviders(t *testing.T, d *pgDB) *pgRefunds { return stubProvidersWith(t, d, "") }

// stubProvidersWith is stubProviders with more settings: extra is JSON members
// that follow the provider keys, for example `,"cancel_hours":"1"`.
func stubProvidersWith(t *testing.T, d *pgDB, extra string) *pgRefunds {
	t.Helper()
	d.install(t, `{"stripe_secret_key":"`+testStripeKey+`","paypal_client_id":"`+testPayPalClient+`","paypal_secret":"`+testPayPalSecret+`","paypal_sandbox":true`+extra+`}`)
	inner, c := callHost, &pgRefunds{}
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		switch fn {
		case sdk.FnEntitiesGet:
			return jsonInto(`{"id":"e-slot","schema_slug":"page","name":"Harbour walk","status":"published","url":"https://example.org/harbour"}`, out)
		case sdk.FnHTTPFetch:
			url, _ := a["url"].(string)
			switch {
			case strings.HasSuffix(url, "/v1/oauth2/token"):
				return jsonInto(`{"status":200,"body":`+jsonText(`{"access_token":"`+testPayPalToken+`","expires_in":32400}`)+`}`, out)
			case strings.HasSuffix(url, "/v1/refunds"):
				c.mu.Lock()
				c.stripe++
				c.mu.Unlock()
				return jsonInto(`{"status":200,"body":`+jsonText(`{"id":"re_1"}`)+`}`, out)
			case strings.HasSuffix(url, "/refund"):
				c.mu.Lock()
				c.paypal++
				c.mu.Unlock()
				return jsonInto(`{"status":201,"body":`+jsonText(`{"id":"RF1","status":"COMPLETED"}`)+`}`, out)
			}
			return fmt.Errorf("unexpected fetch %s", url)
		}
		return inner(fn, args, out)
	}
	return c
}

// ISC-5..7: the cancel marks the time and queues one mail per address; the
// sweep refunds each paid order once, cancels the free one, releases the hold.
func TestPGCancelTimeOnce(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 20, adultType, freeType)
	calls := stubProviders(t, d)

	stripeOrder := f.hold(t, "s", item{"adult", 2})
	if ok, err := payOrder(stripeOrder, "stripe", "pi_s", 2000, "EUR"); err != nil || !ok {
		t.Fatalf("pay stripe: %v %v", ok, err)
	}
	res, err := holdSlot(f.cart(f.slotID, "p", "paypal", item{"adult", 1}))
	if err != nil || res.OrderID == nil {
		t.Fatalf("hold paypal: %+v %v", res, err)
	}
	paypalOrder := *res.OrderID
	if ok, err := payOrder(paypalOrder, "paypal", "CAP1", 1000, "EUR"); err != nil || !ok {
		t.Fatalf("pay paypal: %v %v", ok, err)
	}
	// A second order of the same address as the stripe order: one mail for both.
	second := f.cart(f.slotID, "s2", "stripe", item{"adult", 1})
	second.Buyer.Email = "s@example.org"
	res, err = holdSlot(second)
	if err != nil || res.OrderID == nil {
		t.Fatalf("hold again: %+v %v", res, err)
	}
	again := *res.OrderID
	if ok, err := payOrder(again, "stripe", "pi_s2", 1000, "EUR"); err != nil || !ok {
		t.Fatalf("pay again: %v %v", ok, err)
	}
	res, err = holdSlot(f.cart(f.slotID, "f", "none", item{"free", 1}))
	if err != nil || res.OrderID == nil {
		t.Fatalf("hold free: %+v %v", res, err)
	}
	if ok, err := completeFree(*res.OrderID); err != nil || !ok {
		t.Fatalf("free: %v %v", ok, err)
	}
	free := *res.OrderID
	pending := f.hold(t, "w", item{"adult", 1})
	f.taken(t, 6)

	cancel := func() (int, map[string]any) {
		return post(t, "/admin/times/{id}/cancel", fmt.Sprint(f.slotID), owner, `{"reason":"storm warning"}`)
	}
	code, body := cancel()
	if code != 200 || body["ok"] != true || !same(body["mails"], 3) || !same(body["left"], 5) {
		t.Fatalf("cancel: %d %v", code, body)
	}
	if got := d.sql(t, fmt.Sprintf(`SELECT status || '/' || cancel_reason FROM slots WHERE id = %d;`, f.slotID)); got != "cancelled/storm warning" {
		t.Errorf("slot %q", got)
	}
	sends := func() int {
		return atoi(t, d.sql(t, `SELECT count(*) FROM email_sends WHERE kind = 'slot_cancelled';`))
	}
	if n := sends(); n != 3 {
		t.Errorf("%d sends, want one per address (3)", n)
	}
	code, body = cancel()
	if code != 200 || body["already"] != true || sends() != 3 {
		t.Errorf("repeat: %d %v, %d sends", code, body, sends())
	}
	if calls.stripe+calls.paypal != 0 {
		t.Error("the request itself called a provider")
	}

	slotCancelStep(10e9)
	if calls.stripe != 2 || calls.paypal != 1 {
		t.Errorf("provider refunds: stripe %d paypal %d, want 2 and 1", calls.stripe, calls.paypal)
	}
	for _, id := range []int64{stripeOrder, again, paypalOrder} {
		got := d.sql(t, fmt.Sprintf(`SELECT status || ':' || (refunded_cents = total_cents) FROM orders WHERE id = %d;`, id))
		if got != "refunded:true" {
			t.Errorf("order %d is %q", id, got)
		}
	}
	if got := d.sql(t, fmt.Sprintf(`SELECT status FROM orders WHERE id = %d;`, free)); got != "cancelled" {
		t.Errorf("free order is %q", got)
	}
	if got := d.sql(t, fmt.Sprintf(`SELECT status FROM orders WHERE id = %d;`, pending)); got != "cancelled" {
		t.Errorf("pending order is %q", got)
	}
	f.taken(t, 0)
	if n := sends(); n != 3 {
		t.Errorf("%d sends after the sweep, the mail was queued by the cancel", n)
	}

	slotCancelStep(10e9)
	if calls.stripe != 2 || calls.paypal != 1 {
		t.Errorf("second sweep called a provider: stripe %d paypal %d", calls.stripe, calls.paypal)
	}
}

// ISC-4: closing a time stops holds at once; opening it again allows them.
func TestPGHoldRefusedOnClosedTime(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 20, adultType)
	id := fmt.Sprint(f.slotID)
	if code, body := post(t, "/admin/times/{id}", id, owner, `{"status":"closed"}`); code != 200 {
		t.Fatalf("close: %d %v", code, body)
	}
	res, err := holdSlot(f.cart(f.slotID, "a", "stripe", item{"adult", 1}))
	if err != nil || res.OrderID != nil || !res.SlotClosed {
		t.Fatalf("hold on a closed time: %+v %v", res, err)
	}
	if code, body := post(t, "/admin/times/{id}", id, owner, `{"status":"open"}`); code != 200 {
		t.Fatalf("reopen: %d %v", code, body)
	}
	f.hold(t, "b", item{"adult", 1})
}

// ISC-3: the size cannot go below the places taken, and a refusal changes nothing.
func TestPGCapacityNotBelowBooked(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 8, adultType)
	f.hold(t, "a", item{"adult", 3})
	f.hold(t, "b", item{"adult", 3})
	id := fmt.Sprint(f.slotID)
	code, body := post(t, "/admin/times/{id}", id, owner, `{"capacity":5}`)
	if code != 409 || !same(body["booked"], 6) || !strings.Contains(fmt.Sprint(body["error"]), "6") {
		t.Fatalf("below taken: %d %v", code, body)
	}
	if got := d.sql(t, fmt.Sprintf(`SELECT capacity FROM slots WHERE id = %d;`, f.slotID)); got != "8" {
		t.Errorf("capacity %s after a refusal", got)
	}
	if code, body = post(t, "/admin/times/{id}", id, owner, `{"capacity":6}`); code != 200 {
		t.Errorf("to the booked count: %d %v", code, body)
	}
}

// ISC-12: a schedule save never moves a time with bookings; it lists it.
func TestPGScheduleEditKeepsBookedTimes(t *testing.T) {
	d := needPG(t)
	d.applyMigrations(t, "")
	d.sql(t, `INSERT INTO events (entity_id, name) VALUES ('e-slot', 'Walk');
INSERT INTO ticket_types (event_id, name, capacity, price_cents) VALUES ('e-slot', 'adult', 1000, 1000);`)
	d.install(t, `{}`)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesGet {
			return jsonInto(`{"id":"e-slot","schema_slug":"page","name":"Harbour walk","status":"published","url":"https://example.org/harbour"}`, out)
		}
		return inner(fn, args, out)
	}
	save := func(id int64, at string) (int, map[string]any) {
		return request(t, sdk.HTTPRequest{Method: "POST", Pattern: "/admin/schedules", User: owner, Body: fmt.Sprintf(
			`{"id":%d,"entry":"e-slot","starts_on":"2020-01-01","weekdays":[1,2,3,4,5,6,7],"times":[{"at":"%s"}],"duration_minutes":90,"capacity":8,"time_zone":"UTC","notice_hours":0,"min_party":1}`, id, at)})
	}
	code, body := save(0, "18:00")
	if code != 200 || body["ok"] != true {
		t.Fatalf("create: %d %v", code, body)
	}
	sid := int64(body["id"].(float64))
	future := `starts_at > now() + interval '1 hour' AND schedule_id = ` + fmt.Sprint(sid)
	if n := atoi(t, d.sql(t, `SELECT count(*) FROM slots WHERE `+future+`;`)); n == 0 {
		t.Fatal("the schedule made no times")
	}
	booked := d.id(t, `SELECT id FROM slots WHERE `+future+` ORDER BY starts_at DESC LIMIT 1;`)
	before := d.sql(t, fmt.Sprintf(`SELECT id || '|' || starts_at || '|' || capacity FROM slots WHERE id = %d;`, booked))
	d.sql(t, fmt.Sprintf(`UPDATE slots SET taken = 2 WHERE id = %d;
WITH o AS (INSERT INTO orders (event_id, name, email, status, slot_id) VALUES ('e-slot', 'Ana', 'ana@example.org', 'paid', %d) RETURNING id)
INSERT INTO attendees (order_id, event_id, type_id, code, slot_id, places) SELECT id, 'e-slot', (SELECT min(id) FROM ticket_types), 'c-booked', %d, 2 FROM o;`, booked, booked, booked))

	code, body = save(sid, "10:00")
	if code != 200 || body["ok"] != true {
		t.Fatalf("edit: %d %v", code, body)
	}
	if after := d.sql(t, fmt.Sprintf(`SELECT id || '|' || starts_at || '|' || capacity FROM slots WHERE id = %d;`, booked)); after != before {
		t.Errorf("the booked time changed: %q -> %q", before, after)
	}
	if n := atoi(t, d.sql(t, `SELECT count(*) FROM slots WHERE `+future+` AND id <> `+fmt.Sprint(booked)+` AND (starts_at AT TIME ZONE 'UTC')::time = '18:00';`)); n != 0 {
		t.Errorf("%d unbooked 18:00 times are left", n)
	}
	if n := atoi(t, d.sql(t, `SELECT count(*) FROM slots WHERE `+future+` AND (starts_at AT TIME ZONE 'UTC')::time = '10:00';`)); n == 0 {
		t.Error("no 10:00 times were made")
	}
	needs, _ := body["needs_you"].([]any)
	if len(needs) != 1 || !same(needs[0].(map[string]any)["id"], booked) || !same(needs[0].(map[string]any)["booked"], 2) {
		t.Errorf("needs_you %v", body["needs_you"])
	}
}

// ISC-11: the guest lists take a time on real SQL: the list, the check-in
// state and the export count only that time's tickets.
func TestPGGuestListsPerTime(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 20, adultType)
	other := f.newSlot(t, 8, 3)
	a := f.hold(t, "a", item{"adult", 1})
	if ok, err := payOrder(a, "stripe", "pi_a", 1000, "EUR"); err != nil || !ok {
		t.Fatalf("pay: %v %v", ok, err)
	}
	b, err := holdSlot(f.cart(other, "b", "stripe", item{"adult", 1}))
	if err != nil || b.OrderID == nil {
		t.Fatalf("hold: %+v %v", b, err)
	}
	if ok, err := payOrder(*b.OrderID, "stripe", "pi_b", 1000, "EUR"); err != nil || !ok {
		t.Fatalf("pay: %v %v", ok, err)
	}
	slot := map[string][]string{"slot": {fmt.Sprint(f.slotID)}}
	code, body := get(t, "/admin/events/{id}/attendees", "e-slot", owner, slot)
	if code != 200 || len(body["attendees"].([]any)) != 1 || len(body["times"].([]any)) != 2 {
		t.Errorf("list: %d %v", code, body)
	}
	if code, body = get(t, "/admin/events/{id}/attendees", "e-slot", owner, nil); len(body["attendees"].([]any)) != 2 {
		t.Errorf("every time: %d %v", code, body)
	}
	slot["q"] = []string{"Ana"}
	code, body = get(t, "/admin/events/{id}/checkin", "e-slot", owner, slot)
	tm, _ := body["time"].(map[string]any)
	if code != 200 || !same(body["total"], 1) || tm == nil || !same(tm["booked"], 1) || !same(tm["capacity"], 20) {
		t.Errorf("check-in: %d %v", code, body)
	}
	in, _ := json.Marshal(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/events/{id}/attendees.csv", PathValues: map[string]string{"id": "e-slot"}, User: owner,
		Query: map[string][]string{"slot": {fmt.Sprint(other)}}})
	out, err := guest.Handle(guest.HTTPExport, in)
	if err != nil {
		t.Fatal(err)
	}
	var resp sdk.HTTPResponse
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(resp.Body), "\n")
	if resp.Status != 200 || len(lines) != 2 || !strings.Contains(lines[0], ",seat,time,company,company_address,tax_id") || !regexp.MustCompile(`,\d{4}-\d\d-\d\d \d\d:\d\d,,,$`).MatchString(lines[1]) {
		t.Errorf("csv %d %q", resp.Status, resp.Body)
	}
}

// A refund that keeps failing must not pin the front of the sweep: with a
// budget for one provider call per run, the orders of another cancelled time
// are still refunded, and an order that failed sweepMaxTries times is flagged
// for the owner and no longer tried.
func TestPGSweepFailingOrdersDoNotStarveOthers(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 20, adultType)
	other := f.newSlot(t, 20, 3)
	paid := func(slot int64, who, ref string) int64 {
		res, err := holdSlot(f.cart(slot, who, "stripe", item{"adult", 1}))
		if err != nil || res.OrderID == nil {
			t.Fatalf("hold %s: %+v %v", who, res, err)
		}
		if ok, err := payOrder(*res.OrderID, "stripe", ref, 1000, "EUR"); err != nil || !ok {
			t.Fatalf("pay %s: %v %v", who, ok, err)
		}
		return *res.OrderID
	}
	bad1, bad2 := paid(f.slotID, "b1", "pi_bad1"), paid(f.slotID, "b2", "pi_bad2")
	good1, good2 := paid(other, "g1", "pi_good1"), paid(other, "g2", "pi_good2")
	for _, s := range []int64{f.slotID, other} {
		d.sql(t, fmt.Sprintf(`UPDATE slots SET status = 'cancelled' WHERE id = %d;`, s))
	}

	// Every provider call takes 2 s of a fake clock: the 4 s budget of a run
	// starts one call.
	clock := time.Now()
	d.install(t, `{"stripe_secret_key":"`+testStripeKey+`"}`)
	origNow, inner := now, callHost
	now = func() time.Time { return clock }
	fetched := map[string]int{}
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesGet {
			return jsonInto(`{"id":"e-slot","schema_slug":"page","name":"Harbour walk","status":"published","url":"https://example.org/harbour"}`, out)
		}
		if fn == sdk.FnHTTPFetch {
			clock = clock.Add(2 * time.Second)
			a, _ := args.(map[string]any)
			body, _ := a["body"].(string)
			ref := ""
			for _, r := range []string{"pi_bad1", "pi_bad2", "pi_good1", "pi_good2"} {
				if strings.Contains(body, r) {
					ref = r
				}
			}
			fetched[ref]++
			if strings.HasPrefix(ref, "pi_bad") {
				return jsonInto(`{"status":400,"body":"{}"}`, out)
			}
			return jsonInto(`{"status":200,"body":`+jsonText(`{"id":"re_1"}`)+`}`, out)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { now, callHost = origNow, inner })
	age := func() {
		d.sql(t, `UPDATE orders SET refund_claimed_at = refund_claimed_at - interval '2 days' WHERE refund_claimed_at IS NOT NULL;`)
	}
	status := func(id int64) string {
		return d.sql(t, fmt.Sprintf(`SELECT status || '/' || coalesce(problem, '') FROM orders WHERE id = %d;`, id))
	}

	for run := 0; run < 4; run++ { // the cron comes every 5 minutes: claims are free again
		slotCancelStep(4 * time.Second)
		age()
	}
	if status(good1) != "refunded/" || status(good2) != "refunded/" {
		t.Fatalf("the failing orders starved the others: %q %q (calls %v)", status(good1), status(good2), fetched)
	}
	for run := 0; run < 30; run++ {
		slotCancelStep(4 * time.Second)
		age()
	}
	if fetched["pi_bad1"] != sweepMaxTries || fetched["pi_bad2"] != sweepMaxTries {
		t.Errorf("tries of the failing orders: %v, want %d each", fetched, sweepMaxTries)
	}
	for _, id := range []int64{bad1, bad2} {
		if got := status(id); got != "paid/refund_failed" {
			t.Errorf("order %d is %q, want it flagged for the owner", id, got)
		}
	}
	code, body := get(t, "/admin/times/{id}", fmt.Sprint(f.slotID), owner, nil)
	if code != 200 || !same(body["stuck"], 2) {
		t.Errorf("time detail: %d %v", code, body)
	}
}

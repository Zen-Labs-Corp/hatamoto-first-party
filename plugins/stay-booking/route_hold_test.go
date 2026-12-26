package main

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const testKeyHex = "abababababababababababababababababababababababababababababababab"

// flowHost is a fake host for the booking pages and routes: the settings with
// Stripe keys, the rooms, and a database that answers by statement. The cells
// can be replaced per test.
type flowHostT struct {
	*fakeHost
	plans, extras, held, insert, withdraw, avail, booking string
	holdErr, insertErr                                    error
	firstUse, capFull                                     string // answers of the form token use and the hold cap
}

func flowHost(t *testing.T) *flowHostT {
	h := &flowHostT{fakeHost: roomsHost(t),
		plans: `[{"id":1,"code":"flex","name":"Flex","payment_mode":"full","deposit_percent":0,"cancel_days_before":14},
{"id":2,"code":"saver","name":"Saver","payment_mode":"full","deposit_percent":0,"cancel_days_before":null}]`,
		avail: twoPlanCell, extras: `[]`, booking: `null`, held: heldCell, insert: `{"id":9,"full":false}`, withdraw: `{"withdrawn":false}`,
		firstUse: `true`, capFull: `false`}
	// The site's own address comes from the /book entry, never from a header.
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			return `{"url":"` + siteURL + `/book"}`, nil
		}
		return roomsList, nil
	}
	h.answer = func(c call) (string, error) {
		switch {
		case c.sql == consumeTokenSQL:
			return h.firstUse, nil
		case c.sql == holdCapSQL:
			return h.capFull, nil
		case strings.Contains(c.sql, "FROM stay_meta"):
			return `"` + testKeyHex + `"`, nil
		case strings.Contains(c.sql, "FROM stay_bookings b"):
			return h.booking, nil
		case strings.Contains(c.sql, "'cancel_days_before'"):
			return h.plans, nil
		case strings.Contains(c.sql, "FROM (SELECT * FROM stay_extras"):
			return h.extras, nil
		case strings.HasPrefix(c.sql, "WITH w AS (SELECT $1::text AS rt"):
			return h.held, h.holdErr
		case strings.Contains(c.sql, "INSERT INTO stay_bookings"):
			return h.insert, h.insertErr
		case strings.Contains(c.sql, "status = 'failed'"):
			return h.withdraw, nil
		case strings.Contains(c.sql, "generate_series(1, 60)"):
			return `{}`, nil
		}
		return h.avail, nil
	}
	return h
}

// statements are the recorded db calls whose SQL contains sub.
func (h *flowHostT) statements(sub string) []call {
	var out []call
	for _, c := range h.dbCalls() {
		// The confirmation statement carries the balance mail insert of whole homes;
		// a search for queued mails means the mails the flow queues itself.
		if sub == "INSERT INTO stay_mail_queue" && strings.HasPrefix(c.sql, "WITH b AS (SELECT id, hold_id") {
			continue
		}
		if strings.Contains(c.sql, sub) {
			out = append(out, c)
		}
	}
	return out
}

// holdForm is a valid hold post for room r1, plan flex. The form token is
// issued ten seconds ago (the plugin refuses a form posted too fast).
func holdForm(t *testing.T, extra url.Values) sdk.HTTPRequest {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = 0xab
	}
	old := now
	t.Cleanup(func() { now = old })
	issued := now()
	ft := formToken(key)
	now = func() time.Time { return issued.Add(10 * time.Second) }
	v := url.Values{"checkin": {"2027-06-19"}, "checkout": {"2027-06-22"}, "adults": {"2"}, "children": {"0"},
		"room": {"r1"}, "rate": {"flex"}, "ft": {ft}}
	for k, vals := range extra {
		v[k] = vals
	}
	r := formReq(v.Encode(), nil)
	r.Pattern, r.Path = routeHold, routeHold
	return r
}

func location(t *testing.T, res sdk.HTTPResponse) url.Values {
	t.Helper()
	if res.Status != http.StatusSeeOther {
		t.Fatalf("status %d body %q", res.Status, res.Body)
	}
	u, err := url.Parse(res.Headers["Location"])
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("_path", u.Path)
	return q
}

func TestHoldRedirectsToDetailsToken(t *testing.T) {
	h := flowHost(t)
	res, err := serve(holdForm(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	loc := location(t, res)
	if loc.Get("_path") != "/book/details" || len(loc) != 2 || !tokenRe.MatchString(loc.Get("t")) {
		t.Fatalf("location = %v", loc)
	}
	ins := h.statements("INSERT INTO stay_bookings")
	if len(ins) != 1 {
		t.Fatalf("%d booking inserts", len(ins))
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = 0xab
	}
	secret, ok := verifyToken(key, kindBooking, loc.Get("t"))
	if !ok || ins[0].args[4] != secret {
		t.Errorf("token does not carry the booking secret: %v %v", ok, secret)
	}
	// Server-side price: 3 x 10000, hold and plan from the server.
	a := ins[0].args
	if a[16] != int64(30000) || a[15] != "EUR" || a[9] != int64(1) || a[11] != int64(7) || a[7] != "r1" || a[6] != "direct" || a[22] != siteURL {
		t.Errorf("insert args = %v", a)
	}
	if res.Headers["Cache-Control"] != "no-store" {
		t.Errorf("headers = %v", res.Headers)
	}
}

// ISC-2: nothing priced from the request.
func TestHoldIgnoresPriceFields(t *testing.T) {
	h := flowHost(t)
	req := holdForm(t, url.Values{"total": {"1"}, "price": {"1"}, "deposit": {"1"}, "currency": {"USD"},
		"nights": {"9"}, "pay_now": {"1"}, "offer": {"x"}, "t": {"forged"}})
	res, _ := serve(req)
	location(t, res)
	a := h.statements("INSERT INTO stay_bookings")[0].args
	if a[16] != int64(30000) || a[17] != int64(30000) || a[15] != "EUR" || a[12] != 2 || a[1] != "2027-06-19" || a[2] != "2027-06-22" {
		t.Errorf("stored values follow the form: %v", a)
	}
	if a[23] != nil {
		t.Errorf("offer taken from the form: %v", a[23])
	}
}

func TestHoldJustTakenShowsAlternatives(t *testing.T) {
	h := flowHost(t)
	h.held = `{"held":false}`
	res, _ := serve(holdForm(t, nil))
	loc := location(t, res)
	if loc.Get("_path") != "/book" || loc.Get("step") != stepTaken || loc.Get("room") != "r1" || loc.Get("rate") != "flex" || loc.Get("checkin") != "2027-06-19" {
		t.Errorf("location = %v", loc)
	}
	if n := len(h.statements("INSERT INTO stay_bookings")); n != 0 {
		t.Errorf("%d bookings created without a hold", n)
	}
}

func TestHoldSoldOutPlanIsTaken(t *testing.T) {
	h := flowHost(t)
	h.avail = strings.Replace(twoPlanCell, `"free_units":[11,12]`, `"free_units":[]`, 1)
	res, _ := serve(holdForm(t, nil))
	if loc := location(t, res); loc.Get("step") != stepTaken {
		t.Errorf("location = %v", loc)
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "INSERT INTO stay_nights") {
			t.Error("tried to hold a sold-out room")
		}
	}
}

func TestHoldExtraFullReleasesHold(t *testing.T) {
	h := flowHost(t)
	h.extras = `[{"id":3,"code":"parking","name":"Parking","unit":"night","price_cents":1800,"cap_per_night":1,"left":1}]`
	h.insert = `{"id":null,"full":true}`
	res, _ := serve(holdForm(t, url.Values{"extra": {"3"}}))
	loc := location(t, res)
	if loc.Get("step") != stepExtraFull || loc.Get("_path") != "/book" {
		t.Errorf("location = %v", loc)
	}
	rel := h.statements("DELETE FROM stay_nights WHERE hold_id")
	if len(rel) != 1 || rel[0].args[0] != int64(7) {
		t.Errorf("hold not released: %+v", rel)
	}
	// The booking row carries the extra, priced by the server: 3 nights x 1800.
	ins := h.statements("INSERT INTO stay_bookings")[0]
	if ins.args[0] != "{3}" || !strings.Contains(ins.args[24].(string), `"total_cents":5400`) || ins.args[16] != int64(35400) {
		t.Errorf("extras args = %v / total %v", ins.args[24], ins.args[16])
	}
}

func TestHoldExtraOutBeforeHolding(t *testing.T) {
	h := flowHost(t)
	h.extras = `[{"id":3,"code":"parking","name":"Parking","unit":"night","price_cents":1800,"cap_per_night":1,"left":0}]`
	for _, id := range []string{"3", "99"} { // none left, and not offered at all
		res, _ := serve(holdForm(t, url.Values{"extra": {id}}))
		if loc := location(t, res); loc.Get("step") != stepExtraFull {
			t.Errorf("extra %s: location = %v", id, loc)
		}
	}
	if n := len(h.statements("INSERT INTO stay_nights")); n != 0 {
		t.Errorf("%d holds for an extra that is out", n)
	}
}

func TestHoldReleasesOnBookingError(t *testing.T) {
	h := flowHost(t)
	h.insertErr = errors.New("db down")
	res, _ := serve(holdForm(t, nil))
	if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "db down") {
		t.Errorf("%d %q", res.Status, res.Body)
	}
	if n := len(h.statements("DELETE FROM stay_nights WHERE hold_id")); n != 1 {
		t.Errorf("%d releases", n)
	}
}

func TestHoldRefusedWithoutKeys(t *testing.T) {
	h := flowHost(t)
	h.settings = `{}`
	res, _ := serve(holdForm(t, nil))
	if loc := location(t, res); loc.Get("_path") != "/book" || len(loc) != 1 {
		t.Errorf("location = %v", loc)
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("db writes without keys: %+v", h.dbCalls())
	}
}

func TestHoldHoneypotAndStaleForm(t *testing.T) {
	h := flowHost(t)
	res, _ := serve(holdForm(t, url.Values{"website": {"http://spam.example"}}))
	if loc := location(t, res); loc.Get("_path") != "/book" || loc.Get("room") != "r1" || loc.Get("step") != "" {
		t.Errorf("honeypot location = %v", loc)
	}
	res, _ = serve(holdForm(t, url.Values{"ft": {"1.deadbeef"}}))
	location(t, res)
	// Posted at once, before the form could have been read.
	req := holdForm(t, nil)
	now = func() time.Time { return time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC) }
	res, _ = serve(req)
	location(t, res)
	if n := len(h.statements("INSERT INTO stay_nights")) + len(h.statements("INSERT INTO stay_bookings")); n != 0 {
		t.Errorf("%d hold writes for a refused form", n)
	}
}

func TestHoldBadStateAndPlan(t *testing.T) {
	h := flowHost(t)
	req := holdForm(t, url.Values{"checkin": {"2020-01-01"}})
	res, _ := serve(req)
	if loc := location(t, res); loc.Get("_path") != "/book" || len(loc) != 1 {
		t.Errorf("bad dates: %v", loc)
	}
	res, _ = serve(holdForm(t, url.Values{"rate": {"nope"}}))
	if loc := location(t, res); loc.Get("_path") != "/book" || loc.Get("rate") != "" || loc.Get("room") != "r1" ||
		loc.Get("step") != stepNoRate || loc.Get("checkin") != "2027-06-19" || loc.Get("checkout") != "2027-06-22" {
		t.Errorf("unknown plan: %v", loc)
	}
	res, _ = serve(holdForm(t, url.Values{"room": {""}}))
	if loc := location(t, res); len(loc) != 1 {
		t.Errorf("no room: %v", loc)
	}
	if n := len(h.statements("INSERT INTO stay_nights")); n != 0 {
		t.Errorf("%d holds", n)
	}
}

func TestHoldNoRateComesBack(t *testing.T) {
	for _, rate := range []string{"", "nope", "BAD!"} {
		h := flowHost(t)
		res, _ := serve(holdForm(t, url.Values{"rate": {rate}}))
		loc := location(t, res)
		if loc.Get("_path") != "/book" || loc.Get("step") != stepNoRate || loc.Get("room") != "r1" ||
			loc.Get("checkin") != "2027-06-19" || loc.Get("checkout") != "2027-06-22" || loc.Get("rate") != "" {
			t.Errorf("rate %q: %v", rate, loc)
		}
		if n := len(h.statements("INSERT INTO stay_nights")) + len(h.statements("INSERT INTO stay_bookings")); n != 0 {
			t.Errorf("rate %q: %d hold writes", rate, n)
		}
	}
}

func TestHoldBotWithoutRateStaysSilent(t *testing.T) {
	flowHost(t)
	res, _ := serve(holdForm(t, url.Values{"website": {"http://spam.example"}, "rate": {""}}))
	if loc := location(t, res); loc.Get("step") != "" {
		t.Errorf("honeypot location = %v", loc)
	}
}

func TestHoldFormRules(t *testing.T) {
	h := flowHost(t)
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			return `{"url":"https://hotel.example.com/book"}`, nil
		}
		return roomsList, nil
	}
	post := func(mod func(*sdk.HTTPRequest)) int {
		r := holdForm(t, nil)
		mod(&r)
		res, _ := serve(r)
		return res.Status
	}
	if got := post(func(r *sdk.HTTPRequest) { r.Headers["content-type"] = "application/json" }); got != 415 {
		t.Errorf("json = %d", got)
	}
	if got := post(func(r *sdk.HTTPRequest) { r.Body = strings.Repeat("a=b&", 5000) }); got != 413 {
		t.Errorf("large = %d", got)
	}
	if got := post(func(r *sdk.HTTPRequest) { r.Headers["origin"] = "https://evil.example.net" }); got != 403 {
		t.Errorf("foreign origin = %d", got)
	}
	if got := post(func(r *sdk.HTTPRequest) { r.BodyB64, r.Body = "YT1i", "" }); got != 400 {
		t.Errorf("base64 = %d", got)
	}
	if got := post(func(r *sdk.HTTPRequest) { r.Headers["origin"] = "https://hotel.example.com" }); got != 303 {
		t.Errorf("own origin = %d", got)
	}
	if n := len(h.statements("INSERT INTO stay_bookings")); n != 1 {
		t.Errorf("%d bookings from five posts, want only the valid one", n)
	}
}

// The origin the sender names never decides where Stripe sends a guest back to:
// only the /book entry's own url does.
func TestSiteOriginIgnoresRequestHeader(t *testing.T) {
	h := flowHost(t)
	h.entities = nil
	if got := siteOrigin(); got != "" {
		t.Errorf("no entry url: origin = %q, want none", got)
	}
	h.entities = func(string, map[string]any) (string, error) { return `{"url":"https://hotel.example.com/book"}`, nil }
	if got := siteOrigin(); got != "https://hotel.example.com" {
		t.Errorf("origin = %q", got)
	}
	for _, bad := range []string{``, `{"url":"javascript:alert(1)"}`, `{"url":"//host/book"}`, `{"url":"/book"}`, `{}`} {
		h.entities = func(string, map[string]any) (string, error) { return bad, nil }
		if got := siteOrigin(); got != "" {
			t.Errorf("%q gave %q", bad, got)
		}
	}
}

// Routes the flow does not own still reach the inventory's handler.
func TestServePublicLeavesOtherRoutes(t *testing.T) {
	flowHost(t)
	if _, ok := servePublic(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/status"}); ok {
		t.Error("servePublic took the status route")
	}
	if _, ok := servePublic(sdk.HTTPRequest{Method: "GET", Pattern: routeHold}); ok {
		t.Error("servePublic answered a GET on the hold route")
	}
	res, _ := serve(sdk.HTTPRequest{Method: "POST", Pattern: "/nope"})
	if res.Status != 404 {
		t.Errorf("unknown route = %d", res.Status)
	}
}

// The form token works once, and an anonymous visitor cannot hold more than the
// site's cap: a replayed form and a capped site take no room.
func TestHoldTokenSingleUseAndCap(t *testing.T) {
	for name, tc := range map[string]struct{ first, capFull, step string }{
		"replayed token": {first: `false`, capFull: `false`, step: ""},
		"cap reached":    {first: `true`, capFull: `true`, step: stepTaken},
	} {
		h := flowHost(t)
		h.firstUse, h.capFull = tc.first, tc.capFull
		res, err := serve(holdForm(t, nil))
		if err != nil {
			t.Fatal(err)
		}
		loc := location(t, res)
		if loc.Get("_path") != "/book" || loc.Get("step") != tc.step {
			t.Errorf("%s: location = %v", name, loc)
		}
		if n := len(h.statements("INSERT INTO stay_bookings")) + len(h.statements("WITH w AS (SELECT $1::text AS rt")); n != 0 {
			t.Errorf("%s: %d statements took a room", name, n)
		}
		if tc.capFull == "true" {
			var args []any
			for _, c := range h.dbCalls() {
				if c.sql == holdCapSQL {
					args = c.args
				}
			}
			if len(args) != 3 || args[2] != "r1" {
				t.Errorf("%s: cap args = %v, want the room type r1 last", name, args)
			}
		}
	}
}

const keylessSettings = `{"allow_pay_at_hotel":true}`

func TestHoldKeylessRefusesCardPlan(t *testing.T) {
	h := flowHost(t) // flex is a full plan
	h.settings = keylessSettings
	loc := location(t, mustServe(t, holdForm(t, nil)))
	if loc.Get("_path") != "/book" || loc.Get("step") != stepNoRate || loc.Get("rate") != "" {
		t.Errorf("location = %v", loc)
	}
	if n := len(h.statements("INSERT INTO stay_bookings")) + len(h.statements("WITH w AS (SELECT $1::text AS rt")); n != 0 {
		t.Errorf("%d writes for a card plan without keys", n)
	}
}

func TestHoldKeylessPayAtHotelPlan(t *testing.T) {
	h := flowHost(t)
	h.settings = keylessSettings
	h.plans = strings.Replace(h.plans, `"payment_mode":"full"`, `"payment_mode":"pay_at_hotel"`, 1)
	loc := location(t, mustServe(t, holdForm(t, nil)))
	if loc.Get("_path") != "/book/details" || len(h.statements("INSERT INTO stay_bookings")) != 1 {
		t.Errorf("location = %v", loc)
	}
}

func mustServe(t *testing.T, r sdk.HTTPRequest) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestHoldRuleRefusalIsTheRuleStep(t *testing.T) {
	// Refused by the offer (the quote step): 2027-06-19 is a Saturday.
	h := flowHost(t)
	h.avail = ruleCell(`"stay_kind":"entire_place"`, `{"first_night":"2027-06-01","last_night":"2027-06-30","arrival_days":17}`)
	res, _ := serve(holdForm(t, nil))
	if loc := location(t, res); loc.Get("step") != stepRule || loc.Get("room") != "r1" || loc.Get("checkin") != "2027-06-19" {
		t.Errorf("quote refusal: %v", loc)
	}
	if n := len(h.statements("INSERT INTO stay_nights")); n != 0 {
		t.Errorf("%d hold statements for a refused offer", n)
	}
	// Refused by the hold statement itself (another stay arrived in between).
	for reason, step := range map[string]string{"arrival_day": stepRule, "departure_day": stepRule, "gap": stepRule, "sold_out": stepTaken} {
		h := flowHost(t)
		h.held = `{"held":false,"picked":false,"rule":"` + reason + `"}`
		if reason == "sold_out" {
			h.held = `{"held":false}`
		}
		res, _ := serve(holdForm(t, nil))
		if loc := location(t, res); loc.Get("step") != step {
			t.Errorf("%s: step %q, want %q", reason, loc.Get("step"), step)
		}
		if n := len(h.statements("INSERT INTO stay_bookings")); n != 0 {
			t.Errorf("%s: %d bookings created", reason, n)
		}
	}
}

// A guest hold never carries the phone override.
func TestHoldGuestNeverOverrides(t *testing.T) {
	h := flowHost(t)
	body := holdForm(t, url.Values{"override": {"true"}})
	res, _ := serve(body)
	if res.Status != http.StatusSeeOther {
		t.Fatalf("status %d", res.Status)
	}
	for _, c := range h.dbCalls() {
		if c.sql == holdUnitSQL && c.args[9] != false {
			t.Errorf("guest hold override arg = %v", c.args[9])
		}
	}
	if n := len(h.statements("INSERT INTO stay_nights")); n != 1 {
		t.Errorf("%d hold statements, want 1", n)
	}
}

// homeHoldHost is a flow host where room r1 is a whole home with three stale
// feeds whose channel does not answer.
func homeHoldHost(t *testing.T) *flowHostT {
	h := flowHost(t)
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			return `{"url":"` + siteURL + `/book"}`, nil
		}
		return strings.Replace(roomsList, `"attributes":{"size_m2":18`, `"attributes":{"stay_kind":"entire_place","size_m2":18`, 1), nil
	}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == staleFeedsSQL {
			return staleFeedsAnswer(3), nil
		}
		return inner(c)
	}
	return h
}

func TestHoldOfHomeReadsStaleFeedsFirstAndFailsOpen(t *testing.T) {
	h := homeHoldHost(t)
	req := holdForm(t, nil)
	s := installSleepingFeeds(t, now())
	res, err := serve(req)
	if err != nil {
		t.Fatal(err)
	}
	if loc := location(t, res); loc.Get("_path") != "/book/details" {
		t.Fatalf("location = %v", loc)
	}
	if len(s.timeouts) == 0 || s.timeouts[0] > 2000 {
		t.Errorf("fetch timeouts = %v", s.timeouts)
	}
	for _, sub := range []string{"UPDATE stay_ical_feeds", "INSERT INTO stay_mail_queue"} {
		if n := len(h.statements(sub)); n != 0 {
			t.Errorf("%d statements with %q from a failed fresh read", n, sub)
		}
	}
	kept := 0
	for _, l := range h.logs {
		if l == "stay-booking fresh read: kept stored data" {
			kept++
		}
	}
	if kept != 1 {
		t.Errorf("%d fresh-read log lines, want 1", kept)
	}
	// The stale feeds are read before the quote.
	var stale, quote = -1, -1
	for i, c := range h.dbCalls() {
		if c.sql == staleFeedsSQL && stale < 0 {
			stale = i
		}
		if strings.Contains(c.sql, "generate_series") && quote < 0 {
			quote = i
		}
	}
	if stale < 0 || (quote >= 0 && stale > quote) {
		t.Errorf("stale-feed query at %d, first quote statement at %d", stale, quote)
	}
}

// A hold on a home steps aside while another request reads its feed, and goes
// on once nobody does.
func TestHoldOfHomeWhileFeedIsReadTriesAgain(t *testing.T) {
	for name, tc := range map[string]struct{ reading, path, step string }{
		"being read": {reading: "true", path: "/book", step: stepTryAgain},
		"not read":   {reading: "false", path: "/book/details", step: ""},
	} {
		h := homeHoldHost(t)
		inner := h.answer
		h.answer = func(c call) (string, error) {
			switch c.sql {
			case staleFeedsSQL:
				return `{"slot":null,"stamp":null,"busy":false,"feeds":[]}`, nil
			case freshReadingSQL:
				return tc.reading, nil
			}
			return inner(c)
		}
		loc := location(t, mustServe(t, holdForm(t, nil)))
		if loc.Get("_path") != tc.path || loc.Get("step") != tc.step {
			t.Errorf("%s: location = %v", name, loc)
		}
		if tc.step == "" {
			continue
		}
		if n := len(h.statements("INSERT INTO stay_bookings")) + len(h.statements("WITH w AS (SELECT $1::text AS rt")); n != 0 {
			t.Errorf("%s: %d statements took a room", name, n)
		}
		if n := len(h.statements("generate_series")); n != 0 {
			t.Errorf("%s: %d quote statements after the refusal", name, n)
		}
	}
}

func TestHoldOfHotelRoomDoesNotReadFeeds(t *testing.T) {
	h := flowHost(t)
	if res, err := serve(holdForm(t, nil)); err != nil {
		t.Fatal(err)
	} else {
		location(t, res)
	}
	if n := len(h.statements("FROM stay_ical_feeds")); n != 0 {
		t.Errorf("%d feed queries for a hotel room", n)
	}
}

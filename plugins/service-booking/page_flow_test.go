package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/service-booking/slots"
	"hatamoto.dev/sdk"
)

// renderPath runs the page filter on path with the query given and returns the
// one block that replaced the placeholder.
func renderPath(t *testing.T, path string, q map[string]string) sdk.Block {
	t.Helper()
	out, err := pageFilter(pageCtx(path, q))
	if err != nil {
		t.Fatal(err)
	}
	return blockOf(t, out)
}

const berlin = `{"timezone":"Europe/Berlin","phone":"07700 900123"}`

func contentJSON(b sdk.Block) string {
	raw, _ := json.Marshal(b.Content)
	return string(raw)
}

func TestPGPageDetails(t *testing.T) {
	e := holdSalon(t)
	e.settings = berlin
	hold := postHold(t, holdForm([]string{"cut"}, "", "2027-01-15", holdSlot, raceFormToken(t)))
	tok := hold.Query().Get("t")

	b := renderPath(t, pathDetails, map[string]string{"t": tok})
	if b.Type != "sbk_details" || b.ID != "b1" {
		t.Fatalf("block = %s %s", b.Type, b.ID)
	}
	c := b.Content
	if c["summary"] != "Fri 15 Jan, 11:00 to 12:00 with Mia. 1 h in total." {
		t.Errorf("summary = %v", c["summary"])
	}
	secret, _ := verifyToken(mustKey(t), kindHold, tok)
	lk, _ := lookupHold(secret)
	until := parseUTC(lk.Hold.ExpiresAt).In(time.FixedZone("CET", 3600)).Format("15:04 MST")
	if c["held_until"] != "We hold this time until "+until+"." {
		t.Errorf("held_until = %v, want %s", c["held_until"], until)
	}
	if c["action"] != "/p/service-booking/book/details" || c["token"] != tok || c["test"] != nil || c["problem"] != nil {
		t.Errorf("content = %s", contentJSON(b))
	}
	if !strings.Contains(c["policy"].(string), "48 hours") {
		t.Errorf("policy = %v", c["policy"])
	}
	for step, want := range detailsProblems {
		if got := renderPath(t, pathDetails, map[string]string{"t": tok, "step": step}); got.Content["problem"] != want {
			t.Errorf("step %s: %v", step, got.Content["problem"])
		}
	}
	html := renderFlow(t, "sbk_details", c)
	for _, want := range []string{`<form method="post" action="/p/service-booking/book/details">`, `name="name"`, `name="email"`, `name="phone"`,
		`name="policy" value="1" required`, `name="optin" value="1"`, `<input type="hidden" name="t" value="` + tok + `">`,
		`<button type="submit">Confirm booking</button>`, `class="sbk-policy"`} {
		if !strings.Contains(html, want) {
			t.Errorf("details html lacks %q:\n%s", want, html)
		}
	}

	// Tampered, empty, another kind and made-up tokens all look alike: no data.
	key := mustKey(t)
	for name, bad := range map[string]string{
		"tampered": tamper(tok), "empty": "", "junk": "nonsense",
		"booking kind": signCode(key, kindBooking, secret), "ics kind": signCode(key, kindICS, secret),
	} {
		nb := renderPath(t, pathDetails, map[string]string{"t": bad})
		if nb.Type != "sbk_notice" || nb.Content["title"] != "Booking not found" || strings.Contains(contentJSON(nb), "Mia") {
			t.Errorf("%s: %s %s", name, nb.Type, contentJSON(nb))
		}
	}

	// A signed token with no hold behind it (swept after it lapsed) is "gone".
	if g := renderPath(t, pathDetails, map[string]string{"t": signCode(key, kindHold, strings.Repeat("a", 32))}); g.Content["title"] != "This time is no longer held" {
		t.Errorf("unknown hold: %s", contentJSON(g))
	}
	// A lapsed hold sends the client back to choose again, keeping the service.
	lapse(t, e)
	gone := renderPath(t, pathDetails, map[string]string{"t": tok})
	if gone.Type != "sbk_notice" || gone.Content["title"] != "This time is no longer held" || gone.Content["back"] != "/appointments?service=cut" {
		t.Errorf("lapsed hold: %s", contentJSON(gone))
	}

	// A confirmed booking links to its confirmed page.
	hold2 := postHold(t, holdForm([]string{"cut"}, "", "2027-01-15", holdSlot, raceFormToken(t)))
	done := postDetails(t, detailsForm(hold2.Query().Get("t"), nil))
	again := renderPath(t, pathDetails, map[string]string{"t": hold2.Query().Get("t")})
	if again.Content["title"] != "Your booking is confirmed" || again.Content["back"] != pathConfirmed+"?t="+done.Query().Get("t") {
		t.Errorf("after confirm: %s", contentJSON(again))
	}
}

// tamper changes the last character of a token.
func tamper(tok string) string {
	if strings.HasSuffix(tok, "0") {
		return tok[:len(tok)-1] + "1"
	}
	return tok[:len(tok)-1] + "0"
}

func mustKey(t *testing.T) []byte {
	t.Helper()
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestPGPageDetailsTestVisit(t *testing.T) {
	e := prereqSalon(t)
	e.settings = berlin
	tok := postHold(t, holdForm([]string{"colour"}, "1", "2027-01-15", holdSlot, raceFormToken(t))).Query().Get("t")
	b := renderPath(t, pathDetails, map[string]string{"t": tok})
	test, _ := b.Content["test"].(map[string]any)
	if test == nil {
		t.Fatalf("no test block: %s", contentJSON(b))
	}
	times := test["times"].([]map[string]any)
	if len(times) != maxTestTimes || !strings.HasPrefix(test["rule"].(string), "We need a quick patch test at least 48 hours before") ||
		test["have"] != "I've had one here in the last 6 months." || test["none"] != nil {
		t.Errorf("test = %v", test)
	}
	if first := times[0]; first["label"] != "Fri 1 Jan, 15:00" || first["value"] != "2027-01-01T14:00:00Z" {
		t.Errorf("first test time = %v", first)
	}
	html := renderFlow(t, "sbk_details", b.Content)
	if n := strings.Count(html, `name="test_start"`); n != maxTestTimes+1 {
		t.Errorf("%d test_start radios, want %d", n, maxTestTimes+1)
	}
	if !strings.Contains(html, `<input type="radio" name="test_start" value="">`) || !strings.Contains(html, "I&#39;ve had one here") {
		t.Errorf("no 'had one' option:\n%s", html)
	}

	// With the test in the hold the form shows it and offers no choice.
	secret, _ := verifyToken(mustKey(t), kindHold, tok)
	lk, _ := lookupHold(secret)
	slot, ok, err := testSlotAt(testNeed{ServiceID: "patch", Deadline: time.Date(2027, 1, 13, 10, 0, 0, 0, time.UTC)}, defaultSettings(), time.Date(2027, 1, 12, 9, 0, 0, 0, time.UTC))
	if err != nil || !ok {
		t.Fatalf("test slot: %v %v", ok, err)
	}
	if added, err := addTestToHold(lk.Hold.ID, slot); err != nil || !added {
		t.Fatal(added, err)
	}
	held := renderPath(t, pathDetails, map[string]string{"t": tok})
	if held.Content["test"] != nil || held.Content["test_held"] != "Patch test: Tue 12 Jan, 10:00" {
		t.Errorf("held test: %s", contentJSON(held))
	}
	if strings.Contains(held.Content["summary"].(string), "Patch") {
		t.Errorf("the summary counts the test: %v", held.Content["summary"])
	}
}

func TestPGPageDetailsValidRecordStillShowsRule(t *testing.T) {
	// The form cannot know the email yet, so it always offers the test; the
	// server skips it when a pass record exists (TestPGDetailsWithTest).
	e := prereqSalon(t)
	e.settings = berlin
	tok := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", holdSlot, raceFormToken(t))).Query().Get("t")
	if b := renderPath(t, pathDetails, map[string]string{"t": tok}); b.Content["test"] != nil {
		t.Errorf("a service with no rule got a test block: %s", contentJSON(b))
	}
}

func TestPGPageConfirmed(t *testing.T) {
	e := holdSalon(t)
	e.settings = berlin
	seed(t, e, `UPDATE sbk_staff SET entry_id = NULL`)
	tok := postHold(t, holdForm([]string{"colour", "cut"}, "1", "2027-01-15", holdSlot, raceFormToken(t))).Query().Get("t")
	done := postDetails(t, detailsForm(tok, nil))
	ct := done.Query().Get("t")

	b := renderPath(t, pathConfirmed, map[string]string{"t": ct})
	if b.Type != "sbk_confirmed" {
		t.Fatalf("block = %s %s", b.Type, contentJSON(b))
	}
	c := b.Content
	if c["heading"] != "See you Friday, Ana." || c["services"] != "Colour + Cut" || c["when"] != "Fri 15 Jan, 11:00" || c["with"] != "Priya" ||
		c["reminder"] != "A reminder comes the day before." {
		t.Errorf("content = %s", contentJSON(b))
	}
	key := mustKey(t)
	secret, _ := verifyToken(key, kindBooking, ct)
	if c["manage_href"] != pathManage+"?t="+url.QueryEscape(ct) || c["ics_href"] != "/p/service-booking/ics/"+signCode(key, kindICS, secret) {
		t.Errorf("links = %v %v", c["manage_href"], c["ics_href"])
	}
	if js := contentJSON(b); strings.Contains(js, "example.test") || regexp.MustCompile(`SB-[A-Z0-9]+`).MatchString(js) {
		t.Errorf("the page shows the email or the reference: %s", js)
	}
	html := renderFlow(t, "sbk_confirmed", c)
	for _, want := range []string{"See you Friday, Ana.", "Colour &#43; Cut", "Add to calendar", "Change or cancel", `class="sbk sbk-confirmed"`} {
		if !strings.Contains(html, want) {
			t.Errorf("confirmed html lacks %q:\n%s", want, html)
		}
	}

	// A tampered token, a hold token and a calendar token open nothing.
	for name, bad := range map[string]string{
		"tampered": tamper(ct), "empty": "", "hold kind": signCode(key, kindHold, secret), "ics kind": signCode(key, kindICS, secret),
	} {
		nb := renderPath(t, pathConfirmed, map[string]string{"t": bad})
		if nb.Type != "sbk_notice" || nb.Content["title"] != "Booking not found" || strings.Contains(contentJSON(nb), "Ana") {
			t.Errorf("%s: %s", name, contentJSON(nb))
		}
	}
	// A booking that is not confirmed shows nothing: held, then cancelled.
	held := heldBooking(t, e, []string{"cut"}, "2", "2027-01-15T14:00:00Z", 1)
	hsecret := ""
	{
		var s struct{ S string }
		_ = dbJSON(`SELECT jsonb_build_object('s', secret) FROM sbk_bookings WHERE id = $1`, &s, held)
		hsecret = s.S
	}
	if nb := renderPath(t, pathConfirmed, map[string]string{"t": signCode(key, kindBooking, hsecret)}); nb.Type != "sbk_notice" {
		t.Errorf("a held booking rendered %s", nb.Type)
	}
	seed(t, e, `UPDATE sbk_bookings SET status = 'cancelled' WHERE secret = $1`, secret)
	if nb := renderPath(t, pathConfirmed, map[string]string{"t": ct}); nb.Type != "sbk_notice" {
		t.Errorf("a cancelled booking rendered %s", nb.Type)
	}
}

func TestPGPageConfirmedShowsTest(t *testing.T) {
	e := prereqSalon(t)
	e.settings = berlin
	tok := postHold(t, holdForm([]string{"colour"}, "1", "2027-01-15", holdSlot, raceFormToken(t))).Query().Get("t")
	done := postDetails(t, detailsForm(tok, url.Values{"test_start": {"2027-01-12T09:00:00Z"}}))
	b := renderPath(t, pathConfirmed, map[string]string{"t": done.Query().Get("t")})
	tests, _ := b.Content["tests"].([]map[string]any)
	if b.Type != "sbk_confirmed" || len(tests) != 1 || tests[0]["name"] != "Patch test" || tests[0]["when"] != "Tue 12 Jan, 10:00" {
		t.Fatalf("tests = %s", contentJSON(b))
	}
	if html := renderFlow(t, "sbk_confirmed", b.Content); !strings.Contains(html, "<p>Patch test <strong>Tue 12 Jan, 10:00</strong></p>") {
		t.Errorf("html:\n%s", html)
	}
}

func TestSummaryTextTotal(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/London")
	mk := func(price int64) holdItem {
		return holdItem{Minutes: 60, PriceCents: price, StartsAt: "2027-01-15T11:15:00Z", EndsAt: "2027-01-15T12:15:00Z"}
	}
	if got := summaryText([]holdItem{mk(6000), mk(6000)}, "Priya", loc, "GBP"); got != "Fri 15 Jan, 11:15 to 12:15 with Priya. 120 GBP in total." {
		t.Errorf("priced = %q", got)
	}
	if got := summaryText([]holdItem{mk(5050)}, "", loc, "GBP"); got != "Fri 15 Jan, 11:15 to 12:15. 50.50 GBP in total." {
		t.Errorf("fractional = %q", got)
	}
	// Cut (60 min, 15 min buffer) then colour (60 min): the span is 135 min,
	// the same total the slots step shows.
	cut := holdItem{Minutes: 60, StartsAt: "2027-01-15T11:15:00Z", EndsAt: "2027-01-15T12:15:00Z"}
	colour := holdItem{Minutes: 60, StartsAt: "2027-01-15T12:30:00Z", EndsAt: "2027-01-15T13:30:00Z"}
	if got := summaryText([]holdItem{cut, colour}, "", loc, "GBP"); got != "Fri 15 Jan, 11:15 to 13:30. 2 h 15 in total." {
		t.Errorf("unpriced = %q", got)
	}
}

// TestBuildGridCaptionNeedsOneLength: Anyone gets Ana before 12:00 and Priya,
// whose colour is shorter, after 13:00. One caption would contradict a row.
func TestBuildGridCaptionNeedsOneLength(t *testing.T) {
	h := func(from, to int) map[int][]slots.Span {
		m := map[int][]slots.Span{}
		for d := 1; d <= 7; d++ {
			m[d] = []slots.Span{{Start: from, End: to}}
		}
		return m
	}
	svc := slots.Service{ID: "colour", Name: "Colour", Minutes: 120,
		Overrides: map[int64]slots.Override{2: {Minutes: 90}}}
	in := slots.Input{
		Loc: time.UTC, Now: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), StepMin: 60, HorizonDays: 90,
		People:   []slots.Person{{ID: 1, Hours: h(9*60, 12*60)}, {ID: 2, Hours: h(13*60, 17*60)}},
		Services: []slots.Service{svc}, Busy: map[slots.Owner]map[int64]bool{},
	}
	set := settings{Loc: time.UTC}
	start := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	href := func(string) string { return "" }
	g := buildGrid(in, set, start, start, "2027-01-15", time.Time{}, href)
	if len(g.Times) < 2 || g.Minutes != 0 {
		t.Errorf("mixed lengths: times %d, Minutes %d, want no caption", len(g.Times), g.Minutes)
	}
	in.StaffID = 1
	g = buildGrid(in, set, start, start, "2027-01-15", time.Time{}, href)
	if g.Minutes != 120 {
		t.Errorf("one person: Minutes %d, want 120", g.Minutes)
	}
}

// withStripeKeys adds fake Stripe keys to the settings the fake host answers.
func withStripeKeys(settings string) string {
	var doc map[string]any
	if err := json.Unmarshal([]byte(settings), &doc); err != nil {
		panic(err)
	}
	doc["stripe_secret_key"], doc["stripe_webhook_secret"] = testStripeKey, testStripeSecret
	raw, _ := json.Marshal(doc)
	return string(raw)
}

func TestPGPaymentServiceNeedsKeys(t *testing.T) {
	e := holdSalon(t)
	seed(t, e, `UPDATE sbk_services SET payment_mode = 'deposit' WHERE service_id = 'colour'`)
	slots := map[string]string{"service": "colour", "date": "2027-01-15"}

	e.settings = berlin
	if b := renderPath(t, pathSlots, slots); b.Type != "sbk_notice" || b.Content["title"] != "Call to book" {
		t.Errorf("without keys: %s %s", b.Type, contentJSON(b))
	}
	b := renderPath(t, pathSlots, nil)
	if b.Type != "sbk_slots" || strings.Contains(contentJSON(b), "Colour") || !strings.Contains(contentJSON(b), "Cut") {
		t.Errorf("chooser without keys lists a payment service: %s", contentJSON(b))
	}
	if b := renderPath(t, pathSlots, map[string]string{"service": "cut"}); strings.Contains(contentJSON(b), "Colour") {
		t.Errorf("add list without keys: %s", contentJSON(b))
	}

	e.settings = withStripeKeys(berlin)
	if b := renderPath(t, pathSlots, slots); b.Type != "sbk_slots" || len(b.Content["times"].([]map[string]any)) == 0 {
		t.Errorf("with keys: %s %s", b.Type, contentJSON(b))
	}
	if b := renderPath(t, pathSlots, nil); !strings.Contains(contentJSON(b), "Colour") {
		t.Errorf("chooser with keys misses the payment service: %s", contentJSON(b))
	}
}

// slotsContent renders the slots page and returns its content as decoded JSON.
func modeSlotsContent(t *testing.T, q map[string]string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(contentJSON(renderPath(t, pathSlots, q))), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// An either service shows In person and Video; the video choice round-trips in
// every link, carries a hidden mode field and the note; in person leaves the
// links as before; an in-person-only service shows no choice.
func TestPGSlotsModeChoice(t *testing.T) {
	e := videoSalon(t, "either")
	q := map[string]string{"service": "cut", "date": "2027-01-15"}
	page := modeSlotsContent(t, q)
	modes, _ := page["modes"].([]any)
	if len(modes) != 2 || modes[0].(map[string]any)["current"] != true || modes[1].(map[string]any)["current"] != false {
		t.Fatalf("modes = %v", page["modes"])
	}
	if strings.Contains(fmt.Sprint(page), "mode=") && !strings.Contains(modes[1].(map[string]any)["href"].(string), "mode=video") {
		t.Error("the video link lacks mode=video")
	}
	if page["mode"] != nil || page["video_note"] != nil {
		t.Error("in person must not carry the video field or note")
	}
	if href := modes[0].(map[string]any)["href"].(string); strings.Contains(href, "mode") {
		t.Errorf("the in-person link names a mode: %s", href)
	}

	q["mode"] = "video"
	page = modeSlotsContent(t, q)
	if page["mode"] != "video" || page["video_note"] == nil {
		t.Errorf("video page lacks its field or note: %s", fmt.Sprint(page))
	}
	for _, p := range page["people"].([]any) {
		if !strings.Contains(p.(map[string]any)["href"].(string), "mode=video") {
			t.Errorf("a person link dropped the mode: %v", p)
		}
	}
	for _, d := range page["days"].([]any) {
		if h, _ := d.(map[string]any)["href"].(string); h != "" && !strings.Contains(h, "mode=video") {
			t.Errorf("a day link dropped the mode: %s", h)
		}
	}
	// Only Priya has a video link: the times come from her alone, and with no room.
	seed(t, e, `UPDATE sbk_resources SET active = false`)
	if page = modeSlotsContent(t, q); len(timesOf(page)) == 0 {
		t.Error("video times need no room")
	}
	q["mode"] = "in_person"
	if page = modeSlotsContent(t, q); len(timesOf(page)) != 0 {
		t.Error("in person times need the room")
	}

	seed(t, e, `UPDATE sbk_services SET mode = 'in_person' WHERE service_id = 'cut'`)
	seed(t, e, `UPDATE sbk_resources SET active = true`)
	q["mode"] = "video"
	page = modeSlotsContent(t, q)
	if page["modes"] != nil || page["mode"] != nil {
		t.Errorf("an in-person service must ignore mode=video: %s", fmt.Sprint(page))
	}
}

// timesOf is the start times a decoded slots page lists.
func timesOf(page map[string]any) []any {
	times, _ := page["times"].([]any)
	return times
}

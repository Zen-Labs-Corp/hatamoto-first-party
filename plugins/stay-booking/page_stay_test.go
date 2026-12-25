package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const (
	stayTestAddress = "1 Larch Lane, Pinewood"
	stayTestWifi    = "LarchNet"
	stayTestWifiPW  = "wifipass-77"
	stayTestSpaced  = "4 8 1 9"
)

// stayHost is a flow host with a home h1 (a house guide, stay info with a
// sealed door code and wifi password) and a confirmed booking of it
// (19 to 22 June 2027, site time zone Europe/Madrid, guide window from 12 June).
type stayHost struct {
	*flowHostT
	openErr error
	info    string
}

func newStayHost(t *testing.T, mods ...string) *stayHost {
	t.Helper()
	h := &stayHost{flowHostT: flowHost(t)}
	h.settings = `{"stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"whsec_abcdefghij12","timezone":"Europe/Madrid"}`
	h.booking = confirmedCell(append([]string{`"room_type_id":"r1"`, `"room_type_id":"h1"`}, mods...)...)
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			return `{"url":"` + siteURL + `/book"}`, nil
		}
		return `{"items":[
{"id":"h1","slug":"larch","name":"Larch Cabin","status":"published","attributes":{"stay_kind":"entire_place","check_in_from":"16:00",
"house_guide":"<h3>Hot tub</h3><p>Cover it after use.</p><h3>Nearby</h3><p>Bakery &amp; shop in the village.</p>"}},
{"id":"r1","slug":"double","name":"Double","status":"published","attributes":{"house_guide":"<h3>Hidden</h3><p>x</p>"}}],"next_cursor":null}`, nil
	}
	h.info = `{"room_type_id":"h1","address":"` + stayTestAddress + `","arrival_window":"16:00-20:00","directions":"Turn left at the mill",
"access_code_sealed":"fake|stayinfo:h1:access_code|4819","wifi_name":"` + stayTestWifi + `","wifi_password_sealed":"fake|stayinfo:h1:wifi_password|` + stayTestWifiPW + `","updated_at":"2027-01-02T03:04:05Z"}`
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM stay_info WHERE room_type_id") {
			return h.info, nil
		}
		return inner(c)
	}
	host := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnDataOpen {
			return host(fn, args, out)
		}
		if h.openErr != nil {
			return h.openErr
		}
		oa := args.(sdk.DataOpenArgs)
		parts := strings.SplitN(oa.Sealed, "|", 3)
		if len(parts) != 3 || parts[1] != oa.Context {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "cannot open"}
		}
		return jsonInto(`{"plaintext":"`+parts[2]+`"}`, out)
	}
	return h
}

// stayAt sets the clock to a UTC instant for the test.
func stayAt(t *testing.T, utc string) {
	t.Helper()
	at, err := time.Parse(time.RFC3339, utc)
	if err != nil {
		t.Fatal(err)
	}
	old := now
	t.Cleanup(func() { now = old })
	now = func() time.Time { return at }
}

func stayPageOf(t *testing.T, query map[string]string) sdk.PageContext {
	t.Helper()
	out, err := pageFilter(sdk.PageContext{Path: pathStay, Query: query, Blocks: []sdk.Block{{ID: "ph", Type: placeholderType}}})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// pageText is everything a page carries as text: block content as JSON and
// every section rendered.
func pageText(t *testing.T, p sdk.PageContext) string {
	t.Helper()
	var sb strings.Builder
	for _, b := range p.Blocks {
		raw, _ := json.Marshal(b.Content)
		sb.Write(raw)
		sb.WriteString(renderSection(t, b.Type, b.Content))
	}
	return sb.String()
}

func requireNoStayValues(t *testing.T, text string) {
	t.Helper()
	for _, v := range []string{stayTestAddress, stayTestWifi, stayTestWifiPW, stayTestSpaced, "4819", "Turn left"} {
		if strings.Contains(text, v) {
			t.Errorf("page carries %q:\n%s", v, text)
		}
	}
}

func TestStayWindow(t *testing.T) {
	from, until := stayWindow("2027-06-19", "2027-06-22", 7)
	if from != "2027-06-12" || until != "2027-06-23" {
		t.Errorf("window %s..%s", from, until)
	}
	if from, until := stayWindow("2027-03-02", "2027-03-03", 0); from != "2027-03-02" || until != "2027-03-04" {
		t.Errorf("zero days: %s..%s", from, until)
	}
	if from, until := stayWindow("2027-03-02", "2027-03-03", 5); from != "2027-02-25" || until != "2027-03-04" {
		t.Errorf("month edge: %s..%s", from, until)
	}
	if from, until := stayWindow("x", "y", 3); from != "" || until != "" {
		t.Errorf("bad dates: %s..%s", from, until)
	}
}

func TestStayPageWindowEdges(t *testing.T) {
	cases := []struct {
		name, at string
		private  bool
		note     string // key of the fixed note
	}{
		{"day before from, local 23:30", "2027-06-11T21:30:00Z", false, "locked_note"},
		{"from, local 00:30", "2027-06-11T22:30:00Z", true, "window_note"},
		{"arrival day", "2027-06-19T10:00:00Z", true, "window_note"},
		{"until, checkout + 1", "2027-06-23T20:00:00Z", true, "window_note"},
		{"day after until, local 00:30", "2027-06-23T22:30:00Z", false, "ended_note"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			newStayHost(t)
			stayAt(t, c.at)
			p := stayPageOf(t, map[string]string{"t": detailToken()})
			if len(p.Blocks) != 2 || p.Blocks[0].Type != sectionStayAccess || p.Blocks[0].ID != "ph" || p.Blocks[1].Type != sectionStayGuide {
				t.Fatalf("blocks = %+v", p.Blocks)
			}
			text := pageText(t, p)
			if c.private {
				for _, v := range []string{stayTestAddress, stayTestWifi, stayTestWifiPW, stayTestSpaced} {
					if !strings.Contains(text, v) {
						t.Errorf("missing %q:\n%s", v, text)
					}
				}
			} else {
				requireNoStayValues(t, text)
			}
			if _, ok := p.Blocks[0].Content[c.note]; !ok {
				t.Errorf("no %s in %+v", c.note, p.Blocks[0].Content)
			}
			if !strings.Contains(text, "Cover it after use.") || !strings.Contains(text, "Bakery &amp; shop") && !strings.Contains(text, "Bakery & shop") {
				t.Errorf("guide missing:\n%s", text)
			}
		})
	}
}

func TestStayPageLockedNoteHasDate(t *testing.T) {
	newStayHost(t)
	stayAt(t, "2027-06-01T10:00:00Z")
	c := stayPageOf(t, map[string]string{"t": detailToken()}).Blocks[0].Content
	if c["locked_note"] != "Your arrival details (address, door code, wifi) appear here from 12 June." {
		t.Errorf("note = %v", c["locked_note"])
	}
	if c["arrival"] != "Saturday 19 June, from 16:00" || c["home"] != "Larch Cabin" {
		t.Errorf("content = %+v", c)
	}
}

func TestStayPageStatusesGetPublicPartOnly(t *testing.T) {
	for _, status := range []string{"cancelled", "attention", "departed", "no_show"} {
		t.Run(status, func(t *testing.T) {
			newStayHost(t, `"status":"confirmed"`, `"status":"`+status+`"`)
			stayAt(t, "2027-06-19T10:00:00Z")
			p := stayPageOf(t, map[string]string{"t": detailToken()})
			if len(p.Blocks) != 2 || p.Blocks[0].Type != sectionStayAccess {
				t.Fatalf("blocks = %+v", p.Blocks)
			}
			text := pageText(t, p)
			requireNoStayValues(t, text)
			if !strings.Contains(text, "Cover it after use.") || !strings.Contains(text, "no longer shown") {
				t.Errorf("text:\n%s", text)
			}
		})
	}
}

func TestStayPageArrivedSeesPrivatePart(t *testing.T) {
	newStayHost(t, `"status":"confirmed"`, `"status":"arrived"`)
	stayAt(t, "2027-06-20T10:00:00Z")
	if text := pageText(t, stayPageOf(t, map[string]string{"t": detailToken()})); !strings.Contains(text, stayTestSpaced) {
		t.Errorf("no code:\n%s", text)
	}
}

func TestStayPageHeldAndBadTokens(t *testing.T) {
	h := newStayHost(t)
	stayAt(t, "2027-06-19T10:00:00Z")
	for name, q := range map[string]map[string]string{"none": {}, "garbage": {"t": "nope"}, "wrong kind": {"t": signCode(testKeyBytes(), kindICS, detailSecret)}} {
		p := stayPageOf(t, q)
		if len(p.Blocks) != 1 || p.Blocks[0].Type != "stay_notice" {
			t.Errorf("%s: blocks = %+v", name, p.Blocks)
		}
		requireNoStayValues(t, pageText(t, p))
	}
	h.booking = `null`
	if p := stayPageOf(t, map[string]string{"t": detailToken()}); p.Blocks[0].Type != "stay_notice" || p.Blocks[0].Content["title"] != "Booking not found" {
		t.Errorf("unknown booking: %+v", p.Blocks)
	}
	h.booking = confirmedCell(`"room_type_id":"r1"`, `"room_type_id":"h1"`, `"status":"confirmed"`, `"status":"held"`)
	p := stayPageOf(t, map[string]string{"t": detailToken()})
	if len(p.Blocks) != 1 || p.Blocks[0].Type != "stay_notice" {
		t.Fatalf("held: %+v", p.Blocks)
	}
	requireNoStayValues(t, pageText(t, p))
}

func TestStayPageRoomBookingIsNotFound(t *testing.T) {
	h := newStayHost(t)
	h.booking = confirmedCell()
	stayAt(t, "2027-06-19T10:00:00Z")
	p := stayPageOf(t, map[string]string{"t": detailToken()})
	if len(p.Blocks) != 1 || p.Blocks[0].Type != "stay_notice" || p.Blocks[0].Content["title"] != "Booking not found" {
		t.Errorf("blocks = %+v", p.Blocks)
	}
	if n := len(h.statements("stay_info")); n != 0 {
		t.Errorf("a room booking read stay info %d times", n)
	}
	if strings.Contains(pageText(t, p), "Hidden") {
		t.Error("a room's house guide was shown")
	}
}

func TestStayPageOpenFailureKeepsPageAndDropsSecrets(t *testing.T) {
	h := newStayHost(t)
	h.openErr = errors.New("no key")
	stayAt(t, "2027-06-19T10:00:00Z")
	p := stayPageOf(t, map[string]string{"t": detailToken()})
	text := pageText(t, p)
	for _, v := range []string{stayTestSpaced, "4819", stayTestWifiPW} {
		if strings.Contains(text, v) {
			t.Errorf("page carries %q", v)
		}
	}
	for _, v := range []string{stayTestAddress, stayTestWifi, "Cover it after use."} {
		if !strings.Contains(text, v) {
			t.Errorf("page lacks %q:\n%s", v, text)
		}
	}
}

func TestStayPageInfoReadFailureKeepsPublicPart(t *testing.T) {
	h := newStayHost(t)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM stay_info WHERE room_type_id") {
			return "", errors.New("down")
		}
		return inner(c)
	}
	stayAt(t, "2027-06-19T10:00:00Z")
	text := pageText(t, stayPageOf(t, map[string]string{"t": detailToken()}))
	requireNoStayValues(t, text)
	if !strings.Contains(text, "Cover it after use.") {
		t.Errorf("guide missing:\n%s", text)
	}
}

func TestStayPageWithoutGuideHasNoGuideBlock(t *testing.T) {
	h := newStayHost(t)
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			return `{"url":"` + siteURL + `/book"}`, nil
		}
		return `{"items":[{"id":"h1","slug":"larch","name":"Larch Cabin","status":"published","attributes":{"stay_kind":"entire_place"}}],"next_cursor":null}`, nil
	}
	stayAt(t, "2027-06-19T10:00:00Z")
	if p := stayPageOf(t, map[string]string{"t": detailToken()}); len(p.Blocks) != 1 || p.Blocks[0].Type != sectionStayAccess {
		t.Errorf("blocks = %+v", p.Blocks)
	}
}

func TestSpacedDigits(t *testing.T) {
	for in, want := range map[string]string{"4819": "4 8 1 9", "48 19": "48 19", "A12": "A12", "7": "7", "": ""} {
		if got := spacedDigits(in); got != want {
			t.Errorf("spacedDigits(%q) = %q, want %q", in, got, want)
		}
	}
}

// No page other than /my-stay carries the door code, the wifi or the address.
func TestStayValuesAppearOnNoOtherPage(t *testing.T) {
	newStayHost(t)
	stayAt(t, "2027-06-19T10:00:00Z")
	for name, html := range stepHTML(t) {
		if strings.Contains(name, "(stay_access)") {
			continue // the stay page shows them by design
		}
		for _, v := range []string{stayTestSpaced, "4819", stayTestWifiPW, stayTestAddress} {
			if strings.Contains(html, v) {
				t.Errorf("%s carries %q", name, v)
			}
		}
	}
}

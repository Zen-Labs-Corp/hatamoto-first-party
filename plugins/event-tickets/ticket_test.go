package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"image/png"
	"os"
	"os/exec"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// ticketHost fakes the signing key, the ticket lookup and the event read.
type ticketHost struct {
	key       string
	ticket    string // jsonb cell of the lookup; "null" = unknown or anonymised
	entity    string
	entityErr error
	lookups   []string
	lookupSQL string
}

const holderRow = `{"status":"active","event_id":"e1","holder":"Ana <b>","type_name":"Standard","event_name":"Gig (stored)"}`

func newTicketHost(t *testing.T) *ticketHost {
	h := &ticketHost{ticket: holderRow, entity: gigEntity}
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		switch {
		case fn == sdk.FnSettingsGet:
			return jsonInto(`{}`, out)
		case fn == sdk.FnEntitiesGet:
			if h.entityErr != nil {
				return h.entityErr
			}
			return jsonInto(h.entity, out)
		case strings.HasPrefix(sql, "INSERT INTO meta"):
			if h.key == "" {
				h.key = a["args"].([]any)[1].(string)
			}
			return nil
		case strings.Contains(sql, "FROM meta"):
			return jsonInto(`{"rows":[["`+h.key+`"]]}`, out)
		case strings.Contains(sql, "FROM attendees a"):
			h.lookupSQL = sql
			h.lookups = append(h.lookups, a["args"].([]any)[0].(string))
			return jsonInto(`{"rows":[[`+h.ticket+`]]}`, out)
		}
		t.Errorf("unexpected host call %q %q", fn, sql)
		return nil
	}
	return h
}

// token signs a fresh ticket token for code.
func (h *ticketHost) token(t *testing.T, kind string) string {
	t.Helper()
	if _, err := hmacSecret(); err != nil {
		t.Fatal(err)
	}
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	return signCode(key, kind, "0123456789abcdef0123456789abcdef")
}

func publicGet(t *testing.T, pattern string, values map[string]string, query map[string][]string) sdk.HTTPResponse {
	t.Helper()
	in, _ := json.Marshal(sdk.HTTPRequest{Method: "GET", Pattern: pattern, PathValues: values, Query: query})
	out, err := guest.Handle(guest.HTTPExport, in)
	if err != nil {
		t.Fatalf("handler returned an error: %v", err)
	}
	var resp sdk.HTTPResponse
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Fatal(err)
	}
	return resp
}

func getTicket(t *testing.T, tok string) sdk.HTTPResponse {
	return publicGet(t, "/ticket/{token}", map[string]string{"token": tok}, nil)
}

func flipTok(tok string) string {
	return tok[:len(tok)-1] + string(flipHex(tok[len(tok)-1]))
}

func TestTicketPage(t *testing.T) {
	h := newTicketHost(t)
	r := getTicket(t, h.token(t, kindTicket))
	if r.Status != 200 {
		t.Fatalf("status %d", r.Status)
	}
	if !strings.HasPrefix(r.Headers["Content-Type"], "text/html") || r.Headers["Cache-Control"] != "no-store, private" {
		t.Errorf("headers %v", r.Headers)
	}
	for _, want := range []string{"01234567 89abcdef 01234567 89abcdef", "data:image/png;base64,", "Gig", "Standard", "Ana &lt;b&gt;", "Active"} {
		if !strings.Contains(r.Body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, bad := range []string{"<script", "<form", "<b>"} {
		if strings.Contains(r.Body, bad) {
			t.Errorf("page contains %q", bad)
		}
	}
	if len(h.lookups) != 1 || h.lookups[0] != "0123456789abcdef0123456789abcdef" {
		t.Errorf("lookups %v", h.lookups)
	}
}

func TestTicketPageShowsJoinLinkToHolder(t *testing.T) {
	h := newTicketHost(t) // gigEntity: hybrid, join_link_public "false"
	r := getTicket(t, h.token(t, kindTicket))
	if !strings.Contains(r.Body, `href="https://meet.example.org/x"`) {
		t.Error("the holder sees the join link even when it is not public")
	}
	h.entity = strings.Replace(gigEntity, `"hybrid"`, `"offline"`, 1)
	if r := getTicket(t, h.token(t, kindTicket)); strings.Contains(r.Body, "meet.example.org") {
		t.Error("an offline event has no join link")
	}
}

func TestTicketPageSurvivesHostError(t *testing.T) {
	h := newTicketHost(t)
	h.entityErr = errors.New("host exploded")
	r := getTicket(t, h.token(t, kindTicket))
	if r.Status != 200 || !strings.Contains(r.Body, "Gig (stored)") {
		t.Fatalf("%d %s", r.Status, r.Body)
	}
	if strings.Contains(r.Body, "exploded") {
		t.Error("host error text in the page")
	}
}

func TestTicketPageCancelled(t *testing.T) {
	h := newTicketHost(t)
	h.ticket = strings.Replace(holderRow, `"active"`, `"cancelled"`, 1)
	r := getTicket(t, h.token(t, kindTicket))
	if !strings.Contains(r.Body, "Cancelled") || strings.Contains(r.Body, "data:image") || strings.Contains(r.Body, "meet.example.org") {
		t.Errorf("a cancelled ticket shows no QR and no join link: %s", r.Body)
	}
}

func TestTicketNotFoundIsUniform(t *testing.T) {
	h := newTicketHost(t)
	good := h.token(t, kindTicket)
	var bodies []string
	for name, tok := range map[string]string{
		"forged":  flipTok(good),
		"kind":    h.token(t, kindWait),
		"garbage": "nope",
	} {
		r := getTicket(t, tok)
		if r.Status != 404 {
			t.Errorf("%s: status %d", name, r.Status)
		}
		bodies = append(bodies, r.Body)
	}
	h.ticket = "null" // unknown code, or an anonymised order
	r := getTicket(t, good)
	bodies = append(bodies, r.Body)
	if r.Status != 404 {
		t.Errorf("unknown code: %d", r.Status)
	}
	for _, b := range bodies {
		if b != bodies[0] {
			t.Errorf("answers differ: %q vs %q", b, bodies[0])
		}
	}
	if len(h.lookups) != 1 {
		t.Errorf("a forged token must not reach the database: %v", h.lookups)
	}
}

// TestTicketQRFirstCallFreshProcess serves qr.png as the first and only plugin
// call of a new process: the native stand-in for a cold plugin instance, whose
// first call also pays for every package init and a cold heap. It does not run
// the wasm module.
func TestTicketQRFirstCallFreshProcess(t *testing.T) {
	if os.Getenv("ET_QR_CHILD") == "1" {
		h := newTicketHost(t)
		tok := h.token(t, kindTicket)
		r := publicGet(t, "/ticket/{token}/qr.png", map[string]string{"token": tok}, nil)
		if r.Status != 200 || r.Headers["Content-Type"] != "image/png" {
			t.Fatalf("%d %v", r.Status, r.Headers)
		}
		raw, err := base64.StdEncoding.DecodeString(r.BodyB64)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := png.Decode(bytes.NewReader(raw)); err != nil {
			t.Fatal(err)
		}
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestTicketQRFirstCallFreshProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), "ET_QR_CHILD=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestTicketQRRoute(t *testing.T) {
	h := newTicketHost(t)
	tok := h.token(t, kindTicket)
	r := publicGet(t, "/ticket/{token}/qr.png", map[string]string{"token": tok}, nil)
	if r.Status != 200 || r.Headers["Content-Type"] != "image/png" || r.Headers["Cache-Control"] != "public, max-age=86400, immutable" {
		t.Fatalf("%d %v", r.Status, r.Headers)
	}
	raw, err := base64.StdEncoding.DecodeString(r.BodyB64)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.Decode(bytes.NewReader(raw)); err != nil {
		t.Error(err)
	}
	want, _ := qrPNG(ticketURL("https://example.org", tok), qrSize)
	if !bytes.Equal(raw, want) {
		t.Error("the QR holds the absolute ticket URL when the origin is known")
	}
	if r := publicGet(t, "/ticket/{token}/qr.png", map[string]string{"token": flipTok(tok)}, nil); r.Status != 404 || r.BodyB64 != "" {
		t.Errorf("forged: %d", r.Status)
	}
	h.ticket = "null"
	if r := publicGet(t, "/ticket/{token}/qr.png", map[string]string{"token": tok}, nil); r.Status != 404 {
		t.Errorf("unknown: %d", r.Status)
	}
}

func TestTicketPageStatusWords(t *testing.T) {
	for status, want := range map[string]string{"pending": "Awaiting payment", "refunded": "Refunded", "expired": "Expired", "cancelled": "Cancelled", "active": "Active"} {
		h := newTicketHost(t)
		h.ticket = strings.Replace(holderRow, `"status":"active"`, `"status":"`+status+`"`, 1)
		r := getTicket(t, h.token(t, kindTicket))
		if r.Status != 200 || !strings.Contains(r.Body, want) {
			t.Errorf("%s: %d %s", status, r.Status, r.Body)
		}
		if hasQR := strings.Contains(r.Body, "data:image"); hasQR != (status == "active") {
			t.Errorf("%s: QR on the page = %v", status, hasQR)
		}
	}
}

// The ticket page shows the seat with the type, and the lookup reads the label.
func TestTicketPageShowsTheSeat(t *testing.T) {
	h := newTicketHost(t)
	h.ticket = strings.Replace(holderRow, `"type_name":"Standard"`, `"type_name":"Std, Stalls A-12"`, 1)
	r := getTicket(t, h.token(t, kindTicket))
	if r.Status != 200 || !strings.Contains(r.Body, "Std, Stalls A-12") {
		t.Fatalf("%d: %s", r.Status, r.Body)
	}
	if !strings.Contains(h.lookupSQL, "t.name || coalesce(', ' || a.seat_label, '') AS type_name") {
		t.Errorf("lookup does not read the seat label: %s", h.lookupSQL)
	}
}

const slotHolderRow = `{"status":"active","event_id":"p1","holder":"Ana","type_name":"Adult","event_name":"Walk (stored)","slot_id":5}`

func TestTicketPageOfABookedTime(t *testing.T) {
	h := newTicketHost(t)
	h.ticket, h.entity = slotHolderRow, walkEntity
	fakeSlots(walkFacts)
	tok := h.token(t, kindTicket)
	r := getTicket(t, tok)
	if r.Status != 200 {
		t.Fatalf("status %d: %s", r.Status, r.Body)
	}
	body := html.UnescapeString(r.Body)
	for _, want := range []string{"<h1>Old Harbour Walk</h1>", "Fri 9 Jul 2027, 18:00 to 20:00", "All times are in Lisbon time.", "Meet", "Lighthouse steps, Quay Street 4, Old Town", "Look for the green flag.",
		`href="https://www.openstreetmap.org/search?query=Quay+Street+4+Lisbon"`, `href="/p/event-tickets/ticket/` + tok + `/event.ics"`, "Add to calendar", "Adult"} {
		if !strings.Contains(body, want) {
			t.Errorf("lacks %q: %s", want, body)
		}
	}
	// a cancelled ticket keeps the time but gets no map and calendar links
	h.ticket = strings.Replace(slotHolderRow, `"active"`, `"cancelled"`, 1)
	if r := getTicket(t, tok); strings.Contains(r.Body, "event.ics") || strings.Contains(r.Body, "Open in maps") || !strings.Contains(r.Body, "Fri 9 Jul 2027") {
		t.Errorf("a cancelled ticket keeps the time but has no links: %s", r.Body)
	}
}

func TestTicketPageOfABookedTimeWithoutAMeetingPoint(t *testing.T) {
	h := newTicketHost(t)
	h.ticket, h.entity = slotHolderRow, strings.Replace(walkEntity, `"meeting_point"`, `"other"`, 1)
	fakeSlots(walkFacts)
	r := getTicket(t, h.token(t, kindTicket))
	if r.Status != 200 || strings.Contains(r.Body, "Meet") || strings.Contains(r.Body, "Open in maps") || !strings.Contains(r.Body, "Add to calendar") {
		t.Errorf("%d: %s", r.Status, r.Body)
	}
}

func TestTicketLookupAsksForTheSlot(t *testing.T) {
	h := newTicketHost(t)
	getTicket(t, h.token(t, kindTicket))
	if !strings.Contains(h.lookupSQL, "coalesce(a.slot_id, 0) AS slot_id") {
		t.Errorf("the lookup does not read the slot: %s", h.lookupSQL)
	}
	if r := getTicket(t, h.token(t, kindTicket)); strings.Contains(r.Body, "event.ics") || strings.Contains(r.Body, "Time zone") {
		t.Errorf("a plain ticket has no slot facts: %s", r.Body)
	}
}

func TestQRRouteOfABookedTimeUsesTheEntryOrigin(t *testing.T) {
	h := newTicketHost(t)
	h.ticket, h.entity = slotHolderRow, walkEntity
	fakeSlots(walkFacts)
	tok := h.token(t, kindTicket)
	r := publicGet(t, "/ticket/{token}/qr.png", map[string]string{"token": tok}, nil)
	want, _ := qrPNG(ticketURL("https://example.org", tok), qrSize)
	if r.Status != 200 || r.BodyB64 != base64.StdEncoding.EncodeToString(want) {
		t.Errorf("status %d, the QR holds the entry's origin", r.Status)
	}
}

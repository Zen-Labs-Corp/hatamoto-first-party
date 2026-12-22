package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

var (
	manageTok   = strings.Repeat("ab12", 16)
	manageEarly = time.Date(2027, 7, 1, 12, 0, 0, 0, time.UTC) // well before the walk
	manageLate  = time.Date(2027, 7, 8, 18, 0, 0, 0, time.UTC) // inside the 24 hours
)

const (
	liveBooking = `{"id":7,"slot_id":5,"event_id":"p1","status":"paid","currency":"EUR","total_cents":8300,"refunded_cents":0,"starts_at":"2027-07-09T17:00:00Z",
"tickets":[{"code":"0123456789abcdef0123456789abcdef","type_name":"Adult","type_id":1,"places":2}],"places":2,"count":1,"whole":false}`
	cancelledBooking = `{"event_id":"p1","slot_id":5,"status":"cancelled","name":"Ana","email":"ana@example.com","anonymised":false,"total_cents":8300,"currency":"EUR","tickets":[]}`
)

// pageHost answers the manage page reads and records the moves.
type pageHost struct {
	*mailHost
	moves   [][]any
	cancels int
	calls   int
}

func newPageHost(t *testing.T, settings string, at time.Time) *pageHost {
	h := &pageHost{mailHost: newMailHost(t)}
	h.settings, h.entity, h.order = settings, walkEntity, cancelledBooking
	fakeSlots(walkFacts)
	fixedNow(t, at)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		h.calls++
		switch {
		case strings.Contains(sql, "o.manage_hash = $1"):
			if ar[0] != manageHash(manageTok) {
				return jsonInto(`{"rows":[[null]]}`, out)
			}
			return jsonInto(`{"rows":[[`+liveBooking+`]]}`, out)
		case strings.HasPrefix(sql, "WITH o AS (UPDATE orders SET status = 'cancelled'"):
			h.cancels++
			return jsonInto(`{"rows":[[true]]}`, out)
		case strings.Contains(sql, "jsonb_array_elements_text($6"):
			return jsonInto(`{"rows":[[[{"id":6,"starts_at":"2027-07-10T17:00:00Z","ends_at":"2027-07-10T19:00:00Z","tz":"Europe/Lisbon","left":4}]]]}`, out)
		case strings.HasPrefix(sql, "WITH cur AS"):
			h.moves = append(h.moves, ar)
			return jsonInto(`{"rows":[[{"moved":true}]]}`, out)
		case strings.HasPrefix(sql, "INSERT INTO payment_events"):
			return nil
		}
		return inner(fn, args, out)
	}
	return h
}

const manageSettings = `{"cancel_hours":"24","cancel_refund":"none","contact_line":"Call 555 0100"}`

func manageGet(t *testing.T, tok string, q map[string]string) (int, string) {
	t.Helper()
	query := map[string][]string{}
	for k, v := range q {
		query[k] = []string{v}
	}
	r := serveManage(tok, query)
	return r.Status, r.Body
}

func manageSigAt(t *testing.T, action, arg string, at time.Time) string {
	t.Helper()
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	return manageSig(key, action, manageHash(manageTok), arg, at)
}

func TestManagePageRejectsJunkBeforeAnyHostCall(t *testing.T) {
	h := newPageHost(t, manageSettings, manageEarly)
	for _, tok := range []string{"", "x", strings.ToUpper(manageTok), manageTok + "0", manageTok[:63]} {
		if st, _ := manageGet(t, tok, nil); st != http.StatusNotFound {
			t.Errorf("%q: %d", tok, st)
		}
	}
	if h.calls != 0 {
		t.Errorf("%d host calls for junk", h.calls)
	}
	if st, _ := manageGet(t, strings.Repeat("0", 64), nil); st != http.StatusNotFound {
		t.Errorf("unknown token: %d", st)
	}
}

func TestManagePageOverview(t *testing.T) {
	newPageHost(t, manageSettings, manageEarly)
	st, body := manageGet(t, manageTok, nil)
	if st != http.StatusOK {
		t.Fatalf("%d %s", st, body)
	}
	for _, want := range []string{"Old Harbour Walk", "Fri 9 Jul 2027, 18:00 to 20:00", "1 ticket", "Cancel this booking", "?do=cancel", "Choose another time", "not refunded", "Ticket (Adult)"} {
		if !strings.Contains(body, want) {
			t.Errorf("lacks %q: %s", want, body)
		}
	}
	for _, bad := range []string{manageHash(manageTok), "ana@example.com", "<form", "<script"} {
		if strings.Contains(body, bad) {
			t.Errorf("page shows %q", bad)
		}
	}
}

func TestManagePageClosedWindow(t *testing.T) {
	newPageHost(t, manageSettings, manageLate)
	st, body := manageGet(t, manageTok, nil)
	if st != http.StatusOK || strings.Contains(body, "Cancel this booking") || !strings.Contains(body, "Online changes closed on") || !strings.Contains(body, "Call 555 0100") {
		t.Errorf("%d %s", st, body)
	}
	for _, q := range []map[string]string{{"do": "cancel"}, {"do": "move"}, {"cancel": manageSigAt(t, "cancel", "", manageLate.Add(-time.Minute))}} {
		if st, body := manageGet(t, manageTok, q); st != http.StatusConflict || !strings.Contains(body, "(24 hours before the start)") {
			t.Errorf("%v: %d %s", q, st, body)
		}
	}
}

func TestManagePageNotOfferedWithoutTheSetting(t *testing.T) {
	newPageHost(t, `{}`, manageEarly)
	if st, body := manageGet(t, manageTok, map[string]string{"do": "cancel"}); st != http.StatusConflict || !strings.Contains(body, "Changes are not offered online for this booking.") {
		t.Errorf("%d %s", st, body)
	}
}

func TestManagePageCancelNeedsTwoHops(t *testing.T) {
	h := newPageHost(t, manageSettings, manageEarly)
	if st, body := manageGet(t, manageTok, map[string]string{"do": "cancel"}); st != http.StatusOK || !strings.Contains(body, "?cancel=") || h.cancels != 0 {
		t.Fatalf("%d %s", st, body)
	}
	if st, _ := manageGet(t, manageTok, map[string]string{"cancel": "1.00"}); st != http.StatusNotFound {
		t.Errorf("bad value: %d", st)
	}
	if st, body := manageGet(t, manageTok, map[string]string{"cancel": manageSigAt(t, "cancel", "", manageEarly)}); st != http.StatusOK || !strings.Contains(body, "Confirm again") || h.cancels != 0 {
		t.Errorf("stale value: %d %s", st, body)
	}
	st, body := manageGet(t, manageTok, map[string]string{"cancel": manageSigAt(t, "cancel", "", manageEarly.Add(-time.Minute))})
	if st != http.StatusOK || !strings.Contains(body, "Your booking is cancelled") || !strings.Contains(body, "This booking is not refunded.") || h.cancels != 1 {
		t.Fatalf("%d %s", st, body)
	}
	if len(h.mails) != 1 || !strings.Contains(h.mails[0]["subject"].(string), "Cancelled: Old Harbour Walk") {
		t.Errorf("mails %+v", h.mails)
	}
}

func TestManagePageMoveFlow(t *testing.T) {
	h := newPageHost(t, manageSettings, manageEarly)
	st, body := manageGet(t, manageTok, map[string]string{"do": "move"})
	if st != http.StatusOK || !strings.Contains(body, "?do=move&amp;slot=6") || !strings.Contains(body, "Sat 10 Jul 2027, 18:00 to 20:00") {
		t.Fatalf("%d %s", st, body)
	}
	st, body = manageGet(t, manageTok, map[string]string{"do": "move", "slot": "6"})
	if st != http.StatusOK || !strings.Contains(body, "Move to Sat 10 Jul 2027") || !strings.Contains(body, "?move=6&amp;t=") {
		t.Fatalf("%d %s", st, body)
	}
	if _, body = manageGet(t, manageTok, map[string]string{"do": "move", "slot": "99"}); !strings.Contains(body, "no longer available") {
		t.Errorf("an unlisted time is confirmed: %s", body)
	}
	if st, _ := manageGet(t, manageTok, map[string]string{"move": "6", "t": manageSigAt(t, "move", "7", manageEarly.Add(-time.Minute))}); st != http.StatusNotFound || len(h.moves) != 0 {
		t.Errorf("a value for another target moved the booking: %d", st)
	}
	st, body = manageGet(t, manageTok, map[string]string{"move": "6", "t": manageSigAt(t, "move", "6", manageEarly.Add(-time.Minute))})
	if st != http.StatusOK || !strings.Contains(body, "Moved to") || !strings.Contains(body, "Ticket (Adult)") || len(h.moves) != 1 {
		t.Fatalf("%d %s", st, body)
	}
	if got := h.moves[0]; len(got) != 7 || !same(got[0], 7) || !same(got[1], 5) || !same(got[2], 6) || !same(got[3], 24) {
		t.Errorf("move args %v", got)
	}
}

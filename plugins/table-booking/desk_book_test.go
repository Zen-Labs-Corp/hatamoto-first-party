package main

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const (
	deskBookPattern = "/admin/desk/bookings"
	seatedPattern   = "/admin/bookings/{id}/seated"
	leftPattern     = "/admin/bookings/{id}/left"
	notePattern     = "/admin/bookings/{id}/note"
)

const deskPhoneBody = `{"kind":"phone","date":"2027-01-15","time":"19:00","service_id":1,"party":2,"name":"Ana Ruiz"}`

// deskBookHost is a hold host that also answers deskConfirmSQL.
func deskBookHost(t *testing.T, doc string) *fakeHost {
	h := deskHost(t, doc)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "WITH h AS (SELECT id FROM tb_holds WHERE id = (SELECT hold_id") {
			status := "confirmed"
			if c.args[11] == "walk_in" {
				status = "seated"
			}
			return `{"outcome":"confirmed","ref":"TB-1001","status":"` + status + `"}`, nil
		}
		return inner(c)
	}
	return h
}

func deskConfirmCall(t *testing.T, h *fakeHost) call {
	t.Helper()
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH h AS (SELECT id FROM tb_holds WHERE id = (SELECT hold_id") {
			return c
		}
	}
	t.Fatal("no desk confirm statement ran")
	return call{}
}

func TestDeskBookRefusesBadBodies(t *testing.T) {
	h := deskBookHost(t, holdDoc)
	for name, body := range map[string]string{
		"no kind":        `{"date":"2027-01-15","time":"19:00","service_id":1,"party":2,"name":"Ana"}`,
		"unknown kind":   `{"kind":"online","date":"2027-01-15","time":"19:00","service_id":1,"party":2,"name":"Ana"}`,
		"party zero":     `{"kind":"phone","date":"2027-01-15","time":"19:00","service_id":1,"party":0,"name":"Ana"}`,
		"party 100":      `{"kind":"phone","date":"2027-01-15","time":"19:00","service_id":1,"party":100,"name":"Ana"}`,
		"bad date":       `{"kind":"phone","date":"2027-02-30","time":"19:00","service_id":1,"party":2,"name":"Ana"}`,
		"bad time":       `{"kind":"phone","date":"2027-01-15","time":"7pm","service_id":1,"party":2,"name":"Ana"}`,
		"no service":     `{"kind":"phone","date":"2027-01-15","time":"19:00","party":2,"name":"Ana"}`,
		"phone no name":  `{"kind":"phone","date":"2027-01-15","time":"19:00","service_id":1,"party":2}`,
		"bad email":      `{"kind":"phone","date":"2027-01-15","time":"19:00","service_id":1,"party":2,"name":"Ana","email":"ana"}`,
		"bad phone":      `{"kind":"phone","date":"2027-01-15","time":"19:00","service_id":1,"party":2,"name":"Ana","phone":"call me"}`,
		"bad occasion":   `{"kind":"phone","date":"2027-01-15","time":"19:00","service_id":1,"party":2,"name":"Ana","occasion":"party"}`,
		"long staff":     `{"kind":"phone","date":"2027-01-15","time":"19:00","service_id":1,"party":2,"name":"Ana","staff_note":"` + strings.Repeat("x", 301) + `"}`,
		"bad table":      `{"kind":"phone","date":"2027-01-15","time":"19:00","service_id":1,"party":2,"name":"Ana","tables":[0]}`,
		"walk-in future": `{"kind":"walk_in","date":"2027-01-15","service_id":1,"party":2}`,
		"unknown key":    `{"kind":"phone","date":"2027-01-15","time":"19:00","service_id":1,"party":2,"name":"Ana","gift_code":"x"}`,
		"not json":       `kind=phone`,
	} {
		if code, _ := adminPost(t, deskBookPattern, nil, asEditor, body); code != http.StatusBadRequest {
			t.Errorf("%s got %d", name, code)
		}
	}
	if n := len(holdCalls(h)) + callsWith(h, "WITH h AS (SELECT id FROM tb_holds WHERE id"); n != 0 {
		t.Errorf("%d hold or confirm statements for refused bodies", n)
	}
	if code, _ := adminPost(t, deskBookPattern, nil, &sdk.HTTPUser{ID: "u", Role: "viewer"}, deskPhoneBody); code != http.StatusForbidden {
		t.Errorf("viewer got %d", code)
	}
}

func TestDeskBookHeldAreaIs409(t *testing.T) {
	doc := strings.Replace(holdDoc, `"self":null}`, `"self":null,"held":{"all":false,"tables":[11],"services":[]}}`, 1)
	h := deskBookHost(t, doc)
	code, body := adminPost(t, deskBookPattern, nil, asEditor,
		`{"kind":"phone","date":"2027-01-15","time":"19:00","service_id":1,"party":2,"name":"Ana","tables":[11]}`)
	if code != http.StatusConflict || body["error"] != "area_held" {
		t.Errorf("got %d %v", code, body)
	}
	if len(holdCalls(h)) != 0 {
		t.Error("a hold ran for a held area")
	}
	// No free table: unavailable, not area_held.
	if code, body := adminPost(t, deskBookPattern, nil, asEditor,
		`{"kind":"phone","date":"2027-01-15","time":"19:00","service_id":1,"party":2,"name":"Ana","tables":[99]}`); code != http.StatusConflict || body["error"] != "unavailable" {
		t.Errorf("unknown table got %d %v", code, body)
	}
}

func TestDeskBookWalkInDefaults(t *testing.T) {
	h := deskBookHost(t, holdDoc)
	setNow(t, time.Date(2027, 1, 10, 19, 20, 0, 0, time.UTC))
	code, body := adminPost(t, deskBookPattern, nil, asEditor, `{"kind":"walk_in","service_id":1,"party":2}`)
	if code != http.StatusOK || body["status"] != "seated" || body["ref"] != "TB-1001" {
		t.Fatalf("got %d %v", code, body)
	}
	a := deskConfirmCall(t, h).args
	if a[1] != "Walk-in" || a[2] != "" || a[11] != "walk_in" || a[12] != nil {
		t.Errorf("confirm args = %#v", a)
	}
	if h := holdCalls(h)[0].args; h[4] != "2027-01-10T19:15:00Z" {
		t.Errorf("walk-in starts %v, want the current 15 minute cell", h[4])
	}
	if h.mailTries != 0 {
		t.Error("a walk-in sent mail")
	}
}

func TestDeskBookPhoneWithAndWithoutEmail(t *testing.T) {
	h := deskBookHost(t, holdDoc)
	if code, body := adminPost(t, deskBookPattern, nil, asOwner, deskPhoneBody); code != http.StatusOK || body["status"] != "confirmed" {
		t.Fatalf("got %d %v", code, body)
	}
	a := deskConfirmCall(t, h).args
	if a[1] != "Ana Ruiz" || a[2] != "" || a[4] != false || a[11] != "phone" {
		t.Errorf("phone entry without an email: %#v", a)
	}
	h = deskBookHost(t, holdDoc)
	code, body := adminPost(t, deskBookPattern, nil, asEditor,
		`{"kind":"phone","date":"2027-01-15","time":"19:00","service_id":1,"party":2,"name":"Ana","email":" Ana@Example.COM ","news":true,"notes":"no nuts","staff_note":"window","occasion":"birthday"}`)
	if code != http.StatusOK || body["note_kept"] != true {
		t.Fatalf("got %d %v", code, body)
	}
	a = deskConfirmCall(t, h).args
	if a[2] != "ana@example.com" || a[4] != true || a[5] != deskConsentText || a[6] != "birthday" || a[7] == nil || a[12] != "window" {
		t.Errorf("confirm args = %#v", a)
	}
	// News needs an email.
	h = deskBookHost(t, holdDoc)
	adminPost(t, deskBookPattern, nil, asEditor, `{"kind":"phone","date":"2027-01-15","time":"19:00","service_id":1,"party":2,"name":"Ana","news":true}`)
	if a := deskConfirmCall(t, h).args; a[4] != false {
		t.Errorf("news without an email = %v", a[4])
	}
}

func TestDeskBookLostRaceIs409(t *testing.T) {
	h := deskBookHost(t, holdDoc)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "WITH h AS (SELECT id FROM tb_holds WHERE id = (SELECT hold_id") {
			return `{"outcome":"none"}`, nil
		}
		return inner(c)
	}
	if code, body := adminPost(t, deskBookPattern, nil, asEditor, deskPhoneBody); code != http.StatusConflict || body["error"] != "unavailable" {
		t.Errorf("got %d %v", code, body)
	}
}

func TestDeskSQLShape(t *testing.T) {
	for _, q := range []string{deskConfirmSQL, markSeatedSQL, markLeftSQL, noteBookingSQL} {
		assertGuardWords(t, q)
	}
	if strings.Contains(deskConfirmSQL, "'owner'") || strings.Contains(deskConfirmSQL, "gift") {
		t.Error("the desk confirm queues owner mail or touches gift cards")
	}
}

func moveHost(t *testing.T, reply string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return reply, nil }
	return h
}

func TestDeskStatusMoves(t *testing.T) {
	for _, pattern := range []string{seatedPattern, leftPattern} {
		moveHost(t, `{"found":false,"moved":0,"was":false}`)
		if code, _ := adminPost(t, pattern, bookingOne, asEditor, `{}`); code != http.StatusNotFound {
			t.Errorf("%s unknown id got %d", pattern, code)
		}
		moveHost(t, `{"found":true,"moved":0,"was":false}`)
		if code, body := adminPost(t, pattern, bookingOne, asEditor, ``); code != http.StatusConflict || body["error"] != feeNotAllowed {
			t.Errorf("%s wrong state got %d %v", pattern, code, body)
		}
		moveHost(t, `{"found":true,"moved":1,"was":false}`)
		if code, body := adminPost(t, pattern, bookingOne, asEditor, `{}`); code != http.StatusOK || body["moved"] != true {
			t.Errorf("%s move got %d %v", pattern, code, body)
		}
		moveHost(t, `{"found":true,"moved":0,"was":true}`)
		if code, body := adminPost(t, pattern, bookingOne, asOwner, `{}`); code != http.StatusOK || body["moved"] != false {
			t.Errorf("%s repeat got %d %v", pattern, code, body)
		}
		h := moveHost(t, `{"found":true,"moved":1,"was":false}`)
		if code, _ := adminPost(t, pattern, bookingOne, &sdk.HTTPUser{ID: "u", Role: "viewer"}, `{}`); code != http.StatusForbidden || len(h.calls) != 0 {
			t.Errorf("%s viewer got %d with %d calls", pattern, code, len(h.calls))
		}
		if code, _ := adminPost(t, pattern, map[string]string{"id": "0"}, asEditor, `{}`); code != http.StatusNotFound {
			t.Errorf("%s bad id got %d", pattern, code)
		}
		if code, _ := adminPost(t, pattern, bookingOne, asEditor, `{"status":"x"}`); code != http.StatusBadRequest {
			t.Errorf("%s body field got %d", pattern, code)
		}
	}
}

func TestDeskNoteRoute(t *testing.T) {
	h := moveHost(t, `{"found":true,"moved":1}`)
	if code, _ := adminPost(t, notePattern, bookingOne, asEditor, `{}`); code != http.StatusBadRequest {
		t.Errorf("empty body got %d", code)
	}
	if code, _ := adminPost(t, notePattern, bookingOne, asEditor, `{"staff_note":"`+strings.Repeat("x", 301)+`"}`); code != http.StatusBadRequest {
		t.Errorf("long staff note got %d", code)
	}
	if code, _ := adminPost(t, notePattern, bookingOne, asEditor, `{"notes":"line\nbreak"}`); code != http.StatusBadRequest {
		t.Errorf("control character got %d", code)
	}
	if code, body := adminPost(t, notePattern, bookingOne, asEditor, `{"staff_note":" by the window ","notes":"no nuts"}`); code != http.StatusOK || body["ok"] != true {
		t.Fatalf("got %d %v", code, body)
	}
	c := h.calls[len(h.calls)-1]
	if c.args[1] != true || c.args[2] != "by the window" || c.args[3] != true || c.args[4] == nil || c.args[4] == "no nuts" {
		t.Errorf("args = %#v", c.args)
	}
	if len(h.seals) != 1 || h.seals[0].Context != "diet:7" {
		t.Errorf("seals = %+v", h.seals)
	}
	// Clearing the dietary note sends null, not a seal.
	h = moveHost(t, `{"found":true,"moved":1}`)
	adminPost(t, notePattern, bookingOne, asEditor, `{"notes":""}`)
	if c := h.calls[len(h.calls)-1]; c.args[1] != false || c.args[3] != true || c.args[4] != nil || len(h.seals) != 0 {
		t.Errorf("clear args = %#v seals %d", c.args, len(h.seals))
	}
	moveHost(t, `{"found":true,"moved":0}`)
	if code, _ := adminPost(t, notePattern, bookingOne, asEditor, `{"staff_note":"x"}`); code != http.StatusConflict {
		t.Errorf("cancelled booking got %d", code)
	}
	moveHost(t, `{"found":false,"moved":0}`)
	if code, _ := adminPost(t, notePattern, bookingOne, asEditor, `{"staff_note":"x"}`); code != http.StatusNotFound {
		t.Errorf("unknown booking got %d", code)
	}
	h = moveHost(t, `{"found":true,"moved":1}`)
	h.sealOff = true
	if code, _ := adminPost(t, notePattern, bookingOne, asEditor, `{"notes":"no nuts"}`); code != http.StatusServiceUnavailable {
		t.Errorf("unsealable note got %d", code)
	}
}

// deskDayVenue seeds a service that runs all day, so that "now" is a seating,
// and two tables of two to four seats.
func deskDayVenue(t *testing.T, e *pgEnvT) {
	t.Helper()
	seedVenue(t, e, 2)
	seed(t, e, `UPDATE tb_services SET first_seating = '00:00', last_seating = '23:45'`)
}

func deskCell(t *testing.T, e *pgEnvT, sql string, args ...any) int64 {
	t.Helper()
	return count(t, e, sql, args...)
}

// TestDeskFlowPG runs the desk against a real database: a walk-in is seated
// and takes its table, a phone booking confirms with its mail, leaving frees
// the later cells and the counters, and no_show can be undone only while no
// fee row exists.
func TestDeskFlowPG(t *testing.T) {
	e := openPG(t)
	deskDayVenue(t, e)
	e.settings = `{"timezone":"UTC"}`
	// Walk-in for two at the current cell.
	code, body := adminPost(t, deskBookPattern, nil, asEditor, `{"kind":"walk_in","service_id":1,"party":2,"notes":"no nuts"}`)
	if code != http.StatusOK || body["status"] != "seated" {
		t.Fatalf("walk-in got %d %v", code, body)
	}
	id := int64(body["id"].(float64))
	if n := deskCell(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'seated' AND source = 'walk_in' AND name = 'Walk-in' AND guest_id IS NULL
		AND seated_at IS NOT NULL AND email IS NULL AND diet_sealed IS NOT NULL`, id); n != 1 {
		t.Fatalf("walk-in row wrong (%d)", n)
	}
	if n := deskCell(t, e, `SELECT count(*) FROM tb_mail_queue`); n != 0 {
		t.Errorf("walk-in queued %d mails", n)
	}
	cellsBefore := deskCell(t, e, `SELECT cardinality(slots) FROM tb_bookings WHERE id = $1`, id)
	if n := deskCell(t, e, `SELECT count(*) FROM tb_table_claims WHERE booking_id = $1`, id); n != cellsBefore {
		t.Fatalf("%d claims for %d cells", n, cellsBefore)
	}
	// Phone booking for the other table with an email: a guest and one mail.
	day := time.Now().UTC().Add(3 * time.Hour)
	if day.Day() != time.Now().UTC().Day() {
		t.Skip("too close to midnight for a phone booking later today")
	}
	hhmm := day.Truncate(15 * time.Minute).Format("15:04")
	code, body = adminPost(t, deskBookPattern, nil, asEditor,
		`{"kind":"phone","date":"`+day.Format("2006-01-02")+`","time":"`+hhmm+`","service_id":1,"party":3,"name":"Ana Ruiz","email":"Ana@Example.com","news":true}`)
	if code != http.StatusOK || body["status"] != "confirmed" {
		t.Fatalf("phone got %d %v", code, body)
	}
	if n := deskCell(t, e, `SELECT count(*) FROM tb_guests WHERE email = 'ana@example.com' AND news_opt_in AND news_consent_text = $1`, deskConsentText); n != 1 {
		t.Error("no guest with the desk consent")
	}
	if n := deskCell(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'confirm'`); n != 1 {
		t.Errorf("%d confirm mails", n)
	}
	if n := deskCell(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'owner'`); n != 0 {
		t.Errorf("%d owner mails", n)
	}
	// The same table set cannot be entered twice for the walk-in's cell.
	if code, body = adminPost(t, deskBookPattern, nil, asEditor, `{"kind":"walk_in","service_id":1,"party":2}`); code != http.StatusOK {
		t.Fatalf("second walk-in got %d %v", code, body)
	}
	if code, body = adminPost(t, deskBookPattern, nil, asEditor, `{"kind":"walk_in","service_id":1,"party":2}`); code != http.StatusConflict || body["error"] != "unavailable" {
		t.Errorf("third walk-in with no table got %d %v", code, body)
	}
	// Left: the later cells and covers come back, the first stays.
	coversBefore := deskCell(t, e, `SELECT coalesce(sum(covers), 0) FROM tb_slot_counts`)
	if code, body = adminPost(t, leftPattern, map[string]string{"id": strconv.FormatInt(id, 10)}, asEditor, `{}`); code != http.StatusOK || body["moved"] != true {
		t.Fatalf("left got %d %v", code, body)
	}
	if n := deskCell(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'left' AND left_at IS NOT NULL AND cardinality(slots) BETWEEN 1 AND $2
		AND claims_expected = claims_taken AND counts_expected = counts_taken AND claims_expected = cardinality(table_ids) * cardinality(slots)`, id, cellsBefore-1); n != 1 {
		t.Fatal("left booking not shrunk in step")
	}
	left := deskCell(t, e, `SELECT cardinality(slots) FROM tb_bookings WHERE id = $1`, id)
	if n := deskCell(t, e, `SELECT count(*) FROM tb_table_claims WHERE booking_id = $1`, id); n != left {
		t.Errorf("%d claims for %d kept cells", n, left)
	}
	if now := deskCell(t, e, `SELECT coalesce(sum(covers), 0) FROM tb_slot_counts`); now != coversBefore-2*(cellsBefore-left) {
		t.Errorf("covers %d -> %d after freeing %d cells of 2", coversBefore, now, cellsBefore-left)
	}
	if code, body = adminPost(t, leftPattern, map[string]string{"id": strconv.FormatInt(id, 10)}, asEditor, `{}`); code != http.StatusOK || body["moved"] != false {
		t.Errorf("repeat left got %d %v", code, body)
	}
	if code, _ = adminPost(t, seatedPattern, map[string]string{"id": strconv.FormatInt(id, 10)}, asEditor, `{}`); code != http.StatusConflict {
		t.Errorf("seating a left booking got %d", code)
	}
	// The first cell stays claimed; from the next quarter hour the table is free.
	if code, body = adminPost(t, deskBookPattern, nil, asEditor, `{"kind":"walk_in","service_id":1,"party":2}`); code != http.StatusConflict {
		t.Errorf("walk-in in the cell the party sat down got %d %v", code, body)
	}
	next := time.Now().UTC().Truncate(15 * time.Minute).Add(15 * time.Minute).Format("15:04")
	if code, body = adminPost(t, deskBookPattern, nil, asEditor, `{"kind":"walk_in","service_id":1,"party":2,"time":"`+next+`"}`); code != http.StatusOK {
		t.Errorf("walk-in on the freed table got %d %v", code, body)
	}
}

// TestDeskSeatedMovesPG: confirmed -> seated inside the window only; a
// no_show comes back to seated until a fee row exists.
func TestDeskSeatedMovesPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, seedBookingSQL)
	idArgs := map[string]string{"id": "1"}
	seed(t, e, `UPDATE tb_bookings SET id = 1, starts_at = now() + interval '3 hours', ends_at = now() + interval '5 hours'`)
	if code, _ := adminPost(t, seatedPattern, idArgs, asEditor, `{}`); code != http.StatusConflict {
		t.Errorf("seating 3 hours early got %d", code)
	}
	seed(t, e, `UPDATE tb_bookings SET starts_at = now() + interval '1 hour', ends_at = now() + interval '3 hours'`)
	if code, body := adminPost(t, seatedPattern, idArgs, asEditor, `{}`); code != http.StatusOK || body["moved"] != true {
		t.Errorf("seating inside the window got %d %v", code, body)
	}
	if code, body := adminPost(t, seatedPattern, idArgs, asEditor, `{}`); code != http.StatusOK || body["moved"] != false {
		t.Errorf("repeat got %d %v", code, body)
	}
	seed(t, e, `UPDATE tb_bookings SET status = 'no_show'`)
	if code, _ := adminPost(t, seatedPattern, idArgs, asEditor, `{}`); code != http.StatusOK {
		t.Errorf("late arrival got %d", code)
	}
	seed(t, e, `UPDATE tb_bookings SET status = 'no_show'`)
	seed(t, e, `INSERT INTO tb_payments (booking_id, kind, currency, status) VALUES (1, 'fee', 'EUR', 'pending')`)
	if code, _ := adminPost(t, seatedPattern, idArgs, asEditor, `{}`); code != http.StatusConflict {
		t.Errorf("seating a no-show with a fee row got %d", code)
	}
	seed(t, e, `UPDATE tb_payments SET status = 'failed'`)
	if code, _ := adminPost(t, seatedPattern, idArgs, asEditor, `{}`); code != http.StatusOK {
		t.Errorf("seating after a failed fee row got %d", code)
	}
}

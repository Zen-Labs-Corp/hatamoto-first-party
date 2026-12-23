package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/service-booking/slots"
)

func mustDay(t *testing.T, d string) time.Time {
	t.Helper()
	day, err := time.Parse(dateLayout, d)
	if err != nil {
		t.Fatal(err)
	}
	return day
}

// firstSlotAt is the slot the engine offers for start (any person it lists first).
func firstSlotAt(t *testing.T, a availability, set settings, start string) slots.Slot {
	t.Helper()
	at, _ := time.Parse(time.RFC3339, start)
	got := slots.At(a.input(set, 1, modeInPerson), at)
	if len(got) == 0 {
		t.Fatalf("no slot at %s", start)
	}
	return got[0]
}

// bookOnline books a visit through the public flow and returns the booking
// token and id.
func bookOnline(t *testing.T, e *pgEnvT, services []string, staff, start, email string, extra url.Values) (string, int64) {
	t.Helper()
	hold := postHold(t, holdForm(services, staff, "2027-01-15", start, raceFormToken(t)))
	if hold.Path != pathDetails {
		t.Fatalf("hold = %s", hold)
	}
	v := url.Values{"email": {email}}
	for k, vs := range extra {
		v[k] = vs
	}
	done := postDetails(t, detailsForm(hold.Query().Get("t"), v))
	if done.Path != pathConfirmed {
		t.Fatalf("details = %s", done)
	}
	secret, ok := verifyToken(mustKey(t), kindBooking, done.Query().Get("t"))
	if !ok {
		t.Fatal("bad booking token")
	}
	return done.Query().Get("t"), count(t, e, `SELECT id FROM sbk_bookings WHERE secret = $1`, secret)
}

func postManage(t *testing.T, route string, v url.Values) *url.URL {
	t.Helper()
	res, err := serve(formPost(route, route, v))
	if err != nil || res.Status != http.StatusSeeOther {
		t.Fatalf("%s: %d %q %v", route, res.Status, res.Body, err)
	}
	u, err := url.Parse(res.Headers["Location"])
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func moveForm(tok, start string) url.Values {
	return url.Values{"t": {tok}, "start": {start}, "date": {strings.SplitN(start, "T", 2)[0]}}
}

// at pins the clock for the rest of the test.
func at(t *testing.T, when string) {
	t.Helper()
	orig := now
	tm, err := time.Parse(time.RFC3339, when)
	if err != nil {
		t.Fatal(err)
	}
	now = func() time.Time { return tm }
	t.Cleanup(func() { now = orig })
}

func manageSalon(t *testing.T) *pgEnvT {
	e := holdSalon(t)
	e.settings = `{"contact_email":"` + ownerMail + `"}`
	return e
}

func TestPGMove(t *testing.T) {
	e := manageSalon(t)
	tok, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	seed(t, e, `UPDATE sbk_bookings SET reminder_queued_at = now() WHERE id = $1`, id)
	var before struct{ Ref, Secret string }
	_ = dbJSON(`SELECT jsonb_build_object('ref', ref, 'secret', secret) FROM sbk_bookings WHERE id = $1`, &before, id)

	// 15 minutes later overlaps the old time: the cell count stays, none is orphaned.
	u := postManage(t, routeMove, moveForm(tok, "2027-01-15T10:15:00Z"))
	if u.Path != pathManage || u.Query().Get("step") != stepMoved || u.Query().Get("t") != tok {
		t.Fatalf("move = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1`, id); n != 24 {
		t.Errorf("%d cells after the move, want 24", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1 AND cell_start < '2027-01-15T10:15:00Z'`, id); n != 0 {
		t.Errorf("%d cells before the new start", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells`); n != 24 {
		t.Errorf("%d cells in all, want 24", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'confirmed' AND moves = 1 AND ref = $2 AND secret = $3
      AND starts_at = '2027-01-15T10:15:00Z' AND ends_at = '2027-01-15T11:15:00Z' AND staff_id = 1 AND reminder_queued_at IS NULL
      AND cells_wanted = 24 AND cells_taken = 24`, id, before.Ref, before.Secret); n != 1 {
		t.Error("the booking row is not as expected after the move")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_booking_items WHERE booking_id = $1 AND starts_at = '2027-01-15T10:15:00Z' AND ends_at = '2027-01-15T11:15:00Z' AND resource_id = 1`, id); n != 1 {
		t.Error("the item was not re-timed")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE (kind = 'changed' AND ref = $1 AND to_email = 'ana@example.test')
      OR (kind = 'owner_notice' AND ref = $2 AND to_email = $3)`, itoa(id)+":1", itoa(id)+":moved:1", ownerMail); n != 2 {
		t.Errorf("%d move mails, want the changed mail and the owner notice", n)
	}
	// The same post again is a no-op: no second move, no second mail.
	if u := postManage(t, routeMove, moveForm(tok, "2027-01-15T10:15:00Z")); u.Query().Get("step") != stepMoved {
		t.Errorf("repeat = %s", u)
	}
	if n := count(t, e, `SELECT moves FROM sbk_bookings WHERE id = $1`, id); n != 1 {
		t.Errorf("moves = %d after a repeat", n)
	}

	// A move to another day frees the old time for anyone.
	if u := postManage(t, routeMove, moveForm(tok, "2027-01-16T09:00:00Z")); u.Query().Get("step") != stepMoved {
		t.Fatalf("day move = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1 AND cell_start >= '2027-01-16T09:00:00Z' AND cell_start < '2027-01-16T10:00:00Z' AND owner_kind = 'staff'`, id); n != 12 {
		t.Errorf("%d person cells on the new day", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells`); n != 24 {
		t.Errorf("%d cells in all after the day move, want 24", n)
	}
	if h := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", holdSlot, raceFormToken(t))); h.Path != pathDetails {
		t.Errorf("the old time is not free: %s", h)
	}
	if n := count(t, e, `SELECT moves FROM sbk_bookings WHERE id = $1`, id); n != 2 {
		t.Errorf("moves = %d, want 2", n)
	}
}

func TestPGMoveToTakenTime(t *testing.T) {
	e := manageSalon(t)
	tok, id := bookOnline(t, e, []string{"colour"}, "1", holdSlot, "ana@example.test", nil)
	bookOnline(t, e, []string{"colour"}, "1", "2027-01-15T14:00:00Z", "bo@example.test", nil)
	cells := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1`, id)

	// Taken on the page's own check: the old time stays.
	if u := postManage(t, routeMove, moveForm(tok, "2027-01-15T14:30:00Z")); u.Query().Get("step") != stepTaken || u.Query().Get("date") != "2027-01-15" {
		t.Errorf("move onto a booked time = %s", u)
	}
	for _, bad := range []string{"nonsense", "2027-01-15T10:07:00Z", "2027-01-15T03:00:00Z", "2026-01-15T10:00:00Z"} {
		if u := postManage(t, routeMove, moveForm(tok, bad)); u.Query().Get("step") != stepTaken {
			t.Errorf("start %q = %s", bad, u)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND moves = 0 AND starts_at = $2`, id, holdSlot); n != 1 {
		t.Error("the booking changed")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1`, id); n != cells {
		t.Errorf("cells = %d, want %d", n, cells)
	}

	// A race the page check cannot see: the statement itself refuses and the
	// old cells stay.
	set := defaultSettings()
	a, err := readAvailability([]string{"colour"}, 1, mustDay(t, "2027-01-16"), mustDay(t, "2027-01-18"), id)
	if err != nil {
		t.Fatal(err)
	}
	slot := firstSlotAt(t, a, set, "2027-01-16T10:00:00Z")
	seed(t, e, `INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, block_id) VALUES ('staff', 1, '2027-01-16T10:30:00Z', 99)`)
	if moved, err := moveBooking(id, slot, 0, "", nil); moved || !isLostRace(err) {
		t.Errorf("move onto a cell taken meanwhile = %v, %v", moved, err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1 AND cell_start >= '2027-01-15T10:00:00Z' AND cell_start < '2027-01-15T11:45:00Z'`, id); n != cells {
		t.Errorf("the old cells changed: %d, want %d", n, cells)
	}
	// A booking that moved since it was read is left alone.
	slot = firstSlotAt(t, a, set, "2027-01-16T12:00:00Z")
	if moved, err := moveBooking(id, slot, 5, "", nil); moved || err != nil {
		t.Errorf("stale move = %v, %v", moved, err)
	}
}

func TestPGMoveInsideWindowAndCancelPolicy(t *testing.T) {
	e := manageSalon(t)
	tok, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	at(t, "2027-01-14T12:00:00Z") // 22 hours before the visit: inside the 48 hour window

	if u := postManage(t, routeMove, moveForm(tok, "2027-01-15T14:00:00Z")); u.Query().Get("step") != stepCall {
		t.Errorf("move in the window = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND moves = 0 AND starts_at = $2`, id, holdSlot); n != 1 {
		t.Error("a move in the window changed the booking")
	}
	page := renderPath(t, pathManage, map[string]string{"t": tok})
	if page.Content["move_href"] != nil || page.Content["free_until"] != nil ||
		page.Content["window_note"] != "It's less than 48 hours to go, so our cancellation policy applies." {
		t.Errorf("default view in the window: %s", contentJSON(page))
	}
	cancel := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepCancel})
	if cancel.Content["cancel_label"] != "Cancel anyway" || cancel.Content["policy"] == nil || cancel.Content["move_href"] != nil {
		t.Errorf("cancel view in the window: %s", contentJSON(cancel))
	}
	// Moving is also refused when someone asks for the move view by hand.
	if mv := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepMove}); mv.Content["move"] != nil {
		t.Errorf("move view in the window: %s", contentJSON(mv))
	}
	// A cancel is always allowed.
	if u := postManage(t, routeCancel, url.Values{"t": {tok}}); u.Query().Get("step") != stepCancelled {
		t.Errorf("cancel in the window = %s", u)
	}
}

func TestPGCancel(t *testing.T) {
	e := manageSalon(t)
	tok, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	other, otherID := bookOnline(t, e, []string{"cut"}, "2", "2027-01-15T14:00:00Z", "bo@example.test", nil)
	otherCells := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1`, otherID)

	if u := postManage(t, routeCancel, url.Values{"t": {tok}}); u.Path != pathManage || u.Query().Get("step") != stepCancelled {
		t.Fatalf("cancel = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'cancelled' AND cancelled_at IS NOT NULL`, id); n != 1 {
		t.Error("the booking is not cancelled")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1`, id); n != 0 {
		t.Errorf("%d cells left", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1`, otherID); n != otherCells {
		t.Errorf("another booking's cells changed: %d, want %d", n, otherCells)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'confirmed'`, otherID); n != 1 {
		t.Error("another booking changed")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE (kind = 'cancelled' AND ref = $1 AND to_email = 'ana@example.test')
      OR (kind = 'owner_notice' AND ref = $2 AND to_email = $3)`, itoa(id), itoa(id)+":cancelled", ownerMail); n != 2 {
		t.Errorf("%d cancel mails", n)
	}
	// The time is free again.
	if h := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", holdSlot, raceFormToken(t))); h.Path != pathDetails {
		t.Errorf("hold on the freed time = %s", h)
	}
	// A repeat is the same answer and writes nothing.
	if u := postManage(t, routeCancel, url.Values{"t": {tok}}); u.Query().Get("step") != stepCancelled {
		t.Errorf("repeat cancel = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE (kind = 'cancelled' AND ref = $1) OR ref = $1 || ':cancelled'`, itoa(id)); n != 2 {
		t.Errorf("%d mails after a repeat cancel", n)
	}
	// A cancelled booking cannot move; the page says so.
	if u := postManage(t, routeMove, moveForm(tok, "2027-01-16T09:00:00Z")); u.Query().Get("step") != stepGone {
		t.Errorf("move after cancel = %s", u)
	}
	page := renderPath(t, pathManage, map[string]string{"t": tok})
	if page.Content["cancelled"] != true || page.Content["message"] != "Your booking is cancelled." || page.Content["move_href"] != nil {
		t.Errorf("cancelled page: %s", contentJSON(page))
	}
	_ = other
}

func TestPGCancelCascadesToTest(t *testing.T) {
	e := prereqSalon(t)
	e.settings = `{"contact_email":"` + ownerMail + `"}`
	tok, id := bookOnline(t, e, []string{"colour"}, "1", holdSlot, "ana@example.test", url.Values{"test_start": {"2027-01-12T09:00:00Z"}})
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE parent_booking_id = $1 AND status = 'confirmed'`, id); n != 1 {
		t.Fatal("no test visit booked")
	}
	if u := postManage(t, routeCancel, url.Values{"t": {tok}}); u.Query().Get("step") != stepCancelled {
		t.Fatalf("cancel = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE status = 'cancelled'`); n != 2 {
		t.Errorf("%d cancelled bookings, want the treatment and its test", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells`); n != 0 {
		t.Errorf("%d cells left", n)
	}
	// One mail for the client, not one per booking.
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'cancelled'`); n != 1 {
		t.Errorf("%d cancelled mails, want 1", n)
	}
}

func TestPGMoveRespectsTheTestVisit(t *testing.T) {
	e := prereqSalon(t)
	tok, id := bookOnline(t, e, []string{"colour"}, "1", holdSlot, "ana@example.test", url.Values{"test_start": {"2027-01-12T09:00:00Z"}})
	// The test ends 09:30 on the 12th; 48 hours later is 09:30 on the 14th.
	if u := postManage(t, routeMove, moveForm(tok, "2027-01-14T09:00:00Z")); u.Query().Get("step") != stepTest {
		t.Errorf("a move too close to the test = %s", u)
	}
	if u := postManage(t, routeMove, moveForm(tok, "2027-01-14T10:00:00Z")); u.Query().Get("step") != stepMoved {
		t.Errorf("a move with enough lead = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE parent_booking_id = $1 AND starts_at = '2027-01-12T09:00:00Z'`, id); n != 1 {
		t.Error("the test visit moved")
	}
	// The move page offers no time before the floor.
	view := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepMove, "date": "2027-01-14"})
	for _, m := range view.Content["times"].([]map[string]any) {
		if m["value"].(string) < "2027-01-14T09:30:00Z" {
			t.Errorf("time %v is offered before the lead ends", m["value"])
		}
	}
}

func TestPGManageTokens(t *testing.T) {
	e := manageSalon(t)
	tok, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	key := mustKey(t)
	secret, _ := verifyToken(key, kindBooking, tok)
	for name, bad := range map[string]string{
		"tampered": tamper(tok), "empty": "", "junk": "nonsense",
		"hold kind": signCode(key, kindHold, secret), "ics kind": signCode(key, kindICS, secret),
	} {
		for _, route := range []string{routeMove, routeCancel} {
			if u := postManage(t, route, moveForm(bad, "2027-01-16T09:00:00Z")); u.Path != pathManage || u.Query().Get("step") != "" {
				t.Errorf("%s on %s = %s", name, route, u)
			}
		}
		nb := renderPath(t, pathManage, map[string]string{"t": bad})
		want := "Booking not found"
		if bad == "" {
			want = "Use the link in your email"
		}
		if nb.Type != "sbk_notice" || nb.Content["title"] != want || strings.Contains(contentJSON(nb), "Cut") {
			t.Errorf("%s: %s", name, contentJSON(nb))
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'confirmed' AND moves = 0`, id); n != 1 {
		t.Error("a bad token changed the booking")
	}
	// A held booking is not manageable.
	held := heldBooking(t, e, []string{"cut"}, "2", "2027-01-15T14:00:00Z", 1)
	var hs struct{ S string }
	_ = dbJSON(`SELECT jsonb_build_object('s', secret) FROM sbk_bookings WHERE id = $1`, &hs, held)
	if nb := renderPath(t, pathManage, map[string]string{"t": signCode(key, kindBooking, hs.S)}); nb.Type != "sbk_notice" {
		t.Errorf("a held booking rendered %s", nb.Type)
	}
	// The request must come from the site.
	r := formPost(routeCancel, routeCancel, url.Values{"t": {tok}})
	r.Headers["origin"] = "https://elsewhere.example.test"
	if res, _ := serve(r); res.Status != http.StatusForbidden {
		t.Errorf("a foreign origin = %d", res.Status)
	}
}

func TestPGPageManage(t *testing.T) {
	e := manageSalon(t)
	e.settings = `{"timezone":"Europe/Berlin","contact_email":"` + ownerMail + `"}`
	tok, _ := bookOnline(t, e, []string{"colour", "cut"}, "1", holdSlot, "ana@example.test", nil)

	b := renderPath(t, pathManage, map[string]string{"t": tok})
	c := b.Content
	if b.Type != "sbk_manage" || c["heading"] != "My booking, Ana" || c["services"] != "Colour + Cut" || c["when"] != "Fri 15 Jan, 11:00" ||
		c["with"] != "Priya" || c["free_until"] != "Free until Wed 13 Jan, 11:00." || c["move_href"] != "/my-appointment?step=move&t="+url.QueryEscape(tok) ||
		c["cancel_href"] != "/my-appointment?step=cancel&t="+url.QueryEscape(tok) {
		t.Errorf("default view: %s", contentJSON(b))
	}
	if strings.Contains(contentJSON(b), "example.test") {
		t.Error("the page shows an email address")
	}
	html := renderFlow(t, "sbk_manage", c)
	for _, want := range []string{"My booking, Ana", "Free until Wed 13 Jan, 11:00.", "Move to another time", ">Cancel</a>"} {
		if !strings.Contains(html, want) {
			t.Errorf("default html lacks %q:\n%s", want, html)
		}
	}

	// The move view: the same person, the booking's own time is offered, and
	// the form posts to the move route.
	mv := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepMove, "date": "2027-01-15"})
	if mv.Content["move"] != true || mv.Content["action"] != "/p/service-booking/my-booking/move" || mv.Content["date"] != "2027-01-15" {
		t.Fatalf("move view: %s", contentJSON(mv))
	}
	var labels []string
	for _, m := range mv.Content["times"].([]map[string]any) {
		labels = append(labels, m["label"].(string))
	}
	if !strings.Contains(strings.Join(labels, " "), "11:00") {
		t.Errorf("the booking's own time is not offered: %v", labels)
	}
	html = renderFlow(t, "sbk_manage", mv.Content)
	for _, want := range []string{`<form method="post" action="/p/service-booking/my-booking/move">`, `<input type="radio" name="start" value="2027-01-15T10:00:00Z" required>`,
		`<input type="hidden" name="t" value="` + tok + `">`, `<button type="submit">Move</button>`, `aria-current="date"`} {
		if !strings.Contains(html, want) {
			t.Errorf("move html lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, "<script") {
		t.Error("script in the manage section")
	}

	// The cancel view outside the window: plain button, "Move instead".
	cv := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepCancel})
	html = renderFlow(t, "sbk_manage", cv.Content)
	for _, want := range []string{`<form method="post" action="/p/service-booking/my-booking/cancel">`, `<button type="submit">Cancel booking</button>`, "Move instead"} {
		if !strings.Contains(html, want) {
			t.Errorf("cancel html lacks %q:\n%s", want, html)
		}
	}
	// Messages: a failure is an alert.
	if m := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepTaken}); m.Content["failed"] != true || m.Content["move"] != true {
		t.Errorf("taken view: %s", contentJSON(m))
	}
	if m := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepMoved}); m.Content["failed"] != false || m.Content["message"] == nil {
		t.Errorf("moved view: %s", contentJSON(m))
	}
	// Without a token the page says where the link is.
	if n := renderPath(t, pathManage, nil); n.Content["title"] != "Use the link in your email" {
		t.Errorf("no token: %s", contentJSON(n))
	}
}

// TestPGNoCancelOrMoveOnceStarted: a visit whose start has passed is neither
// cancelled nor moved, by the statements and by the pages.
func TestPGNoCancelOrMoveOnceStarted(t *testing.T) {
	e := manageSalon(t)
	tok, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	a, err := readAvailability([]string{"cut"}, 1, mustDay(t, "2027-01-16"), mustDay(t, "2027-01-18"), id)
	if err != nil {
		t.Fatal(err)
	}
	slot := firstSlotAt(t, a, defaultSettings(), "2027-01-16T09:00:00Z")
	seed(t, e, `UPDATE sbk_bookings SET starts_at = now() - interval '1 hour', ends_at = now() - interval '30 minutes' WHERE id = $1`, id)

	if moved, err := moveBooking(id, slot, 0, "", nil); moved || err != nil {
		t.Errorf("move of a started visit = %v, %v", moved, err)
	}
	if ok, err := cancelBooking(id, ownerMail, false); ok || err != nil {
		t.Errorf("cancel of a started visit = %v, %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'confirmed' AND moves = 0 AND cancelled_at IS NULL`, id); n != 1 {
		t.Error("the started visit changed")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1`, id); n == 0 {
		t.Error("the cells of the started visit were freed")
	}

	// The routes and the page, with the clock after the visit of the booking.
	seed(t, e, `UPDATE sbk_bookings SET starts_at = $2, ends_at = $3 WHERE id = $1`, id, holdSlot, "2027-01-15T11:30:00Z")
	at(t, "2027-01-16T00:00:00Z")
	if u := postManage(t, routeCancel, url.Values{"t": {tok}}); u.Query().Get("step") != stepPast {
		t.Errorf("cancel route after the start = %s", u)
	}
	if u := postManage(t, routeMove, moveForm(tok, "2027-01-16T09:00:00Z")); u.Query().Get("step") != stepPast {
		t.Errorf("move route after the start = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'confirmed'`, id); n != 1 {
		t.Error("the route changed the started visit")
	}
	page := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepCancel})
	if page.Content["cancel_href"] != nil || page.Content["move_href"] != nil || page.Content["cancel"] != nil || page.Content["failed"] != true {
		t.Errorf("manage page after the start: %s", contentJSON(page))
	}
}

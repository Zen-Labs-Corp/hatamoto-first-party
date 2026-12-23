package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const markerService = "MRKSVC-7f3a"

// everyText is a mail as one string, to search it.
func everyText(m outMail) string { return m.Subject + "\n" + m.Text + "\n" + m.HTML }

// With discreet_messages on, no page, mail kind or calendar file names the
// service; each says "Appointment with" the person instead.
func TestPGDiscreetEverywhere(t *testing.T) {
	e, rec := mailSalon(t)
	e.settings = `{"contact_email":"` + ownerMail + `","timezone":"Europe/Paris","discreet_messages":true,"after_visit_email":true,"review_url":"https://reviews.example/kelford"}`
	seed(t, e, `UPDATE sbk_services SET name = $1`, markerService)
	const ana, bo = "ana@example.test", "bo@example.test"

	// Booking A: confirmed, moved, then cancelled.
	at(t, "2027-01-10T09:00:00Z")
	tokA, idA := bookOnline(t, e, []string{"cut"}, "1", holdSlot, ana, nil)
	mailCron(time.Minute)
	mailCron(time.Minute)
	if u := postManage(t, routeMove, moveForm(tokA, "2027-01-15T12:00:00Z")); u.Query().Get("step") != stepMoved {
		t.Fatalf("move = %s", u)
	}
	mailCron(time.Minute)
	mailCron(time.Minute)
	pages := map[string]string{}
	for _, path := range []string{pathConfirmed, pathManage} {
		pages[path] = contentJSON(renderPath(t, path, map[string]string{"t": tokA}))
	}
	key := mustKey(t)
	secret, _ := verifyToken(key, kindBooking, tokA)
	res, err := serve(icsReq(signCode(key, kindICS, secret)))
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("ics: %d %v", res.Status, err)
	}
	pages["ics"] = res.Body
	if u := postManage(t, routeCancel, url.Values{"t": {tokA}}); u.Query().Get("step") != stepCancelled {
		t.Fatalf("cancel = %s", u)
	}
	mailCron(time.Minute)
	mailCron(time.Minute)

	// Booking B: reminder, then the after-visit mail.
	bookOnline(t, e, []string{"cut"}, "1", "2027-01-15T14:00:00Z", bo, nil)
	mailCron(time.Minute)
	at(t, "2027-01-14T14:01:00Z")
	mailCron(time.Minute)
	mailCron(time.Minute)
	at(t, "2027-01-15T18:00:00Z")
	mailCron(time.Minute)
	mailCron(time.Minute)

	kinds := map[string]bool{}
	for _, m := range rec.all() {
		text := everyText(m)
		if strings.Contains(text, "MRKSVC") {
			t.Errorf("mail %q names the service:\n%s", m.Subject, text)
		}
		for _, k := range []string{"Your appointment on", "Reminder: ", "Thank you for your visit", "New booking: "} {
			if strings.HasPrefix(m.Subject, k) {
				kinds[k] = true
			}
		}
	}
	for _, k := range []string{"Your appointment on", "Reminder: ", "Thank you for your visit", "New booking: "} {
		if !kinds[k] {
			t.Errorf("no %q mail was sent", k)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind IN ('confirmation', 'changed', 'cancelled', 'reminder', 'after_visit', 'owner_notice') AND sent_at IS NOT NULL`); n < 6 {
		t.Errorf("only %d mails were sent", n)
	}
	if m := rec.to(ana, "Your appointment on"); len(m) == 0 || !strings.Contains(m[0].Text, "Appointment with") {
		t.Errorf("the confirmation does not say who: %v", m)
	}
	for name, body := range pages {
		if strings.Contains(body, "MRKSVC") {
			t.Errorf("%s names the service", name)
		}
		if !strings.Contains(body, "Appointment with") {
			t.Errorf("%s does not say \"Appointment with\"", name)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'cancelled'`, idA); n != 1 {
		t.Error("booking A is not cancelled")
	}
}

// Without the setting the service is named as before and no mail is private.
func TestPGDiscreetOffNamesService(t *testing.T) {
	e, rec := mailSalon(t)
	seed(t, e, `UPDATE sbk_services SET name = $1`, markerService)
	bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	mailCron(time.Minute)
	mailCron(time.Minute)
	c := rec.to("ana@example.test", "Your appointment on")
	if len(c) != 1 || !strings.Contains(c[0].Text, markerService) || strings.Contains(c[0].Text, "Appointment with") || rec.privateKeys != 0 {
		t.Errorf("default confirmation: %+v, %d private keys", c, rec.privateKeys)
	}
}

// A date of birth is sealed and never in a mail, the calendar file or a page.
func TestPGBirthDateStaysOutOfMailAndFiles(t *testing.T) {
	e, rec := mailSalon(t)
	e.settings = `{"contact_email":"` + ownerMail + `","timezone":"Europe/Paris","ask_birth_date":"required","intake_link_key":"` + formKey + `"}`
	seed(t, e, `UPDATE sbk_services SET intake_form = 'first-visit' WHERE service_id = 'cut'`)
	const ana = "ana@example.test"
	at(t, "2027-01-10T09:00:00Z")
	tok, _ := bookOnline(t, e, []string{"cut"}, "1", holdSlot, ana, url.Values{"birth_date": {"1988-03-04"}})
	mailCron(time.Minute)
	mailCron(time.Minute)
	postManage(t, routeMove, moveForm(tok, "2027-01-15T12:00:00Z"))
	at(t, "2027-01-14T10:01:00Z")
	mailCron(time.Minute)
	mailCron(time.Minute)
	if len(rec.all()) < 3 {
		t.Fatalf("%d mails", len(rec.all()))
	}
	forms := []string{"1988-03-04", "04/03/1988", "4 Mar 1988", "19880304", "03/04/1988"}
	for _, m := range rec.all() {
		for _, f := range forms {
			if strings.Contains(everyText(m), f) {
				t.Errorf("mail %q carries the birth date as %q", m.Subject, f)
			}
		}
	}
	key := mustKey(t)
	secret, _ := verifyToken(key, kindBooking, tok)
	res, _ := serve(icsReq(signCode(key, kindICS, secret)))
	body := res.Body + contentJSON(renderPath(t, pathConfirmed, map[string]string{"t": tok})) + contentJSON(renderPath(t, pathManage, map[string]string{"t": tok}))
	for _, f := range forms {
		if strings.Contains(body, f) {
			t.Errorf("the calendar file or a page carries %q", f)
		}
	}
	client := count(t, e, `SELECT id FROM sbk_clients WHERE lower(email) = $1`, ana)
	stored, _ := sealedBirth(t, e, client)
	if stored == "1988-03-04" || stored != fakeSealText("client:"+itoa(client)+":birth_date", "1988-03-04") {
		t.Errorf("stored birth date = %q", stored)
	}
}

// A video booking takes no room and shows its link only to its own client; an
// in-person booking of the same service takes the room and has no link.
func TestPGVideoBookingNoRoomNoLeak(t *testing.T) {
	const link = "https://video.example.test/r/MRKVID"
	e := videoSalon(t, "either")
	e.settings = mailSettings
	rec := withMail(t)
	sealed, err := sealStaff(1, link)
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE sbk_staff SET video_link = $1 WHERE id = 1`, sealed)
	book := func(mode, start, email string) (string, int64) {
		v := holdForm([]string{"cut"}, "1", "2027-01-15", start, raceFormToken(t))
		v.Set("mode", mode)
		hold := postHold(t, v)
		if hold.Path != pathDetails {
			t.Fatalf("%s hold = %s", mode, hold)
		}
		done := postDetails(t, detailsForm(hold.Query().Get("t"), url.Values{"email": {email}}))
		if done.Path != pathConfirmed {
			t.Fatalf("%s details = %s", mode, done)
		}
		secret, _ := verifyToken(mustKey(t), kindBooking, done.Query().Get("t"))
		return done.Query().Get("t"), count(t, e, `SELECT id FROM sbk_bookings WHERE secret = $1`, secret)
	}
	tokV, idV := book(modeVideo, holdSlot, "ana@example.test")
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE owner_kind = 'resource' AND booking_id = $1`, idV); n != 0 {
		t.Errorf("a video booking holds %d room cells", n)
	}
	tokP, idP := book(modeInPerson, "2027-01-15T14:00:00Z", "bo@example.test")
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE owner_kind = 'resource' AND booking_id = $1`, idP); n == 0 {
		t.Error("an in-person booking of the same service took no room")
	}
	mailCron(time.Minute)
	mailCron(time.Minute)
	at(t, "2027-01-14T10:01:00Z")
	mailCron(time.Minute)
	mailCron(time.Minute)
	for _, m := range rec.all() {
		has := strings.Contains(everyText(m), "video.example.test")
		own := m.To == "ana@example.test" && (strings.HasPrefix(m.Subject, "Your appointment on") || strings.HasPrefix(m.Subject, "Reminder: "))
		if has != own {
			t.Errorf("mail %q to %s: link present %v, want %v", m.Subject, m.To, has, own)
		}
	}
	for _, path := range []string{pathConfirmed, pathManage} {
		if !strings.Contains(contentJSON(renderPath(t, path, map[string]string{"t": tokV})), link) {
			t.Errorf("%s of the video booking lacks the link", path)
		}
		if strings.Contains(contentJSON(renderPath(t, path, map[string]string{"t": tokP})), "video.example.test") {
			t.Errorf("%s of another client carries the link", path)
		}
	}
	idV1 := itoa(idV)
	for name, r := range map[string]sdk.HTTPRequest{
		"staff":    {Method: http.MethodGet, Path: "/admin/staff", Pattern: "/admin/staff", User: asOwner},
		"detail":   {Method: http.MethodGet, Path: "/admin/bookings/" + idV1, Pattern: "/admin/bookings/{id}", PathValues: map[string]string{"id": idV1}, User: asOwner},
		"bookings": {Method: http.MethodGet, Path: "/admin/exports/bookings.csv", Pattern: "/admin/exports/bookings.csv", User: asOwner},
	} {
		res, err := serve(r)
		if err != nil || strings.Contains(res.Body, "video.example.test") {
			t.Errorf("%s: %v, carries the link", name, err)
		}
	}
}

// A follow-up that is only_after sends a client with no record back to the
// first service, writes no booking, and books once an attended one exists.
func TestPGOnlyAfterEndToEnd(t *testing.T) {
	e := followUpSalon(t, requiresOnlyAfter)
	hold := postHold(t, holdForm([]string{"colour"}, "1", "2027-01-15", holdSlot, raceFormToken(t)))
	tok := hold.Query().Get("t")
	u := postDetails(t, detailsForm(tok, url.Values{"email": {"ana@example.test"}}))
	if u.Path != pathSlots || u.Query().Get("step") != stepFirst || u.Query().Get("service") != "patch" {
		t.Fatalf("no record = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings`); n != 0 {
		t.Errorf("%d bookings after a refused follow-up", n)
	}
	page := contentJSON(renderPath(t, pathSlots, map[string]string{"service": "patch", "step": stepFirst}))
	if !strings.Contains(page, "Book an assessment first") {
		t.Errorf("the slots page lacks the message: %s", page)
	}
	attended(t, e, "done", 30)
	if u = postDetails(t, detailsForm(tok, url.Values{"email": {"ana@example.test"}})); u.Path != pathConfirmed {
		t.Errorf("with an attended first service = %s", u)
	}
}

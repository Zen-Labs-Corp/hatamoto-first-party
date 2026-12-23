package main

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// clientOf is the client id of a booking.
func clientOf(t *testing.T, e *pgEnvT, booking int64) int64 {
	t.Helper()
	return count(t, e, `SELECT client_id FROM sbk_bookings WHERE id = $1`, booking)
}

// addNote stores a sealed note for the client, as the notes route does.
func addNote(t *testing.T, e *pgEnvT, client int64, text string) {
	t.Helper()
	sealed, err := sealClient(client, sealNote, text)
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `INSERT INTO sbk_client_notes (client_id, body_sealed, by_role) VALUES ($1, $2, 'owner')`, client, sealed)
}

func clientList(t *testing.T, q string) []any {
	t.Helper()
	code, body := clientsGet(t, asEditor, q)
	if code != http.StatusOK {
		t.Fatalf("clients?q=%s = %d %v", q, code, body)
	}
	return body["clients"].([]any)
}

func TestClientSearchPlainFieldsOnly(t *testing.T) {
	e, ana, bo := deskDay(t)
	addNote(t, e, clientOf(t, e, bo), "Brennan from the market, likes tea")
	seed(t, e, `UPDATE sbk_clients SET phone = '+39 055 1234' WHERE id = $1`, clientOf(t, e, ana))
	if n := len(clientList(t, "Brennan")); n != 0 {
		t.Errorf("a note matched the search: %d clients", n)
	}
	if n := len(clientList(t, "ANA")); n != 1 {
		t.Errorf("name search (any case) = %d, want 1", n)
	}
	if n := len(clientList(t, "bo@example")); n != 1 {
		t.Errorf("email search = %d, want 1", n)
	}
	if n := len(clientList(t, "055 12")); n != 1 {
		t.Errorf("phone search = %d, want 1", n)
	}
	if n := len(clientList(t, "")); n != 2 {
		t.Errorf("all = %d, want 2", n)
	}
	// "%" and "_" are literal.
	if n := len(clientList(t, "%")); n != 0 {
		t.Errorf("a percent sign matched %d clients", n)
	}
	if n := len(clientList(t, "_n_")); n != 0 {
		t.Errorf("underscores matched %d clients", n)
	}
	if e.seal.openCalls() != 0 {
		t.Error("the list opened a sealed value")
	}
}

func TestClientListMoreThanFifty(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO sbk_clients (name) SELECT 'Client ' || g FROM generate_series(1, 51) g`)
	code, body := clientsGet(t, asOwner, "")
	if code != http.StatusOK || len(body["clients"].([]any)) != 50 || body["more"] != true {
		t.Errorf("list = %d, %d clients, more %v", code, len(body["clients"].([]any)), body["more"])
	}
}

func TestClientRecordHistoryAndCounts(t *testing.T) {
	e, ana, _ := deskDay(t)
	c := clientOf(t, e, ana)
	seed(t, e, `UPDATE sbk_bookings SET status = 'done' WHERE id = $1`, ana)
	seed(t, e, `UPDATE sbk_clients SET no_show_count = 2 WHERE id = $1`, c)
	seed(t, e, `INSERT INTO sbk_test_records (client_id, service_id, tested_on, product_line, result, by_staff_id)
      VALUES ($1, 'cut', '2026-12-08', 'permanent colour', 'pass', 1)`, c)
	code, body := adminRequestPath(t, "/admin/clients/{id}", itoa(c), asOwner)
	if code != http.StatusOK {
		t.Fatalf("record = %d %v", code, body)
	}
	cl := body["client"].(map[string]any)
	if cl["name"] != "Ana" || cl["visits"] != float64(1) || cl["no_show_count"] != float64(2) || cl["email"] != "ana@example.test" {
		t.Errorf("client = %v", cl)
	}
	hist := body["history"].([]any)
	if len(hist) != 1 || hist[0].(map[string]any)["status"] != "done" || hist[0].(map[string]any)["services"].([]any)[0] != "Cut" || hist[0].(map[string]any)["date"] != "2027-01-15" {
		t.Errorf("history = %v", hist)
	}
	tests := body["tests"].([]any)
	tr := tests[0].(map[string]any)
	if len(tests) != 1 || tr["result"] != "pass" || tr["by_staff"] != "Priya" || tr["valid_until"] != "2027-06-09" || tr["product_line"] != "permanent colour" {
		t.Errorf("tests = %v", tests)
	}
}

// The validity shown is the one online booking applies: the requiring
// service's own requires_valid_days, else the site default.
func TestClientRecordValidUntilUsesServiceValidity(t *testing.T) {
	e, ana, _ := deskDay(t)
	c := clientOf(t, e, ana)
	seed(t, e, `UPDATE sbk_services SET requires_service_id = 'cut', requires_valid_days = 30 WHERE service_id = 'colour'`)
	seed(t, e, `INSERT INTO sbk_test_records (client_id, service_id, tested_on, result) VALUES ($1, 'cut', '2026-12-08', 'pass')`, c)
	code, body := adminRequestPath(t, "/admin/clients/{id}", itoa(c), asOwner)
	tests, _ := body["tests"].([]any)
	if code != http.StatusOK || len(tests) != 1 || tests[0].(map[string]any)["valid_until"] != "2027-01-07" {
		t.Errorf("record = %d %v", code, body["tests"])
	}
}

func TestClientRecordOpensNotes(t *testing.T) {
	e, ana, _ := deskDay(t)
	c := clientOf(t, e, ana)
	addNote(t, e, c, "prefers the window chair")
	addNote(t, e, c, "allergic to latex")
	sealedTest, _ := sealClient(c, sealTest, "no reaction after 48 hours")
	seed(t, e, `INSERT INTO sbk_test_records (client_id, service_id, tested_on, result, notes_sealed) VALUES ($1, 'cut', '2026-12-08', 'pass', $2)`, c, sealedTest)
	_, body := adminRequestPath(t, "/admin/clients/{id}", itoa(c), asEditor)
	notes := body["notes"].([]any)
	if len(notes) != 2 || notes[0].(map[string]any)["body"] != "allergic to latex" || notes[1].(map[string]any)["body"] != "prefers the window chair" {
		t.Errorf("notes = %v", notes)
	}
	if got := body["tests"].([]any)[0].(map[string]any)["notes"]; got != "no reaction after 48 hours" {
		t.Errorf("test notes = %v", got)
	}
}

func TestClientRecordUnopenableNote(t *testing.T) {
	e, ana, bo := deskDay(t)
	c := clientOf(t, e, ana)
	// A note sealed for another client does not open under this client's context.
	other, _ := sealClient(clientOf(t, e, bo), sealNote, "bo's private note")
	seed(t, e, `INSERT INTO sbk_client_notes (client_id, body_sealed, by_role) VALUES ($1, $2, 'owner')`, c, other)
	code, body := adminRequestPath(t, "/admin/clients/{id}", itoa(c), asOwner)
	n := body["notes"].([]any)[0].(map[string]any)
	if code != http.StatusOK || n["unavailable"] != true || n["body"] != "" {
		t.Errorf("note = %d %v, want unavailable", code, n)
	}
}

func TestClientRecordAudits(t *testing.T) {
	e, ana, _ := deskDay(t)
	c := clientOf(t, e, ana)
	adminRequestPath(t, "/admin/clients/{id}", itoa(c), asEditor)
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE client_id = $1 AND action = 'client_open' AND actor_role = 'editor' AND booking_id IS NULL`, c); n != 1 {
		t.Errorf("%d client_open rows, want 1", n)
	}
}

func TestClientRecord404(t *testing.T) {
	e := openPG(t)
	if code, _ := adminRequestPath(t, "/admin/clients/{id}", "99", asOwner); code != http.StatusNotFound {
		t.Errorf("missing = %d, want 404", code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit`); n != 0 {
		t.Error("a missing client wrote an audit row")
	}
}

// sealedBirth is the stored birth date of a client, as the database holds it.
func sealedBirth(t *testing.T, e *pgEnvT, client int64) (string, bool) {
	t.Helper()
	var v *string
	if err := e.pool.QueryRow(context.Background(), `SELECT birth_date FROM `+e.schema+`.sbk_clients WHERE id = $1`, client).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v == nil {
		return "", false
	}
	return *v, true
}

// The birth date is sealed under the client's own context, kept for a
// returning client, and appears in no mail, no calendar file and no export;
// the form link carries it, sealed in the link.
func TestPGBirthDateSealed(t *testing.T) {
	e, rec := mailSalon(t)
	e.settings = `{"contact_email":"` + ownerMail + `","timezone":"Europe/Paris","ask_birth_date":"optional","intake_link_key":"` + formKey + `"}`
	seed(t, e, `UPDATE sbk_services SET intake_form = 'first-visit' WHERE service_id = 'cut'`)
	const ana = "ana@example.test"
	hold := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", holdSlot, raceFormToken(t)))
	if page := contentJSON(renderPath(t, pathDetails, map[string]string{"t": hold.Query().Get("t")})); !strings.Contains(page, `"birth":true`) || !strings.Contains(page, "form_note") {
		t.Errorf("details page lacks the birth field: %s", page)
	}
	done := postDetails(t, detailsForm(hold.Query().Get("t"), url.Values{"email": {ana}, "birth_date": {"1988-03-04"}}))
	if done.Path != pathConfirmed {
		t.Fatalf("details = %s", done)
	}
	tok := done.Query().Get("t")
	secret, _ := verifyToken(mustKey(t), kindBooking, tok)
	id := count(t, e, `SELECT id FROM sbk_bookings WHERE secret = $1`, secret)
	client := clientOf(t, e, id)
	stored, ok := sealedBirth(t, e, client)
	want := fakeSealText("client:"+itoa(client)+":birth_date", "1988-03-04")
	if !ok || stored == "1988-03-04" || stored != want {
		t.Fatalf("stored %q, want %q", stored, want)
	}

	// A returning client gives another date: the stored one stays.
	bookOnline(t, e, []string{"cut"}, "1", "2027-01-15T14:00:00Z", ana, url.Values{"birth_date": {"1990-01-01"}})
	if again, _ := sealedBirth(t, e, client); again != want {
		t.Errorf("the stored value was replaced: %q", again)
	}

	// Mails and calendar file carry no date, not even sealed.
	mailCron(time.Minute)
	mailCron(time.Minute)
	if len(rec.all()) == 0 {
		t.Fatal("no mail sent")
	}
	for _, m := range rec.all() {
		if strings.Contains(m.Subject+m.Text+m.HTML, "1988") || strings.Contains(m.Text, "fake-seal") {
			t.Errorf("a mail carries the birth date:\n%s", m.Text)
		}
	}
	key := mustKey(t)
	for name, r := range map[string]sdk.HTTPRequest{
		"ics":     icsReq(signCode(key, kindICS, secret)),
		"clients": {Method: http.MethodGet, Path: "/admin/exports/clients.csv", Pattern: "/admin/exports/clients.csv", User: asOwner},
	} {
		res, err := serve(r)
		if err != nil || res.Status != http.StatusOK {
			t.Fatalf("%s: %d %v", name, res.Status, err)
		}
		if strings.Contains(res.Body, "1988-03-04") || strings.Contains(res.Body, "fake-seal") {
			t.Errorf("%s carries the birth date", name)
		}
	}

	// The form link has it, and it opens to the date.
	b := &flowBooking{}
	if err := dbJSON(bookingByIDSQL, &b, id); err != nil {
		t.Fatal(err)
	}
	set := defaultSettings()
	set.IntakeLinkKey = formKey
	link := formLinkOf(set, testOrigin, b)
	u, _ := url.Parse(link)
	if plain := openTestLink(t, formKey, u.Query().Get("d")); !strings.Contains(plain, `"bd":"1988-03-04"`) {
		t.Errorf("the link lacks the birth date: %s", plain)
	}
}

// A phone booking has no typed name: the link still opens, with the stored
// client's name and birth date.
func TestPGFormLinkPhoneBooking(t *testing.T) {
	e, _ := mailSalon(t)
	e.settings = `{"contact_email":"` + ownerMail + `","timezone":"Europe/Paris","ask_birth_date":"optional","intake_link_key":"` + formKey + `"}`
	seed(t, e, `UPDATE sbk_services SET intake_form = 'first-visit' WHERE service_id = 'cut'`)
	done := postDetails(t, detailsForm(postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", holdSlot, raceFormToken(t))).Query().Get("t"),
		url.Values{"email": {"ana@example.test"}, "birth_date": {"1988-03-04"}}))
	secret, _ := verifyToken(mustKey(t), kindBooking, done.Query().Get("t"))
	id := count(t, e, `SELECT id FROM sbk_bookings WHERE secret = $1`, secret)
	seed(t, e, `UPDATE sbk_bookings SET guest_name = ''`)
	b := &flowBooking{}
	if err := dbJSON(bookingByIDSQL, &b, id); err != nil {
		t.Fatal(err)
	}
	b.ClientName = ""
	set := defaultSettings()
	set.IntakeLinkKey = formKey
	link := formLinkOf(set, testOrigin, b)
	if link == "" {
		t.Fatal("no link for a booking without a typed name")
	}
	u, _ := url.Parse(link)
	plain := openTestLink(t, formKey, u.Query().Get("d"))
	if strings.Contains(plain, `"n":""`) || !strings.Contains(plain, `"bd":"1988-03-04"`) {
		t.Errorf("the link lacks the stored name or date: %s", plain)
	}
	if intakeLink(testOrigin, formKey, "f", "ref", time.Now(), " ", "a@b.test", "", "") != "" {
		t.Error("a link was built without a name")
	}
}

// A required date that is missing, or one that is not a date, sends the client
// back to the form and writes nothing.
func TestPGBirthDateRequired(t *testing.T) {
	e := holdSalon(t)
	e.settings = `{"timezone":"Europe/Paris","ask_birth_date":"required"}`
	hold := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", holdSlot, raceFormToken(t)))
	for value, step := range map[string]string{"": stepBirth, "2999-01-01": stepBadDate, "soon": stepBadDate} {
		u := postDetails(t, detailsForm(hold.Query().Get("t"), url.Values{"birth_date": {value}}))
		if u.Path != pathDetails || u.Query().Get("step") != step {
			t.Errorf("birth %q: %s, want step %s", value, u, step)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings`); n != 0 {
		t.Errorf("%d bookings written", n)
	}
}

// A client found by email alone is not given a birth date typed for another
// person, and the form link carries the name typed on its own booking.
func TestPGBirthDateOtherNameSameEmail(t *testing.T) {
	e, _ := mailSalon(t)
	e.settings = `{"contact_email":"` + ownerMail + `","timezone":"Europe/Paris","ask_birth_date":"optional","intake_link_key":"` + formKey + `"}`
	seed(t, e, `UPDATE sbk_services SET intake_form = 'first-visit' WHERE service_id = 'cut'`)
	const mail = "ana@example.test"
	_, first := bookOnline(t, e, []string{"cut"}, "1", holdSlot, mail, nil)
	client := clientOf(t, e, first)

	_, other := bookOnline(t, e, []string{"cut"}, "1", "2027-01-15T14:00:00Z", mail,
		url.Values{"name": {"Bea Other"}, "birth_date": {"1990-01-01"}})
	if clientOf(t, e, other) != client {
		t.Fatal("the second booking did not attach to the client by email")
	}
	if v, ok := sealedBirth(t, e, client); ok {
		t.Errorf("a date typed for another name was stored: %q", v)
	}
	set := defaultSettings()
	set.IntakeLinkKey = formKey
	link := func(id int64) string {
		b := &flowBooking{}
		if err := dbJSON(bookingByIDSQL, &b, id); err != nil {
			t.Fatal(err)
		}
		u, _ := url.Parse(formLinkOf(set, testOrigin, b))
		return openTestLink(t, formKey, u.Query().Get("d"))
	}
	if plain := link(other); !strings.Contains(plain, "Bea Other") || strings.Contains(plain, "Ana Lopez") || strings.Contains(plain, `"bd"`) && !strings.Contains(plain, `"bd":""`) {
		t.Errorf("link of the other booking: %s", plain)
	}

	// The same name in other letters is the same person: the date is kept.
	_, same := bookOnline(t, e, []string{"cut"}, "1", "2027-01-15T11:00:00Z", mail,
		url.Values{"name": {"ANA LOPEZ"}, "birth_date": {"1988-03-04"}})
	if _, ok := sealedBirth(t, e, client); !ok {
		t.Error("the date typed under the stored name was not kept")
	}
	if plain := link(same); !strings.Contains(plain, `"bd":"1988-03-04"`) {
		t.Errorf("link lacks the date: %s", plain)
	}
}

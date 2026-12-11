package main

import (
	"net/http"
	"testing"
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

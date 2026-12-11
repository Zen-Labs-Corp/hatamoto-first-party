package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestNoteStoredSealedOnly(t *testing.T) {
	e, ana, _ := deskDay(t)
	c := clientOf(t, e, ana)
	const plain = "Brennan likes the window chair"
	if code, body := notePost(t, "notes", itoa(c), asEditor, noteBody(plain)); code != http.StatusOK {
		t.Fatalf("add = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_client_notes WHERE client_id = $1 AND by_role = 'editor' AND body_sealed LIKE 'fake-seal:%'
      AND position('Brennan' in body_sealed) = 0`, c); n != 1 {
		t.Error("the note is not stored sealed")
	}
	if got := e.seal.sealed; len(got) != 1 {
		t.Fatalf("%d sealed values", len(got))
	}
	for _, v := range e.seal.sealed {
		if v[0] != clientSealContext(c, sealNote) || v[1] != plain {
			t.Errorf("sealed %q with context %q", v[1], v[0])
		}
	}
	// No other row of the schema holds the text (audit rows, clients, bookings).
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE position('Brennan' in action || actor_role) > 0`); n != 0 {
		t.Error("the text reached the audit table")
	}
	// It reads back through the record route.
	_, body := adminRequestPath(t, "/admin/clients/{id}", itoa(c), asOwner)
	if got := body["notes"].([]any)[0].(map[string]any)["body"]; got != plain {
		t.Errorf("note read back = %v", got)
	}
}

func TestNoteAudits(t *testing.T) {
	e, ana, _ := deskDay(t)
	c := clientOf(t, e, ana)
	notePost(t, "notes", itoa(c), asOwner, noteBody("hello"))
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE client_id = $1 AND action = 'note_add' AND actor_role = 'owner' AND booking_id IS NULL`, c); n != 1 {
		t.Errorf("%d note_add rows, want 1", n)
	}
}

func TestNoteUnknownClient404(t *testing.T) {
	e := openPG(t)
	if code, _ := notePost(t, "notes", "99", asOwner, noteBody("x")); code != http.StatusNotFound {
		t.Errorf("note for a missing client = %d, want 404", code)
	}
	if code, _ := notePost(t, "tests", "99", asOwner, testBody(nil)); code != http.StatusNotFound {
		t.Errorf("test for a missing client = %d, want 404", code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit`); n != 0 {
		t.Error("a refused request wrote an audit row")
	}
}

func TestTestRecordSealedNotesPlainResult(t *testing.T) {
	e, ana, _ := deskDay(t)
	c := clientOf(t, e, ana)
	code, body := notePost(t, "tests", itoa(c), asEditor, testBody(map[string]any{"notes": "no reaction at all"}))
	if code != http.StatusOK {
		t.Fatalf("add = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_test_records WHERE client_id = $1 AND service_id = 'cut' AND result = 'pass'
      AND tested_on = '2026-12-20' AND product_line = 'permanent' AND by_staff_id = 1
      AND notes_sealed LIKE 'fake-seal:%' AND position('reaction' in notes_sealed) = 0`, c); n != 1 {
		t.Error("the record is not as expected")
	}
	found := false
	for _, v := range e.seal.sealed {
		if v[0] == clientSealContext(c, sealTest) && v[1] == "no reaction at all" {
			found = true
		}
	}
	if !found {
		t.Error("the notes were not sealed with the test context")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE client_id = $1 AND action = 'test_add' AND actor_role = 'editor'`, c); n != 1 {
		t.Error("no test_add audit row")
	}
	// No person, no notes.
	if code, _ := notePost(t, "tests", itoa(c), asEditor, testBody(map[string]any{"by_staff_id": 0, "notes": ""})); code != http.StatusOK {
		t.Fatal(code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_test_records WHERE client_id = $1 AND by_staff_id IS NULL AND notes_sealed = ''`, c); n != 1 {
		t.Error("a record with no person and no notes is not stored as NULL and ''")
	}
}

func TestTestRecordUnknownServiceOrPerson400(t *testing.T) {
	e, ana, _ := deskDay(t)
	c := clientOf(t, e, ana)
	if code, _ := notePost(t, "tests", itoa(c), asOwner, testBody(map[string]any{"service_id": "nope"})); code != http.StatusBadRequest {
		t.Errorf("unknown service = %d, want 400", code)
	}
	if code, _ := notePost(t, "tests", itoa(c), asOwner, testBody(map[string]any{"by_staff_id": 99})); code != http.StatusBadRequest {
		t.Errorf("unknown person = %d, want 400", code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_test_records`); n != 0 {
		t.Error("a refused record was stored")
	}
}

func TestTestRecordCountsForBooking(t *testing.T) {
	e, ana, _ := deskDay(t)
	c := clientOf(t, e, ana)
	day := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	if ok, err := hasValidTest("ana@example.test", "cut", day, 183); err != nil || ok {
		t.Fatalf("before the record: %v %v", ok, err)
	}
	// A fail record does not count; a pass record does.
	notePost(t, "tests", itoa(c), asOwner, testBody(map[string]any{"result": "fail"}))
	if ok, _ := hasValidTest("ana@example.test", "cut", day, 183); ok {
		t.Error("a fail record counted")
	}
	if code, _ := notePost(t, "tests", itoa(c), asOwner, testBody(nil)); code != http.StatusOK {
		t.Fatal(code)
	}
	if ok, err := hasValidTest("ana@example.test", "cut", day, 183); err != nil || !ok {
		t.Errorf("after a pass record: %v %v", ok, err)
	}
	if strings.Contains(hasValidTestSQL, "notes_sealed") {
		t.Error("the booking rule reads the notes")
	}
}

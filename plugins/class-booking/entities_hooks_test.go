package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestEntryHooksIgnoreOtherSchemas(t *testing.T) {
	h := newFakeHost(t)
	for _, schema := range []string{"page", "post", "", "Class"} {
		ev := sdk.EntityEvent{ID: "e1", SchemaSlug: schema, Name: "x"}
		if err := onEntryUpdated(ev); err != nil {
			t.Error(err)
		}
		if err := onEntryDeleted(ev); err != nil {
			t.Error(err)
		}
	}
	if err := onEntryUpdated(sdk.EntityEvent{SchemaSlug: "class"}); err != nil {
		t.Error(err)
	}
	if len(h.calls) != 0 {
		t.Errorf("%d host calls for events that are not ours", len(h.calls))
	}
}

func TestEntryUpdatedRefreshesNames(t *testing.T) {
	h := newFakeHost(t)
	if err := onEntryUpdated(sdk.EntityEvent{ID: "c1", SchemaSlug: "class", Name: "Vinyasa Flow"}); err != nil {
		t.Fatal(err)
	}
	if err := onEntryUpdated(sdk.EntityEvent{ID: "i1", SchemaSlug: "instructor", Name: "Ann"}); err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != 2 {
		t.Fatalf("%d calls", len(h.calls))
	}
	for i, want := range []string{"class_name", "instructor_name"} {
		c := h.calls[i]
		if !strings.Contains(c.sql, "SET "+want+" =") || !strings.Contains(c.sql, "starts_at > now()") || c.args[0] == "" {
			t.Errorf("call %d = %+v", i, c)
		}
		assertGuardWords(t, c.sql)
	}
}

// TestEntryDeletedOnlyFlags: a deleted entry sets a flag. It never deletes a
// row, cancels a session or touches a booking (ISC-A-2).
func TestEntryDeletedOnlyFlags(t *testing.T) {
	h := newFakeHost(t)
	onEntryDeleted(sdk.EntityEvent{ID: "c1", SchemaSlug: "class"})
	onEntryDeleted(sdk.EntityEvent{ID: "i1", SchemaSlug: "instructor"})
	if len(h.calls) != 3 { // the instructor's register email goes too
		t.Fatalf("%d calls", len(h.calls))
	}
	for _, c := range h.calls {
		if c.sql == instructorEmailDeleteSQL {
			continue
		}
		up := strings.ToUpper(c.sql)
		for _, banned := range []string{"DELETE", "CANCELLED", "CB_BOOKINGS", "INSERT"} {
			if strings.Contains(up, banned) {
				t.Errorf("a deleted entry runs %s: %s", banned, c.sql)
			}
		}
		if !strings.Contains(c.sql, "_missing = true") {
			t.Errorf("no flag set: %s", c.sql)
		}
	}
}

// TestEntryHooksFailOpen: a failing host never makes a hook fail, and the log
// carries the step and the code, not the host's text or the entry's name.
func TestEntryHooksFailOpen(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "boom ann@example.com"}
	}
	for _, f := range []func(sdk.EntityEvent) error{onEntryUpdated, onEntryDeleted} {
		if err := f(sdk.EntityEvent{ID: "c1", SchemaSlug: "class", Name: "Secret Name"}); err != nil {
			t.Errorf("hook returned %v", err)
		}
	}
	if len(h.logs) != 2 {
		t.Fatalf("logs = %v", h.logs)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "boom") || strings.Contains(l, "example.com") || strings.Contains(l, "Secret") || !strings.Contains(l, sdk.ErrUnavailable) {
			t.Errorf("log %q", l)
		}
	}
}

// TestPGEntryHooks runs both statements on a real database: the name follows
// the entry on the rule and the future sessions only, and a deleted entry
// flags them without removing anything.
func TestPGEntryHooks(t *testing.T) {
	e := pgStudio(t)
	room := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Studio A","capacity":12}`))
	rule := newRule(t, "c1", "i1", room, 1, "07:00")
	newRule(t, "c2", "i2", room, 2, "07:00")
	seed(t, e, `INSERT INTO cb_sessions (rule_id, class_id, class_name, room_id, starts_at, ends_at, capacity)
		VALUES ($1, 'c1', 'Old name', $2, now() - interval '2 days', now() - interval '2 days' + interval '1 hour', 10)`, rule, room)
	sessions := count(t, e, `SELECT count(*) FROM cb_sessions`)

	if err := onEntryUpdated(sdk.EntityEvent{ID: "c1", SchemaSlug: "class", Name: "Vinyasa Flow"}); err != nil {
		t.Fatal(err)
	}
	if got := count(t, e, `SELECT count(*) FROM cb_rules WHERE class_id = 'c1' AND class_name = 'Vinyasa Flow'`); got != 1 {
		t.Errorf("rule name not refreshed")
	}
	if got := count(t, e, `SELECT count(*) FROM cb_sessions WHERE class_id = 'c1' AND class_name = 'Vinyasa Flow' AND starts_at > now()`); got == 0 {
		t.Errorf("future sessions not refreshed")
	}
	if got := count(t, e, `SELECT count(*) FROM cb_sessions WHERE class_name = 'Old name'`); got != 1 {
		t.Errorf("a past session was renamed")
	}
	if got := count(t, e, `SELECT count(*) FROM cb_rules WHERE class_id = 'c2' AND class_name = 'Pilates'`); got != 1 {
		t.Errorf("another class was renamed")
	}

	if err := onEntryDeleted(sdk.EntityEvent{ID: "i1", SchemaSlug: "instructor"}); err != nil {
		t.Fatal(err)
	}
	if got := count(t, e, `SELECT count(*) FROM cb_rules WHERE instructor_id = 'i1' AND instructor_missing AND NOT class_missing`); got != 1 {
		t.Errorf("rule not flagged")
	}
	if got := count(t, e, `SELECT count(*) FROM cb_sessions WHERE instructor_id = 'i1' AND starts_at > now() AND NOT instructor_missing`); got != 0 {
		t.Errorf("a future session of the instructor is not flagged")
	}
	if got := count(t, e, `SELECT count(*) FROM cb_sessions`); got != sessions {
		t.Errorf("%d sessions, want %d: a deleted entry removes nothing", got, sessions)
	}
	// The next update of an entry that came back clears the flag.
	if err := onEntryUpdated(sdk.EntityEvent{ID: "i1", SchemaSlug: "instructor", Name: "Ann"}); err != nil {
		t.Fatal(err)
	}
	if got := count(t, e, `SELECT count(*) FROM cb_rules WHERE instructor_missing`); got != 0 {
		t.Errorf("flag not cleared")
	}
}

// TestInstructorDeleteDropsEmail: the register email goes with its instructor
// entry, and a class entry never touches the email table.
func TestInstructorDeleteDropsEmail(t *testing.T) {
	h := newFakeHost(t)
	onEntryDeleted(sdk.EntityEvent{ID: "c1", SchemaSlug: "class"})
	onEntryDeleted(sdk.EntityEvent{ID: "i1", SchemaSlug: "instructor"})
	var del []call
	for _, c := range h.calls {
		if strings.Contains(c.sql, "cb_instructor_emails") {
			del = append(del, c)
		}
	}
	if len(del) != 1 || del[0].sql != instructorEmailDeleteSQL || del[0].args[0] != "i1" {
		t.Errorf("email delete calls = %+v", del)
	}
	assertGuardWords(t, instructorEmailDeleteSQL)
}

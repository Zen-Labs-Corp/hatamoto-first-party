package main

import (
	"net/http"
	"testing"

	"hatamoto.dev/sdk"
)

func TestPGInstructorEmails(t *testing.T) {
	e := openPG(t)
	e.entries = map[string][]fakeEntry{"instructor": {{ID: "i2", Name: "Sam Example"}, {ID: "i1", Name: "Priya Example"}}}

	list := func() map[string]string {
		t.Helper()
		code, body := adminGet(t, "/admin/instructors", nil, asEditor, nil)
		if code != http.StatusOK {
			t.Fatalf("GET = %d", code)
		}
		out := map[string]string{}
		rows, _ := body["instructors"].([]any)
		for i, r := range rows {
			m := r.(map[string]any)
			out[m["id"].(string)] = m["email"].(string)
			if want := []string{"i1", "i2"}[i]; m["id"] != want {
				t.Errorf("row %d = %v, want sorted by name (%s)", i, m["id"], want)
			}
		}
		return out
	}
	if got := list(); len(got) != 2 || got["i1"] != "" {
		t.Fatalf("empty list = %v", got)
	}
	if code, _ := adminPost(t, "/admin/instructors", nil, asEditor, `{"instructor_id":"i1","email":" Priya@Example.test "}`); code != http.StatusOK {
		t.Fatalf("save = %d", code)
	}
	if got := list(); got["i1"] != "priya@example.test" || got["i2"] != "" {
		t.Errorf("after save = %v", got)
	}
	if code, _ := adminPost(t, "/admin/instructors", nil, asOwner, `{"instructor_id":"i1","email":""}`); code != http.StatusOK {
		t.Fatalf("clear = %d", code)
	}
	if got := list(); got["i1"] != "" {
		t.Errorf("after clear = %v", got)
	}
	for body, want := range map[string]int{
		`{"instructor_id":"i1","email":"not an email"}`:         http.StatusBadRequest,
		`{"instructor_id":"nope","email":"a@example.test"}`:     http.StatusNotFound,
		`{"instructor_id":"i1","email":"a@example.test","x":1}`: http.StatusBadRequest,
		`{"email":"a@example.test"}`:                            http.StatusBadRequest,
	} {
		if code, _ := adminPost(t, "/admin/instructors", nil, asEditor, body); code != want {
			t.Errorf("%s = %d, want %d", body, code, want)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cb_instructor_emails`); n != 0 {
		t.Errorf("%d rows left", n)
	}
	// The entry delete hook removes the email too.
	if code, _ := adminPost(t, "/admin/instructors", nil, asEditor, `{"instructor_id":"i2","email":"sam@example.test"}`); code != http.StatusOK {
		t.Fatal(code)
	}
	onEntryDeleted(sdk.EntityEvent{ID: "i2", SchemaSlug: "instructor"})
	if n := count(t, e, `SELECT count(*) FROM cb_instructor_emails`); n != 0 {
		t.Errorf("%d rows after the entry delete", n)
	}
}

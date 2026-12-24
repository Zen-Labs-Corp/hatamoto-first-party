package main

import "testing"

// TestInsertStudentEmptyNamePG proves an empty name is stored as ” (members.name is NOT NULL).
func TestInsertStudentEmptyNamePG(t *testing.T) {
	openPG(t)
	m, err := insertStudent("noname@example.com", "", "enrol_ref1")
	if err != nil || m == nil || m.Name != "" {
		t.Fatalf("empty name: %+v %v", m, err)
	}
	m2, err := insertStudent("named@example.com", "Nia", "")
	if err != nil || m2 == nil || m2.Name != "Nia" {
		t.Fatalf("named: %+v %v", m2, err)
	}
	var row []struct {
		Name string `json:"name"`
		Null bool   `json:"null"`
	}
	if err := dbJSON(`SELECT coalesce(jsonb_agg(jsonb_build_object('name', name, 'null', checkout_ref IS NULL)), '[]'::jsonb) FROM members WHERE email = $1`, &row, "named@example.com"); err != nil {
		t.Fatal(err)
	}
	if len(row) != 1 || row[0].Name != "Nia" || !row[0].Null {
		t.Errorf("stored row %+v", row)
	}
}

// TestConfirmEnrolWishPG proves the sign-in statement confirms only an
// unconfirmed enrolment wish, joins the default lists with it, and is idempotent.
func TestConfirmEnrolWishPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO segments (kind, slug, name, default_on) VALUES ('list', 'weekly', 'Weekly', true), ('list', 'daily', 'Daily', false)`)
	for _, email := range []string{"wish@example.com", "form@example.com"} {
		seed(t, e, `INSERT INTO members (email, status, source, added_by) VALUES ($1, 'active', 'enrol', 'form')`, email)
	}
	seed(t, e, `INSERT INTO consents (member_id, kind, text_version, page, how, confirmed) SELECT id, 'signup', 'v1', '/enrol', 'enrol', false FROM members WHERE email = 'wish@example.com'`)
	seed(t, e, `INSERT INTO consents (member_id, kind, text_version, page, how, confirmed, confirmed_at) SELECT id, 'signup', 'v1', '/join', 'form', true, now() FROM members WHERE email = 'form@example.com'`)
	id := func(email string) int64 {
		var n int64
		if err := dbJSON(`SELECT id FROM members WHERE email = $1`, &n, email); err != nil {
			t.Fatal(err)
		}
		return n
	}
	lists := func(email string) []string {
		var out []string
		if err := dbJSON(`SELECT coalesce(jsonb_agg(g.slug ORDER BY g.slug), '[]'::jsonb) FROM member_segments ms JOIN segments g ON g.id = ms.segment_id JOIN members m ON m.id = ms.member_id WHERE m.email = $1`, &out, email); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for i := 0; i < 2; i++ {
		if err := confirmEnrolWish(id("wish@example.com")); err != nil {
			t.Fatal(err)
		}
		if err := confirmEnrolWish(id("form@example.com")); err != nil {
			t.Fatal(err)
		}
		if got := lists("wish@example.com"); len(got) != 1 || got[0] != "weekly" {
			t.Errorf("round %d: wish lists %v, want [weekly]", i, got)
		}
		if got := lists("form@example.com"); len(got) != 0 {
			t.Errorf("round %d: form member joined %v", i, got)
		}
	}
	var ok bool
	if err := dbJSON(`SELECT c.confirmed AND c.confirmed_at IS NOT NULL FROM consents c JOIN members m ON m.id = c.member_id WHERE m.email = 'wish@example.com'`, &ok); err != nil || !ok {
		t.Errorf("wish consent confirmed: %v %v", ok, err)
	}
}

// TestConfirmEnrolWishLaterChoicePG proves a wish is not confirmed when the
// member saved preferences or used the unsubscribe link after making it.
func TestConfirmEnrolWishLaterChoicePG(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO segments (kind, slug, name, default_on) VALUES ('list', 'weekly', 'Weekly', true)`)
	for _, email := range []string{"prefs@example.com", "unsub@example.com", "before@example.com"} {
		seed(t, e, `INSERT INTO members (email, status, source, added_by) VALUES ($1, 'active', 'enrol', 'form')`, email)
		seed(t, e, `INSERT INTO consents (member_id, kind, text_version, page, how, confirmed, created_at) SELECT id, 'signup', 'v1', '/enrol', 'enrol', false, now() - interval '2 days' FROM members WHERE email = $1`, email)
	}
	seed(t, e, `INSERT INTO consents (member_id, kind, text_version, page, how, confirmed, created_at) SELECT id, 'prefs', 'v1', '/account', 'form', true, now() - interval '1 day' FROM members WHERE email = 'prefs@example.com'`)
	seed(t, e, `INSERT INTO events (member_id, kind, ref, created_at) SELECT id, 'prefs', 'unsubscribe', now() - interval '1 day' FROM members WHERE email = 'unsub@example.com'`)
	// An unsubscribe made before the wish does not cancel it.
	seed(t, e, `INSERT INTO events (member_id, kind, ref, created_at) SELECT id, 'prefs', 'unsubscribe', now() - interval '3 days' FROM members WHERE email = 'before@example.com'`)
	for _, email := range []string{"prefs@example.com", "unsub@example.com", "before@example.com"} {
		var id int64
		if err := dbJSON(`SELECT id FROM members WHERE email = $1`, &id, email); err != nil {
			t.Fatal(err)
		}
		if err := confirmEnrolWish(id); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	if err := dbJSON(`SELECT coalesce(jsonb_agg(m.email ORDER BY m.email), '[]'::jsonb) FROM member_segments ms JOIN members m ON m.id = ms.member_id`, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "before@example.com" {
		t.Errorf("members on a list %v, want only before@example.com", got)
	}
	var confirmed int
	if err := dbJSON(`SELECT count(*) FROM consents WHERE how = 'enrol' AND confirmed`, &confirmed); err != nil || confirmed != 1 {
		t.Errorf("confirmed wishes %d, %v, want 1", confirmed, err)
	}
}

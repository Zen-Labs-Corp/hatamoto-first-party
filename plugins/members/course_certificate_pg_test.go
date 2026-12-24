package main

import (
	"strings"
	"testing"
)

// TestCertificateLongNamePG: a member name past the certificate's 120 character
// check (the admin form allows 200) is cut for the certificate, not refused.
func TestCertificateLongNamePG(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO members (email, name, status, source, added_by) VALUES ('long@example.com', $1, 'active', '', 'form')`, strings.Repeat("n", 150))
	seed(t, e, `INSERT INTO course_map (entity_id, key, slug, title) VALUES ('e1', 'basics', 'basics', 'Basics')`)
	var id int64
	if err := dbJSON(`SELECT id FROM members WHERE email = 'long@example.com'`, &id); err != nil {
		t.Fatal(err)
	}
	got, err := issueCertificate(id, "e1", 3, 10)
	if err != nil || got == nil {
		t.Fatalf("issue: %v, %v", got, err)
	}
	var name string
	if err := dbJSON(`SELECT name FROM course_certificates`, &name); err != nil || len(name) != 120 {
		t.Errorf("certificate name %d chars, %v", len(name), err)
	}
}

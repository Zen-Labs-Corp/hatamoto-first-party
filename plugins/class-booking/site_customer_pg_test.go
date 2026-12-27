package main

import "testing"

// siteVisit resolves the customer of a provider subject the way a request does.
func siteVisit(t *testing.T, subject, email string) *customerSession {
	t.Helper()
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	sess, err := siteSession(visitor{Level: levelMembers, Subject: subject, Email: email}, key)
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

// TestSiteCustomer (ISC-11): a subject finds its row on every visit, a new
// subject with the same verified email relinks that row once, and an
// anonymised row is never taken.
func TestSiteCustomer(t *testing.T) {
	e := openPG(t)
	withBookHost(t)

	first := siteVisit(t, "sub-1", "ada@example.test")
	if first == nil || first.CustomerID == 0 || first.Email != "ada@example.test" || first.ID != 0 {
		t.Fatalf("first visit = %+v", first)
	}
	if again := siteVisit(t, "sub-1", "other@example.test"); again == nil || again.CustomerID != first.CustomerID || again.Email != "ada@example.test" {
		t.Errorf("same subject = %+v, want customer %d", again, first.CustomerID)
	}
	if again := siteVisit(t, "sub-1", ""); again == nil || again.CustomerID != first.CustomerID {
		t.Errorf("subject without email = %+v", again)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE signed_in_at IS NOT NULL AND access_subject = 'sub-1' AND email_key IS NOT NULL`); n != 1 {
		t.Errorf("rows with signed_in_at and email key = %d, want 1", n)
	}

	// the provider changed the subject: the same verified email relinks the row
	moved := siteVisit(t, "sub-2", "ada@example.test")
	if moved == nil || moved.CustomerID != first.CustomerID {
		t.Fatalf("relink = %+v, want customer %d", moved, first.CustomerID)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE access_subject = 'sub-2'`); n != 1 {
		t.Errorf("rows for the new subject = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE access_subject = 'sub-1'`); n != 0 {
		t.Errorf("old subject still linked: %d", n)
	}
	if again := siteVisit(t, "sub-2", "ada@example.test"); again == nil || again.CustomerID != first.CustomerID {
		t.Errorf("second visit by the new subject = %+v", again)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers`); n != 1 {
		t.Errorf("customers = %d, want 1 (no duplicate)", n)
	}

	// a subject with no verified email and no row is not a customer
	if s := siteVisit(t, "sub-3", ""); s != nil {
		t.Errorf("no email, no row: %+v", s)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers`); n != 1 {
		t.Errorf("customers = %d, want 1", n)
	}

	// an anonymised row is not relinked: the address gets a fresh row
	seed(t, e, `INSERT INTO cb_customers (email) VALUES ('gone@example.test')`)
	gone := count(t, e, `SELECT id FROM cb_customers WHERE email = 'gone@example.test'`)
	if _, err := anonymiseCustomer(gone, "", ""); err != nil {
		t.Fatal(err)
	}
	fresh := siteVisit(t, "sub-4", "gone@example.test")
	if fresh == nil || fresh.CustomerID == gone {
		t.Fatalf("anonymised row was reused: %+v", fresh)
	}
}

// TestSiteCustomerAnonymisedSubject: anonymising frees the subject, so the same
// subject signs in to a fresh row, never the anonymised one.
func TestSiteCustomerAnonymisedSubject(t *testing.T) {
	openPG(t)
	withBookHost(t)
	first := siteVisit(t, "sub-a", "bo@example.test")
	if out, err := anonymiseCustomer(first.CustomerID, "", ""); err != nil || out.Done != 1 {
		t.Fatalf("anonymise: %+v %v", out, err)
	}
	if again := siteVisit(t, "sub-a", "bo@example.test"); again == nil || again.CustomerID == first.CustomerID {
		t.Errorf("anonymised customer found again: %+v", again)
	}
}

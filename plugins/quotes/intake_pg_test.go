package main

import (
	"testing"
)

// counts returns the row counts of customers, requests and request_events.
func counts(t *testing.T, e *pgEnvT) (customers, requests, events int64) {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM customers`),
		count(t, e, `SELECT count(*) FROM requests`),
		count(t, e, `SELECT count(*) FROM request_events`)
}

func TestPGIntakeIdempotent(t *testing.T) {
	e := openPG(t)
	for range 2 {
		if err := onFormSubmitted(quoteEvent()); err != nil {
			t.Fatal(err)
		}
	}
	if c, r, ev := counts(t, e); c != 1 || r != 1 || ev != 1 {
		t.Fatalf("customers %d, requests %d, events %d; want 1 each", c, r, ev)
	}
	if n := count(t, e, `SELECT count(*) FROM requests WHERE status = 'new' AND photo_count = 2 AND consent AND extras = 'best_extra: evenings'`); n != 1 {
		t.Fatalf("stored request does not match the answer (%d rows)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM request_events WHERE from_status = '' AND to_status = 'new' AND actor = 'form'`); n != 1 {
		t.Fatalf("new event missing (%d rows)", n)
	}
}

func TestPGIntakeMatchesCustomer(t *testing.T) {
	e := openPG(t)
	if err := onFormSubmitted(quoteEvent()); err != nil {
		t.Fatal(err)
	}
	second := quoteEvent()
	second.SubmissionID = "sub-2"
	second.Fields["email"] = "PRIYA@example.com "
	second.Fields["name"] = "P. Shah"
	if err := onFormSubmitted(second); err != nil {
		t.Fatal(err)
	}
	if c, r, ev := counts(t, e); c != 1 || r != 2 || ev != 2 {
		t.Fatalf("same email: customers %d, requests %d, events %d; want 1, 2, 2", c, r, ev)
	}
	if n := count(t, e, `SELECT count(*) FROM customers WHERE name = 'Priya Shah'`); n != 1 {
		t.Fatal("an existing customer name must be kept")
	}

	// A callback with the same phone digits and no email matches by phone.
	cb := quoteEvent()
	cb.FormSlug, cb.SubmissionID = "callback", "sub-3"
	cb.Fields = map[string]any{"name": "Priya", "phone": "(07700) 900-214", "postcode": "AB1 2CD", "consent": true, "best_time": "Morning"}
	if err := onFormSubmitted(cb); err != nil {
		t.Fatal(err)
	}
	if c, r, _ := counts(t, e); c != 1 || r != 3 {
		t.Fatalf("same phone: customers %d, requests %d; want 1, 3", c, r)
	}

	// A different phone and no email is a new customer.
	other := cb
	other.SubmissionID = "sub-4"
	other.Fields = map[string]any{"name": "Sam", "phone": "07700 900 999", "postcode": "ZZ9", "consent": true}
	if err := onFormSubmitted(other); err != nil {
		t.Fatal(err)
	}
	if c, r, _ := counts(t, e); c != 2 || r != 4 {
		t.Fatalf("other phone: customers %d, requests %d; want 2, 4", c, r)
	}
}

func TestPGIntakeUnwatched(t *testing.T) {
	e := openPG(t)
	ev := quoteEvent()
	ev.FormSlug = "contact"
	if err := onFormSubmitted(ev); err != nil {
		t.Fatal(err)
	}
	if c, r, n := counts(t, e); c != 0 || r != 0 || n != 0 {
		t.Fatalf("customers %d, requests %d, events %d; want none", c, r, n)
	}
}

func TestPGIntakeEnquiryValues(t *testing.T) {
	e := openPG(t)
	if err := onFormSubmitted(enquiryEvent()); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM requests WHERE asked_date = '2027-06-12' AND units = 110 AND resource = 'North Hall' AND budget = '20,000 to 30,000'`); n != 1 {
		t.Fatalf("enquiry values not stored (%d rows)", n)
	}
	bad := enquiryEvent()
	bad.SubmissionID = "sub-10"
	bad.Fields["date"], bad.Fields["units"] = "soon", "many"
	if err := onFormSubmitted(bad); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM requests WHERE submission_id = 'sub-10' AND asked_date IS NULL AND units IS NULL`); n != 1 {
		t.Fatalf("unparsed values must store NULL (%d rows)", n)
	}
}

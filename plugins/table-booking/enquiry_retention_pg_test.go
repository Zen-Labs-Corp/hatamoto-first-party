package main

import "testing"

func TestEnquiryAnonymisedPG(t *testing.T) {
	e := openPG(t)
	old := seedEnquiry(t, e, "booked", "2020-03-01", "terrace", false)
	young := seedEnquiry(t, e, "booked", "2020-03-01", "", false)
	future := seedEnquiry(t, e, "new", "2099-03-01", "", false)
	seed(t, e, `UPDATE tb_enquiries SET occasion = 'Birthday', budget = '60', phone = '555', deposit_cents = 20000, replies = '[{"text":"x"}]', party = 12`)
	seed(t, e, `UPDATE tb_enquiries SET created_at = now() - interval '25 months' WHERE id IN ($1, $2)`, old, future)
	seed(t, e, `UPDATE tb_enquiries SET created_at = now() - interval '23 months' WHERE id = $1`, young)

	batches("enquiries", anonymiseEnquiriesSQL, 24, batchSize)

	var row struct {
		Name, Email, Phone, Notes, Occasion, Budget, Status, Day string
		Replies                                                  string
		Party                                                    int
		Deposit                                                  int64
		Anonymised                                               bool
	}
	read := func(id int64) {
		t.Helper()
		if err := dbJSON(`SELECT to_jsonb(r) FROM (SELECT name AS "Name", email AS "Email", phone AS "Phone", notes AS "Notes", occasion AS "Occasion",
			budget AS "Budget", status AS "Status", day::text AS "Day", replies::text AS "Replies", party AS "Party", deposit_cents AS "Deposit",
			anonymised_at IS NOT NULL AS "Anonymised" FROM tb_enquiries WHERE id = $1) r`, &row, id); err != nil {
			t.Fatal(err)
		}
	}
	read(old)
	if !row.Anonymised || row.Name != "" || row.Email != "" || row.Phone != "" || row.Notes != "" || row.Occasion != "" || row.Budget != "" || row.Replies != "[]" {
		t.Errorf("personal fields kept: %+v", row)
	}
	if row.Day != "2020-03-01" || row.Party != 12 || row.Status != "booked" || row.Deposit != 20000 {
		t.Errorf("date, party, status or money lost: %+v", row)
	}
	for name, id := range map[string]int64{"23 months": young, "date in the future": future} {
		read(id)
		if row.Anonymised || row.Name != "Ada" || row.Email != "ada@example.com" || row.Notes != "Cake" {
			t.Errorf("%s: touched: %+v", name, row)
		}
	}
	// A second run changes nothing.
	seed(t, e, `UPDATE tb_enquiries SET updated_at = '2021-01-01' WHERE id = $1`, old)
	batches("enquiries", anonymiseEnquiriesSQL, 24, batchSize)
	if n := count(t, e, `SELECT count(*) FROM tb_enquiries WHERE id = $1 AND updated_at = '2021-01-01'`, old); n != 1 {
		t.Error("a second run touched the anonymised row")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_enquiries WHERE anonymised_at IS NOT NULL`); n != 1 {
		t.Errorf("%d anonymised rows", n)
	}
}

func TestPastHoldsDroppedPG(t *testing.T) {
	e := openPG(t)
	seedVenue(t, e, 1)
	past := seedEnquiry(t, e, "booked", "2020-03-01", "terrace", false)
	yesterday := seedEnquiry(t, e, "booked", "2020-03-02", "terrace", false)
	future := seedEnquiry(t, e, "booked", "2099-03-01", "", true)
	seed(t, e, `INSERT INTO tb_area_holds (enquiry_id, day, area_id) VALUES ($1, current_date - 2, (SELECT id FROM tb_areas WHERE code = 'terrace')),
		($2, current_date - 1, (SELECT id FROM tb_areas WHERE code = 'terrace'))`, past, yesterday)
	seed(t, e, `INSERT INTO tb_area_holds (enquiry_id, day, all_areas) VALUES ($1, '2099-03-01', true)`, future)
	batches("area_holds", dropPastHoldsSQL, batchSize)
	if n := count(t, e, `SELECT count(*) FROM tb_area_holds WHERE enquiry_id = $1`, past); n != 0 {
		t.Error("a hold two days past stayed")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_area_holds WHERE enquiry_id IN ($1, $2)`, yesterday, future); n != 2 {
		t.Errorf("holds kept = %d, want yesterday's and the future one", n)
	}
	if err := maintain(); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_area_holds`); n != 2 {
		t.Errorf("maintain changed the holds: %d", n)
	}
}

package main

import "testing"

func enquiryFixture() enquiryIn {
	return enquiryIn{Day: civilDate{2027, 1, 15}, Time: "19:30", Party: 12,
		Space: spaceView{Slug: "the-cellar", Name: "The Cellar", AreaCode: "cellar", Exclusive: true}, HasSpace: true,
		Occasion: "Birthday", Budget: "60", Name: "Ada Lovelace", Email: "Ada@Example.com", Phone: "+351 912 345 678", Notes: "Cake"}
}

func TestEnquiryStoredPG(t *testing.T) {
	e := openPG(t)
	id, outcome, err := insertEnquiry(enquiryFixture())
	if err != nil || outcome != "stored" || id < 1 {
		t.Fatalf("insertEnquiry = %d, %q, %v", id, outcome, err)
	}
	var row struct {
		Status, Day, AtTime, SpaceSlug, SpaceName, AreaCode, Occasion, Budget, Name, Email, Phone, Notes string
		Party                                                                                            int
		Exclusive, OwnerMailed, GuestMailed                                                              bool
	}
	if err := dbJSON(`SELECT to_jsonb(r) FROM (SELECT status AS "Status", day::text AS "Day", at_time AS "AtTime", party AS "Party",
		space_slug AS "SpaceSlug", space_name AS "SpaceName", area_code AS "AreaCode", exclusive AS "Exclusive", occasion AS "Occasion",
		budget AS "Budget", name AS "Name", email AS "Email", phone AS "Phone", notes AS "Notes", owner_mailed AS "OwnerMailed",
		guest_mailed AS "GuestMailed" FROM tb_enquiries WHERE id = $1) r`, &row, id); err != nil {
		t.Fatal(err)
	}
	want := row
	want.Status, want.Day, want.AtTime, want.Party = "new", "2027-01-15", "19:30", 12
	want.SpaceSlug, want.SpaceName, want.AreaCode, want.Exclusive = "the-cellar", "The Cellar", "cellar", true
	want.Occasion, want.Budget, want.Name, want.Email, want.Phone, want.Notes = "Birthday", "60", "Ada Lovelace", "ada@example.com", "+351 912 345 678", "Cake"
	if row != want {
		t.Errorf("row = %+v, want %+v", row, want)
	}
	if err := dbExec(markMailedSQL, id, true, false); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_enquiries WHERE owner_mailed AND NOT guest_mailed`); n != 1 {
		t.Errorf("mail flags not stored: %d", n)
	}
}

func TestEnquiryEmailCapPG(t *testing.T) {
	e := openPG(t)
	for i := 0; i < maxEnquiriesPerEmailDay; i++ {
		if _, outcome, err := insertEnquiry(enquiryFixture()); err != nil || outcome != "stored" {
			t.Fatalf("enquiry %d: %q, %v", i+1, outcome, err)
		}
	}
	id, outcome, err := insertEnquiry(enquiryFixture())
	if err != nil || outcome != "limit" || id != 0 {
		t.Errorf("4th enquiry = %d, %q, %v; want limit", id, outcome, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_enquiries`); n != 3 {
		t.Errorf("%d rows, want 3", n)
	}
	other := enquiryFixture()
	other.Email = "grace@example.com"
	if _, outcome, _ := insertEnquiry(other); outcome != "stored" {
		t.Errorf("another email = %q, want stored", outcome)
	}
}

func TestEnquiryHourCapPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO tb_enquiries (day, party, name, email) SELECT current_date + 30, 10, 'G', 'g' || g || '@example.com' FROM generate_series(1, $1::int) g`, maxEnquiriesPerHour)
	id, outcome, err := insertEnquiry(enquiryFixture())
	if err != nil || outcome != "busy" || id != 0 {
		t.Errorf("enquiry past the hour cap = %d, %q, %v; want busy", id, outcome, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_enquiries`); n != int64(maxEnquiriesPerHour) {
		t.Errorf("%d rows, want %d", n, maxEnquiriesPerHour)
	}
}

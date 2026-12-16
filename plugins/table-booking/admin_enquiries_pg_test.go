package main

import (
	"net/http"
	"strconv"
	"testing"
	"time"
)

// seedEnquiry stores one enquiry and returns its id.
func seedEnquiry(t *testing.T, e *pgEnvT, status, day, area string, exclusive bool) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO tb_enquiries (status, day, party, area_code, exclusive, space_name, name, email, notes)
		VALUES ($1, $2::date, 12, $3, $4, 'The Cellar', 'Ada', 'ada@example.com', 'Cake')`, status, day, area, exclusive)
	var id int64
	if err := dbJSON(`SELECT to_jsonb(max(id)) FROM tb_enquiries`, &id); err != nil {
		t.Fatal(err)
	}
	return id
}

func idPath(id int64) map[string]string {
	return map[string]string{"id": strconv.FormatInt(id, 10)}
}

func TestReplyStoredAndRepliedPG(t *testing.T) {
	e := openPG(t)
	e.settings = `{"contact_email":"hello@restaurant.example"}`
	id := seedEnquiry(t, e, "new", "2027-01-15", "", false)
	code, body := adminPost(t, enquiryReplyPattern, idPath(id), asEditor, `{"text":"We have room."}`)
	if code != http.StatusOK || body["status"] != "replied" {
		t.Fatalf("got %d %v", code, body)
	}
	var row struct {
		Status  string `json:"status"`
		Replies []struct {
			Role, Text string
		} `json:"replies"`
	}
	if err := dbJSON(`SELECT to_jsonb(r) FROM (SELECT status, replies FROM tb_enquiries WHERE id = $1) r`, &row, id); err != nil {
		t.Fatal(err)
	}
	if row.Status != "replied" || len(row.Replies) != 1 || row.Replies[0].Role != "editor" || row.Replies[0].Text != "We have room." {
		t.Errorf("row = %+v", row)
	}
	if len(e.mails) != 1 || e.mails[0].To[0] != "ada@example.com" {
		t.Errorf("mails = %+v", e.mails)
	}
	// Twenty replies are the most.
	seed(t, e, `UPDATE tb_enquiries SET replies = (SELECT jsonb_agg(jsonb_build_object('at', now(), 'role', 'owner', 'text', 'x')) FROM generate_series(1, 20)) WHERE id = $1`, id)
	if code, _ := adminPost(t, enquiryReplyPattern, idPath(id), asOwner, `{"text":"One more"}`); code != http.StatusConflict {
		t.Errorf("the 21st reply got %d", code)
	}
	if code, _ := adminPost(t, enquiryReplyPattern, idPath(id+99), asOwner, `{"text":"Hi"}`); code != http.StatusNotFound {
		t.Errorf("unknown id got %d", code)
	}
}

func TestBookedCreatesHoldPG(t *testing.T) {
	e := openPG(t)
	seedVenue(t, e, 2)
	area := seedEnquiry(t, e, "replied", "2027-01-15", "terrace", false)
	code, body := adminPost(t, enquiryStatusPatt, idPath(area), asEditor, `{"status":"booked"}`)
	if code != http.StatusOK || body["hold"] != true {
		t.Fatalf("space area: %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_area_holds h JOIN tb_areas a ON a.id = h.area_id WHERE h.enquiry_id = $1 AND a.code = 'terrace' AND NOT h.all_areas AND h.day = '2027-01-15'`, area); n != 1 {
		t.Errorf("area hold rows = %d", n)
	}
	if code, _ := adminPost(t, enquiryStatusPatt, idPath(area), asEditor, `{"status":"booked"}`); code != http.StatusConflict {
		t.Errorf("booking twice got %d", code)
	}

	all := seedEnquiry(t, e, "new", "2027-01-16", "terrace", true)
	if code, body := adminPost(t, enquiryStatusPatt, idPath(all), asOwner, `{"status":"booked"}`); code != http.StatusOK || body["hold"] != true {
		t.Fatalf("exclusive: %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_area_holds WHERE enquiry_id = $1 AND all_areas AND area_id IS NULL`, all); n != 1 {
		t.Errorf("all-areas hold rows = %d", n)
	}

	none := seedEnquiry(t, e, "new", "2027-01-17", "", false)
	if code, body := adminPost(t, enquiryStatusPatt, idPath(none), asOwner, `{"status":"booked"}`); code != http.StatusOK || body["hold"] != false {
		t.Fatalf("no space: %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_area_holds WHERE enquiry_id = $1`, none); n != 0 {
		t.Errorf("hold rows without a space = %d", n)
	}

	// The staff override picks the area; an unknown one is refused and changes nothing.
	pick := seedEnquiry(t, e, "new", "2027-01-18", "", false)
	if code, _ := adminPost(t, enquiryStatusPatt, idPath(pick), asOwner, `{"status":"booked","area_id":999999}`); code != http.StatusBadRequest {
		t.Errorf("unknown area got %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_enquiries WHERE id = $1 AND status = 'new'`, pick); n != 1 {
		t.Error("a refused area changed the enquiry")
	}
	if code, body := adminPost(t, enquiryStatusPatt, idPath(pick), asOwner, `{"status":"booked","area_id":`+strconv.FormatInt(areaID(t, e, "inside"), 10)+`}`); code != http.StatusOK || body["hold"] != true {
		t.Fatalf("override: %d %v", code, body)
	}
}

func areaID(t *testing.T, e *pgEnvT, code string) int64 {
	t.Helper()
	var id int64
	if err := dbJSON(`SELECT to_jsonb(id) FROM tb_areas WHERE code = $1`, &id, code); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestLostReleasesHoldPG(t *testing.T) {
	e := openPG(t)
	seedVenue(t, e, 2)
	id := seedEnquiry(t, e, "new", "2027-01-15", "terrace", false)
	if code, _ := adminPost(t, enquiryStatusPatt, idPath(id), asOwner, `{"status":"booked"}`); code != http.StatusOK {
		t.Fatal(code)
	}
	if code, body := adminPost(t, enquiryStatusPatt, idPath(id), asEditor, `{"status":"lost"}`); code != http.StatusOK || body["status"] != "lost" {
		t.Fatalf("lost: %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_area_holds WHERE enquiry_id = $1`, id); n != 0 {
		t.Errorf("hold rows after lost = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_enquiries WHERE id = $1 AND status = 'lost'`, id); n != 1 {
		t.Error("status not lost")
	}
	if code, _ := adminPost(t, enquiryStatusPatt, idPath(id+99), asOwner, `{"status":"lost"}`); code != http.StatusNotFound {
		t.Errorf("unknown id got %d", code)
	}
}

func TestListColumnsPG(t *testing.T) {
	e := openPG(t)
	seedVenue(t, e, 1)
	setNow(t, time.Now())
	open := seedEnquiry(t, e, "new", "2099-01-15", "terrace", false)
	seedEnquiry(t, e, "booked", "2099-01-16", "", false)
	seedEnquiry(t, e, "lost", "2099-01-17", "", false)
	last := seedEnquiry(t, e, "lost", "2099-01-18", "", false)
	seed(t, e, `UPDATE tb_enquiries SET updated_at = date_trunc('month', now()) - interval '1 day' WHERE id = $1`, last)
	gone := seedEnquiry(t, e, "new", "2099-01-19", "", false)
	seed(t, e, `UPDATE tb_enquiries SET anonymised_at = now(), name = '' WHERE id = $1`, gone)
	old := seedEnquiry(t, e, "booked", "2020-01-19", "", false)
	_ = old
	seed(t, e, `INSERT INTO tb_area_holds (enquiry_id, day, area_id) VALUES ($1, '2099-01-15', (SELECT id FROM tb_areas WHERE code = 'terrace'))`, open)

	code, body := adminGet(t, enquiriesPattern, asEditor, nil)
	if code != http.StatusOK {
		t.Fatalf("got %d", code)
	}
	rows, _ := body["enquiries"].([]any)
	if len(rows) != 3 {
		t.Fatalf("%d cards, want new + booked + this month's lost", len(rows))
	}
	first, _ := rows[0].(map[string]any)
	if first["status"] != "new" || first["hold"] != true || first["name"] != "Ada" || first["space_name"] != "The Cellar" || first["day"] != "2099-01-15" {
		t.Errorf("first card = %v", first)
	}
	for _, k := range []string{"id", "at_time", "party", "exclusive", "occasion", "budget", "email", "phone", "notes", "replies", "deposit_cents", "currency", "owner_mailed", "guest_mailed", "created_at"} {
		if _, ok := first[k]; !ok {
			t.Errorf("card has no %q", k)
		}
	}
	if body["lost_this_month"] != float64(1) {
		t.Errorf("lost_this_month = %v", body["lost_this_month"])
	}
	if areas, _ := body["areas"].([]any); len(areas) != 2 {
		t.Errorf("areas = %v", body["areas"])
	}
}

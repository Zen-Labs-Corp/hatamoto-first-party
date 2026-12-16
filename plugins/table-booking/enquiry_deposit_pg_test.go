package main

import (
	"net/http"
	"strconv"
	"testing"
)

type enquiryPayRow struct {
	ID        int64   `json:"id"`
	Status    string  `json:"status"`
	Kind      string  `json:"kind"`
	Booking   *int64  `json:"booking_id"`
	Amount    int64   `json:"amount_cents"`
	Currency  string  `json:"currency"`
	Session   *string `json:"stripe_session_id"`
	URL       *string `json:"checkout_url"`
	ExpiresAt *string `json:"session_expires_at"`
}

func enquiryPayRows(t *testing.T, id int64) []enquiryPayRow {
	t.Helper()
	var rows []enquiryPayRow
	if err := dbJSON(`SELECT COALESCE(jsonb_agg(to_jsonb(p) ORDER BY id), '[]'::jsonb) FROM tb_payments p WHERE enquiry_id = $1`, &rows, id); err != nil {
		t.Fatal(err)
	}
	return rows
}

func depositEnv(t *testing.T) (*pgEnvT, *fakeStripe) {
	t.Helper()
	e := openPG(t)
	f := withFakeStripe(t, e)
	seedVenue(t, e, 2)
	return e, f
}

func TestDepositRowAndStatusPG(t *testing.T) {
	e, f := depositEnv(t)
	id := seedEnquiry(t, e, "replied", "2099-01-15", "terrace", false)
	code, body := adminPost(t, depositPattern, idPath(id), asEditor, `{"amount_cents":20000}`)
	if code != http.StatusOK || body["status"] != "deposit_requested" {
		t.Fatalf("got %d %v", code, body)
	}
	rows := enquiryPayRows(t, id)
	if len(rows) != 1 {
		t.Fatalf("%d rows", len(rows))
	}
	r := rows[0]
	if r.Kind != "enquiry" || r.Booking != nil || r.Status != "pending" || r.Amount != 20000 || r.Currency != "EUR" || r.Session == nil || r.URL == nil || r.ExpiresAt == nil {
		t.Errorf("row %+v", r)
	}
	site, _ := installID()
	reqs := f.calls("POST /v1/checkout/sessions")
	if len(reqs) != 1 || reqs[0].Idem != "tb-"+site+"-enquiry-"+strconv.FormatInt(r.ID, 10)+"-0" || reqs[0].Form.Get("metadata[tb_site]") != site {
		t.Errorf("session calls %+v", reqs)
	}
	var row struct {
		Status      string `json:"status"`
		Deposit     int64  `json:"deposit_cents"`
		Currency    string `json:"currency"`
		HoldAreaID  int64  `json:"hold_area_id"`
		HoldAll     bool   `json:"hold_all"`
		AreaMatches bool   `json:"area_matches"`
	}
	if err := dbJSON(`SELECT to_jsonb(r) FROM (SELECT status, deposit_cents, currency, hold_area_id, hold_all,
		hold_area_id = (SELECT id FROM tb_areas WHERE code = 'terrace') AS area_matches FROM tb_enquiries WHERE id = $1) r`, &row, id); err != nil {
		t.Fatal(err)
	}
	if row.Status != "deposit_requested" || row.Deposit != 20000 || row.Currency != "EUR" || row.HoldAll || !row.AreaMatches {
		t.Errorf("enquiry %+v", row)
	}
	if len(e.mails) != 1 || e.mails[0].To[0] != "ada@example.com" {
		t.Errorf("mails %+v", e.mails)
	}
	// The list shows the payment and that deposits are ready.
	_, list := adminGet(t, enquiriesPattern, asOwner, nil)
	cards, _ := list["enquiries"].([]any)
	card, _ := cards[0].(map[string]any)
	pay, _ := card["payment"].(map[string]any)
	if list["deposits_ready"] != true || pay["status"] != "pending" || pay["amount_cents"] != float64(20000) {
		t.Errorf("list: ready %v, payment %v", list["deposits_ready"], card["payment"])
	}
}

func TestSecondRequestExpiresFirstPG(t *testing.T) {
	e, f := depositEnv(t)
	id := seedEnquiry(t, e, "new", "2099-01-15", "", false)
	for _, amount := range []string{"20000", "30000"} {
		if code, _ := adminPost(t, depositPattern, idPath(id), asOwner, `{"amount_cents":`+amount+`}`); code != http.StatusOK {
			t.Fatalf("deposit %s got %d", amount, code)
		}
	}
	rows := enquiryPayRows(t, id)
	if len(rows) != 2 || rows[0].Status != "expired" || rows[1].Status != "pending" || rows[1].Amount != 30000 {
		t.Fatalf("rows %+v", rows)
	}
	exp := f.calls("POST /v1/checkout/sessions/" + *rows[0].Session + "/expire")
	if len(exp) != 1 {
		t.Errorf("%d expire calls for the first session", len(exp))
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE enquiry_id = $1 AND status = 'pending'`, id); n != 1 {
		t.Errorf("%d pending rows", n)
	}
}

func TestDepositPastDateRefusedPG(t *testing.T) {
	e, f := depositEnv(t)
	id := seedEnquiry(t, e, "new", "2020-01-15", "", false)
	if code, _ := adminPost(t, depositPattern, idPath(id), asOwner, `{"amount_cents":20000}`); code != http.StatusConflict {
		t.Errorf("past date got %d", code)
	}
	booked := seedEnquiry(t, e, "booked", "2099-01-15", "", false)
	if code, _ := adminPost(t, depositPattern, idPath(booked), asOwner, `{"amount_cents":20000}`); code != http.StatusConflict {
		t.Errorf("booked got %d", code)
	}
	if code, _ := adminPost(t, depositPattern, idPath(booked+99), asOwner, `{"amount_cents":20000}`); code != http.StatusNotFound {
		t.Errorf("unknown got %d", code)
	}
	open := seedEnquiry(t, e, "new", "2099-01-16", "", false)
	if code, _ := adminPost(t, depositPattern, idPath(open), asOwner, `{"amount_cents":20000,"area_id":999999}`); code != http.StatusBadRequest {
		t.Errorf("unknown area got %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments`); n != 0 || f.total() != 0 || len(e.mails) != 0 {
		t.Errorf("%d rows, %d provider calls, %d mails for refused requests", n, f.total(), len(e.mails))
	}
}

func TestLostExpiresPendingPG(t *testing.T) {
	e, f := depositEnv(t)
	id := seedEnquiry(t, e, "new", "2099-01-15", "", false)
	if code, _ := adminPost(t, depositPattern, idPath(id), asOwner, `{"amount_cents":20000}`); code != http.StatusOK {
		t.Fatal(code)
	}
	if code, body := adminPost(t, enquiryStatusPatt, idPath(id), asEditor, `{"status":"lost"}`); code != http.StatusOK || body["status"] != "lost" {
		t.Fatalf("lost: %d %v", code, body)
	}
	rows := enquiryPayRows(t, id)
	if len(rows) != 1 || rows[0].Status != "expired" {
		t.Fatalf("rows %+v", rows)
	}
	if exp := f.calls("POST /v1/checkout/sessions/" + *rows[0].Session + "/expire"); len(exp) != 1 {
		t.Errorf("%d expire calls", len(exp))
	}
}

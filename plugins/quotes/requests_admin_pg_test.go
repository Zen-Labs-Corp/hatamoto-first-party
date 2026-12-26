package main

import "testing"

// seedAsking inserts a request that asks for a date, with a status.
func seedAsking(t *testing.T, e *pgEnvT, id int, date, status string) {
	t.Helper()
	seed(t, e, `INSERT INTO customers (name, email, email_key) VALUES ('C', $1::text, $1::text)`, itoa(id)+"@example.com")
	seed(t, e, `INSERT INTO requests (id, form_id, form_slug, submission_id, customer_id, status, submitted_at, asked_date, resource)
		SELECT $1::int, 'f', 'enquiry', 's' || $1::text, id, $3::text, now(), NULLIF($2::text, '')::date, 'north hall'
		FROM customers WHERE email_key = $4::text`, id, date, status, itoa(id)+"@example.com")
}

func TestPGInboxClash(t *testing.T) {
	e := openPG(t)
	seedAsking(t, e, 1, "2027-06-12", "new")
	seedAsking(t, e, 2, "2027-06-12", "quoted")
	seedAsking(t, e, 3, "2027-06-12", "lost")
	seedAsking(t, e, 4, "2027-06-12", "done")
	seedAsking(t, e, 5, "2027-07-03", "new")

	clash := func(status string) map[int]float64 {
		r := req(editor, "", "")
		r.Query["status"] = []string{status}
		out := map[int]float64{}
		for _, it := range replyMap(t, serveInbox(r))["items"].([]any) {
			m := it.(map[string]any)
			out[int(m["id"].(float64))] = m["clash"].(float64)
		}
		return out
	}
	if got := clash("new"); got[1] != 2 || got[5] != 1 {
		t.Errorf("new clash = %v, want 1 -> 2 and 5 -> 1", got)
	}
	if got := clash("quoted"); got[2] != 2 {
		t.Errorf("quoted clash = %v, want 2 -> 2", got)
	}
	if got := clash("lost"); got[3] != 0 {
		t.Errorf("lost clash = %v, want 3 -> 0", got)
	}
	if got := clash("done"); got[4] != 0 {
		t.Errorf("done clash = %v, want 4 -> 0", got)
	}
	d := replyMap(t, serveRequest(req(editor, "1", "")))
	if d["clash"] != 2.0 || d["asked_date"] != "2027-06-12" || d["resource"] != "north hall" {
		t.Errorf("detail = %v", d)
	}
}

func TestPGInboxMatchesTheSpace(t *testing.T) {
	e := openPG(t)
	e.settings = `{"resource_type":"room"}`
	seedAsking(t, e, 1, "2027-06-12", "new")
	base := e.host
	callHost = func(fn string, args, out any) error {
		if fn == "entities.list" {
			return jsonInto(`{"items":[{"id":"e1","slug":"north-hall","name":"North Hall","status":"published","path":"/n","attributes":{}}],"next_cursor":""}`, out)
		}
		return base(fn, args, out)
	}
	it := replyMap(t, serveInbox(req(editor, "", "")))["items"].([]any)[0].(map[string]any)
	if it["resource_slug"] != "north-hall" || it["resource_name"] != "North Hall" {
		t.Fatalf("item = %v", it)
	}
	d := replyMap(t, serveRequest(req(editor, "1", "")))
	if d["resource_slug"] != "north-hall" || d["units_label"] != defaultUnitsLabel {
		t.Fatalf("detail = %v", d)
	}
	if d["hold_on_send"] != true || d["hold_days"] != 7.0 || d["has_date"] != false {
		t.Fatalf("hold keys = %v", d)
	}
	seed(t, e, `INSERT INTO dates (resource, date, state, request_id, expires_at) VALUES ('north-hall', '2027-06-12', 'held', 1, now() + interval '2 days')`)
	if d = replyMap(t, serveRequest(req(editor, "1", ""))); d["has_date"] != true {
		t.Errorf("has_date = %v, want true", d["has_date"])
	}
	e.settings = `{"resource_type":"room","hold_on_send":false}`
	if d = replyMap(t, serveRequest(req(editor, "1", ""))); d["hold_on_send"] != false {
		t.Errorf("hold_on_send = %v, want false", d["hold_on_send"])
	}
	e.settings = `{}`
	if d = replyMap(t, serveRequest(req(editor, "1", ""))); d["hold_on_send"] != false {
		t.Errorf("dates off: hold_on_send = %v, want false", d["hold_on_send"])
	}
}

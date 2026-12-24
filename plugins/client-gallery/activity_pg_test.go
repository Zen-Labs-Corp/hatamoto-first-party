package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestPGActivity checks (A7) two entries of one email visitor on one day make one visit row and another day a second,
// a send, a single and a bundle download and the invite mail show with who, what and when newest first,
// mail events carry no address, and a download records the visitor's day.
func TestPGActivity(t *testing.T) {
	e := openPG(t)
	orig := now
	t.Cleanup(func() { now = orig })
	at := func(day, hour int) {
		now = func() time.Time { return time.Date(2026, 5, day, hour, 0, 0, 0, time.UTC) }
	}
	gid := seedLockGallery(t, e, "activity01")
	seed(t, e, `INSERT INTO cg_sets (gallery_id, folder, folder_key, set_key, label, position) VALUES ($1, 'f', 'fk-activity', 'party', 'Party', 0)`, gid)
	seed(t, e, `INSERT INTO cg_files (gallery_id, set_id, pos, media_id, filename) SELECT $1, id, 0, 'm1', 'IMG_0001.jpg' FROM cg_sets WHERE gallery_id = $1`, gid)

	tok1, tok2, tok3 := strings.Repeat("1", 64), strings.Repeat("2", 64), strings.Repeat("3", 64)
	at(2, 9)
	for _, tok := range []string{tok1, tok2} {
		if err := saveSession(tok, gid, "a@example.com", now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cg_visits WHERE gallery_id = $1`, gid); n != 1 {
		t.Fatalf("%d visit rows after two entries on one day, want 1", n)
	}
	at(3, 9)
	if err := saveSession(tok3, gid, "a@example.com", now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := saveSession(strings.Repeat("4", 64), gid, "", now().Add(time.Hour)); err != nil { // link entry: no visitor, no visit
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_visits WHERE gallery_id = $1`, gid); n != 2 {
		t.Fatalf("%d visit rows on two days, want 2", n)
	}

	vid := count(t, e, `SELECT id FROM cg_visitors WHERE gallery_id = $1`, gid)
	seed(t, e, `INSERT INTO cg_sends (gallery_id, visitor_id, pick_count, sent_at) VALUES ($1, $2, 3, '2026-05-03T10:00:00Z')`, gid, vid)
	seed(t, e, `INSERT INTO cg_downloads (gallery_id, visitor_id, media_id, bundle, what, size, at) VALUES
	  ($1, $2, 'm1', false, 'file', 'original', '2026-05-03T11:00:00Z')`, gid, vid)
	seed(t, e, `INSERT INTO cg_downloads (gallery_id, visitor_id, bundle, what, set_key, size, at) VALUES
	  ($1, $2, true, 'set', 'party', 'large', '2026-05-03T12:00:00Z')`, gid, vid)
	seed(t, e, `INSERT INTO cg_mail_log (gallery_id, kind, recipient_hash, sent_at) VALUES ($1, 'invite', 'hash-of-client', '2026-05-01T08:00:00Z')`, gid)
	seed(t, e, `INSERT INTO cg_mail_log (gallery_id, visitor_id, kind, recipient_hash, reminder_days, closes_on, sent_at) VALUES ($1, $2, 'reminder', 'hash-v', 7, '2026-05-09', '2026-05-02T08:00:00Z')`, gid, vid)
	seed(t, e, `INSERT INTO cg_mail_log (gallery_id, kind, recipient_hash, sent_at) VALUES ($1, 'picks_sent_owner', 'hash-o', '2026-05-03T10:00:00Z')`, gid)

	res, err := serve(activityReq(asOwner, idString(gid)))
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("activity = %d %v", res.Status, err)
	}
	var body struct {
		Events   []map[string]any `json:"events"`
		Visitors []map[string]any `json:"visitors"`
	}
	if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, ev := range body.Events {
		kinds = append(kinds, ev["kind"].(string)+":"+ev["at"].(string))
	}
	want := "download:2026-05-03T12:00:00Z send:2026-05-03T10:00:00Z visits:2026-05-03 mail:2026-05-02T08:00:00Z visits:2026-05-02 mail:2026-05-01T08:00:00Z"
	// the single download at 11:00 sits between the bundle and the send
	want = strings.Replace(want, " send:", " download:2026-05-03T11:00:00Z send:", 1)
	if got := strings.Join(kinds, " "); got != want {
		t.Errorf("events:\n got %s\nwant %s", got, want)
	}
	byAt := func(kind, at string) map[string]any {
		for _, ev := range body.Events {
			if ev["kind"] == kind && ev["at"] == at {
				return ev
			}
		}
		t.Fatalf("no %s event at %s", kind, at)
		return nil
	}
	if ev := byAt("download", "2026-05-03T11:00:00Z"); ev["what"] != "IMG_0001.jpg" || ev["who"] != "a@example.com" || ev["bundle"] != false || ev["size"] != "original" {
		t.Errorf("single download = %v", ev)
	}
	if ev := byAt("download", "2026-05-03T12:00:00Z"); ev["what"] != "set" || ev["set"] != "party" || ev["bundle"] != true {
		t.Errorf("bundle download = %v", ev)
	}
	if ev := byAt("send", "2026-05-03T10:00:00Z"); ev["n"] != float64(3) || ev["who"] != "a@example.com" {
		t.Errorf("send = %v", ev)
	}
	if ev := byAt("mail", "2026-05-01T08:00:00Z"); ev["who"] != "client" || ev["what"] != "invite" {
		t.Errorf("invite = %v", ev)
	}
	if ev := byAt("mail", "2026-05-02T08:00:00Z"); ev["who"] != "visitor" || ev["what"] != "reminder" {
		t.Errorf("reminder = %v", ev)
	}
	if ev := byAt("visits", "2026-05-03"); ev["n"] != float64(1) {
		t.Errorf("visits = %v", ev)
	}
	for _, ev := range body.Events {
		if ev["kind"] == "mail" && strings.Contains(res.Body, "hash-") {
			t.Error("a mail log hash reached the reply")
		}
		if ev["what"] == "picks_sent_owner" {
			t.Error("an owner mail is listed")
		}
	}
	if len(body.Visitors) != 1 || body.Visitors[0]["label"] != "a@example.com" {
		t.Errorf("visitors = %v", body.Visitors)
	}

	// A download records the visitor's day (fail open, one row per day).
	at(4, 9)
	for i := 0; i < 2; i++ {
		if err := dbExec(sqlVisit, gid, vid, today()); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cg_visits WHERE gallery_id = $1 AND day = '2026-05-04'`, gid); n != 1 {
		t.Errorf("%d visit rows for the download day, want 1", n)
	}
}

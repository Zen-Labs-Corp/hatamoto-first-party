package main

import (
	"strconv"
	"strings"
	"testing"
)

// TestPGOwnerPicksListsTheSentList checks the owner view holds exactly the sent visitor's picks, not another visitor's, and reopen works end to end.
func TestPGOwnerPicksListsTheSentList(t *testing.T) {
	e := openPG(t)
	gid := seedPickGallery(t, e, "ownerview1", "client@example.com", 5, 5)
	seed(t, e, `UPDATE cg_galleries SET client_name = 'Hartley Sam' WHERE id = $1`, gid)
	c := sessionFor(t, gid, "client@example.com")
	client := pickerFor(t, "ownerview1", c)
	guest := pickerFor(t, "ownerview1", sessionFor(t, gid, "guest@example.com"))
	pickSome(t, client, 2) // m0, m1
	if res, err := pickFile(guest, "m4", true); err != nil || !res.Changed {
		t.Fatalf("guest pick: %+v %v", res, err)
	}
	notePostTo(t, "ownerview1", "file=m1&note=Warmer%2C+please", c)

	p, err := loadOwnerPicks(gid)
	if err != nil || p == nil || p.Sent != nil || len(p.Rows) != 0 || !p.PicksOpen {
		t.Fatalf("before the send: %+v %v", p, err)
	}
	if l, err := sendPicks(client, "Ours"); err != nil || l == nil {
		t.Fatalf("send: %v %v", l, err)
	}
	code, body := adminRequest(t, picksAdminReq("GET", "/admin/galleries/{id}/picks", idString(gid), asOwner))
	if code != 200 || body["names"] != "F0.jpg\nF1.jpg" || body["filter"] != "F0 OR F1" || body["picks_open"] != false {
		t.Fatalf("view = %d %v", code, body)
	}
	if sent, _ := body["sent"].(map[string]any); sent["by"] != "client@example.com" || sent["count"] != float64(2) || sent["message"] != "Ours" {
		t.Errorf("sent = %v", body["sent"])
	}
	res, _ := serve(picksAdminReq("GET", "/admin/galleries/{id}/picks.csv", idString(gid), asOwner))
	if want := "file,set,note\nF0.jpg,main,\nF1.jpg,main,\"Warmer, please\"\n"; res.Body != want {
		t.Errorf("csv = %q", res.Body)
	}
	if strings.Contains(res.Body, "F4") {
		t.Error("the guest's pick is in the list")
	}

	// Reopen: the client can change the list again.
	if res, _ := pickFile(client, "m2", true); res.Changed {
		t.Fatal("pick before reopen")
	}
	if code, body := adminRequest(t, picksAdminReq("POST", "/admin/galleries/{id}/picks/reopen", idString(gid), asEditor)); code != 200 || body["ok"] != true {
		t.Fatalf("reopen = %d %v", code, body)
	}
	if res, _ := pickFile(client, "m2", true); !res.Changed {
		t.Error("pick after reopen refused")
	}
	if code, _ := adminRequest(t, picksAdminReq("POST", "/admin/galleries/{id}/picks/reopen", "999999", asOwner)); code != 404 {
		t.Errorf("reopen of an unknown gallery = %d", code)
	}
	// The view follows the list after reopen and shows the latest send.
	p, _ = loadOwnerPicks(gid)
	if p == nil || len(p.Rows) != 3 || !p.PicksOpen || p.Sent == nil || p.Sent.Count != 2 {
		t.Errorf("after reopen: %+v", p)
	}
}

// TestPGOwnerPicksLatestSend checks the second send, from another list of a password gallery after reopen, is the one shown.
func TestPGOwnerPicksLatestSend(t *testing.T) {
	e := openPG(t)
	gid := seedLockGallery(t, e, "ownerview2")
	seedFiles(t, e, gid, "main", 0, 4)
	a := pickerFor(t, "ownerview2", sessionFor(t, gid, ""))
	b := pickerFor(t, "ownerview2", sessionFor(t, gid, ""))
	pickSome(t, a, 1)
	pickSome(t, b, 3)
	if l, _ := sendPicks(a, "first"); l == nil {
		t.Fatal("first send")
	}
	seed(t, e, `UPDATE cg_galleries SET picks_open = true WHERE id = $1`, gid)
	if l, _ := sendPicks(b, "second"); l == nil {
		t.Fatal("second send")
	}
	p, err := loadOwnerPicks(gid)
	if err != nil || p == nil || p.Sent == nil || p.Sent.Message != "second" || len(p.Rows) != 3 {
		t.Fatalf("latest send: %+v %v", p, err)
	}
	if p.Sent.By != "A visitor" {
		t.Errorf("by = %q for a visitor without an email or client name", p.Sent.By)
	}
	seed(t, e, `UPDATE cg_galleries SET client_name = 'Hartley Sam' WHERE id = $1`, gid)
	if p, _ = loadOwnerPicks(gid); p.Sent.By != "Hartley Sam" {
		t.Errorf("by = %q, want the client name", p.Sent.By)
	}
}

// idString is the id as a path value.
func idString(id int64) string { return strconv.FormatInt(id, 10) }

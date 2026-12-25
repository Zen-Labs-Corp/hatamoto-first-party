package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPGCalFeed(t *testing.T) {
	e := openPG(t)
	e.settings = `{"resource_type":"room"}`
	seedResources(t, e)
	reqs := seedRequests(t, e, 2)
	s := guardSettings()
	day := guardDay(3)
	if ok, err := placeHold(s, "hall", day, reqs[0], 1, time.Now().Add(72*time.Hour)); err != nil || !ok {
		t.Fatalf("hold = %v, %v", ok, err)
	}
	if ok, err := placeHold(s, "bar", guardDay(5), reqs[1], 1, time.Now().Add(72*time.Hour)); err != nil || !ok {
		t.Fatalf("hold = %v, %v", ok, err)
	}

	link := func(resource string) string {
		m := adminJSON(t, "POST", "/admin/cal/rotate", `{"resource":"`+resource+`"}`, nil, "", http.StatusOK)
		u, _ := m["url"].(string)
		i := strings.LastIndex(u, "/cal/")
		if i < 0 {
			t.Fatalf("url = %q", u)
		}
		return strings.TrimSuffix(u[i+len("/cal/"):], ".ics")
	}
	get := func(file string) (int, string, map[string]string) {
		resp, err := serve(feedReq(file + ".ics"))
		if err != nil {
			t.Fatal(err)
		}
		return resp.Status, resp.Body, resp.Headers
	}

	all := link("")
	code, body, h := get(all)
	if code != http.StatusOK || !strings.HasPrefix(h["Content-Type"], "text/calendar") || h["Cache-Control"] != "no-store" {
		t.Fatalf("all feed = %d %v", code, h)
	}
	if !strings.Contains(body, "Held to ") || !strings.Contains(body, "Priya Shah") || strings.Contains(body, "Blocked") {
		t.Errorf("all feed:\n%s", body)
	}
	if strings.Count(body, "BEGIN:VEVENT") != 2 {
		t.Errorf("all feed has %d events, want the 2 holds (no covered rows)", strings.Count(body, "BEGIN:VEVENT"))
	}

	one := link("lawn")
	_, body, _ = get(one)
	if !strings.Contains(body, "Blocked (Lawn)") || strings.Count(body, "BEGIN:VEVENT") != 1 {
		t.Errorf("lawn feed:\n%s", body)
	}

	// Rotating replaces the old link.
	next := link("")
	if next == all {
		t.Fatal("rotate gave the same token")
	}
	if code, _, _ := get(all); code != http.StatusNotFound {
		t.Errorf("old link = %d, want 404", code)
	}
	if code, _, _ := get(next); code != http.StatusOK {
		t.Errorf("new link = %d, want 200", code)
	}
	if code, _, _ := get(newToken()); code != http.StatusNotFound {
		t.Errorf("unknown token = %d, want 404", code)
	}
	if n := count(t, e, `SELECT count(*) FROM cal_tokens`); n != 2 {
		t.Errorf("tokens = %d, want one per scope", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cal_tokens WHERE token_hash = $1`, hashToken(next)); n != 1 {
		t.Error("the hash of the token is not stored")
	}
}

func TestPGCalRotateUnknownResource(t *testing.T) {
	e := openPG(t)
	e.settings = `{"resource_type":"room"}`
	seedResources(t, e)
	resp, _ := serve(adminReq("POST", "/admin/cal/rotate", `{"resource":"ghost"}`, nil))
	if resp.Status != http.StatusBadRequest {
		t.Errorf("unknown resource = %d %s", resp.Status, resp.Body)
	}
}

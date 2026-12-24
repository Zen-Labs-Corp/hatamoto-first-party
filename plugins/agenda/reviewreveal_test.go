package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func reveal(body string, u *sdk.HTTPUser) sdk.HTTPResponse {
	res, _ := serve(postJSON("/admin/reveal", u, body))
	return res
}

func TestRevealByOwner(t *testing.T) {
	h := newWriteHost(t, reviewSettings, `{"revealed_by":"owner1","revealed_at":"2027-02-10T06:30:00Z"}`)
	res := reveal(`{"proposal_id":7}`, ownerUser)
	if res.Status != 200 || !strings.Contains(res.Body, `"revealed_by":"owner1"`) || res.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("%d %s %v", res.Status, res.Body, res.Headers)
	}
	c := h.calls[len(h.calls)-1]
	for _, part := range []string{"ON CONFLICT (proposal_id) DO UPDATE", "COALESCE(decisions.revealed_by, EXCLUDED.revealed_by)", "COALESCE(decisions.revealed_at, EXCLUDED.revealed_at)"} {
		if !strings.Contains(c.sql, part) {
			t.Errorf("sql lacks %q", part)
		}
	}
	for _, bad := range []string{"speakers_map", "outcome", "decided_by", "decided_at"} {
		if strings.Contains(c.sql, bad) {
			t.Errorf("sql mentions %q", bad)
		}
	}
	if len(c.args) != 3 || c.args[0] != int64(7) || c.args[1] != "owner1" || c.args[2] != stamp(writeAt) {
		t.Errorf("args = %v", c.args)
	}
}

func TestRevealRefusals(t *testing.T) {
	h := newWriteHost(t, reviewSettings, `null`)
	for _, u := range []*sdk.HTTPUser{editor, {ID: "v", Role: "viewer"}, nil, {ID: "", Role: "owner"}} {
		if res := reveal(`{"proposal_id":7}`, u); res.Status != 403 {
			t.Errorf("%+v = %d", u, res.Status)
		}
	}
	for _, body := range []string{`{`, `{"proposal_id":0}`, `{"proposal_id":7,"x":1}`, `{"proposal_id":7} {}`} {
		if res := reveal(body, ownerUser); res.Status != 400 {
			t.Errorf("%q = %d", body, res.Status)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("SQL issued: %v", h.calls)
	}
	if res := reveal(`{"proposal_id":7}`, ownerUser); res.Status != 404 {
		t.Errorf("no row = %d", res.Status)
	}
	h.err = errors.New("pq: secret relation decisions")
	res := reveal(`{"proposal_id":7}`, ownerUser)
	if res.Status != 503 || strings.Contains(res.Body, "secret") {
		t.Errorf("host error = %d %s", res.Status, res.Body)
	}
}

func TestRevealAcrossRoutes(t *testing.T) {
	h := newReviewHost(t, reviewSettings)
	h.revealed[1] = true
	list := call(t, adminReq("/admin/proposals", "/admin/proposals", editor, nil, nil)).Body
	if !strings.Contains(list, seedName) || strings.Contains(list, "Bob Example") {
		t.Errorf("list = %s", list)
	}
	d2 := call(t, detailReq("2", editor)).Body
	noSeed(t, "detail 2", d2)
	if strings.Contains(d2, `"speaker"`) {
		t.Errorf("detail 2 has a speaker block: %s", d2)
	}
	csvBody := call(t, csvReq(editor)).Body
	if strings.Contains(csvBody, seedName) || strings.Contains(csvBody, "Bob Example") {
		t.Errorf("csv = %s", csvBody)
	}
	h.assertGated(true)
}

func TestRevealResponseHasNoSpeaker(t *testing.T) {
	newWriteHost(t, reviewSettings, `{"revealed_by":"owner1","revealed_at":"2027-02-10T06:30:00Z"}`)
	noSeed(t, "reveal response", reveal(`{"proposal_id":7}`, ownerUser).Body)
}

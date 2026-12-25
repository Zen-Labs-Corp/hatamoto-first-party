package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const decisionFound = `{"found":true,"changed":true,"needs_confirm":false}`

// decideHost is a write host that also answers the call page lookup, so the
// reply's no_origin flag is under the test's control.
func decideHost(t *testing.T, reply, siteURL string) *writeHost {
	t.Helper()
	h := newWriteHost(t, `{"site_url":"`+siteURL+`"}`, reply)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesGet {
			return errors.New("no page")
		}
		return inner(fn, args, out)
	}
	return h
}

func decide(body string, u *sdk.HTTPUser) sdk.HTTPResponse {
	res, _ := serve(postJSON("/admin/decision", u, body))
	return res
}

func TestDecisionEditorForbidden(t *testing.T) {
	h := decideHost(t, decisionFound, "")
	if res := decide(`{"proposal_id":7,"outcome":"accepted"}`, editor); res.Status != 403 {
		t.Errorf("editor = %d", res.Status)
	}
	if len(h.calls) != 0 {
		t.Errorf("SQL issued: %v", h.calls)
	}
}

func TestDecisionAnonymousForbidden(t *testing.T) {
	h := decideHost(t, decisionFound, "")
	for _, u := range []*sdk.HTTPUser{nil, {ID: "", Role: "owner"}, {ID: "v", Role: "viewer"}} {
		if res := decide(`{"proposal_id":7,"outcome":"accepted"}`, u); res.Status != 403 {
			t.Errorf("%+v = %d", u, res.Status)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("SQL issued: %v", h.calls)
	}
}

func TestDecisionBadOutcome(t *testing.T) {
	h := decideHost(t, decisionFound, "")
	for _, o := range []string{"", "confirmed", "withdrawn", "ACCEPTED", "accepted "} {
		if res := decide(`{"proposal_id":7,"outcome":"`+o+`"}`, ownerUser); res.Status != 400 {
			t.Errorf("outcome %q = %d", o, res.Status)
		}
	}
	if res := decide(`{"proposal_id":0,"outcome":"accepted"}`, ownerUser); res.Status != 400 {
		t.Errorf("id 0 = %d", res.Status)
	}
	if len(h.calls) != 0 {
		t.Errorf("SQL issued: %v", h.calls)
	}
}

func TestDecisionUnknownKeys(t *testing.T) {
	h := decideHost(t, decisionFound, "")
	for _, body := range []string{`{"proposal_id":7,"outcome":"accepted","x":1}`, `{`, `{"proposal_id":7,"outcome":"accepted"} {}`} {
		if res := decide(body, ownerUser); res.Status != 400 {
			t.Errorf("%q = %d", body, res.Status)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("SQL issued: %v", h.calls)
	}
}

func TestDecisionNeedsConfirm(t *testing.T) {
	decideHost(t, `{"found":true,"changed":false,"needs_confirm":true}`, "https://example.org")
	res := decide(`{"proposal_id":7,"outcome":"declined"}`, ownerUser)
	if res.Status != 200 || !strings.Contains(res.Body, `"needs_confirm":true`) || !strings.Contains(res.Body, `"ok":false`) {
		t.Errorf("%d %s", res.Status, res.Body)
	}
}

func TestDecisionChangedReply(t *testing.T) {
	decideHost(t, decisionFound, "")
	res := decide(`{"proposal_id":7,"outcome":"waitlisted"}`, ownerUser)
	for _, want := range []string{`"ok":true`, `"changed":true`, `"outcome":"waitlisted"`, `"no_origin":true`} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("body lacks %s: %s", want, res.Body)
		}
	}
	decideHost(t, `{"found":true,"changed":false,"needs_confirm":false}`, "https://example.org")
	res = decide(`{"proposal_id":7,"outcome":"waitlisted"}`, ownerUser)
	if !strings.Contains(res.Body, `"changed":false`) || !strings.Contains(res.Body, `"no_origin":false`) {
		t.Errorf("unchanged reply = %s", res.Body)
	}
	decideHost(t, `{"found":false}`, "")
	if res := decide(`{"proposal_id":7,"outcome":"waitlisted"}`, ownerUser); res.Status != 404 {
		t.Errorf("gone = %d", res.Status)
	}
	h := decideHost(t, decisionFound, "")
	h.err = errors.New("pq: secret relation decisions")
	res = decide(`{"proposal_id":7,"outcome":"waitlisted"}`, ownerUser)
	if res.Status != 503 || strings.Contains(res.Body, "secret") {
		t.Errorf("host error = %d %s", res.Status, res.Body)
	}
}

func TestDecisionPassesConfirmArg(t *testing.T) {
	h := decideHost(t, decisionFound, "")
	decide(`{"proposal_id":7,"outcome":"accepted","confirm":true}`, ownerUser)
	decide(`{"proposal_id":7,"outcome":"accepted"}`, ownerUser)
	if len(h.calls) != 2 {
		t.Fatalf("calls = %d", len(h.calls))
	}
	a := h.calls[0].args
	if len(a) != 5 || a[0] != int64(7) || a[1] != "accepted" || a[2] != "owner1" || a[3] != stamp(writeAt) || a[4] != true {
		t.Errorf("args = %v", a)
	}
	if h.calls[1].args[4] != false {
		t.Errorf("confirm default = %v", h.calls[1].args[4])
	}
}

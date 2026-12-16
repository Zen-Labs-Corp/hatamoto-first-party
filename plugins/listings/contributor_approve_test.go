package main

import (
	"errors"
	"testing"
)

func TestApproveSQLPassesTheHostGuard(t *testing.T) {
	for _, q := range []string{approveSQL, revokeSQL, resyncSQL, hasApprovedSQL, managersSQL} {
		assertGuardWords(t, q)
	}
}

func TestApproveClaimAnswers(t *testing.T) {
	cases := []struct {
		cell             string
		ok, full, failed bool
	}{
		{`{"ok":true,"claim":true,"free":true}`, true, false, false},
		{`{"ok":false,"claim":true,"free":false}`, false, true, false},
		{`{"ok":false,"claim":false,"free":true}`, false, false, false},
		{`{"ok":false,"claim":false,"free":false}`, false, false, false}, // claim gone: not "full"
	}
	for _, tc := range cases {
		h := newFakeHost(t)
		h.answer = func(call) (string, error) { return tc.cell, nil }
		ok, full, err := approveClaim(5, 3, "owner")
		if ok != tc.ok || full != tc.full || err != nil {
			t.Errorf("%s: got ok=%v full=%v err=%v", tc.cell, ok, full, err)
		}
		if len(h.dbCalls()) != 1 || h.dbCalls()[0].args[1] != 3 || h.dbCalls()[0].args[2] != "owner" {
			t.Errorf("%s: calls %+v", tc.cell, h.dbCalls())
		}
	}
}

func TestApproveClaimRetriesALostSlotThreeTimes(t *testing.T) {
	h := newFakeHost(t)
	n := 0
	h.answer = func(call) (string, error) {
		n++
		if n < 3 {
			return "", errors.New("duplicate key")
		}
		return `{"ok":true,"claim":true,"free":true}`, nil
	}
	if ok, _, err := approveClaim(1, 3, ""); !ok || err != nil || n != 3 {
		t.Errorf("ok=%v err=%v calls=%d", ok, err, n)
	}
	h2 := newFakeHost(t)
	h2.answer = func(call) (string, error) { return "", errors.New("duplicate key") }
	if ok, _, err := approveClaim(1, 3, ""); ok || err == nil || len(h2.dbCalls()) != 3 {
		t.Errorf("ok=%v err=%v calls=%d, want an error after 3 tries", ok, err, len(h2.dbCalls()))
	}
}

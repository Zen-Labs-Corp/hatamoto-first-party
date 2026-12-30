package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk/guest"
)

func purged(t *testing.T, ev purgedEvent) error {
	t.Helper()
	in, _ := json.Marshal(ev)
	_, err := guest.Handle(formSubmissionPurged.Export(), in)
	return err
}

func TestPurgeExportName(t *testing.T) {
	if got := formSubmissionPurged.Export(); got != "on_form_submission_purged" {
		t.Fatalf("export = %q", got)
	}
}

func TestPurgeDeletesRowsByFormAndIDs(t *testing.T) {
	h := newFakeHost(t)
	ev := purgedEvent{FormID: "f1", FormSlug: "listing-enquiry", SubmissionIDs: []string{"a", "b", "a", ""}, Reason: "purged"}
	for i := 0; i < 2; i++ { // the same event twice is harmless
		if err := purged(t, ev); err != nil {
			t.Fatal(err)
		}
	}
	dels := sweepCalls(h, "DELETE FROM lst_enquiries")
	if len(dels) != 2 {
		t.Fatalf("deletes = %d", len(dels))
	}
	if dels[0].args[0] != "listing-enquiry" || dels[0].args[1] != `["a","b"]` {
		t.Fatalf("args = %v", dels[0].args)
	}
	if !strings.Contains(dels[0].sql, "form_slug = $1") {
		t.Errorf("sql = %s", dels[0].sql)
	}
	assertGuardWords(t, dels[0].sql)
}

func TestPurgeCapsAndValidatesIDs(t *testing.T) {
	h := newFakeHost(t)
	var all []string
	for i := 0; i < maxPurgeIDs+10; i++ {
		all = append(all, fmt.Sprint("s", i))
	}
	all = append([]string{strings.Repeat("x", maxRefID+1)}, all...)
	if err := purged(t, purgedEvent{FormSlug: "enquiry", SubmissionIDs: all}); err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := json.Unmarshal([]byte(sweepCalls(h, "DELETE")[0].args[1].(string)), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != maxPurgeIDs || got[0] != "s0" {
		t.Fatalf("ids = %d, first %q", len(got), got[0])
	}
}

func TestPurgeIgnoresEmptyEvents(t *testing.T) {
	h := newFakeHost(t)
	for _, ev := range []purgedEvent{
		{FormSlug: "enquiry"},
		{SubmissionIDs: []string{"a"}},
		{FormSlug: strings.Repeat("f", maxRefID+1), SubmissionIDs: []string{"a"}},
	} {
		if err := purged(t, ev); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.calls) != 0 {
		t.Fatalf("db calls = %d", len(h.calls))
	}
}

func TestPurgeFailsOpenAndLogsNoSubmissionIDs(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errors.New("db down") }
	if err := purged(t, purgedEvent{FormSlug: "enquiry", SubmissionIDs: []string{"secret-id"}}); err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(h.logs) != 1 || strings.Contains(h.logs[0], "secret-id") {
		t.Fatalf("logs = %v", h.logs)
	}
}

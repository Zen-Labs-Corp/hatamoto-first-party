package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// hookCalls are the calls of the index upkeep: the outcome statements that
// follow a publish are left out.
func hookCalls(h *fakeHost) []call {
	var out []call
	for _, c := range h.calls {
		switch c.sql {
		case entryIndexedSQL, openSuggestionSQL, suggestionLiveSQL, linkSubmissionSQL, submissionClaimSQL, approveSQL, openUpdatesSQL, dropExpirySQL:
			continue
		}
		out = append(out, c)
	}
	return out
}

func sqlCalls(h *fakeHost, sql string) int {
	n := 0
	for _, c := range h.calls {
		if c.sql == sql {
			n++
		}
	}
	return n
}

func outcomeHost(t *testing.T, entity string, answer func(c call) (string, error)) *mailHost {
	m := newMailHost(t)
	m.entities = func(string, map[string]any) (string, error) { return entity, nil }
	m.answer = answer
	return m
}

const outcomeEntry = `{"id":"e1","schema_slug":"listing","name":"Corran & Daughters","status":"published","published_at":"2026-03-04T05:06:07Z","attributes":{"phone":"01632 960000","postcode":"AB1 2CD"}}`

func suggestionAnswer(fields string) func(call) (string, error) {
	return func(c call) (string, error) {
		switch c.sql {
		case entryIndexedSQL:
			return "true", nil
		case openSuggestionSQL:
			return `{"id":4,"fields":` + fields + `,"email":"owner@example.com"}`, nil
		}
		return "null", nil
	}
}

func TestSuggestionOutcomeLive(t *testing.T) {
	m := outcomeHost(t, outcomeEntry, suggestionAnswer(`{"phone":"01632 960000"}`))
	fire(t, sdk.EntityUpdated, event("e1", "listing", "published"))
	if sqlCalls(m.fakeHost, suggestionLiveSQL) != 1 || len(m.sent) != 1 || m.sent[0].To != "owner@example.com" ||
		!strings.Contains(m.sent[0].Subject, "are live") {
		t.Fatalf("calls %d sent %+v", sqlCalls(m.fakeHost, suggestionLiveSQL), m.sent)
	}

	m = outcomeHost(t, outcomeEntry, suggestionAnswer(`{"phone":"01632 960000","website":"https://example.com"}`))
	fire(t, sdk.EntityUpdated, event("e1", "listing", "published"))
	if sqlCalls(m.fakeHost, suggestionLiveSQL) != 0 || len(m.sent) != 0 {
		t.Fatalf("a field differs: sent %+v", m.sent)
	}

	m = outcomeHost(t, outcomeEntry, func(c call) (string, error) {
		if c.sql == openSuggestionSQL {
			return "", errTest
		}
		return "true", nil
	})
	fire(t, sdk.EntityUpdated, event("e1", "listing", "published"))
	if sqlCalls(m.fakeHost, suggestionLiveSQL) != 0 || len(m.sent) != 0 {
		t.Fatal("acted on a db error")
	}
	for _, l := range m.logs {
		if strings.Contains(l, errTest.Error()) {
			t.Errorf("log holds the error text: %q", l)
		}
	}
}

func linkAnswer(indexed bool, link string) func(call) (string, error) {
	return func(c call) (string, error) {
		switch c.sql {
		case entryIndexedSQL:
			if indexed {
				return "true", nil
			}
			return "false", nil
		case linkSubmissionSQL:
			return link, nil
		case submissionClaimSQL:
			return "9", nil
		case approveSQL:
			return `{"ok":true,"claim":true,"free":true}`, nil
		}
		return "null", nil
	}
}

func TestLinkSubmissionOnlyWhenFresh(t *testing.T) {
	const link = `{"contributor":3,"email":"sender@example.com"}`
	m := outcomeHost(t, outcomeEntry, linkAnswer(true, link))
	fire(t, sdk.EntityUpdated, event("e1", "listing", "published"))
	if sqlCalls(m.fakeHost, linkSubmissionSQL) != 0 || len(m.sent) != 0 {
		t.Fatal("linked an entry that was already indexed")
	}

	m = outcomeHost(t, outcomeEntry, linkAnswer(false, link))
	fire(t, sdk.EntityPublished, event("e1", "listing", "published"))
	if sqlCalls(m.fakeHost, linkSubmissionSQL) != 1 || sqlCalls(m.fakeHost, submissionClaimSQL) != 1 || sqlCalls(m.fakeHost, approveSQL) != 1 {
		t.Fatalf("calls: %+v", m.calls)
	}
	if len(m.sent) != 1 || m.sent[0].To != "sender@example.com" || !strings.Contains(m.sent[0].Subject, "is now listed") {
		t.Fatalf("sent %+v", m.sent)
	}

	m = outcomeHost(t, outcomeEntry, func(c call) (string, error) {
		if c.sql == entryIndexedSQL {
			return "", errTest
		}
		return linkAnswer(false, link)(c)
	})
	fire(t, sdk.EntityPublished, event("e1", "listing", "published"))
	if sqlCalls(m.fakeHost, linkSubmissionSQL) != 0 {
		t.Fatal("linked on doubt")
	}
}

func TestLinkSubmissionNoCandidate(t *testing.T) {
	m := outcomeHost(t, outcomeEntry, linkAnswer(false, "null"))
	fire(t, sdk.EntityPublished, event("e1", "listing", "published"))
	if sqlCalls(m.fakeHost, linkSubmissionSQL) != 1 || sqlCalls(m.fakeHost, submissionClaimSQL) != 0 || len(m.sent) != 0 {
		t.Fatalf("calls %+v sent %+v", m.calls, m.sent)
	}
}

func TestLinkSubmissionArgs(t *testing.T) {
	m := outcomeHost(t, outcomeEntry, linkAnswer(false, "null"))
	fire(t, sdk.EntityPublished, event("e1", "listing", "published"))
	for _, c := range m.calls {
		if c.sql == linkSubmissionSQL {
			if len(c.args) != 5 || c.args[3] != "2026-03-04T05:06:07Z" || c.args[4] != "01632960000" {
				t.Fatalf("args = %v", c.args)
			}
			return
		}
	}
	t.Fatal("no link statement")
}

func TestLinkSubmissionNeedsPublishTime(t *testing.T) {
	entry := strings.Replace(outcomeEntry, `"published_at":"2026-03-04T05:06:07Z",`, "", 1)
	m := outcomeHost(t, entry, linkAnswer(false, `{"contributor":3,"email":"sender@example.com"}`))
	fire(t, sdk.EntityPublished, event("e1", "listing", "published"))
	if sqlCalls(m.fakeHost, linkSubmissionSQL) != 0 {
		t.Fatal("linked an entry with no publish time")
	}
}

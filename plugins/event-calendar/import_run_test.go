package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	gcalURL = "https://calendar.google.com/calendar/ical/example%40example.org/public/basic.ics"
)

func feedOf(n int, prefix string) string {
	var evs []string
	for i := range n {
		evs = append(evs, vevent(fmt.Sprintf("UID:%s%d@example.org", prefix, i), fmt.Sprintf("SUMMARY:Event %s%d", prefix, i), "DTSTART:20270612T100000Z"))
	}
	return icsBody(evs...)
}

// runFetch drives the fetch steps the way the host does: each step starts from
// the last checkpoint.
func (h *runHost) runFetch(t *testing.T) (steps int) {
	t.Helper()
	h.phase = "fetch"
	for steps < 30 {
		steps++
		h.finished, h.failed = nil, ""
		if _, err := onStep(sdk.RunStep{RunID: h.runID, Phase: sdk.RunPhaseFetch, Cursor: h.cursor}); err != nil {
			t.Fatalf("step error: %v", err)
		}
		if h.finished != nil || h.failed != "" {
			return steps
		}
	}
	t.Fatal("the fetch phase did not end")
	return steps
}

func (h *runHost) records(t *testing.T) []importRecord {
	t.Helper()
	var keys []string
	for k := range h.buffer {
		if strings.HasPrefix(k, bufEvent) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out []importRecord
	for _, k := range keys {
		var r importRecord
		if err := json.Unmarshal(h.buffer[k], &r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func TestImportKey(t *testing.T) {
	a := importKey("google", "Town Hall: Events & More, long name here", "u1")
	if a != importKey("google", "Town Hall: Events & More, long name here", "u1") || a == importKey("google", "Town Hall: Events & More, long name here", "u2") {
		t.Error("the key must follow the UID")
	}
	if !strings.HasPrefix(a, "google-town-hall-events-more-lo-") || strings.HasPrefix(a, keyPrefix) {
		t.Errorf("key %q", a)
	}
	if k := importKey("ical", "dup-", "x"); strings.HasPrefix(k, keyPrefix) {
		t.Errorf("key %q starts with %q", k, keyPrefix)
	}
	if k := importKey("ical", "", "x"); !strings.HasPrefix(k, "ical--") || len(k) != len("ical--")+16 {
		t.Errorf("key %q", k)
	}
}

// manualRun is a hand-started import of one address, as the Imports tab fills the run form.
func manualRun(url, kind, name string, pages map[string]fakePage) *runHost {
	return &runHost{name: runEditDates, runID: "r1", pages: pages,
		params: map[string]any{"action": "import_url", "url": url, "kind": kind, "name": name}}
}

func TestImportCaps(t *testing.T) {
	t.Run("a feed of 250 events is read whole", func(t *testing.T) {
		h := manualRun(gcalURL, "google", "Google", map[string]fakePage{gcalURL: {status: 200, body: feedOf(250, "g")}})
		h.install(t)
		if steps := h.runFetch(t); steps != 1 {
			t.Errorf("%d steps, one source wanted", steps)
		}
		if h.failed != "" || h.finished == nil {
			t.Fatalf("failed %q finished %v", h.failed, h.finished)
		}
		if got := len(h.records(t)); got != 250 {
			t.Errorf("%d events buffered, want 250", got)
		}
		if string(h.buffer[bufStat]) != `{"over":0}` {
			t.Errorf("stat %s", h.buffer[bufStat])
		}
	})

	t.Run("events over the read cap are dropped and counted", func(t *testing.T) {
		h := manualRun(gcalURL, "google", "Google", map[string]fakePage{gcalURL: {status: 200, body: feedOf(2050, "g")}})
		h.install(t)
		h.runFetch(t)
		if h.failed != "" || h.finished == nil {
			t.Fatalf("failed %q finished %v", h.failed, h.finished)
		}
		if got := len(h.records(t)); got != maxReadEvents {
			t.Errorf("%d events buffered, want %d", got, maxReadEvents)
		}
		if string(h.buffer[bufStat]) != `{"over":50}` {
			t.Errorf("stat %s", h.buffer[bufStat])
		}
	})

	t.Run("the run summary says how many were left out", func(t *testing.T) {
		h := manualRun(gcalURL, "google", "Google", map[string]fakePage{gcalURL: {status: 200, body: feedOf(2050, "g")}})
		h.created = true
		h.install(t)
		h.runFetch(t)
		h.phase = "transform"
		h.step(t)
		sum, _ := h.finished.(sdk.RunFinishArgs)
		b, _ := json.Marshal(sum.Summary)
		var got map[string]int
		_ = json.Unmarshal(b, &got)
		if h.failed != "" || got["created"] != manualCreateCap || got["skipped_over_cap"] != 50 || got["next_run"] != 1800 {
			t.Errorf("failed %q, summary %v", h.failed, got)
		}
		if want := "Imported 200 events, 1850 skipped; 1800 left for the next run (at most 200 new events a run)"; h.progress != want {
			t.Errorf("progress message %q, want %q", h.progress, want)
		}
	})

	t.Run("the checkpoint stays small with 8 sources", func(t *testing.T) {
		var items []string
		pages := map[string]fakePage{}
		for i := range 8 {
			u := fmt.Sprintf("https://calendar.google.com/calendar/ical/c%d%%40example.org/public/basic.ics", i)
			items = append(items, fmt.Sprintf(`{"name":"Cal %d","kind":"google","url":%q,"schedule":"daily"}`, i, u))
			pages[u] = fakePage{status: 200, body: feedOf(40, fmt.Sprintf("c%d", i))}
		}
		h := &runHost{name: runScheduledImport, runID: "r9", pages: pages, settings: `{"import_sources":[` + strings.Join(items, ",") + `]}`}
		h.install(t)
		h.phase = "fetch"
		for range 7 {
			if _, err := onStep(sdk.RunStep{RunID: h.runID, Phase: sdk.RunPhaseFetch, Cursor: h.cursor}); err != nil {
				t.Fatal(err)
			}
			if len(h.cursor) >= maxImportCursor/2 {
				t.Errorf("checkpoint of %d bytes", len(h.cursor))
			}
		}
		if h.failed != "" {
			t.Errorf("failed %q", h.failed)
		}
	})

	t.Run("truncated answer fails the run", func(t *testing.T) {
		h := manualRun(gcalURL, "google", "Google", map[string]fakePage{gcalURL: {status: 200, body: feedOf(3, "g"), truncated: true}})
		h.install(t)
		h.runFetch(t)
		note := string(h.buffer["err/00"])
		if !strings.HasPrefix(h.failed, "No calendar could be read") || !strings.Contains(note, "too large") || strings.Contains(note, "example") {
			t.Errorf("failed %q, error note %s", h.failed, note)
		}
	})

	t.Run("a blocked host fails the run without the address", func(t *testing.T) {
		h := manualRun(gcalURL, "google", "Google", map[string]fakePage{gcalURL: {err: &sdk.HostError{Code: sdk.ErrBlocked}}})
		h.install(t)
		h.runFetch(t)
		if !strings.HasPrefix(h.failed, "No calendar could be read") || strings.Contains(h.failed, "google.com") {
			t.Errorf("failed %q", h.failed)
		}
	})

	t.Run("a bad answer fails the run", func(t *testing.T) {
		h := manualRun(gcalURL, "google", "Google", map[string]fakePage{gcalURL: {status: 404}})
		h.install(t)
		h.runFetch(t)
		if !strings.HasPrefix(h.failed, "No calendar could be read") {
			t.Errorf("failed %q", h.failed)
		}
	})

	t.Run("duplicate UIDs are imported once", func(t *testing.T) {
		twice := icsBody(
			vevent("UID:same@example.org", "SUMMARY:First", "DTSTART:20270612T100000Z"),
			vevent("UID:same@example.org", "SUMMARY:Second", "DTSTART:20270612T100000Z"),
			vevent("UID:other@example.org", "SUMMARY:Other", "DTSTART:20270613T100000Z"))
		h := manualRun(gcalURL, "google", "Google", map[string]fakePage{gcalURL: {status: 200, body: twice}})
		h.install(t)
		h.runFetch(t)
		recs := h.records(t)
		if len(recs) != 2 {
			t.Fatalf("records %+v", recs)
		}
		titles := []string{recs[0].Ev.Title, recs[1].Ev.Title}
		sort.Strings(titles)
		if titles[0] != "First" || titles[1] != "Other" {
			t.Errorf("titles %v", titles)
		}
		for _, r := range recs {
			if r.Kind != "google" || r.Source != "Google" || r.Key != importKey("google", "Google", r.Ev.UID) || strings.HasPrefix(r.Key, keyPrefix) {
				t.Errorf("record %+v", r)
			}
		}
	})
}

func TestImportURLFetch(t *testing.T) {
	page := `<html><script type="application/ld+json">{"@type":"Event","name":"Jam","startDate":"2027-06-12T19:00:00Z","url":"https://example.org/e/1"}</script></html>`
	h := &runHost{name: runEditDates, runID: "r2", params: map[string]any{"action": "import_url", "url": "webcal://example.org/one.ics", "kind": "eventbrite", "name": "One"},
		pages: map[string]fakePage{"https://example.org/one.ics": {status: 200, body: page}}}
	h.install(t)
	h.runFetch(t)
	recs := h.records(t)
	if h.failed != "" || len(recs) != 1 || recs[0].Kind != "eventbrite" || recs[0].Source != "One" || recs[0].Ev.Title != "Jam" {
		t.Fatalf("failed %q records %+v", h.failed, recs)
	}

	for name, params := range map[string]map[string]any{
		"no address": {"action": "import_url"},
		"bad scheme": {"action": "import_url", "url": "ftp://example.org/x"},
		"bad kind":   {"action": "import_url", "url": "https://example.org/x", "kind": "outlook2"},
	} {
		h := &runHost{name: runEditDates, runID: "r3", params: params}
		h.install(t)
		h.runFetch(t)
		if h.failed == "" {
			t.Errorf("%s: the run should fail", name)
		}
	}

	h = &runHost{name: runEditDates, runID: "r4", params: map[string]any{"action": "import_url", "url": "https://example.org/page"},
		pages: map[string]fakePage{"https://example.org/page": {status: 200, body: "<html>nothing here</html>"}}}
	h.install(t)
	h.runFetch(t)
	if !strings.HasPrefix(h.failed, "No calendar could be read") {
		t.Errorf("failed %q", h.failed)
	}
}

// A scheduled run reads the enabled daily sources whose host is listed; an
// address outside the list is noted, never fetched.
func TestScheduledRunReadsListedDailySources(t *testing.T) {
	other := "https://calendar.example.org/x.ics"
	h := &runHost{name: runScheduledImport, runID: "r10", settings: `{"import_sources":[
		{"name":"Town","kind":"google","url":"` + gcalURL + `","schedule":"daily"},
		{"name":"Off","kind":"google","url":"` + gcalURL + `","schedule":"off"},
		{"name":"Paused","kind":"google","url":"` + gcalURL + `","schedule":"daily","enabled":false},
		{"name":"Elsewhere","kind":"ical","url":"` + other + `","schedule":"daily"}]}`,
		pages: map[string]fakePage{gcalURL: {status: 200, body: feedOf(3, "g")}, other: {status: 200, body: feedOf(3, "o")}}}
	h.install(t)
	h.runFetch(t)
	if h.failed != "" || len(h.records(t)) != 3 {
		t.Fatalf("failed %q, records %d", h.failed, len(h.records(t)))
	}
	if len(h.fetched) != 1 || h.fetched[0] != gcalURL {
		t.Errorf("fetched %v", h.fetched)
	}
	note := string(h.buffer["err/01"])
	if !strings.Contains(note, "Run now") || !strings.Contains(note, "Elsewhere") || strings.Contains(note, "example.org") {
		t.Errorf("note %q", note)
	}
}

func TestImportSourceReadsTheNamedSource(t *testing.T) {
	h := &runHost{name: runEditDates, runID: "r11", params: map[string]any{"action": "import_source", "name": "Town"},
		settings: `{"import_sources":[{"name":"Other","kind":"google","url":"` + gcalURL + `"},{"name":"Town","kind":"google","url":"` + gcalURL + `","schedule":"off"}]}`,
		pages:    map[string]fakePage{gcalURL: {status: 200, body: feedOf(2, "t")}}}
	h.install(t)
	h.runFetch(t)
	recs := h.records(t)
	if h.failed != "" || len(recs) != 2 || recs[0].Source != "Town" {
		t.Errorf("failed %q, records %+v", h.failed, recs)
	}

	h = &runHost{name: runEditDates, runID: "r12", params: map[string]any{"action": "import_source", "name": "Nope"}, settings: `{"import_sources":[]}`}
	h.install(t)
	h.runFetch(t)
	if h.failed != "That source is not in the settings." {
		t.Errorf("failed %q", h.failed)
	}
}

func TestBandsintownKeyNeverLeaks(t *testing.T) {
	fixedNow(t, bitNow)
	pages := map[string]fakePage{
		"ok":        {status: 200, body: fixture(t, "upcoming.json")},
		"refused":   {status: 401, body: `{"error":"` + bitKey + `"}`},
		"forbidden": {status: 403, body: bitKey},
		"missing":   {status: 404, body: bitKey},
		"server":    {status: 500, body: bitKey},
		"message":   {status: 200, body: `{"errorMessage":"` + bitKey + `"}`},
		"fetch":     {err: &sdk.HostError{Code: sdk.ErrBlocked, Message: bitURL}},
	}
	for name, page := range pages {
		t.Run(name, func(t *testing.T) {
			h := &runHost{name: runScheduledImport, runID: "bk", created: true, settings: bitSettings, pages: map[string]fakePage{bitURL: page}}
			h.install(t)
			h.runFetch(t)
			h.phase = "transform"
			h.step(t)
			summary, _ := json.Marshal(h.finished)
			all := []string{h.failed, h.progress, string(summary)}
			for k, v := range h.buffer {
				all = append(all, k, string(v))
			}
			for _, up := range h.upserts {
				all = append(all, up.Name, up.Slug, up.SourceKey, string(up.Attributes))
			}
			if name == "ok" && len(h.upserts) != 5 {
				t.Errorf("%d upserts", len(h.upserts))
			}
			for _, s := range all {
				if strings.Contains(s, bitKey) || strings.Contains(s, "app_id") {
					t.Errorf("the key shows up in %q", s)
				}
			}
		})
	}

	h := &runHost{name: runScheduledImport, runID: "bk", settings: `{"import_sources":[{"name":"Shows","kind":"bandsintown","account_name":"` + bitProfile + `","schedule":"daily"}]}`}
	h.install(t)
	h.runFetch(t)
	if note := string(h.buffer["err/00"]); !strings.Contains(note, "no Bandsintown key") || len(h.fetched) != 0 {
		t.Errorf("note %s, fetched %v", note, h.fetched)
	}
}

func TestBandsintownScheduledRunFetchesOncePerSource(t *testing.T) {
	fixedNow(t, bitNow)
	h := &runHost{name: runScheduledImport, runID: "bo", settings: bitSettings, pages: map[string]fakePage{bitURL: {status: 200, body: fixture(t, "upcoming.json")}}}
	h.install(t)
	if steps := h.runFetch(t); steps != 1 || h.failed != "" {
		t.Fatalf("%d steps, failed %q", steps, h.failed)
	}
	if len(h.fetched) != 1 || h.fetched[0] != bitURL {
		t.Errorf("fetched %v, want one request", h.fetched)
	}
	if got := len(h.records(t)); got != 5 {
		t.Errorf("%d events buffered", got)
	}
}

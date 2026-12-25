package main

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// fakeHost serves settings.get, entities.list and entities.get from a set of
// raw entity JSON documents keyed by id; getErr/listErr make a call fail.
type fakeHost struct {
	entities        []string
	getErr, listErr error
	getCalls        []map[string]any
	dbRows          string // jsonb cell the index answers with; empty: no db
	listCalls       int
	missingType     string            // entities.list of this type is not_found, as in core
	meta            map[string]string // the meta table; nil: it is not there
	metaExecs       []string          // SQL of every statement that wrote it
}

func (h *fakeHost) install(t *testing.T) {
	t.Helper()
	callHost = func(fn string, args, out any) error {
		switch fn {
		case "settings.get":
			return json.Unmarshal([]byte(`{}`), out)
		case "db.exec":
			return h.execMeta(args.(map[string]any))
		case "db.query":
			if sql, _ := args.(map[string]any)["sql"].(string); strings.Contains(sql, "FROM meta WHERE key = $1") {
				return h.queryMeta(out)
			}
			if h.dbRows == "" {
				return errors.New("no db")
			}
			return json.Unmarshal([]byte(`{"rows":[[`+h.dbRows+`]]}`), out)
		case "entities.list":
			h.listCalls++
			if h.listErr != nil {
				return h.listErr
			}
			if h.missingType != "" && args.(map[string]any)["schema_slug"] == h.missingType {
				return &sdk.HostError{Code: sdk.ErrNotFound}
			}
			var items []string
			for _, e := range h.entities {
				var d entityDTO
				_ = json.Unmarshal([]byte(e), &d)
				if d.Status == "published" && d.SchemaSlug == args.(map[string]any)["schema_slug"] {
					items = append(items, e)
				}
			}
			return json.Unmarshal([]byte(`{"items":[`+strings.Join(items, ",")+`]}`), out)
		case "entities.get":
			a := args.(map[string]any)
			h.getCalls = append(h.getCalls, a)
			if h.getErr != nil {
				return h.getErr
			}
			for _, e := range h.entities {
				var d entityDTO
				_ = json.Unmarshal([]byte(e), &d)
				if a["schema_slug"] != nil && a["schema_slug"] != d.SchemaSlug {
					continue
				}
				if d.Slug == a["slug"] || (a["id"] != nil && d.ID == a["id"]) {
					return json.Unmarshal([]byte(e), out)
				}
			}
			return &sdk.HostError{Code: sdk.ErrNotFound, Message: "not found"}
		}
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
	now = func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { now = time.Now })
}

// queryMeta answers the feed cache read from h.meta.
func (h *fakeHost) queryMeta(out any) error {
	if h.meta == nil {
		return errors.New("no db")
	}
	cell := map[string]any{"cache": nil, "gen": "0"}
	if v, ok := h.meta[feedCacheKey]; ok {
		cell["cache"] = v
	}
	if v, ok := h.meta[feedGenKey]; ok {
		cell["gen"] = v
	}
	b, _ := json.Marshal(cell)
	return json.Unmarshal([]byte(`{"rows":[[`+string(b)+`]]}`), out)
}

// execMeta emulates the feed cache writes: the store (refused when the
// generation moved) and the drop.
func (h *fakeHost) execMeta(a map[string]any) error {
	sql, _ := a["sql"].(string)
	args, _ := a["args"].([]any)
	switch {
	case h.meta == nil || !strings.Contains(sql, "meta"):
		return nil
	case strings.Contains(sql, "INSERT INTO meta (key, value) SELECT"):
		gen := h.meta[feedGenKey]
		if gen == "" {
			gen = "0"
		}
		if gen == args[3] {
			h.meta[feedCacheKey] = args[1].(string)
			h.metaExecs = append(h.metaExecs, "store")
		}
	case slices.Contains(args, any(feedGenKey)):
		delete(h.meta, feedCacheKey)
		n, _ := strconv.Atoi(h.meta[feedGenKey])
		h.meta[feedGenKey] = strconv.Itoa(n + 1)
		h.metaExecs = append(h.metaExecs, "drop")
	}
	return nil
}

const (
	evFuture = `{"id":"f1","schema_slug":"event","slug":"future","name":"Future, show","status":"published","url":"https://example.com/e/future","attributes":{"start_at":"2026-07-01T19:00","end_at":"2026-07-01T21:00","venue_name":"Hall"},"updated_at":"2026-05-01T00:00:00Z"}`
	evPast   = `{"id":"p1","schema_slug":"event","slug":"old","name":"Old","status":"published","attributes":{"start_at":"2026-01-01T19:00"}}`
	evDraft  = `{"id":"d1","schema_slug":"event","slug":"draft","name":"Draft","status":"draft","attributes":{"start_at":"2026-08-01"}}`
	evOther  = `{"id":"o1","schema_slug":"post","slug":"post","name":"Post","status":"published","attributes":{"start_at":"2026-08-01"}}`
)

// callQuery calls a route that reads the query string.
func callQuery(t *testing.T, method, pattern string, query map[string][]string) sdk.HTTPResponse {
	t.Helper()
	in, _ := json.Marshal(sdk.HTTPRequest{Method: method, Pattern: pattern, Query: query})
	out, err := guest.Handle(guest.HTTPExport, in)
	if err != nil {
		t.Fatalf("handler returned an error: %v", err)
	}
	var r sdk.HTTPResponse
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func call(t *testing.T, method, pattern, file string) sdk.HTTPResponse {
	t.Helper()
	in, _ := json.Marshal(sdk.HTTPRequest{Method: method, Pattern: pattern, PathValues: map[string]string{"file": file}})
	out, err := guest.Handle(guest.HTTPExport, in)
	if err != nil {
		t.Fatalf("handler returned an error: %v", err)
	}
	var r sdk.HTTPResponse
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestFeedWithoutNewTypeStillServesLegacyEvents(t *testing.T) {
	(&fakeHost{entities: []string{evFuture}, missingType: "calendar-event"}).install(t)
	r := call(t, "GET", "/events.ics", "")
	if r.Status != 200 || !strings.Contains(r.Body, "SUMMARY:Future") {
		t.Errorf("status = %d, body = %q", r.Status, r.Body)
	}
}

func TestFeedRoute(t *testing.T) {
	(&fakeHost{entities: []string{evFuture, evPast, evDraft, evOther}}).install(t)
	r := call(t, "GET", "/events.ics", "")
	if r.Status != 200 || r.Headers["Content-Type"] != "text/calendar; charset=utf-8" || r.Headers["Cache-Control"] != "public, max-age=900" {
		t.Fatalf("status/headers = %d %v", r.Status, r.Headers)
	}
	if _, ok := r.Headers["Content-Disposition"]; ok {
		t.Error("feed has a Content-Disposition")
	}
	if !strings.Contains(r.Body, "SUMMARY:Future\\, show\r\n") || !strings.Contains(r.Body, "DTSTART:20260701T190000Z\r\n") {
		t.Errorf("body = %q", r.Body)
	}
	for _, no := range []string{"Old", "Draft", "Post"} {
		if strings.Contains(r.Body, "SUMMARY:"+no) {
			t.Errorf("feed contains %s", no)
		}
	}
}

const idxRows = `[{"id":"f1","schema_slug":"event","slug":"future","name":"Future, show","starts_at":"2026-07-01T17:00:00+00:00","ends_at":"2026-07-01T19:00:00+00:00"},
 {"id":"x9","schema_slug":"event","slug":"indexed","name":"Indexed only","starts_at":"2026-08-01T10:00:00+00:00","ends_at":"2026-08-01T10:00:00+00:00"},
 {"id":"z0","schema_slug":"post","slug":"stale","name":"Stale type","starts_at":"2026-08-02T10:00:00+00:00","ends_at":"2026-08-02T10:00:00+00:00"}]`

func TestFeedReadsIndex(t *testing.T) {
	indexedOnly := `{"id":"x9","schema_slug":"event","slug":"indexed","name":"Indexed only","status":"published","attributes":{"start_at":"2026-08-01T10:00"}}`
	h := &fakeHost{entities: []string{evFuture, indexedOnly}, dbRows: idxRows}
	h.install(t)
	r := call(t, "GET", "/events.ics", "")
	if r.Status != 200 || !strings.Contains(r.Body, "SUMMARY:Indexed only\r\n") || !strings.Contains(r.Body, "SUMMARY:Future\\, show\r\n") {
		t.Fatalf("response = %+v", r)
	}
	if strings.Contains(r.Body, "Stale type") {
		t.Error("an event of a type that is no longer accepted is listed")
	}
	if h.listCalls != 0 {
		t.Errorf("entities.list calls = %d", h.listCalls)
	}
	// the index keeps no URL: it is read from the entity
	if !strings.Contains(r.Body, "URL:https://example.com/e/future\r\n") {
		t.Errorf("feed has no URL from the entity: %q", r.Body)
	}
}

func TestEmptyReconciledIndexIsTrusted(t *testing.T) {
	h := &fakeHost{entities: []string{evFuture}, dbRows: `[]`}
	h.install(t)
	r := call(t, "GET", "/events.ics", "")
	if r.Status != 200 || strings.Contains(r.Body, "SUMMARY:Future") || h.listCalls != 0 {
		t.Fatalf("status = %d, list calls = %d, body = %q", r.Status, h.listCalls, r.Body)
	}
}

func TestIndexMissFallsBack(t *testing.T) {
	h := &fakeHost{entities: []string{evFuture}, dbRows: `null`} // NULL: no reconcile has completed
	h.install(t)
	r := call(t, "GET", "/events.ics", "")
	if r.Status != 200 || !strings.Contains(r.Body, "SUMMARY:Future") || h.listCalls == 0 {
		t.Fatalf("status = %d, list calls = %d", r.Status, h.listCalls)
	}
}

func TestFeedDropsRowsOfGoneEntities(t *testing.T) {
	// f1 exists and is published; x9 is not known to the host (deleted), so its row must not be served
	h := &fakeHost{entities: []string{evFuture}, dbRows: idxRows}
	h.install(t)
	r := call(t, "GET", "/events.ics", "")
	if r.Status != 200 || !strings.Contains(r.Body, "SUMMARY:Future") || strings.Contains(r.Body, "Indexed only") {
		t.Fatalf("response = %+v", r)
	}
	// an unpublished entity is dropped too
	draft := strings.Replace(evFuture, `"status":"published"`, `"status":"draft"`, 1)
	h = &fakeHost{entities: []string{draft}, dbRows: idxRows}
	h.install(t)
	if r := call(t, "GET", "/events.ics", ""); strings.Contains(r.Body, "SUMMARY:Future") {
		t.Errorf("unpublished event in the feed: %q", r.Body)
	}
}

func TestFindEventFromIndex(t *testing.T) {
	h := &fakeHost{entities: []string{evFuture}, dbRows: idxRows}
	h.install(t)
	r := call(t, "GET", "/event/{file}", "future.ics")
	if r.Status != 200 || !strings.Contains(r.Body, "SUMMARY:Future") || h.listCalls != 0 || len(h.getCalls) != 1 || h.getCalls[0]["id"] != "f1" {
		t.Fatalf("response = %+v, lists = %d, gets = %v", r, h.listCalls, h.getCalls)
	}
}

func TestFeedHostFailureIsPlain503(t *testing.T) {
	(&fakeHost{listErr: errors.New("secret internal detail")}).install(t)
	r := call(t, "GET", "/events.ics", "")
	if r.Status != 503 || r.Headers["Content-Type"] != "text/plain; charset=utf-8" || strings.Contains(r.Body, "secret") {
		t.Fatalf("response = %+v", r)
	}
}

func TestSingleEventRoute(t *testing.T) {
	h := &fakeHost{entities: []string{evFuture, evPast, evDraft, evOther}}
	h.install(t)
	r := call(t, "GET", "/event/{file}", "old.ics")
	if r.Status != 200 || r.Headers["Content-Disposition"] != `inline; filename="old.ics"` ||
		r.Headers["Content-Type"] != "text/calendar; charset=utf-8" || r.Headers["Cache-Control"] != "public, max-age=900" {
		t.Fatalf("status/headers = %d %v", r.Status, r.Headers)
	}
	if !strings.Contains(r.Body, "SUMMARY:Old\r\n") || strings.Count(r.Body, "BEGIN:VEVENT") != 1 {
		t.Errorf("body = %q", r.Body)
	}
	g := h.getCalls[len(h.getCalls)-1] // auto mode asks calendar-event first, then event
	if len(h.getCalls) != 2 || h.getCalls[0]["schema_slug"] != "calendar-event" || g["slug"] != "old" || g["schema_slug"] != "event" || g["parent_id"] != nil {
		t.Errorf("get args = %v", g)
	}
}

func TestFindEventAutoMode(t *testing.T) {
	newEv := evOnType("n1", "calendar-event", `{"start_at":"2026-07-01T19:00"}`)
	(&fakeHost{entities: []string{newEv, evPast}}).install(t)
	for _, file := range []string{"n1.ics", "old.ics"} {
		if r := call(t, "GET", "/event/{file}", file); r.Status != 200 {
			t.Errorf("%s: status = %d", file, r.Status)
		}
	}
}

func TestSingleEventRoute404s(t *testing.T) {
	(&fakeHost{entities: []string{evFuture, evDraft, evOther}}).install(t)
	for _, file := range []string{"draft.ics", "post.ics", "missing.ics", "future", "future.txt", ".ics", "a/b.ics", "..%2f.ics", "../x.ics", "Future.ics"} {
		r := call(t, "GET", "/event/{file}", file)
		if r.Status != 404 || r.Headers["Content-Type"] != "text/plain; charset=utf-8" || r.Body != "not found" ||
			r.Headers["Cache-Control"] != "public, max-age=60" {
			t.Errorf("%q: response = %+v", file, r)
		}
	}
	if r := call(t, "POST", "/events.ics", ""); r.Status != 404 {
		t.Errorf("POST status = %d", r.Status)
	}
}

func TestSingleEventFallsBackToListScan(t *testing.T) {
	(&fakeHost{entities: []string{evFuture}, getErr: &sdk.HostError{Code: sdk.ErrNotFound}}).install(t)
	if r := call(t, "GET", "/event/{file}", "future.ics"); r.Status != 200 {
		t.Fatalf("status = %d", r.Status)
	}
}

func TestSingleEventHostDown(t *testing.T) {
	(&fakeHost{getErr: errors.New("x"), listErr: errors.New("y")}).install(t)
	r := call(t, "GET", "/event/{file}", "future.ics")
	if r.Status != 503 || r.Body != "unavailable" {
		t.Fatalf("response = %+v", r)
	}
}

func TestHeadAnswersLikeGet(t *testing.T) {
	(&fakeHost{entities: []string{evFuture}}).install(t)
	for _, c := range []struct{ pattern, file string }{{"/events.ics", ""}, {"/event/{file}", "future.ics"}} {
		g := call(t, "GET", c.pattern, c.file)
		h := call(t, "HEAD", c.pattern, c.file)
		if h.Status != 200 || h.Headers["Content-Type"] != g.Headers["Content-Type"] || h.Headers["Cache-Control"] != g.Headers["Cache-Control"] {
			t.Errorf("%s: HEAD = %d %v, GET = %d %v", c.pattern, h.Status, h.Headers, g.Status, g.Headers)
		}
	}
}

func TestSingleEventOtherGetErrorDoesNotScan(t *testing.T) {
	h := &fakeHost{entities: []string{evFuture}, getErr: &sdk.HostError{Code: sdk.ErrInternal}}
	h.install(t)
	listed := false
	inner := callHost
	callHost = func(fn string, args, out any) error {
		listed = listed || fn == "entities.list"
		return inner(fn, args, out)
	}
	r := call(t, "GET", "/event/{file}", "future.ics")
	if r.Status != 503 || listed {
		t.Fatalf("status = %d, scanned = %v", r.Status, listed)
	}
}

func TestSingleEventScanStopsAtMatch(t *testing.T) {
	(&fakeHost{getErr: &sdk.HostError{Code: sdk.ErrNotFound}}).install(t)
	inner := callHost
	pages := 0
	callHost = func(fn string, args, out any) error {
		if fn != "entities.list" {
			return inner(fn, args, out)
		}
		pages++
		return json.Unmarshal([]byte(`{"items":[`+evFuture+`],"next_cursor":"more"}`), out)
	}
	if r := call(t, "GET", "/event/{file}", "future.ics"); r.Status != 200 || pages != 1 {
		t.Fatalf("status = %d, pages = %d", r.Status, pages)
	}
}

// One entity that repeats comes back from the index as several rows.
const repeatingRows = `[{"id":"f1","schema_slug":"event","slug":"future","name":"Future, show","starts_at":"2026-07-01T17:00:00+00:00","ends_at":"2026-07-01T19:00:00+00:00","base_starts_at":"2026-07-01T17:00:00+00:00"},
 {"id":"f1","schema_slug":"event","slug":"future","name":"Future, show","starts_at":"2026-07-08T17:00:00+00:00","ends_at":"2026-07-08T19:00:00+00:00","base_starts_at":"2026-07-01T17:00:00+00:00"},
 {"id":"f1","schema_slug":"event","slug":"future","name":"Future, show","starts_at":"2026-07-15T17:00:00+00:00","ends_at":"2026-07-15T19:00:00+00:00","base_starts_at":"2026-07-01T17:00:00+00:00"}]`

func TestFeedHasOneEventPerOccurrence(t *testing.T) {
	h := &fakeHost{entities: []string{evFuture}, dbRows: repeatingRows}
	h.install(t)
	r := call(t, "GET", "/events.ics", "")
	body := unfold(r.Body)
	if n := strings.Count(body, "BEGIN:VEVENT"); n != 3 {
		t.Fatalf("VEVENTs = %d\n%s", n, body)
	}
	for _, uid := range []string{"UID:f1@" + icsUIDDomain, "UID:f1-20260708@" + icsUIDDomain, "UID:f1-20260715@" + icsUIDDomain} {
		if strings.Count(body, uid+"\r\n") != 1 {
			t.Errorf("missing or repeated %s", uid)
		}
	}
	// every date keeps its own start, the details come from the entity
	for _, start := range []string{"DTSTART:20260701T170000Z", "DTSTART:20260708T170000Z", "DTSTART:20260715T170000Z"} {
		if !strings.Contains(body, start) {
			t.Errorf("missing %s", start)
		}
	}
	if strings.Count(body, "URL:https://example.com/e/future") != 3 {
		t.Errorf("details were not put on every date")
	}
	// ... with one entity read, not one per date
	if n := venueGets(h, "f1"); n != 1 {
		t.Errorf("entity read %d times, want 1", n)
	}
}

func TestEventICSListsTheNextTwelveDates(t *testing.T) {
	weekly := evOnType("r1", "event", `{"start_at":"2026-01-06T18:00","end_at":"2026-01-06T19:00","time_zone":"UTC","repeat":"weekly","repeat_every":1}`)
	ended := evOnType("r2", "event", `{"start_at":"2026-01-06T18:00","time_zone":"UTC","repeat":"weekly","repeat_until":"2026-02-01"}`)
	h := &fakeHost{entities: []string{weekly, ended, evFuture}}
	h.install(t)

	body := unfold(call(t, "GET", "/event/{file}", "r1.ics").Body)
	if n := strings.Count(body, "BEGIN:VEVENT"); n != 12 {
		t.Fatalf("VEVENTs = %d\n%s", n, body)
	}
	// now is Monday 2026-06-01: the next Tuesday is the 2nd; the first date
	// listed is not the base date, so every UID carries its day
	for _, want := range []string{"UID:r1-20260602@", "UID:r1-20260616@", "UID:r1-20260818@", "DTSTART:20260602T180000Z", "DTEND:20260602T190000Z"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "UID:r1@") || strings.Contains(body, "20260825") {
		t.Errorf("unexpected date in %s", body)
	}

	// a repeat with nothing left, and an event that does not repeat: one entry
	for _, file := range []string{"r2.ics", "future.ics"} {
		if n := strings.Count(call(t, "GET", "/event/{file}", file).Body, "BEGIN:VEVENT"); n != 1 {
			t.Errorf("%s: VEVENTs = %d", file, n)
		}
	}
}

func TestICSNeverCarriesTheJoinLink(t *testing.T) {
	for name, public := range map[string]string{"missing": "", "private": `"join_link_public":false,`, "public": `"join_link_public":true,`} {
		ev := `{"id":"f1","schema_slug":"event","slug":"future","name":"Future, show","status":"published","url":"https://example.com/e/future","attributes":{` + public +
			`"start_at":"2026-07-01T19:00","end_at":"2026-07-01T21:00","attendance_mode":"online","online_url":"https://meet.example/secret","embed_url":"https://zoom.us/j/1"},"updated_at":"2026-05-01T00:00:00Z"}`
		(&fakeHost{entities: []string{ev}, dbRows: idxRows}).install(t)
		for _, c := range []struct{ pattern, file string }{{"/events.ics", ""}, {"/event/{file}", "future.ics"}} {
			r := call(t, "GET", c.pattern, c.file)
			if r.Status != 200 || !strings.Contains(r.Body, "SUMMARY:Future") {
				t.Fatalf("%s %s: response = %+v", name, c.pattern, r)
			}
			if strings.Contains(r.Body, "meet.example") || strings.Contains(r.Body, "zoom.us") {
				t.Errorf("%s %s: join link in the calendar:\n%s", name, c.pattern, r.Body)
			}
		}
	}
}

func uidLines(body string) []string {
	var out []string
	for _, l := range strings.Split(unfold(body), "\r\n") {
		if strings.HasPrefix(l, "UID:") {
			out = append(out, l)
		}
	}
	return out
}

func TestEventICSChangedDateKeepsUniqueUIDs(t *testing.T) {
	// the 9th moves onto the 16th, which is generated too (at 18:00)
	weekly := evOnType("r1", "event", `{"start_at":"2026-01-06T18:00","end_at":"2026-01-06T19:00","time_zone":"UTC","repeat":"weekly","repeat_every":1,"repeat_overrides":["2026-06-09|2026-06-16T19:00"]}`)
	(&fakeHost{entities: []string{weekly}}).install(t)
	uids := uidLines(call(t, "GET", "/event/{file}", "r1.ics").Body)
	seen := map[string]bool{}
	for _, u := range uids {
		if seen[u] {
			t.Errorf("repeated %s", u)
		}
		seen[u] = true
	}
	for _, want := range []string{"UID:r1-20260609@" + icsUIDDomain, "UID:r1-20260616@" + icsUIDDomain} {
		if !seen[want] {
			t.Errorf("missing %s in %v", want, uids)
		}
	}
	if len(uids) != 12 {
		t.Errorf("%d UIDs, want 12", len(uids))
	}
}

func TestFeedUsesTheGeneratedDayInTheUID(t *testing.T) {
	rows := `[{"id":"f1","schema_slug":"event","slug":"future","name":"Future, show","starts_at":"2026-07-08T17:00:00+00:00","ends_at":"2026-07-08T19:00:00+00:00","base_starts_at":"2026-07-01T17:00:00+00:00","occ_day":"2026-07-01"},
 {"id":"f1","schema_slug":"event","slug":"future","name":"Future, show","starts_at":"2026-07-08T18:00:00+00:00","ends_at":"2026-07-08T19:00:00+00:00","base_starts_at":"2026-07-01T17:00:00+00:00","occ_day":"2026-07-08"}]`
	(&fakeHost{entities: []string{evFuture}, dbRows: rows}).install(t)
	uids := uidLines(call(t, "GET", "/events.ics", "").Body)
	if len(uids) != 2 || uids[0] == uids[1] {
		t.Fatalf("UIDs = %v", uids)
	}
	if uids[0] != "UID:f1@"+icsUIDDomain && uids[1] != "UID:f1@"+icsUIDDomain {
		t.Errorf("the date generated on the first day lost the bare UID: %v", uids)
	}
}

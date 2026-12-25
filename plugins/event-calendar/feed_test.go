package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// feedFixture is n published events (ids e000...) at venues v00...v11 and
// their index rows; the first skip events are left out of the entities.
func feedFixture(n, venues, skip int) (ents []string, rows string) {
	var idx []string
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("e%03d", i)
		d := time.Date(2026, 7, 1+i, 0, 0, 0, 0, time.UTC)
		day, month := d.Day(), int(d.Month())
		year := d.Year()
		venue := fmt.Sprintf("v%02d", i%venues)
		start := fmt.Sprintf("%d-%02d-%02dT19:00", year, month, day)
		if i >= skip {
			ents = append(ents, fmt.Sprintf(`{"id":%q,"schema_slug":"calendar-event","slug":%q,"name":"Show %s","status":"published","url":"https://example.com/e/%s","attributes":{"start_at":%q,"ticket_url":"https://tickets.example.com/%s","venue":[%q]}}`,
				id, id, id, id, start, id, venue))
		}
		idx = append(idx, fmt.Sprintf(`{"id":%q,"schema_slug":"calendar-event","slug":%q,"name":"Show %s","venue_id":%q,"starts_at":"%d-%02d-%02dT17:00:00+00:00","ends_at":"%d-%02d-%02dT19:00:00+00:00"}`,
			id, id, id, venue, year, month, day, year, month, day))
	}
	for v := 0; v < venues; v++ {
		ents = append(ents, fmt.Sprintf(`{"id":"v%02d","schema_slug":"calendar-venue","slug":"v%02d","name":"Venue %02d","status":"published","attributes":{"address":"%d High Street","city":"Leeds"}}`, v, v, v, v+1))
	}
	return ents, "[" + strings.Join(idx, ",") + "]"
}

// execLog records the SQL of every db.exec made through callHost.
func execLog(t *testing.T) *[]string {
	t.Helper()
	var sqls []string
	inner := callHost
	callHost = func(fn string, a, o any) error {
		if fn == "db.exec" {
			sqls = append(sqls, a.(map[string]any)["sql"].(string))
		}
		return inner(fn, a, o)
	}
	return &sqls
}

func TestFeedReadsDetailsByListing(t *testing.T) {
	ents, rows := feedFixture(250, 12, 0)
	h := &fakeHost{entities: ents, dbRows: rows}
	h.install(t)
	r := call(t, "GET", "/events.ics", "")
	if r.Status != 200 {
		t.Fatalf("status = %d", r.Status)
	}
	if len(h.getCalls) != 0 || h.listCalls > 5 {
		t.Errorf("entities.get calls = %d, entities.list calls = %d", len(h.getCalls), h.listCalls)
	}
	if n := strings.Count(r.Body, "BEGIN:VEVENT"); n != 250 {
		t.Errorf("events = %d", n)
	}
	for _, want := range []string{"URL:https://example.com/e/e007\r\n", "12 High Street"} {
		if !strings.Contains(r.Body, want) {
			t.Errorf("feed lacks %q", want)
		}
	}
}

func TestFeedDropsUnlistedRowWhenListingComplete(t *testing.T) {
	ents, rows := feedFixture(10, 2, 1) // e000 is indexed but not published
	h := &fakeHost{entities: ents, dbRows: rows}
	h.install(t)
	execs := execLog(t)
	r := call(t, "GET", "/events.ics", "")
	if n := strings.Count(r.Body, "BEGIN:VEVENT"); r.Status != 200 || n != 9 || strings.Contains(r.Body, "Show e000") {
		t.Fatalf("status = %d, events = %d", r.Status, n)
	}
	for _, q := range *execs {
		if strings.Contains(strings.ToUpper(q), "DELETE") {
			t.Errorf("a GET deleted an index row: %s", q)
		}
	}
}

func TestFeedFallsBackPerIDWhenListingFails(t *testing.T) {
	ents, rows := feedFixture(10, 2, 0)
	h := &fakeHost{entities: ents, dbRows: rows, listErr: errors.New("list failed")}
	h.install(t)
	r := call(t, "GET", "/events.ics", "")
	if n := strings.Count(r.Body, "BEGIN:VEVENT"); r.Status != 200 || n != 10 {
		t.Fatalf("status = %d, events = %d", r.Status, n)
	}
	events := 0
	for _, c := range h.getCalls {
		if id, _ := c["id"].(string); strings.HasPrefix(id, "e") {
			events++
		}
	}
	if events != 10 {
		t.Errorf("event reads = %d, want 10", events)
	}
}

// callH is call with request headers (lower-case keys, as the host sends them).
func callH(t *testing.T, headers map[string]string) sdk.HTTPResponse {
	t.Helper()
	in, _ := json.Marshal(sdk.HTTPRequest{Method: "GET", Pattern: "/events.ics", Headers: headers})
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

func cachedHost(t *testing.T) *fakeHost {
	t.Helper()
	h := &fakeHost{entities: []string{evFuture}, dbRows: idxRows, meta: map[string]string{}}
	h.install(t)
	return h
}

func TestFeedSendsValidators(t *testing.T) {
	cachedHost(t)
	r := callH(t, nil)
	etag := r.Headers["ETag"]
	if r.Status != 200 || len(etag) != 34 || !strings.HasPrefix(etag, `"`) || !strings.HasSuffix(etag, `"`) {
		t.Fatalf("status = %d, etag = %q", r.Status, etag)
	}
	if _, err := http.ParseTime(r.Headers["Last-Modified"]); err != nil {
		t.Errorf("Last-Modified = %q: %v", r.Headers["Last-Modified"], err)
	}
	if r.Headers["Cache-Control"] != "public, max-age=900" {
		t.Errorf("Cache-Control = %q", r.Headers["Cache-Control"])
	}
}

func TestFeedNotModified(t *testing.T) {
	cachedHost(t)
	first := callH(t, nil)
	etag, lm := first.Headers["ETag"], first.Headers["Last-Modified"]
	built, _ := http.ParseTime(lm)
	for name, h := range map[string]map[string]string{
		"exact":    {"if-none-match": etag},
		"weak":     {"if-none-match": "W/" + etag},
		"list":     {"if-none-match": `"x", ` + etag},
		"star":     {"if-none-match": "*"},
		"modified": {"if-modified-since": lm},
		"later":    {"if-modified-since": built.Add(time.Hour).Format(http.TimeFormat)},
	} {
		r := callH(t, h)
		if r.Status != 304 || r.Body != "" || r.Headers["ETag"] != etag || r.Headers["Cache-Control"] != "public, max-age=900" {
			t.Errorf("%s: status = %d, body = %d bytes, headers = %v", name, r.Status, len(r.Body), r.Headers)
		}
	}
	for name, h := range map[string]map[string]string{
		"other tag":     {"if-none-match": `"x"`},
		"earlier":       {"if-modified-since": built.Add(-time.Second).Format(http.TimeFormat)},
		"tag wins":      {"if-none-match": `"x"`, "if-modified-since": lm},
		"unparseable":   {"if-modified-since": "yesterday"},
		"no validators": nil,
	} {
		if r := callH(t, h); r.Status != 200 || r.Body == "" {
			t.Errorf("%s: status = %d, body = %d bytes", name, r.Status, len(r.Body))
		}
	}
}

func TestFeedServedFromCache(t *testing.T) {
	h := cachedHost(t)
	first := callH(t, nil)
	if _, ok := h.meta[feedCacheKey]; !ok || len(h.getCalls) == 0 {
		t.Fatalf("first build: cached = %v, gets = %d", ok, len(h.getCalls))
	}
	gets, lists := len(h.getCalls), h.listCalls
	second := callH(t, nil)
	if second.Body != first.Body || second.Headers["ETag"] != first.Headers["ETag"] || len(h.getCalls) != gets || h.listCalls != lists {
		t.Errorf("second request was rebuilt: gets %d -> %d", gets, len(h.getCalls))
	}
	dropFeedCache()
	callH(t, nil)
	if len(h.getCalls) == gets {
		t.Error("a dropped cache was served")
	}
	gets = len(h.getCalls)
	callH(t, nil)
	if len(h.getCalls) != gets {
		t.Fatal("the rebuilt feed was not cached")
	}
	at := now()
	now = func() time.Time { return at.Add(feedCacheTTL) }
	callH(t, nil)
	if len(h.getCalls) == gets {
		t.Error("an expired cache was served")
	}
}

func TestFeedDegradedBuildNotCached(t *testing.T) {
	h := cachedHost(t)
	at := time.Now()
	clock = func() time.Time { at = at.Add(feedFillBudget); return at } // every look at the clock burns the budget
	t.Cleanup(func() { clock = time.Now })
	if r := callH(t, nil); r.Status != 200 {
		t.Fatalf("status = %d", r.Status)
	}
	if _, ok := h.meta[feedCacheKey]; ok {
		t.Error("a build that ran out of budget was cached")
	}
}

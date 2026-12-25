package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const feedRows = `[{"entry_id":"` + testID + `","slug":"talk","title":"Talk","url":"/s/talk","day":"2026-06-04","start_min":630,"end_min":660,"room":"Main","kind":"session","updated_at":"2026-05-01T10:00:00Z"}]`

func TestAgendaICS(t *testing.T) {
	n := funcHost(t, feedRows, nil)
	res := serveAgendaICS(sdk.HTTPRequest{})
	if res.Status != 200 || *n != 1 {
		t.Fatalf("status %d, queries %d", res.Status, *n)
	}
	h := res.Headers
	if h["Content-Type"] != "text/calendar; charset=utf-8" || h["Cache-Control"] != "public, max-age=300" || h["Content-Disposition"] != `inline; filename="agenda.ics"` {
		t.Errorf("headers = %v", h)
	}
	if !strings.Contains(res.Body, "UID:"+testID+"@agenda.hatamoto") {
		t.Errorf("body: %s", res.Body)
	}
	// the only "@" in the body belongs to UID lines
	for _, l := range strings.Split(res.Body, "\r\n") {
		if strings.Contains(l, "@") && !strings.HasPrefix(l, "UID:") {
			t.Errorf("stray @ in %q", l)
		}
	}
}

func TestSessionICS(t *testing.T) {
	n := funcHost(t, feedRows, nil)
	res := serveSessionICS("talk.ics")
	if res.Status != 200 || *n != 1 || res.Headers["Content-Disposition"] != `inline; filename="talk.ics"` {
		t.Errorf("status %d, queries %d, headers %v", res.Status, *n, res.Headers)
	}
	if res.Headers["Cache-Control"] != "public, max-age=300" {
		t.Errorf("cache = %q", res.Headers["Cache-Control"])
	}
}

func TestSessionICSNotFound(t *testing.T) {
	n := funcHost(t, `[]`, nil)
	for _, f := range []string{"talk", "Bad_Slug.ics", ".ics", "../x.ics"} {
		if res := serveSessionICS(f); res.Status != 404 {
			t.Errorf("%q = %d", f, res.Status)
		}
	}
	if *n != 0 {
		t.Errorf("malformed slugs ran %d queries", *n)
	}
	if res := serveSessionICS("unknown.ics"); res.Status != 404 {
		t.Errorf("unknown slug = %d", res.Status)
	}
}

func TestFeedsDBErrorIs503(t *testing.T) {
	funcHost(t, "", errors.New("secret host text"))
	a, b := serveAgendaICS(sdk.HTTPRequest{}), serveSessionICS("talk.ics")
	for _, res := range []struct {
		s    int
		body string
	}{{a.Status, a.Body}, {b.Status, b.Body}} {
		if res.s != 503 || strings.Contains(res.body, "secret") {
			t.Errorf("got %d %q", res.s, res.body)
		}
	}
}

func TestFeedsOneQuery(t *testing.T) {
	queries := 0
	resetScheduleCache()
	t.Cleanup(resetScheduleCache)
	callHost = func(fn string, args, out any) error {
		if fn == "db.query" {
			if !isVersionQuery(args) {
				queries++
			}
			return json.Unmarshal([]byte(`{"rows":[[`+feedRows+`]]}`), out)
		}
		return json.Unmarshal([]byte(`{}`), out)
	}
	serveAgendaICS(sdk.HTTPRequest{})
	serveSessionICS("talk.ics")
	if queries != 2 {
		t.Errorf("queries = %d, want 2", queries)
	}
}

// A slug shared by several translations gives the file the translation that
// agenda.ics keeps: the locale with the most rows.
func TestSessionICSSameLocaleAsAgendaICS(t *testing.T) {
	row := func(id, slug, locale string) string {
		return `{"entry_id":"` + id + `","slug":"` + slug + `","title":"T-` + locale + `","day":"2026-06-04","start_min":630,"end_min":660,"kind":"session","locale":"` + locale + `","updated_at":"2026-05-01T10:00:00Z"}`
	}
	const en, fr = "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"
	rows := `[` + strings.Join([]string{
		row(en, "keynote", "en"), row(fr, "keynote", "fr"),
		row("33333333-3333-3333-3333-333333333333", "b", "fr"),
	}, ",") + `]`
	funcHost(t, rows, nil)
	res := serveSessionICS("keynote.ics")
	if res.Status != 200 || !strings.Contains(res.Body, "UID:"+fr+"@") || strings.Contains(res.Body, en) {
		t.Errorf("status %d body %s", res.Status, res.Body)
	}
}

// icsHost installs the version-aware fake and clears the feed memo.
func icsHost(t *testing.T) *cacheHost {
	t.Helper()
	h := newCacheHost(t)
	icsMemo.key, icsMemo.body = "", ""
	t.Cleanup(func() { icsMemo.key, icsMemo.body = "", "" })
	return h
}

func icsRequest(name, value string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Headers: map[string]string{name: value}}
}

func TestAgendaICSETag(t *testing.T) {
	h := icsHost(t)
	first := serveAgendaICS(sdk.HTTPRequest{})
	tag := first.Headers["ETag"]
	if first.Status != 200 || tag == "" || tag[0] != '"' {
		t.Fatalf("status %d, ETag %q", first.Status, tag)
	}
	if again := serveAgendaICS(sdk.HTTPRequest{}); again.Headers["ETag"] != tag || again.Body != first.Body {
		t.Errorf("same data, different answer: %q", again.Headers["ETag"])
	}
	h.settings = `{"rooms":["Main"],"time_zone":"Europe/Paris"}`
	if other := serveAgendaICS(sdk.HTTPRequest{}); other.Headers["ETag"] == tag {
		t.Errorf("another time zone kept the ETag %q", tag)
	}
	h.settings = ""
	h.version = `{"sc":3,"sm":"x","pc":1,"pm":"y"}`
	if other := serveAgendaICS(sdk.HTTPRequest{}); other.Headers["ETag"] == tag {
		t.Errorf("another data version kept the ETag %q", tag)
	}
}

func TestAgendaICSNotModified(t *testing.T) {
	h := icsHost(t)
	tag := serveAgendaICS(sdk.HTTPRequest{}).Headers["ETag"]
	resetScheduleCache()
	h.schedule = 0
	for name, header := range map[string]string{
		"exact": tag, "weak": "W/" + tag, "list": `"x", ` + tag, "star": "*",
	} {
		res := serveAgendaICS(icsRequest("if-none-match", header))
		if res.Status != 304 || res.Body != "" || res.Headers["ETag"] != tag || res.Headers["Cache-Control"] != "public, max-age=300" {
			t.Errorf("%s: status %d body %q headers %v", name, res.Status, res.Body, res.Headers)
		}
		if _, has := res.Headers["Content-Disposition"]; has {
			t.Errorf("%s: a 304 carries a file name", name)
		}
	}
	if h.schedule != 0 {
		t.Errorf("a 304 ran %d schedule queries", h.schedule)
	}
	if res := serveAgendaICS(icsRequest("If-None-Match", `"stale"`)); res.Status != 200 || res.Body == "" {
		t.Errorf("a stale tag answered %d", res.Status)
	}
}

func TestAgendaICSMemo(t *testing.T) {
	h := icsHost(t)
	serveAgendaICS(sdk.HTTPRequest{})
	resetScheduleCache() // even a cold row cache must not rebuild the body
	h.schedule = 0
	if res := serveAgendaICS(sdk.HTTPRequest{}); res.Status != 200 || !strings.Contains(res.Body, "BEGIN:VCALENDAR") {
		t.Fatalf("status %d", res.Status)
	}
	if icsMemo.key == "" {
		t.Error("the body was not kept")
	}
}

func TestAgendaICSVersionErrorServesUntagged(t *testing.T) {
	h := icsHost(t)
	h.verErr = errors.New("boom")
	res := serveAgendaICS(icsRequest("If-None-Match", "*"))
	if res.Status != 200 || res.Body == "" {
		t.Fatalf("status %d", res.Status)
	}
	if _, has := res.Headers["ETag"]; has {
		t.Errorf("tagged without a version: %v", res.Headers)
	}
}

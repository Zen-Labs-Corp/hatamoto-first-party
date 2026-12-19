package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const outEntry = "out-entry-1"

// outEnv serves one entry whose attributes and status the test sets.
func outEnv(t *testing.T, status, schema string, attrs map[string]any) *pgEnvT {
	e := openPG(t)
	e.settings = `{"site_host":"jobs.example.org"}`
	e.entities = func(fn string, args map[string]any) (any, error) {
		if args["id"] != outEntry {
			return nil, &sdk.HostError{Code: sdk.ErrNotFound}
		}
		return map[string]any{"id": outEntry, "schema_slug": schema, "name": "Barista", "status": status, "url": "https://jobs.example.org/jobs/barista", "attributes": attrs}, nil
	}
	return e
}

func outGet(method, id string) sdk.HTTPResponse {
	return serveOut(sdk.HTTPRequest{Method: method, Pattern: routeOut, PathValues: map[string]string{"entry": id}})
}

func clicks(t *testing.T, e *pgEnvT) int64 {
	t.Helper()
	return count(t, e, `SELECT COALESCE(sum(count), 0) FROM lst_out_clicks WHERE entity_id = $1`, outEntry)
}

func TestPGOutCountsAndShowsTheLink(t *testing.T) {
	e := outEnv(t, "published", "listing", map[string]any{"apply_url": "https://employer.example/apply?role=a&x=1"})
	r := outGet(http.MethodGet, outEntry)
	if r.Status != 200 || r.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("status %d", r.Status)
	}
	want := `https://employer.example/apply?role=a&amp;utm_source=jobs.example.org&amp;x=1`
	if !strings.Contains(r.Body, `<meta http-equiv="refresh" content="0;url=`+want+`">`) || !strings.Contains(r.Body, `href="`+want+`"`) {
		t.Errorf("body = %s", r.Body)
	}
	if !strings.Contains(r.Body, `rel="nofollow ugc noopener noreferrer"`) {
		t.Errorf("the link has no nofollow ugc rel: %s", r.Body)
	}
	if r.Headers["X-Robots-Tag"] != "noindex, nofollow" {
		t.Errorf("X-Robots-Tag = %q", r.Headers["X-Robots-Tag"])
	}
	if n := clicks(t, e); n != 1 {
		t.Errorf("clicks = %d, want 1", n)
	}
	outGet(http.MethodGet, outEntry)
	if n := count(t, e, `SELECT count(*) FROM lst_out_clicks WHERE entity_id = $1`, outEntry); n != 1 {
		t.Errorf("rows = %d, want one per day", n)
	}
	if n := clicks(t, e); n != 2 {
		t.Errorf("clicks = %d, want 2", n)
	}
	if r := outGet(http.MethodHead, outEntry); r.Status != 200 || clicks(t, e) != 2 {
		t.Errorf("HEAD counted or failed: %d, clicks %d", r.Status, clicks(t, e))
	}
}

func TestPGOutRefusesWhatIsNotAPlainHTTPSLink(t *testing.T) {
	for name, link := range map[string]any{
		"script": "javascript:alert(1)", "http": "http://employer.example/apply", "userinfo": "https://user:pw@employer.example/apply",
		"port": "https://employer.example:8443/apply", "missing": nil, "empty": "", "protocol relative": "//employer.example/apply",
		"no host": "https:///apply", "data": "data:text/html,x", "relative no slash": "apply",
	} {
		attrs := map[string]any{}
		if link != nil {
			attrs["apply_url"] = link
		}
		e := outEnv(t, "published", "listing", attrs)
		if r := outGet(http.MethodGet, outEntry); r.Status != 404 || clicks(t, e) != 0 {
			t.Errorf("%s: status %d, clicks %d", name, r.Status, clicks(t, e))
		}
	}
}

func TestPGOutOnlyForPublishedAcceptedEntries(t *testing.T) {
	good := map[string]any{"apply_url": "https://employer.example/apply"}
	for name, c := range map[string]struct{ status, schema string }{"draft": {"draft", "listing"}, "other type": {"published", "article"}} {
		e := outEnv(t, c.status, c.schema, good)
		if r := outGet(http.MethodGet, outEntry); r.Status != 404 || clicks(t, e) != 0 {
			t.Errorf("%s: status %d, clicks %d", name, r.Status, clicks(t, e))
		}
	}
	e := outEnv(t, "published", "listing", good)
	for _, id := range []string{"unknown", "bad id!", ""} {
		if r := outGet(http.MethodGet, id); r.Status != 404 {
			t.Errorf("entry %q: status %d", id, r.Status)
		}
	}
	if n := clicks(t, e); n != 0 {
		t.Errorf("clicks = %d", n)
	}
}

func TestPGOutSamePathIsRedirected(t *testing.T) {
	e := outEnv(t, "published", "listing", map[string]any{"apply_url": "/jobs/apply"})
	r := outGet(http.MethodGet, outEntry)
	if r.Status != 303 || r.Headers["Location"] != "/jobs/apply" || clicks(t, e) != 1 {
		t.Errorf("status %d, location %q, clicks %d", r.Status, r.Headers["Location"], clicks(t, e))
	}
	if r.Headers["X-Robots-Tag"] != "" {
		t.Errorf("the redirect carries X-Robots-Tag %q", r.Headers["X-Robots-Tag"])
	}
}

func TestPGDeletingAnEntryDropsItsClicks(t *testing.T) {
	e := outEnv(t, "published", "listing", map[string]any{"apply_url": "https://employer.example/apply"})
	outGet(http.MethodGet, outEntry)
	seed(t, e, `INSERT INTO lst_out_clicks (entity_id, day, count) VALUES ('other', '2026-01-01', 4)`)
	if err := onEntityDeleted(sdk.EntityEvent{ID: outEntry, SchemaSlug: "listing"}); err != nil {
		t.Fatal(err)
	}
	if n := clicks(t, e); n != 0 {
		t.Errorf("clicks = %d after delete", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_out_clicks WHERE entity_id = 'other'`); n != 1 {
		t.Error("another entry's clicks were dropped")
	}
}

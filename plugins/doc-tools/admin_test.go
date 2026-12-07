package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func adminHost(t *testing.T, summary string, titles map[string]entity) *fakeHost {
	t.Helper()
	fixedNow(t, "2026-03-31T12:00:00Z")
	return newFakeHost(t, func(c call, out any) error {
		switch c.Fn {
		case "db.query":
			return cell(out, summary)
		case sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{"feedback_retention_days":90}`), out)
		case sdk.FnEntitiesGet:
			p, _ := c.Args["path"].(string)
			e, ok := titles[p]
			if !ok {
				return &sdk.HostError{Code: sdk.ErrNotFound}
			}
			b, _ := json.Marshal(e)
			return json.Unmarshal(b, out)
		}
		return nil
	})
}

func getAdmin() sdk.HTTPResponse {
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/feedback"})
	return res
}

func TestAdminFeedback(t *testing.T) {
	const xss = "<img src=x onerror=alert(1)>"
	f := adminHost(t, `{"votes":20,"yes":15,"comments":2,"pages_under_60":1,"pages":[
		{"path":"/a","yes":1,"no":4,"latest_comment":"`+strings.ReplaceAll(xss, `"`, `\"`)+`"},
		{"path":"/gone","yes":5,"no":0,"latest_comment":null}]}`,
		map[string]entity{"/a": page("1", "a", "", "Page A", "", "")})
	res := getAdmin()
	if res.Status != 200 || res.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("got %d %v", res.Status, res.Headers)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(res.Body), &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"since", "votes", "yes_percent", "comments", "pages_under_60", "retention_days", "pages"} {
		if _, ok := m[k]; !ok {
			t.Fatalf("missing key %q in %s", k, res.Body)
		}
	}
	if len(m) != 7 {
		t.Fatalf("keys %v", m)
	}
	var got adminReply
	_ = json.Unmarshal([]byte(res.Body), &got)
	if got.YesPercent != 75 || got.RetentionDays != 90 || got.Votes != 20 || got.PagesUnder60 != 1 || got.Since != "2026-03-01T12:00:00Z" {
		t.Fatalf("got %+v", got)
	}
	if len(got.Pages) != 2 || got.Pages[0].Path != "/a" || got.Pages[0].Title != "Page A" || got.Pages[1].Title != "/gone" {
		t.Fatalf("pages %+v", got.Pages)
	}
	if got.Pages[0].LatestComment == nil || *got.Pages[0].LatestComment != xss || got.Pages[1].LatestComment != nil {
		t.Fatalf("comments %+v", got.Pages)
	}
	if args := f.calls[0].params(); len(args) != 1 || args[0] != "2026-03-01T12:00:00Z" {
		t.Fatalf("sql args %v", args)
	}
}

func TestAdminEmpty(t *testing.T) {
	adminHost(t, `{"votes":0,"yes":0,"comments":0,"pages_under_60":0,"pages":[]}`, nil)
	var got adminReply
	_ = json.Unmarshal([]byte(getAdmin().Body), &got)
	if got.Votes != 0 || got.YesPercent != 0 || got.Pages == nil || len(got.Pages) != 0 {
		t.Fatalf("got %+v", got)
	}
	adminHost(t, `{"votes":0}`, nil)
	if body := getAdmin().Body; !strings.Contains(body, `"pages":[]`) {
		t.Fatalf("pages must never be null: %s", body)
	}
}

func TestAdminDBError(t *testing.T) {
	newFakeHost(t, func(call, any) error { return errors.New("no table") })
	res := getAdmin()
	if res.Status != 503 || res.Body != `{"error":"Feedback storage is not ready."}` {
		t.Fatalf("got %d %q", res.Status, res.Body)
	}
}

func TestAdminSQLOrder(t *testing.T) {
	for _, want := range []string{"ORDER BY n_no DESC, n_yes ASC", "LIMIT 100", "created_at >= $1"} {
		if !strings.Contains(sqlAdmin, want) {
			t.Errorf("sqlAdmin lacks %q", want)
		}
	}
}

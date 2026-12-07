package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

func trackFixture(t *testing.T, target string) *[]seenSQL {
	t.Helper()
	useNLHost(t)
	useClock(t, clock0)
	cell := `[]`
	if target != "" {
		cell = `[` + mustJSON(target) + `]`
	}
	return interceptDB(t,
		sqlRule{"INSERT INTO newsletter_meta", okCell("")},
		sqlRule{"FROM newsletter_meta WHERE key", okCell(`"` + strings.Repeat("ab", 32) + `"`)},
		sqlRule{"FROM issue_links l JOIN sends s", okCell(cell)},
		sqlRule{"UPDATE sends SET", okCell("")},
	)
}

func updates(seen []seenSQL) int {
	n := 0
	for _, s := range seen {
		if strings.HasPrefix(s.sql, "UPDATE sends") {
			n++
		}
	}
	return n
}

func TestOpenAlwaysGIF(t *testing.T) {
	seen := trackFixture(t, "")
	key := unsubKey()
	for name, tok := range map[string]string{
		"valid":      signTok(key, kindOpen, unsubCode) + ".gif",
		"no suffix":  signTok(key, kindOpen, unsubCode),
		"forged":     unsubCode + "." + strings.Repeat("0", 32) + ".gif",
		"wrong kind": signTok(key, kindListUnsub, unsubCode) + ".gif",
		"junk":       "x",
		"empty":      "",
	} {
		before := len(*seen)
		res := serveOpen(tok)
		if res.Status != 200 || res.Headers["Content-Type"] != "image/gif" || res.BodyB64 != gif1x1 {
			t.Errorf("%s: %d %v", name, res.Status, res.Headers)
		}
		wrote := updates((*seen)[before:])
		switch name {
		case "valid", "no suffix":
			if wrote != 1 {
				t.Errorf("%s: %d updates, want 1", name, wrote)
			}
		default:
			if wrote != 0 {
				t.Errorf("%s wrote", name)
			}
		}
	}
	// Junk costs no statement at all.
	before := len(*seen)
	serveOpen("x.gif")
	serveOpen("")
	if len(*seen) != before {
		t.Error("a junk token ran a statement")
	}
}

func TestClickSameSiteOnly(t *testing.T) {
	key := unsubKey()
	q := func(kv ...string) url.Values {
		v := url.Values{}
		for i := 0; i < len(kv); i += 2 {
			v.Set(kv[i], kv[i+1])
		}
		return v
	}
	seen := trackFixture(t, "/a?x=1#top")
	tok1 := signTok(key, kindClick(1), unsubCode)

	res := serveClick(tok1, q("l", "1"))
	if res.Status != 302 || res.Headers["Location"] != "/a?x=1#top" || updates(*seen) != 1 {
		t.Fatalf("click: %d %v, %d updates", res.Status, res.Headers, updates(*seen))
	}
	// A target in the query is never read.
	res = serveClick(tok1, q("l", "1", "u", "https://evil.example/", "url", "//evil.example", "to", "https://evil.example"))
	if res.Status != 302 || res.Headers["Location"] != "/a?x=1#top" {
		t.Errorf("query target: %d %v", res.Status, res.Headers)
	}
	// Tampered or wrong index, kind, shape: 404, no target lookup, no write.
	before := len(*seen)
	for name, c := range map[string]struct {
		tok string
		q   url.Values
	}{
		"other index":  {tok1, q("l", "2")},
		"no index":     {tok1, q()},
		"letters":      {tok1, q("l", "abc")},
		"long":         {tok1, q("l", "1000")},
		"negative":     {tok1, q("l", "-1")},
		"open kind":    {signTok(key, kindOpen, unsubCode), q("l", "1")},
		"forged":       {unsubCode + "." + strings.Repeat("1", 32), q("l", "1")},
		"junk":         {"x", q("l", "1")},
		"index spaces": {tok1, q("l", " 1")},
	} {
		if res := serveClick(c.tok, c.q); res.Status != 404 || res.Headers["Location"] != "" {
			t.Errorf("%s: %d %v", name, res.Status, res.Headers)
		}
	}
	for _, s := range (*seen)[before:] {
		if strings.Contains(s.sql, "issue_links") || strings.HasPrefix(s.sql, "UPDATE") {
			t.Errorf("a refused click ran %.60q", s.sql)
		}
	}

	// A stored target that is not a same-site path is refused.
	for _, bad := range []string{"https://evil.example/", "//evil.example/", `/\evil.example`, "relative", "/a\r\nSet-Cookie: x=1", ""} {
		trackFixture(t, bad)
		if res := serveClick(tok1, q("l", "1")); res.Status != 404 || res.Headers["Location"] != "" {
			t.Errorf("stored %q: %d %v", bad, res.Status, res.Headers)
		}
	}
	// No stored link for the index: 404.
	trackFixture(t, "")
	if res := serveClick(tok1, q("l", "1")); res.Status != 404 {
		t.Errorf("no link: %d", res.Status)
	}
}

// TestIssueLinksStored: the tick stores the links of a started issue before it
// sends, so the click route finds them.
func TestIssueLinksStored(t *testing.T) {
	h := useNLHost(t)
	useClock(t, clock0)
	h.settings = `{"postal_address":"1 Main St"}`
	h.entities = []map[string]any{composeEntity("published", map[string]any{attrBody: `<p><a href="/about">a</a> <a href="/b">b</a></p>`})}
	stored := `[]`
	var frozen string // issues.access, set only while NULL
	interceptDB(t, sqlRule{"SET access = $2::jsonb WHERE id = $1::bigint AND access IS NULL", func(a []any) (string, int64, error) {
		if frozen != "" {
			return "", 0, nil
		}
		frozen = a[1].(string)
		return "", 1, nil
	}}, sqlRule{"FROM issue_links WHERE issue_id", func([]any) (string, int64, error) { return stored, 0, nil }})
	seen := interceptDB(t, sqlRule{"INSERT INTO issue_links", func(a []any) (string, int64, error) {
		stored = a[1].(string) // the insert's links array has the select's shape
		return "", 1, nil
	}})
	c, ok := readyIssue(issue{ID: 5, EntityID: "e1", State: "started"}, nlSettings{settings: settings{PostalAddress: "1 Main St"}})
	if !ok || len(c.body.Links) != 2 || len(*seen) != 1 {
		t.Fatalf("ready %v, links %v, %d statements", ok, c.body.Links, len(*seen))
	}
	if got := (*seen)[0].args; got[0].(float64) != 5 || !strings.Contains(got[1].(string), `"p":"/about"`) || !strings.Contains(got[1].(string), `"i":1`) {
		t.Errorf("args %v", got)
	}
	// A sending issue already has them, and its frozen access level.
	n := len(*seen)
	readyIssue(issue{ID: 5, EntityID: "e1", State: "sending", Access: json.RawMessage(frozen)}, nlSettings{settings: settings{PostalAddress: "1 Main St"}})
	if len(*seen) != n {
		t.Error("links written again")
	}
}

// TestOpenCountsOnce and TestClickRealPG run the counters on real SQL.
func TestOpenCountsOnce(t *testing.T) {
	e, _ := pgNewsletter(t, 3)
	seed(t, e, `UPDATE sends SET code = lpad(id::text, 32, '0')`)
	seed(t, e, `UPDATE sends SET state = 'sent', sent_at = now() WHERE id = (SELECT min(id) FROM sends)`)
	seed(t, e, `UPDATE sends SET state = 'suppressed' WHERE id = (SELECT max(id) FROM sends)`)
	key, err := nlKey()
	if err != nil {
		t.Fatal(err)
	}
	min := count(t, e, `SELECT min(id) FROM sends`)
	tok := func(id int64) string {
		return signTok(key, kindOpen, fmt.Sprintf("%032d", id)) + ".gif"
	}
	off := useOffsetClock(t)
	serveOpen(tok(min))
	first := count(t, e, `SELECT extract(epoch FROM opened_at)::bigint FROM sends WHERE id = $1`, min)
	if first == 0 {
		t.Fatal("not opened")
	}
	*off = time.Hour
	serveOpen(tok(min))
	serveOpen(tok(min))
	if second := count(t, e, `SELECT extract(epoch FROM opened_at)::bigint FROM sends WHERE id = $1`, min); second != first {
		t.Errorf("opened_at moved: %d -> %d", first, second)
	}
	// A queued or suppressed send is not counted.
	serveOpen(tok(min + 1))
	serveOpen(tok(min + 2))
	if n := count(t, e, `SELECT count(*) FROM sends WHERE opened_at IS NOT NULL`); n != 1 {
		t.Errorf("%d sends opened, want 1", n)
	}
}

func TestClickRealPG(t *testing.T) {
	e, issueID := pgNewsletter(t, 2)
	seed(t, e, `UPDATE sends SET code = lpad(id::text, 32, '0'), state = 'sent', sent_at = now()`)
	seed(t, e, `INSERT INTO issue_links (issue_id, idx, path) VALUES ($1, 0, '/a'), ($1, 1, '/b?x=1')`, issueID)
	key, err := nlKey()
	if err != nil {
		t.Fatal(err)
	}
	id := count(t, e, `SELECT min(id) FROM sends`)
	code := fmt.Sprintf("%032d", id)
	res := serveClick(signTok(key, kindClick(1), code), url.Values{"l": {"1"}})
	if res.Status != 302 || res.Headers["Location"] != "/b?x=1" {
		t.Fatalf("click: %d %v", res.Status, res.Headers)
	}
	if n := count(t, e, `SELECT count(*) FROM sends WHERE clicked_at IS NOT NULL AND opened_at IS NOT NULL`); n != 1 {
		t.Errorf("%d sends marked clicked, want 1", n)
	}
	// Another send's code does not reach this issue's other link by index games.
	if res := serveClick(signTok(key, kindClick(5), code), url.Values{"l": {"5"}}); res.Status != 404 {
		t.Errorf("missing index: %d", res.Status)
	}
}

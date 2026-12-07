package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// sqlRule answers every db call whose SQL holds contains.
type sqlRule struct {
	contains string
	fn       dbHandler
}

// seenSQL is one db call a test saw.
type seenSQL struct {
	sql  string
	args []any
}

// interceptDB answers db calls by substring (the exact-SQL map of the scaffold
// fake is too rigid for generated statements) and records them. A call no rule
// matches falls through to the host installed before.
func interceptDB(t *testing.T, rules ...sqlRule) *[]seenSQL {
	t.Helper()
	var seen []seenSQL
	next := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnDBQuery && fn != sdk.FnDBExec {
			return next(fn, args, out)
		}
		var a struct {
			SQL  string `json:"sql"`
			Args []any  `json:"args"`
		}
		b, _ := json.Marshal(args)
		_ = json.Unmarshal(b, &a)
		assertGuardWords(t, a.SQL)
		for _, r := range rules {
			if !strings.Contains(a.SQL, r.contains) {
				continue
			}
			seen = append(seen, seenSQL{a.SQL, a.Args})
			cell, n, err := r.fn(a.Args)
			if err != nil || out == nil {
				return err
			}
			if fn == sdk.FnDBExec {
				return jsonInto(fmt.Sprintf(`{"rows_affected":%d}`, n), out)
			}
			return jsonInto(`{"rows":[[`+cell+`]]}`, out)
		}
		return next(fn, args, out)
	}
	return &seen
}

func okCell(cell string) dbHandler {
	return func([]any) (string, int64, error) { return cell, 1, nil }
}

func TestAudienceValidate(t *testing.T) {
	for _, tc := range []struct {
		a  audience
		ok bool
	}{
		{audience{"everyone", ""}, true},
		{audience{"free", ""}, true},
		{audience{"paid", ""}, true},
		{audience{"everyone", "x"}, false},
		{audience{"list", "weekly"}, true},
		{audience{"list", "Weekly"}, false},
		{audience{"label", "a b"}, false},
		{audience{"tag", "news"}, true},
		{audience{"source", "/posts/a"}, true},
		{audience{"source", ""}, false},
		{audience{"source", "/a\nb"}, false},
		{audience{"", ""}, false},
		{audience{"admins", ""}, false},
	} {
		if got := tc.a.validate() == ""; got != tc.ok {
			t.Errorf("%+v valid=%v, want %v", tc.a, got, tc.ok)
		}
	}
}

// TestAudienceSegments: every segment keeps the base rule (active members, and
// the lists rule) and passes its value as an argument, never in the text.
func TestAudienceSegments(t *testing.T) {
	h := useNLHost(t)
	useClock(t, clock0)
	h.entities = nil
	next := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesList {
			var a struct {
				Term   map[string]string `json:"term"`
				Cursor string            `json:"cursor"`
			}
			b, _ := json.Marshal(args)
			_ = json.Unmarshal(b, &a)
			if a.Term["kind"] != "tag" || a.Term["slug"] != "news" {
				t.Errorf("term %v", a.Term)
			}
			if a.Cursor == "" {
				return jsonInto(`{"items":[{"path":"/a"},{"path":"/b"}],"next_cursor":"c2"}`, out)
			}
			return jsonInto(`{"items":[{"path":"/c"},{"path":""}],"next_cursor":null}`, out)
		}
		return next(fn, args, out)
	}
	for _, tc := range []struct {
		a    audience
		want string
		args []any
	}{
		{audience{"everyone", ""}, " AND true", nil},
		{audience{"free", ""}, " AND NOT (coalesce(", []any{timeArg(clock0), defaultGraceDays}},
		{audience{"paid", ""}, " AND (coalesce(", []any{timeArg(clock0), defaultGraceDays}},
		{audience{"list", "weekly"}, "g.kind = 'list' AND g.slug = $1", []any{"weekly"}},
		{audience{"label", "vip"}, "g.kind = 'label' AND g.slug = $1", []any{"vip"}},
		{audience{"source", "/posts/a"}, "m.source = $1", []any{"/posts/a"}},
		{audience{"tag", "news"}, "m.source IN (SELECT jsonb_array_elements_text($1::jsonb))", []any{`["/a","/b","/c"]`}},
	} {
		var args []any
		sql, err := tc.a.whereSQL(&args)
		if err != nil {
			t.Fatalf("%+v: %v", tc.a, err)
		}
		if !strings.HasPrefix(sql, baseAudienceSQL) || !strings.Contains(sql, tc.want) {
			t.Errorf("%+v: %s", tc.a, sql)
		}
		if fmt.Sprint(args) != fmt.Sprint(tc.args) {
			t.Errorf("%+v: args %v, want %v", tc.a, args, tc.args)
		}
		if strings.Contains(sql, "vip") || strings.Contains(sql, "weekly") || strings.Contains(sql, "/posts") {
			t.Errorf("a value is in the SQL text: %s", sql)
		}
	}
	if _, err := (audience{"nope", ""}).whereSQL(new([]any)); err == nil {
		t.Error("an invalid audience built SQL")
	}
}

// TestPaidFragments: the paid and tier predicates carry the time, the grace days
// of the settings and the post's tiers as arguments, never in the text; public
// and members posts are full for everyone; an unknown level is teaser for all.
func TestPaidFragments(t *testing.T) {
	h := useNLHost(t)
	useClock(t, clock0)
	h.settings = `{"past_due_grace_days": 3}`
	var args []any
	got, err := postAccess{Level: "tiers", Tiers: []string{"gold", "silver"}}.fullExpr(&args)
	if err != nil || strings.Contains(got, "$at") || strings.Contains(got, "$grace") || strings.Contains(got, "$tiers") || strings.Contains(got, "gold") {
		t.Fatalf("tier expr %q: %v", got, err)
	}
	if fmt.Sprint(args) != fmt.Sprint([]any{timeArg(clock0), 3, `["gold","silver"]`}) {
		t.Errorf("args %v", args)
	}
	args = nil
	if got, err = (postAccess{Level: "tiers"}).fullExpr(&args); err != nil || fmt.Sprint(args[2]) != "[]" {
		t.Errorf("a tier post with no tiers: %q %v %v", got, err, args)
	}
	args = nil
	if got, err = (postAccess{Level: "paid"}).fullExpr(&args); err != nil || len(args) != 2 || strings.Contains(got, "$tiers") {
		t.Errorf("paid expr %q args %v: %v", got, args, err)
	}
	for lvl, want := range map[string]string{"public": "true", "members": "true", "other": "false"} {
		if got, err := (postAccess{Level: lvl}).fullExpr(&args); err != nil || got != want {
			t.Errorf("%s: %q %v", lvl, got, err)
		}
	}
	h.settings = "{}"
	args = nil
	if _, err := (postAccess{Level: "paid"}).fullExpr(&args); err != nil || args[1] != defaultGraceDays {
		t.Errorf("default grace: %v %v", args, err)
	}
}

// TestFanoutSuppressed: suppressed members get a suppressed row, except an
// unsubscribe older than a later confirmed consent; a bounce always stays.
func TestFanoutSuppressed(t *testing.T) {
	useNLHost(t)
	useClock(t, clock0)
	key := make([]byte, 32)
	hAn, hBo, hRe := suppressHash(key, "an@example.com"), suppressHash(key, "bo@example.com"), suppressHash(key, "re@example.com")
	var inserted []struct {
		M    int64
		S, R string
	}
	interceptDB(t,
		sqlRule{"FROM members m WHERE m.id >", okCell(`[` +
			`{"id":1,"email":"An@Example.com","is_full":true},` +
			`{"id":2,"email":"bo@example.com","is_full":true,"consent_at":"2026-12-06T00:00:00Z"},` +
			`{"id":3,"email":"re@example.com","is_full":true,"consent_at":"2026-12-06T00:00:00Z"},` +
			`{"id":4,"email":"ok@example.com","is_full":true}]`)},
		sqlRule{"FROM suppressions", func(a []any) (string, int64, error) {
			return fmt.Sprintf(`[{"hash":%q,"reason":"unsubscribe","created_at":"2026-12-01T00:00:00Z"},`+
				`{"hash":%q,"reason":"bounce","created_at":"2026-12-01T00:00:00Z"},`+
				`{"hash":%q,"reason":"unsubscribe","created_at":"2026-12-01T00:00:00Z"}]`, hAn, hBo, hRe), 0, nil
		}},
		sqlRule{"INSERT INTO sends", func(a []any) (string, int64, error) {
			_ = json.Unmarshal([]byte(a[1].(string)), &inserted)
			return "", 4, nil
		}},
		sqlRule{"UPDATE issues SET fanout_after", okCell("")},
	)
	if _, err := fanoutPage(&issue{ID: 1, Audience: audience{"everyone", ""}}, key, postAccess{Level: "public"}); err != nil {
		t.Fatal(err)
	}
	want := map[int64][2]string{1: {"suppressed", "unsubscribe"}, 2: {"suppressed", "bounce"}, 3: {"queued", ""}, 4: {"queued", ""}}
	for _, r := range inserted {
		if got := [2]string{r.S, r.R}; got != want[r.M] {
			t.Errorf("member %d: %v, want %v", r.M, got, want[r.M])
		}
	}
	if len(inserted) != 4 {
		t.Fatalf("%d rows", len(inserted))
	}
}

// TestFanoutIdempotent (fake): a repeated page sends the same rows to the
// insert, which the unique key turns into no new rows; the cursor moves to the
// last member id and a short page is the end.
func TestFanoutIdempotent(t *testing.T) {
	useNLHost(t)
	key := make([]byte, 32)
	var cursor string
	var afterArgs []any
	interceptDB(t,
		sqlRule{"FROM members m WHERE m.id >", func(a []any) (string, int64, error) {
			afterArgs = append(afterArgs, a[0])
			return `[{"id":5,"email":"a@example.com","is_full":true},{"id":9,"email":"b@example.com","is_full":true}]`, 0, nil
		}},
		sqlRule{"FROM suppressions", okCell(`[]`)},
		sqlRule{"ON CONFLICT (issue_id, member_id) DO NOTHING", okCell("")},
		sqlRule{"UPDATE issues SET fanout_after", func(a []any) (string, int64, error) {
			cursor = a[1].(string)
			return "", 1, nil
		}},
	)
	for range 2 {
		done, err := fanoutPage(&issue{ID: 3, Audience: audience{"everyone", ""}, FanoutAfter: "4"}, key, postAccess{Level: "members"})
		if err != nil || !done || cursor != "9" {
			t.Fatalf("done=%v err=%v cursor=%q", done, err, cursor)
		}
	}
	if fmt.Sprint(afterArgs) != "[4 4]" {
		t.Errorf("after args %v", afterArgs)
	}
}

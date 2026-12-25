package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const pageSettings = `{"time_zone":"Asia/Kolkata","cfp_opens_at":"2027-02-01T09:00","cfp_closes_at":"2027-03-14T23:59",
"formats":[{"name":"Talk","minutes":30}],"levels":["Beginner","Advanced"],"tracks":[{"name":"Web","colour":"#112233"}],"cfp_consent":"I agree."}`

// cfpPageHost fakes the host for the call pages and counts the queries.
type cfpPageHost struct {
	settings string
	editable string
	queries  []string
	setErr   error
}

func (h *cfpPageHost) install(t *testing.T) {
	keyCache = testKey
	t.Cleanup(func() { keyCache = nil })
	callHost = func(fn string, args, out any) error {
		switch fn {
		case "settings.get":
			if h.setErr != nil {
				return h.setErr
			}
			return jsonInto(h.settings, out)
		case "db.query":
			q := args.(map[string]any)["sql"].(string)
			h.queries = append(h.queries, q)
			if strings.Contains(q, "to_jsonb(r)") {
				return fakeCell(out, h.editable)
			}
		}
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
}

func cfpPage(path string, q map[string]string) sdk.PageContext {
	return sdk.PageContext{Path: path, Query: q, Blocks: []sdk.Block{{ID: "s", Type: "cfp_status"}, {ID: "f", Type: "cfp_form"}, {ID: "x", Type: "text"}}}
}

func fill(t *testing.T, p sdk.PageContext) sdk.PageContext {
	t.Helper()
	out, err := pageFilter(p)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func content(t *testing.T, p sdk.PageContext, id string) map[string]any {
	t.Helper()
	for _, b := range p.Blocks {
		if b.ID == id {
			return b.Content
		}
	}
	t.Fatalf("no block %s", id)
	return nil
}

func TestCFPPageModes(t *testing.T) {
	for _, c := range []struct{ at, state, mode string }{
		{"2027-02-01T03:29:59Z", "soon", "soon"},
		{"2027-02-01T03:30:00Z", "open", "new"},
		{"2027-03-14T18:29:00Z", "closed", "closed"},
	} {
		(&cfpPageHost{settings: pageSettings}).install(t)
		at, _ := time.Parse(time.RFC3339, c.at)
		fixedClock(t, at)
		out := fill(t, cfpPage("/call-for-proposals", nil))
		st, f := content(t, out, "s"), content(t, out, "f")
		if st["state"] != c.state || st["line"] == "" || f["mode"] != c.mode {
			t.Errorf("at %s: status %v form %v", c.at, st, f)
		}
		if c.mode == "new" {
			if f["action"] != "/p/agenda/cfp" || f["ft"] == "" || f["consent"] != "I agree." {
				t.Errorf("new form = %v", f)
			}
			if o := f["formats"].([]option); len(o) != 1 || o[0].Value != "Talk" {
				t.Errorf("formats = %v", o)
			}
		} else if f["ft"] != nil {
			t.Errorf("%s form carries a token", c.mode)
		}
	}
}

func TestCFPPageMessages(t *testing.T) {
	(&cfpPageHost{settings: pageSettings}).install(t)
	fixedClock(t, time.Date(2027, 2, 10, 6, 30, 0, 0, time.UTC))
	st := content(t, fill(t, cfpPage("/call-for-proposals", map[string]string{"cfp": "sent"})), "s")
	if m, _ := st["message"].(string); !strings.Contains(m, "receipt") || st["alert"] != false {
		t.Errorf("sent = %v", st)
	}
	// an alert sits next to the fields while the form shows
	for code, text := range map[string]string{"limit": "most proposals", "full": "last hour", "early": "wait"} {
		out := fill(t, cfpPage("/call-for-proposals", map[string]string{"cfp": code}))
		f := content(t, out, "f")
		if m, _ := f["message"].(string); !strings.Contains(m, text) || f["alert"] != true {
			t.Errorf("%s: form = %v", code, f)
		}
		if _, ok := content(t, out, "s")["message"]; ok {
			t.Errorf("%s: status repeats the alert", code)
		}
	}
	st = content(t, fill(t, cfpPage("/call-for-proposals", map[string]string{"cfp": "<b>x</b>"})), "s")
	if _, ok := st["message"]; ok {
		t.Errorf("unknown code printed: %v", st)
	}
}

// The outcome is said once. An alert goes into the form when the form shows its
// fields, any other message into the status block when the page has one, and
// into the form when it stands alone.
func TestCFPMessageShownOnce(t *testing.T) {
	(&cfpPageHost{settings: pageSettings}).install(t)
	fixedClock(t, time.Date(2027, 2, 10, 6, 30, 0, 0, time.UTC))
	out := fill(t, cfpPage("/call-for-proposals", map[string]string{"cfp": "invalid"}))
	if _, ok := content(t, out, "s")["message"]; ok {
		t.Error("status repeats the alert")
	}
	if content(t, out, "f")["message"] == nil {
		t.Error("form has no alert")
	}
	out = fill(t, cfpPage("/call-for-proposals", map[string]string{"cfp": "sent"}))
	if content(t, out, "s")["message"] == nil {
		t.Error("status lost the receipt message")
	}
	if _, ok := content(t, out, "f")["message"]; ok {
		t.Error("form repeats the message")
	}
	only := sdk.PageContext{Path: "/call-for-proposals", Query: map[string]string{"cfp": "sent"}, Blocks: []sdk.Block{{ID: "f", Type: "cfp_form"}}}
	if content(t, fill(t, only), "f")["message"] == nil {
		t.Error("form alone lost the message")
	}
	// the call is closed: no fields, so the status block keeps the alert
	fixedClock(t, time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC))
	out = fill(t, cfpPage("/call-for-proposals", map[string]string{"cfp": "invalid"}))
	if content(t, out, "s")["message"] == nil {
		t.Error("status lost the alert while the form is closed")
	}
	if _, ok := content(t, out, "f")["message"]; ok {
		t.Error("closed form repeats the alert")
	}
}

// The field names in "f" count only with cfp=invalid, only from the fixed list
// and only for fields the form shows.
func TestCFPFieldErrorsParse(t *testing.T) {
	(&cfpPageHost{settings: pageSettings}).install(t)
	fixedClock(t, time.Date(2027, 2, 10, 6, 30, 0, 0, time.UTC))
	form := func(q map[string]string) map[string]any {
		return content(t, fill(t, cfpPage("/call-for-proposals", q)), "f")
	}
	if inv := form(map[string]string{"cfp": "sent", "f": "title,email"})["invalid"].(map[string]string); len(inv) != 0 {
		t.Errorf("f without cfp=invalid: %v", inv)
	}
	f := form(map[string]string{"cfp": "invalid", "f": "email,<script>,title,title,x,consent"})
	errs := f["errors"].([]map[string]string)
	if len(errs) != 3 || errs[0]["field"] != "title" || errs[1]["field"] != "email" || errs[2]["field"] != "consent" || errs[0]["href"] != "#cfp-title" {
		t.Errorf("errors = %v", errs)
	}
	if aria := f["aria"].(map[string]map[string]string); aria["title"]["invalid"] != "true" || aria["title"]["err"] != "cfp-title-err" || aria["bio"]["invalid"] != "false" {
		t.Errorf("aria = %v", aria)
	}
	editPage := sdk.PageContext{Path: "/cfp-edit", Query: map[string]string{"token": routeToken, "cfp": "invalid", "f": "email,consent,bio"}, Blocks: []sdk.Block{{ID: "f", Type: "cfp_form"}}}
	(&cfpPageHost{settings: pageSettings, editable: `{"id":7,"title":"Old","email":"ada@example.org","links":[]}`}).install(t)
	if errs := content(t, fill(t, editPage), "f")["errors"].([]map[string]string); len(errs) != 1 || errs[0]["field"] != "bio" {
		t.Errorf("edit form lists fields it does not show: %v", errs)
	}
}

func TestCFPEditPage(t *testing.T) {
	h := &cfpPageHost{settings: pageSettings,
		editable: `{"id":7,"title":"Old","abstract":"A","format":"talk","level":"","track":"Web","notes":"","email":"ada@example.org","name":"Ada Example","bio":"","links":["https://example.org/a","https://example.org/b"]}`}
	h.install(t)
	fixedClock(t, time.Date(2027, 2, 10, 6, 30, 0, 0, time.UTC))
	// /cfp-edit holds only the form, so the form says the outcome
	editPage := sdk.PageContext{Path: "/cfp-edit", Query: map[string]string{"token": routeToken, "cfp": "saved"}, Blocks: []sdk.Block{{ID: "f", Type: "cfp_form"}}}
	f := content(t, fill(t, editPage), "f")
	vals, _ := f["values"].(map[string]string)
	if f["mode"] != "edit" || f["token"] != routeToken || vals["title"] != "Old" || vals["links"] != "https://example.org/a https://example.org/b" ||
		f["action"] != "/p/agenda/cfp/edit" || f["withdraw"] != "/p/agenda/cfp/withdraw" || f["message"] != "Your changes are saved." {
		t.Errorf("edit form = %v", f)
	}
	if o := f["formats"].([]option); !o[0].Selected {
		t.Errorf("format not selected (case-insensitive): %v", o)
	}
	if len(h.queries) != 1 {
		t.Errorf("queries = %d", len(h.queries))
	}
}

func TestCFPEditPageGone(t *testing.T) {
	for _, c := range []struct {
		name, at, token, editable string
		queries                   int
	}{
		{"after close", "2027-03-14T18:29:00Z", routeToken, `{"id":7}`, 0},
		{"malformed token", "2027-02-10T06:30:00Z", "nope", `{"id":7}`, 0},
		{"unknown token", "2027-02-10T06:30:00Z", routeToken, `null`, 1},
	} {
		h := &cfpPageHost{settings: pageSettings, editable: c.editable}
		h.install(t)
		at, _ := time.Parse(time.RFC3339, c.at)
		fixedClock(t, at)
		f := content(t, fill(t, cfpPage("/cfp-edit", map[string]string{"token": c.token})), "f")
		if f["mode"] != "gone" || f["values"] != nil || len(h.queries) != c.queries {
			t.Errorf("%s: form %v, queries %d", c.name, f, len(h.queries))
		}
	}
}

func TestCFPPageFailsOpen(t *testing.T) {
	h := &cfpPageHost{setErr: errors.New("down")}
	h.install(t)
	in := cfpPage("/call-for-proposals", nil)
	if out := fill(t, in); content(t, out, "s") != nil || content(t, out, "f") != nil {
		t.Error("blocks changed although settings are unreadable")
	}
	h = &cfpPageHost{settings: pageSettings, editable: `{}`}
	h.install(t)
	fixedClock(t, time.Date(2027, 2, 10, 6, 30, 0, 0, time.UTC))
	callHost = func(fn string, args, out any) error {
		if fn == "db.query" {
			return errors.New("down")
		}
		return jsonInto(pageSettings, out)
	}
	if f := content(t, fill(t, cfpPage("/cfp-edit", map[string]string{"token": routeToken})), "f"); f != nil {
		t.Errorf("host error changed the form: %v", f)
	}
}

func TestCFPPageOtherPathsUntouched(t *testing.T) {
	callHost = func(fn string, _, _ any) error { t.Fatalf("host call %q", fn); return nil }
	for _, path := range []string{"/agenda", "/about"} {
		fill(t, cfpPage(path, nil))
	}
	fill(t, sdk.PageContext{Path: "/call-for-proposals", Blocks: []sdk.Block{{Type: "text"}}})
}

const answerRow = `{"title":"Fast pages","format":"Talk","track":"Web","answer_by":"2027-03-20"}`

func answerPage(q map[string]string) sdk.PageContext {
	return sdk.PageContext{Path: "/cfp-confirm", Query: q, Blocks: []sdk.Block{{ID: "a", Type: "cfp_answer"}, {ID: "x", Type: "text"}}}
}

func TestCFPAnswerFillsOpen(t *testing.T) {
	h := &cfpPageHost{settings: pageSettings, editable: answerRow}
	h.install(t)
	fixedClock(t, time.Date(2027, 3, 1, 6, 30, 0, 0, time.UTC))
	c := content(t, fill(t, answerPage(map[string]string{"token": routeToken})), "a")
	if c["state"] != "open" || c["title"] != "Fast pages" || c["line"] != "Talk, 30 minutes, Web track" || c["answer_by"] != "20 March" ||
		c["token"] != routeToken || c["ft"] == "" || c["action"] != "/p/agenda/cfp/answer" || c["message"] != nil {
		t.Errorf("content = %v", c)
	}
	for k, v := range c {
		if s, ok := v.(string); ok && strings.Contains(s, "@") {
			t.Errorf("%s carries an address: %q", k, s)
		}
	}
	if len(h.queries) != 1 || !strings.Contains(h.queries[0], "purpose = 'answer'") {
		t.Errorf("queries = %v", h.queries)
	}
	if x := content(t, fill(t, answerPage(map[string]string{"token": routeToken})), "x"); x != nil {
		t.Errorf("other block changed: %v", x)
	}
}

func TestCFPAnswerGoneToken(t *testing.T) {
	for name, c := range map[string]struct {
		token, row, msg string
		queries         int
	}{
		"not live":  {routeToken, `null`, "This form or link has expired. Please open the page again.", 1},
		"malformed": {"nope", `null`, "This form or link has expired. Please open the page again.", 0},
		"no token":  {"", `null`, "This form or link has expired. Please open the page again.", 0},
	} {
		h := &cfpPageHost{settings: pageSettings, editable: c.row}
		h.install(t)
		got := content(t, fill(t, answerPage(map[string]string{"token": c.token})), "a")
		if got["state"] != "gone" || got["message"] != c.msg || got["alert"] != true || len(h.queries) != c.queries {
			t.Errorf("%s: %v, queries %d", name, got, len(h.queries))
		}
	}
}

func TestCFPAnswerMessageCodes(t *testing.T) {
	for code, want := range map[string]string{
		"confirmed": "Thank you. You are on the agenda; we will send the day and room once it is set.",
		"declined":  "Thank you for telling us. Your talk is withdrawn.",
		"answered":  "This talk already has an answer.",
	} {
		(&cfpPageHost{settings: pageSettings, editable: `null`}).install(t)
		c := content(t, fill(t, answerPage(map[string]string{"token": routeToken, "cfp": code})), "a")
		if c["state"] != "gone" || c["message"] != want {
			t.Errorf("%s: %v", code, c)
		}
	}
	(&cfpPageHost{settings: pageSettings, editable: answerRow}).install(t)
	fixedClock(t, time.Date(2027, 3, 1, 6, 30, 0, 0, time.UTC))
	c := content(t, fill(t, answerPage(map[string]string{"token": routeToken, "cfp": "error"})), "a")
	if c["state"] != "open" || c["alert"] != true || c["message"] == nil {
		t.Errorf("error on a live token: %v", c)
	}
}

func TestCFPAnswerFailsOpen(t *testing.T) {
	(&cfpPageHost{setErr: errors.New("down")}).install(t)
	if c := content(t, fill(t, answerPage(map[string]string{"token": routeToken})), "a"); c != nil {
		t.Errorf("unreadable settings changed the block: %v", c)
	}
	(&cfpPageHost{settings: pageSettings}).install(t)
	callHost = func(fn string, args, out any) error {
		if fn == "db.query" {
			return errors.New("down")
		}
		return jsonInto(pageSettings, out)
	}
	if c := content(t, fill(t, answerPage(map[string]string{"token": routeToken})), "a"); c != nil {
		t.Errorf("host error changed the block: %v", c)
	}
}

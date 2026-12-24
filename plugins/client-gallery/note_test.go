package main

import (
	"strings"
	"testing"
)

func TestNoteSQLGuardWords(t *testing.T) {
	assertGuardWords(t, sqlNoteSave)
	assertGuardWords(t, sqlNoteDelete)
}

// notePost posts a note form for the fixture gallery.
func notePost(t *testing.T, body, cookie string) (status int, loc string) {
	t.Helper()
	res := publicPost(t, "/note/{code}", map[string]string{"code": doorCode}, body, map[string]string{"s": cookie}, "")
	return res.Status, res.Headers["Location"]
}

// TestNoteRouteRules checks size, refusal of long notes, and which statement runs.
func TestNoteRouteRules(t *testing.T) {
	tok := strings.Repeat("f", 64)
	h := pickerFake(t, map[string]any{"visitor": 12}, 0)
	writes := func() (sql string, args []any) {
		for _, c := range h.calls {
			if c.sql == sqlNoteSave || c.sql == sqlNoteDelete {
				sql, args = c.sql, c.args
			}
		}
		return
	}
	if s, loc := notePost(t, "file=m1&at=file&set=main&note=Warmer+please", tok); s != 303 || loc != "/g/abc1234567?photo=m1&set=main" {
		t.Errorf("save: %d %q", s, loc)
	}
	if sql, args := writes(); sql != sqlNoteSave || args[4] != "Warmer please" || args[2] != "m1" || args[1] != float64(12) {
		t.Errorf("save call: %.30q %v", sql, args)
	}
	h.calls = nil
	notePost(t, "file=m1&note=+%0D%0A+", tok)
	if sql, _ := writes(); sql != sqlNoteDelete {
		t.Errorf("blank note ran %.30q, want the delete", sql)
	}
	h.calls = nil
	if s, _ := notePost(t, "file=m1&note="+strings.Repeat("a", 501), tok); s != 303 {
		t.Errorf("long note status %d", s)
	}
	if sql, _ := writes(); sql != "" {
		t.Error("a 501-character note was written")
	}
	if len(h.calls) != 0 {
		t.Errorf("a refused note made %d host calls", len(h.calls))
	}
	notePost(t, "file=m1&note="+strings.Repeat("a", 500), tok)
	if sql, args := writes(); sql != sqlNoteSave || len([]rune(args[4].(string))) != 500 {
		t.Error("a 500-character note was not saved")
	}
	h.calls = nil
	notePost(t, "file=m1&note=a%00b%E2%80%8Bc", tok)
	if _, args := writes(); args[4] != "abc" {
		t.Errorf("controls kept: %q", args[4])
	}
	if s, _ := notePost(t, "file=m1&note="+strings.Repeat("a", 9000), tok); s != 413 {
		t.Errorf("oversize status %d", s)
	}
}

// TestNoteRouteRefusals checks a door, preview or closed refusal writes nothing and an unknown file id is not accepted.
func TestNoteRouteRefusals(t *testing.T) {
	tok := strings.Repeat("a", 64)
	for _, g := range []map[string]any{{"session": false}, {"preview": true}, {"closed": true}} {
		h := pickerFake(t, g, 0)
		if s, _ := notePost(t, "file=m1&note=hi", tok); s != 303 {
			t.Errorf("%v: %d", g, s)
		}
		for _, c := range h.calls {
			if c.sql == sqlNoteSave || c.sql == sqlNoteDelete {
				t.Errorf("%v: wrote", g)
			}
		}
	}
	h := newFakeHost(t)
	if s, loc := notePost(t, "note=hi", tok); s != 303 || loc != "/g/abc1234567" {
		t.Errorf("no file: %d %q", s, loc)
	}
	h.noCalls()
}

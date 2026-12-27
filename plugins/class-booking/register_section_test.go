package main

import (
	"strings"
	"testing"
)

func TestRegisterSectionRenders390(t *testing.T) {
	content := map[string]any{
		"screen": "register", "class": "Sample Class", "when": "Mon 8 Dec, 07:00", "instructor": "Instructor One", "booked": "3",
		"rows": []map[string]any{
			{"key": "a5", "label": "Ada O.", "mark": "late"},
			{"key": "b7", "label": "Ben T.", "mark": ""},
		},
		"walkins_left": 29, "action": "/p/class-booking/register/7.1800000000." + strings.Repeat("a", 32),
		"ft": strings.Repeat("b", 32), "saved": true,
	}
	out := renderSection(t, "class_register", content)
	for _, want := range []string{
		`<form method="post" action="/p/class-booking/register/`, `name="ft"`, `type="radio"`,
		"</label>", `<fieldset`, `<legend>Ada O.</legend>`, `<legend>Ben T.</legend>`, `name="m_a5"`, `name="m_b7"`,
		`name="walkin"`, "Save register", "Register saved.", "Instructor One", "3 booked",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("section lacks %q", want)
		}
	}
	if save, add := strings.Index(out, "Save register"), strings.Index(out, `value="add"`); save < 0 || add < 0 || save > add {
		t.Errorf("Save register at %d must precede Add at %d, so Enter saves", save, add)
	}
	for _, word := range []string{"In", "Late", "No"} {
		if !strings.Contains(out, "> "+word+"</label>") {
			t.Errorf("no visible %q label", word)
		}
	}
	if n := strings.Count(out, " checked"); n != 1 || !strings.Contains(out, `value="late" checked`) {
		t.Errorf("%d checked radios, want only the late one of Ada O.", n)
	}
	for _, banned := range []string{"<script", "<table", "style=", "width:"} {
		if strings.Contains(out, banned) {
			t.Errorf("section holds %q", banned)
		}
	}
	content["walkins_left"], content["saved"] = 0, false
	out = renderSection(t, "class_register", content)
	if strings.Contains(out, `name="walkin"`) || strings.Contains(out, "Register saved.") {
		t.Error("full walk-in list still offers a walk-in, or the saved notice stays")
	}

	out = renderSection(t, "class_register", map[string]any{"screen": "invalid"})
	if !strings.Contains(out, "This register link has expired or is not valid.") || strings.Contains(out, "<form") {
		t.Errorf("invalid screen = %q", out)
	}
	if out := renderSection(t, "class_register", map[string]any{}); strings.TrimSpace(out) != "" {
		t.Errorf("empty content prints %q", out)
	}
}

// A refused link gives the invalid screen without touching the database.
func TestRegisterContentInvalid(t *testing.T) {
	h := newFakeHost(t)
	key := []byte("0123456789abcdef0123456789abcdef")
	for _, tok := range []string{"", "garbage", "1.2.3"} {
		c, err := registerContent(map[string]string{"t": tok}, defaultSettings(), key)
		if err != nil || c["screen"] != "invalid" || c["rows"] != nil {
			t.Errorf("token %q: %v %v", tok, c, err)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls for malformed tokens", len(h.calls))
	}
}

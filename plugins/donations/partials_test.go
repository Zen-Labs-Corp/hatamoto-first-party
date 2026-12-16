package main

import (
	"encoding/json"
	"html/template"
	"strings"
	"testing"
	"time"
)

// statFuncMap names the stat funcs the way the host does for a theme.
func statFuncMap() template.FuncMap {
	fm := template.FuncMap{}
	for name, f := range statFuncs {
		fm["plugin_donations_"+name] = func(arg string) string {
			raw, _ := json.Marshal(arg)
			out, _ := f([]json.RawMessage{raw})
			return out
		}
	}
	return fm
}

func renderTemplate(t *testing.T, files []string, name string, data any) string {
	t.Helper()
	tpl, err := template.New("t").Funcs(statFuncMap()).ParseFiles(files...)
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := tpl.ExecuteTemplate(&sb, name, data); err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

func renderProgress(t *testing.T, entry string) string {
	return renderTemplate(t, []string{"partials/progress.html"}, "plugin/donations/progress", map[string]any{"entry": entry})
}

func TestProgressPartial(t *testing.T) {
	funcsHost(t, `{"goal_amount":10000,"goal_ends_on":"2026-01-04"}`)
	now = func() time.Time { return time.Date(2025, 12, 16, 12, 0, 0, 0, time.UTC) }
	out := renderProgress(t, "/campaigns/roof")
	for _, w := range []string{`<progress max="100" value="64" aria-label="64% of the £10,000 goal">64%</progress>`,
		"£6,410 raised of £10,000", "212 donors", "19 days left"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %s", w, out)
		}
	}
}

func TestProgressPartialNoGoal(t *testing.T) {
	funcsHost(t, `{"gift_examples":[]}`)
	out := renderProgress(t, "/campaigns/roof")
	if strings.Contains(out, "<progress") || !strings.Contains(out, "£6,410 raised") || strings.Contains(out, "left") {
		t.Errorf("no goal: %s", out)
	}
}

func TestProgressPartialUnresolvable(t *testing.T) {
	funcsHost(t, `{"goal_amount":10000}`)
	if out := renderProgress(t, "/missing"); out != "" {
		t.Errorf("unresolvable entry rendered %q", out)
	}
}

func TestDonateButtonPartial(t *testing.T) {
	files := []string{"partials/donate_button.html"}
	out := renderTemplate(t, files, "plugin/donations/donate_button", map[string]any{"entry": "/campaigns/winter-warmth"})
	if want := `<a class="donations-button" href="/donate?for=%2fcampaigns%2fwinter-warmth">Give now</a>`; out != want {
		t.Errorf("got %s", out)
	}
	out = renderTemplate(t, files, "plugin/donations/donate_button", map[string]any{"entry": "fund:roof", "label": "Give to this appeal"})
	if !strings.Contains(out, ">Give to this appeal</a>") || !strings.Contains(out, "for=fund%3aroof") {
		t.Errorf("label: %s", out)
	}
}

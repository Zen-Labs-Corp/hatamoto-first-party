package main

import (
	"os"
	"strings"
	"testing"
)

// uiFile reads a file of the admin page. There is no JS test harness, so the
// admin page is pinned by plain text checks.
func uiFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("ui/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRulesTableStacksOnPhones(t *testing.T) {
	if js := uiFile(t, "app.js"); !strings.Contains(js, `className: "cb-rules"`) {
		t.Error("the repeating classes table has no cb-rules class")
	}
	css := uiFile(t, "app.css")
	for _, want := range []string{"@media (max-width: 600px)", "table.cb-rules td.cb-actions"} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css lacks %q", want)
		}
	}
}

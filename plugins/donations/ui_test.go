package main

import (
	"os"
	"strings"
	"testing"
)

// The destination list is capped, so the offline form must keep a free-text
// field for a path or entry id, and the script must send it.
func TestOfflineFormHasFreeTextDestination(t *testing.T) {
	html, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	js, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), `id="o-other"`) {
		t.Error("index.html lost the free-text destination field")
	}
	if !strings.Contains(string(js), `$("#o-other").value`) {
		t.Error("app.js does not send the free-text destination")
	}
}

// The route answers "queued" when the receipt mail failed; the admin must say so.
func TestOfflineSaveShowsReceiptFailure(t *testing.T) {
	js, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), `out.receipt === "queued"`) {
		t.Error("app.js ignores a failed receipt")
	}
}

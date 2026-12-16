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

// The plugin iframe is sandboxed without allow-forms, so a native submit is
// blocked before any handler runs: the buttons must be driven by click.
func TestAdminButtonsAreNotSubmit(t *testing.T) {
	html, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(html), `type="submit"`) {
		t.Error("index.html has a type=submit button; the sandboxed frame blocks form submission")
	}
	for _, id := range []string{"o-save", "f-show"} {
		if !strings.Contains(string(html), `<button id="`+id+`" type="button"`) {
			t.Errorf("button %s must be type=button", id)
		}
	}
}

// The Gift Aid figure and file address show only when the summary carries them.
func TestAdminShowsGiftAidExport(t *testing.T) {
	html, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	js, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), `id="giftaid-address"`) || !strings.Contains(string(html), `id="giftaid" class="export" hidden`) {
		t.Error("index.html lost the Gift Aid export address")
	}
	if !strings.Contains(string(js), "s.giftaid_csv") || !strings.Contains(string(js), `$("#fig-giftaid").textContent = s.giftaid_claim`) {
		t.Error("app.js does not read the Gift Aid summary keys")
	}
}

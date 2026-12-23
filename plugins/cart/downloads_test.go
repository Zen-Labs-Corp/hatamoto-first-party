package main

import (
	"encoding/json"
	"regexp"
	"testing"
)

func TestDownloadToken(t *testing.T) {
	const tok = "0123456789abcdef0123456789abcdef"
	const media = "11111111-2222-3333-4444-555555555555"
	got := dlToken(tok, 1, media)
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(got) {
		t.Fatalf("token %q is not 32 lower hex", got)
	}
	if dlToken(tok, 1, media) != got {
		t.Error("token is not deterministic")
	}
	for name, other := range map[string]string{
		"pos":   dlToken(tok, 2, media),
		"media": dlToken(tok, 1, "11111111-2222-3333-4444-555555555556"),
		"order": dlToken("fedcba9876543210fedcba9876543210", 1, media),
	} {
		if other == got {
			t.Errorf("token does not differ by %s", name)
		}
	}
	h := dlHash(got)
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(h) || h == got {
		t.Errorf("hash %q", h)
	}
}

func TestDownloadsOnOrderView(t *testing.T) {
	var o orderView
	doc := `{"id":1,"digital_consent_at":"2026-01-02T03:04:05Z","lines":[{"pos":1},{"pos":2}],
"downloads":[{"pos":1,"media_id":"m","used":0,"max_uses":5,"until":"2026-02-01T00:00:00Z"},
{"pos":2,"media_id":"n","used":2,"started":true,"max_uses":5,"until":"2026-02-01T00:00:00Z"}]}`
	if err := json.Unmarshal([]byte(doc), &o); err != nil {
		t.Fatal(err)
	}
	if len(o.Downloads) != 2 || o.DigitalConsentAt == nil {
		t.Fatalf("decoded %+v", o)
	}
	if !o.digitalLine(1) || !o.digitalLine(2) || o.digitalLine(3) {
		t.Error("digitalLine")
	}
	if o.downloadStarted(1) || !o.downloadStarted(2) {
		t.Error("downloadStarted")
	}
}

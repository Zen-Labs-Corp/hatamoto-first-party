package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"hatamoto.dev/sdk"
)

// golden compares v with testdata/golden/<name>. The files were captured from
// the 0.2.1 code: a hotel site (no stay_kind anywhere) must keep producing
// exactly these bytes. STAY_GOLDEN_WRITE=1 rewrites them and is not to be used
// to make a failing comparison pass.
func golden(t *testing.T, name string, v any) {
	t.Helper()
	got, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", "golden", name)
	if os.Getenv("STAY_GOLDEN_WRITE") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from the 0.2.1 golden:\n%s", name, got)
	}
}

func TestGoldenJSONLD(t *testing.T) {
	enrichHost(t)
	golden(t, "jsonld_room.json", enrich(t, roomDoc()).Doc)
	golden(t, "jsonld_home.json", enrich(t, homeDoc()).Doc)
}

// TestGoldenQuotes prices stays of 1, 7, 28 and 30 nights; the fixture has one
// undated base price, so every length is available.
func TestGoldenQuotes(t *testing.T) {
	d, q := fixture()
	out := map[string]any{}
	for _, n := range []int{1, 7, 28, 30} {
		q.CheckOut = addDays(q.CheckIn, n)
		out[strconv.Itoa(n)] = evaluate(d, q, defaultSettings())
	}
	golden(t, "quotes.json", out)
}

// TestGoldenPages freezes the content and the rendered HTML of the guest
// booking steps of a hotel site.
func TestGoldenPages(t *testing.T) {
	out, _ := bookPage(t, twoPlanCell, nil)
	golden(t, "page_search.json", pageGolden(t, out.Blocks[0], "stay_search"))

	q := map[string]string{"rate": "saver"}
	for k, v := range searchQuery {
		q[k] = v
	}
	out, _ = bookPage(t, twoPlanCell, q)
	golden(t, "page_results.json", pageGolden(t, out.Blocks[0], "stay_results"))

	h := flowHost(t)
	origNonce := formNonce
	formNonce = func() string { return "0123456789abcdef" }
	t.Cleanup(func() { formNonce = origNonce })
	golden(t, "page_rates.json", pageGolden(t, ratesPage(t, h, map[string]string{"rate": "saver"}).Blocks[0], "stay_rates"))

	c, html := confirmedPage(t, checkinOnSettings)
	golden(t, "page_confirmed.json", map[string]any{"content": c, "html": html})
}

func pageGolden(t *testing.T, b sdk.Block, section string) map[string]any {
	t.Helper()
	if b.Type != section {
		t.Fatalf("block type %q, want %q", b.Type, section)
	}
	return map[string]any{"content": b.Content, "html": renderSection(t, section, b.Content)}
}

func TestGoldenConfirmMail(t *testing.T) {
	h := newMailHost(t)
	h.put(4)
	_ = enqueueMail(mailConfirm, 4, "")
	h.drain(t)
	if len(h.sent) == 0 {
		t.Fatal("no mail sent")
	}
	m := h.sent[0]
	golden(t, "mail_confirm.json", map[string]string{"subject": m.Subject, "text": m.Text, "html": m.HTML})
}

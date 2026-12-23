package main

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
)

func printLinesJSON(n int, first string) string {
	rows := make([]string, n)
	for i := range rows {
		d := fmt.Sprintf("Line item number %d", i+1)
		if i == 0 {
			d = first
		}
		rows[i] = fmt.Sprintf(`{"position":%d,"description":%q,"qty_h":150,"unit":"h","unit_price_minor":10000}`, i, d)
	}
	return "[" + strings.Join(rows, ",") + "]"
}

func sentVersionJSON(lines string) string {
	return `{"version":2,"rev":3,"sent_at":"2026-12-23T10:00:00Z","valid_until":"2027-01-07","currency":"GBP","tax_rate_bp":2000,
"terms":"Pay in 14 days","notice":"No refunds","subtotal_minor":150000,"tax_minor":30000,"total_minor":180000,"deposit_minor":36000,
"hash":"` + strings.Repeat("a", 64) + `","lines":` + lines + `}`
}

func TestPrintSentVersion(t *testing.T) {
	h := quoteHost(t, quoteDoc("a@b.c", "quoted", "null", sentVersionJSON(printLinesJSON(10, "Plain"))))
	resp := servePrint(req(editor, "7", ""))
	if resp.Status != http.StatusOK || resp.Headers["Content-Type"] != "text/html; charset=utf-8" {
		t.Fatalf("reply = %d %v", resp.Status, resp.Headers)
	}
	body := resp.Body
	if !strings.Contains(body, "@page { size: A4 portrait") || !strings.Contains(body, "break-inside: avoid") {
		t.Error("A4 page rules missing")
	}
	if got := strings.Count(body, "Line item number"); got != 9 || !strings.Contains(body, "Plain") {
		t.Errorf("rows = %d", got)
	}
	for _, want := range []string{"Quote Q-1042", "Version 2, sent 23 December 2026", "Valid until 7 January 2027", "GBP 1800.00", "GBP 360.00", "Tax 20%", "1.5 h", "Pay in 14 days", "No refunds", "Acme", "Ada Lovelace"} {
		if !strings.Contains(body, want) {
			t.Errorf("print lacks %q", want)
		}
	}
	if strings.Contains(body, "Draft</span>") || strings.Contains(body, "http") {
		t.Error("a sent quote is marked draft, or the page links out")
	}
	if len(h.mails) != 0 || quoteExecs(h) != 0 {
		t.Error("print wrote or mailed")
	}
	if out := os.Getenv("QUOTES_PRINT_OUT"); out != "" {
		if err := os.WriteFile(out, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPrintEscapesText(t *testing.T) {
	quoteHost(t, quoteDoc("a@b.c", "quoted", "null", sentVersionJSON(printLinesJSON(1, `<script>alert(1)</script>`))))
	body := servePrint(req(owner, "7", "")).Body
	if strings.Contains(body, "<script>") || !strings.Contains(body, "&lt;script&gt;") {
		t.Error("a line description is not escaped")
	}
}

func TestPrintDraftIsMarked(t *testing.T) {
	draft := `{"version":1,"rev":1,"valid_until":"","lines":[` +
		`{"description":"Core","qty_h":100,"unit_price_minor":100000},` +
		`{"description":"Extra ticked","qty_h":100,"unit_price_minor":5000,"optional":true,"ticked":true},` +
		`{"description":"Extra open","qty_h":100,"unit_price_minor":7000,"optional":true}]}`
	quoteHost(t, quoteDoc("a@b.c", "new", draft, "null"))
	resp := servePrint(req(owner, "7", ""))
	body := resp.Body
	if resp.Status != 200 || !strings.Contains(body, `<span class="draft">Draft</span>`) {
		t.Fatalf("draft not marked: %d", resp.Status)
	}
	// 1050.00 + 20% = 1260.00; the open extra is listed apart and not counted.
	for _, want := range []string{"GBP 1260.00", "Optional extras (not included)", "optional, included", "Extra open"} {
		if !strings.Contains(body, want) {
			t.Errorf("draft print lacks %q", want)
		}
	}
}

func TestPrintVersionQueryAndMissing(t *testing.T) {
	h := quoteHost(t, quoteDoc("a@b.c", "quoted", "null", sentVersionJSON(printLinesJSON(1, "x"))))
	r := req(owner, "7", "")
	r.Query["version"] = []string{"1"}
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case quoteSQL:
			return quoteDoc("a@b.c", "quoted", "null", sentVersionJSON(printLinesJSON(1, "x"))), nil
		case sentVersionSQL:
			return strings.Replace(sentVersionJSON(printLinesJSON(1, "Old line")), `"version":2`, `"version":1`, 1), nil
		}
		return "null", nil
	}
	if resp := servePrint(r); resp.Status != 200 || !strings.Contains(resp.Body, "Old line") || !strings.Contains(resp.Body, "Version 1,") {
		t.Errorf("?version=1 = %d", resp.Status)
	}
	r.Query["version"] = []string{"zero"}
	if resp := servePrint(r); resp.Status != 404 {
		t.Errorf("bad version = %d", resp.Status)
	}
	quoteHost(t, quoteDoc("a@b.c", "new", "null", "null"))
	if resp := servePrint(req(owner, "7", "")); resp.Status != 404 {
		t.Errorf("nothing to print = %d", resp.Status)
	}
}

func TestPrintQtyAndPercent(t *testing.T) {
	for h, want := range map[int64]string{100: "1", 1400: "14", 150: "1.5", 25: "0.25", 105: "1.05"} {
		if got := formatQty(h); got != want {
			t.Errorf("formatQty(%d) = %q, want %q", h, got, want)
		}
	}
	for bp, want := range map[int]string{2000: "20%", 725: "7.25%", 0: "0%", 50: "0.5%"} {
		if got := formatBP(bp); got != want {
			t.Errorf("formatBP(%d) = %q, want %q", bp, got, want)
		}
	}
}

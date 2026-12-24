package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const testImportID = "0123456789abcdef0123456789abcdef"

// importBody makes the request body of one part from a fixture or from rows.
func importBody(t *testing.T, in importPart) string {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func fixturePart(t *testing.T, name string, src importSource) importPart {
	t.Helper()
	h, rows, lines := readImportFixture(t, name)
	return importPart{Import: testImportID, Part: 1, Parts: 1, Source: src, Header: h, Rows: rows, Lines: lines, Total: len(rows)}
}

func importRequest(method, role, body string, dry bool) sdk.HTTPRequest {
	r := adminRequest(method, routeAdminImport, role)
	r.Body = body
	if dry {
		r.Query = map[string][]string{"dry": {"1"}}
	}
	return r
}

func TestImportRoutesOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	for _, m := range []string{"GET", "POST"} {
		for _, role := range []string{"editor", ""} {
			resp, err := serve(importRequest(m, role, "{}", true))
			if err != nil || resp.Status != 403 {
				t.Errorf("%s as %q = %d %v, want 403", m, role, resp.Status, err)
			}
		}
	}
	if len(h.calls) != 0 || h.listCalls != 0 {
		t.Errorf("a refusal made host calls: %d db, %d list", len(h.calls), h.listCalls)
	}
}

// serveAdmin reaches the import handler for the literal path (the host router
// prefers it to /admin/products/{id}).
func TestImportPatternReachesImportHandler(t *testing.T) {
	newFakeHost(t)
	resp := serveAdmin(importRequest("POST", "owner", "not json", true))
	if resp.Status != 400 {
		t.Fatalf("status %d, want the import handler's 400", resp.Status)
	}
	if resp = serveAdmin(importRequest("GET", "owner", "", false)); resp.Status != 200 || !strings.Contains(resp.Body, `"state":"none"`) {
		t.Fatalf("GET = %d %s, want the import handler's empty state", resp.Status, resp.Body)
	}
}

func TestImportRefusals(t *testing.T) {
	newFakeHost(t)
	ok := fixturePart(t, "import_shopify.csv", sourceShopify)
	for name, mut := range map[string]func(*importPart){
		"bad id":       func(p *importPart) { p.Import = "xyz" },
		"bad source":   func(p *importPart) { p.Source = "etsy" },
		"bad part":     func(p *importPart) { p.Part = 2 },
		"over rows":    func(p *importPart) { p.Total = maxImportRows + 1 },
		"lines":        func(p *importPart) { p.Lines = p.Lines[:1] },
		"no header":    func(p *importPart) { p.Header = nil },
		"rows > total": func(p *importPart) { p.Total = 1 },
	} {
		p := ok
		mut(&p)
		resp, _ := serve(importRequest("POST", "owner", importBody(t, p), true))
		if resp.Status != 400 {
			t.Errorf("%s: status %d, want 400", name, resp.Status)
		}
	}
	big := ok
	big.Rows = [][]string{{strings.Repeat("a", maxImportPart)}}
	big.Lines = []int{2}
	big.Total = 1
	if resp, _ := serve(importRequest("POST", "owner", importBody(t, big), true)); resp.Status != 400 {
		t.Errorf("a part over 900 KiB = %d, want 400", resp.Status)
	}
	if resp, _ := serve(importRequest("POST", "owner", `{"import":"`+testImportID+`","extra":1}`, true)); resp.Status != 400 {
		t.Errorf("unknown key = %d, want 400", resp.Status)
	}
}

func TestImportDryRunWritesNothingAndMarksExisting(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"currency":"EUR"}`
	h.list = func(args map[string]any) (string, error) {
		return `{"items":[{"id":"e1","schema_slug":"product","slug":"canvas-tote","name":"Tote","status":"draft"},{"id":"e2","schema_slug":"page","slug":"wool-socks"}]}`, nil
	}
	resp, err := serve(importRequest("POST", "owner", importBody(t, fixturePart(t, "import_shopify.csv", sourceShopify)), true))
	if err != nil || resp.Status != 200 {
		t.Fatalf("%d %v %s", resp.Status, err, resp.Body)
	}
	if len(h.calls) != 0 {
		t.Fatalf("a dry run made %d db calls", len(h.calls))
	}
	var out struct {
		OK       bool         `json:"ok"`
		Products []dryProduct `json:"products"`
		Skipped  []importSkip `json:"skipped"`
		Images   int          `json:"images"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &out); err != nil || !out.OK {
		t.Fatalf("%v %s", err, resp.Body)
	}
	if len(out.Products) != 6 || len(out.Skipped) != 3 || out.Images != 4 {
		t.Fatalf("products %d skipped %d images %d", len(out.Products), len(out.Skipped), out.Images)
	}
	exists := 0
	for _, p := range out.Products {
		if p.Exists {
			exists++
			if p.Slug != "canvas-tote" {
				t.Errorf("%s marked as existing", p.Slug)
			}
		}
	}
	if exists != 1 {
		t.Errorf("%d products marked as existing, want 1 (only product entries count)", exists)
	}
	if tote := out.Products[0]; tote.Variants != 6 || tote.Options != 2 || tote.Stock != 25 || tote.Price != "24.00" {
		t.Errorf("tote %+v", tote)
	}
}

func TestImportDryRunFreesInstanceCaches(t *testing.T) {
	t.Cleanup(func() { resetMembersCache(); resetViewCache() })
	h := newFakeHost(t)
	h.settings = `{"currency":"EUR"}`
	h.list = func(args map[string]any) (string, error) {
		return `{"items":[{"id":"e1","schema_slug":"product","slug":"canvas-tote","name":"Tote","status":"draft"}]}`, nil
	}
	fillInstanceCaches(t)
	resp, err := serve(importRequest("POST", "owner", importBody(t, fixturePart(t, "import_shopify.csv", sourceShopify)), true))
	if err != nil || resp.Status != 200 {
		t.Fatalf("%d %v %s", resp.Status, err, resp.Body)
	}
	if !instanceCachesEmpty() {
		t.Error("the instance caches survived the dry run")
	}
	if !strings.Contains(resp.Body, `"exists":true`) {
		t.Errorf("the existing product is not marked: %s", resp.Body)
	}
}

func TestImportPayloadRoundTrip(t *testing.T) {
	// Multi-byte text across part boundaries must survive the cut.
	var es []payloadEntry
	for i := 0; i < 20; i++ {
		es = append(es, payloadEntry{S: "p" + string(rune('a'+i)), N: "Caf\u00e9 \u65e5\u672c\u8a9e " + strings.Repeat("\u00fc", 50),
			A: map[string]any{"details": "<p>" + strings.Repeat("\u65e5", 120) + " & more</p>", "price": 5.5}})
	}
	p := importPayload{I: testImportID, B: 2, N: 3, E: es}
	parts, ok := encodePayloadParts(p)
	if !ok {
		t.Fatal("did not fit")
	}
	if len(parts) < 2 {
		t.Fatalf("%d parts, want a cut", len(parts))
	}
	for k, v := range parts {
		if len(v) > payloadPartBytes || !strings.HasPrefix(k, "payload") {
			t.Errorf("%s: %d bytes", k, len(v))
		}
	}
	if strings.Contains(parts["payload"], `\u003c`) {
		t.Error("HTML is escaped, which makes the payload larger")
	}
	got, err := decodeImportPayload(joinPayload(parts))
	if err != nil {
		t.Fatal(err)
	}
	if got.I != p.I || got.B != 2 || got.N != 3 || len(got.E) != 20 || got.E[7].N != es[7].N || got.E[19].A["details"] != es[19].A["details"] {
		t.Fatalf("round trip changed the payload: %+v", got.E[0])
	}
	// Over 15 x 4000 bytes does not encode.
	es = append(es, payloadEntry{S: "huge", N: "Huge", A: map[string]any{"details": strings.Repeat("x", maxBatchPayload)}})
	if _, ok := encodePayloadParts(importPayload{I: testImportID, B: 1, N: 1, E: es}); ok {
		t.Error("an oversized payload encoded")
	}
	for _, bad := range []string{``, `{}`, `{"i":"x","b":1,"n":1,"e":[{"s":"a","n":"A"}]}`,
		`{"i":"` + testImportID + `","b":2,"n":1,"e":[{"s":"a","n":"A"}]}`,
		`{"i":"` + testImportID + `","b":1,"n":1,"e":[{"s":"Bad Slug","n":"A"}]}`,
		`{"i":"` + testImportID + `","b":1,"n":1,"e":[]}`,
		`{"i":"` + testImportID + `","b":1,"n":1,"e":[{"s":"a","n":"A"}],"x":1}`} {
		if _, err := decodeImportPayload(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

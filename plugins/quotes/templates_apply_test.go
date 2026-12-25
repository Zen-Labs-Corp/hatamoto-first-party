package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

const applyTemplateJSON = `{"id":4,"name":"Day hire","package_entry_id":null,"min_total_minor":0,
"min_by_day_group":{"sat":{"min_units":0,"min_total_minor":1200000}},"notes":"",
"lines":[{"position":0,"kind":"date_price","label":"Hire","unit_price_minor":0,"min_units":0,"optional":false},
{"position":1,"kind":"per_unit","label":"Feast","unit_price_minor":6800,"min_units":0,"optional":false}]}`

const applyPriceBook = `{"seasons":[{"id":1,"name":"S","from":"2030-01-01","to":"2030-12-31"}],
"prices":[{"resource":"hall","season_id":1,"day_group":"sat","amount_minor":790000}],"specials":[]}`

// applyHost fakes a quote whose request asks for units on a Saturday; heldOn
// is the held date of the quote ("" none).
func applyHost(t *testing.T, source string) *fakeHost {
	h := quoteHost(t, quoteDoc("a@b.c", "new", oneLineDraft, "null"))
	h.settings = `{"currency":"GBP","resource_type":"room","units_label":"guests"}`
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case templateByIDSQL:
			if c.args[0] == int64(4) {
				return applyTemplateJSON, nil
			}
		case applySourceSQL:
			return source, nil
		case priceBookSQL:
			return applyPriceBook, nil
		}
		if strings.Contains(c.sql, "'ref', q.prefix") {
			return quoteDoc("a@b.c", "new", oneLineDraft, "null"), nil
		}
		return "null", nil
	}
	return h
}

func applyReq(templateID, rev int) string {
	return fmt.Sprintf(`{"template_id":%d,"rev":%d}`, templateID, rev)
}

func TestApplyTemplateWritesLinesThenMinimum(t *testing.T) {
	h := applyHost(t, `{"units":60,"asked_date":null,"resource":"","held_resource":"hall","held_on":"2030-06-15"}`)
	resp := serveQuoteTemplate(req(owner, "7", applyReq(4, 2)))
	if resp.Status != http.StatusOK || replyMap(t, resp)["unpriced"] != 0.0 {
		t.Fatalf("reply = %d %s", resp.Status, resp.Body)
	}
	var saved, upsert *call
	for _, c := range h.dbCalls() {
		c := c
		switch c.sql {
		case saveDraftSQL:
			saved = &c
		case upsertMinimumSQL:
			upsert = &c
		}
	}
	if saved == nil || upsert == nil {
		t.Fatalf("save %v upsert %v", saved, upsert)
	}
	lines := saved.args[6].(string)
	for _, want := range []string{`"description":"Hire"`, `"unit_price_minor":790000`, `"qty_h":6000`, `"unit":"guests"`,
		`"description":"` + minSpendLabel + `"`, `"unit_price_minor":2000`} {
		if !strings.Contains(lines, want) {
			t.Errorf("lines lack %s: %s", want, lines)
		}
	}
	if upsert.args[1] != int64(4) || upsert.args[2] != int64(1200000) {
		t.Errorf("upsert args = %v", upsert.args)
	}
}

func TestApplyTemplateWithoutDatesLeavesDatePriceUnpriced(t *testing.T) {
	h := applyHost(t, `{"units":60,"asked_date":"2030-06-15","resource":"Hall","held_resource":null,"held_on":null}`)
	h.settings = `{"currency":"GBP"}` // dates are off: no resource_type
	resp := serveQuoteTemplate(req(owner, "7", applyReq(4, 2)))
	if resp.Status != http.StatusOK || replyMap(t, resp)["unpriced"] != 1.0 {
		t.Fatalf("reply = %d %s", resp.Status, resp.Body)
	}
	for _, c := range h.dbCalls() {
		if c.sql == priceBookSQL {
			t.Error("read prices while dates are off")
		}
	}
}

func TestApplyTemplateStaleRevWritesNoMinimum(t *testing.T) {
	h := applyHost(t, `{"units":60,"asked_date":null,"resource":"","held_resource":null,"held_on":null}`)
	h.affected = func(call) int64 { return 0 }
	resp := serveQuoteTemplate(req(owner, "7", applyReq(4, 1)))
	if resp.Status != http.StatusConflict {
		t.Fatalf("reply = %d %s", resp.Status, resp.Body)
	}
	for _, c := range h.dbCalls() {
		if c.sql == upsertMinimumSQL {
			t.Error("minimum written after a stale save")
		}
	}
}

func TestApplyTemplateMissingTemplateIs404(t *testing.T) {
	applyHost(t, `{"units":1}`)
	if resp := serveQuoteTemplate(req(owner, "7", applyReq(9, 2))); resp.Status != http.StatusNotFound {
		t.Errorf("status = %d", resp.Status)
	}
	if resp := serveQuoteTemplate(req(nil, "7", applyReq(4, 2))); resp.Status != http.StatusForbidden {
		t.Errorf("guest = %d", resp.Status)
	}
}

func TestApplyTemplateSQLGuards(t *testing.T) {
	for _, q := range []string{applySourceSQL, templateByIDSQL, upsertMinimumSQL, quoteMinimumSQL} {
		assertGuardWords(t, q)
	}
}

func TestQuoteSaveKeepsMinimumTopUp(t *testing.T) {
	h := quoteHost(t, quoteDoc("a@b.c", "new", oneLineDraft, "null"))
	base := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == quoteMinimumSQL {
			return "1200000", nil
		}
		return base(c)
	}
	ok := `[{"description":"A","qty_h":100,"unit":"","unit_price_minor":688000},` +
		`{"description":"` + minSpendLabel + `","qty_h":100,"unit":"","unit_price_minor":999}]`
	if resp := serveQuoteSave(req(owner, "7", saveBody(2, ok, ""))); resp.Status != 200 {
		t.Fatalf("save = %d %s", resp.Status, resp.Body)
	}
	for _, c := range h.dbCalls() {
		if c.sql == saveDraftSQL {
			lines := c.args[6].(string)
			if strings.Count(lines, minSpendLabel) != 1 || !strings.Contains(lines, `"unit_price_minor":512000`) {
				t.Errorf("lines = %s", lines)
			}
			return
		}
	}
	t.Error("draft not saved")
}

func TestQuoteSaveWithoutMinimumIsUntouched(t *testing.T) {
	h := quoteHost(t, quoteDoc("a@b.c", "new", oneLineDraft, "null"))
	ok := `[{"description":"A","qty_h":100,"unit":"","unit_price_minor":1000}]`
	serveQuoteSave(req(owner, "7", saveBody(2, ok, "")))
	for _, c := range h.dbCalls() {
		if c.sql == saveDraftSQL {
			want := `[{"position":0,"description":"A","qty_h":100,"unit":"","unit_price_minor":1000,"optional":false,"ticked":false,"line_total_minor":0}]`
			if c.args[6] != want {
				t.Errorf("lines = %v, want %s", c.args[6], want)
			}
			return
		}
	}
	t.Error("draft not saved")
}

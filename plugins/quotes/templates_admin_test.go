package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func templateBody(t *testing.T, mut func(*quoteTemplate)) string {
	t.Helper()
	tpl := venueTemplate()
	if mut != nil {
		mut(&tpl)
	}
	b, err := json.Marshal(tpl)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTemplateSQLGuardWords(t *testing.T) {
	for _, q := range []string{listTemplatesSQL, saveTemplateSQL, deleteTemplateSQL} {
		assertGuardWords(t, q)
	}
}

func TestTemplateRoutesRefuseGuests(t *testing.T) {
	newFakeHost(t)
	for name, f := range map[string]func(sdk.HTTPRequest) sdk.HTTPResponse{
		"list": serveTemplates, "save": serveTemplateSave, "delete": serveTemplateDelete,
	} {
		if resp := f(req(nil, "1", `{}`)); resp.Status != http.StatusForbidden {
			t.Errorf("%s: status %d for a guest", name, resp.Status)
		}
	}
}

func TestServeTemplatesPackageErrorGivesEmptyList(t *testing.T) {
	h := newFakeHost(t)
	h.settings = "{}"
	h.answer = func(c call) (string, error) {
		return `[{"id":3,"name":"Day hire","min_total_minor":0,"min_by_day_group":{},"notes":"","lines":[]}]`, nil
	}
	resp := serveTemplates(req(editor, "", ""))
	if resp.Status != 200 {
		t.Fatalf("status %d: %s", resp.Status, resp.Body)
	}
	m := replyMap(t, resp)
	if pk, ok := m["packages"].([]any); !ok || len(pk) != 0 {
		t.Errorf("packages = %v, want []", m["packages"])
	}
	if ts := m["templates"].([]any); len(ts) != 1 || m["dates_on"] != false || m["units_label"] == nil {
		t.Errorf("reply = %v", m)
	}
	if g, ok := m["day_groups"].([]any); !ok || len(g) == 0 {
		t.Errorf("day_groups = %v", m["day_groups"])
	}
}

func TestServeTemplatesDatabaseError(t *testing.T) {
	h := newFakeHost(t)
	h.settings = "{}"
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: secret detail"}
	}
	if resp := serveTemplates(req(editor, "", "")); resp.Status != 503 || strings.Contains(resp.Body, "secret") {
		t.Errorf("db error -> %d %q", resp.Status, resp.Body)
	}
}

func TestServeTemplateSave(t *testing.T) {
	h := newFakeHost(t)
	h.settings = "{}"
	resp := serveTemplateSave(req(editor, "", templateBody(t, nil)))
	if resp.Status != 200 {
		t.Fatalf("create -> %d %s", resp.Status, resp.Body)
	}
	c := h.dbCalls()
	if len(c) != 1 || c[0].fn != sdk.FnDBExec {
		t.Fatalf("db calls = %+v", c)
	}
	a := c[0].args
	if len(a) != 7 || a[0] != int64(0) || a[1] != "Day hire" || a[2] != "" || a[3] != int64(0) || a[5] != "" {
		t.Fatalf("args = %#v", a)
	}
	var lines []templateLine
	if err := json.Unmarshal([]byte(a[6].(string)), &lines); err != nil || len(lines) != 5 || lines[4].Position != 4 {
		t.Errorf("lines arg = %v, %v", a[6], err)
	}
	if !strings.Contains(a[4].(string), `"sat"`) {
		t.Errorf("min_by_day_group arg = %v", a[4])
	}

	// An unknown id changes no row: 404. The cap changes none either: 409.
	h.affected = func(call) int64 { return 0 }
	upd := templateBody(t, func(x *quoteTemplate) { x.ID = 9 })
	if resp := serveTemplateSave(req(editor, "", upd)); resp.Status != 404 {
		t.Errorf("unknown id -> %d", resp.Status)
	}
	if resp := serveTemplateSave(req(editor, "", templateBody(t, nil))); resp.Status != 409 {
		t.Errorf("cap -> %d", resp.Status)
	}
}

func TestServeTemplateSaveValidates(t *testing.T) {
	h := newFakeHost(t)
	h.settings = "{}"
	for name, mut := range map[string]func(*quoteTemplate){
		"bad kind":      func(x *quoteTemplate) { x.Lines[0].Kind = "flat" },
		"50 lines":      func(x *quoteTemplate) { x.Lines = make([]templateLine, 50) },
		"unknown group": func(x *quoteTemplate) { x.MinByDayGroup = map[string]dayMinimum{"nope": {MinUnits: 1}} },
		"negative id":   func(x *quoteTemplate) { x.ID = -1 },
		"no name":       func(x *quoteTemplate) { x.Name = "" },
	} {
		if resp := serveTemplateSave(req(editor, "", templateBody(t, mut))); resp.Status != 400 {
			t.Errorf("%s -> %d %s", name, resp.Status, resp.Body)
		}
	}
	for name, body := range map[string]string{
		"empty": "", "unknown key": `{"name":"x","extra":1}`, "not json": "nope",
		"too big": `{"name":"` + strings.Repeat("a", maxTemplateBody) + `"}`,
	} {
		if resp := serveTemplateSave(req(editor, "", body)); resp.Status != 400 {
			t.Errorf("%s -> %d", name, resp.Status)
		}
	}
	if n := len(h.dbCalls()); n != 0 {
		t.Errorf("a refused save made %d db calls", n)
	}
}

func TestServeTemplateDelete(t *testing.T) {
	h := newFakeHost(t)
	if resp := serveTemplateDelete(req(editor, "4", "")); resp.Status != 200 {
		t.Fatalf("delete -> %d", resp.Status)
	}
	if c := h.dbCalls(); len(c) != 1 || c[0].args[0] != int64(4) {
		t.Errorf("calls = %+v", c)
	}
	h.affected = func(call) int64 { return 0 }
	if resp := serveTemplateDelete(req(editor, "4", "")); resp.Status != 404 {
		t.Errorf("missing -> %d", resp.Status)
	}
	if resp := serveTemplateDelete(req(editor, "x", "")); resp.Status != 404 {
		t.Errorf("bad id -> %d", resp.Status)
	}
}

func TestListPackages(t *testing.T) {
	h := newFakeHost(t)
	h.list = func(args map[string]any) (string, error) {
		if args["cursor"] == "c2" {
			return `{"items":[{"id":"p3","name":"Late","status":"published","attributes":{}}],"next_cursor":"c3"}`, nil
		}
		return `{"items":[
			{"id":"p1","name":"Feast","status":"published","attributes":{"price_per_unit":6800,"min_units":80}},
			{"id":"p2","name":"Draft","status":"draft","attributes":{"price_per_unit":1}},
			{"id":"p4","name":"Odd","status":"published","attributes":{"price_per_unit":"x","min_units":-3}}],"next_cursor":"c2"}`, nil
	}
	got := listPackages()
	if len(got) != 3 || got[0] != (packageOffer{ID: "p1", Name: "Feast", PricePerUnitMinor: 6800, MinUnits: 80}) ||
		got[1] != (packageOffer{ID: "p4", Name: "Odd"}) || got[2].ID != "p3" {
		t.Fatalf("packages = %+v", got)
	}
	if h.lists[0]["schema_slug"] != "package" || h.lists[0]["status"] != "published" || len(h.lists) != 2 {
		t.Errorf("list calls = %v", h.lists)
	}
}

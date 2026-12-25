package main

import "testing"

func TestPGTemplateSaveListDelete(t *testing.T) {
	e := openPG(t)
	if resp := serveTemplateSave(req(editor, "", templateBody(t, nil))); resp.Status != 200 {
		t.Fatalf("create -> %d %s", resp.Status, resp.Body)
	}
	list := func() []any { return replyMap(t, serveTemplates(req(editor, "", "")))["templates"].([]any) }
	ts := list()
	if len(ts) != 1 {
		t.Fatalf("templates = %v", ts)
	}
	first := ts[0].(map[string]any)
	id := int(first["id"].(float64))
	if len(first["lines"].([]any)) != 5 || first["min_by_day_group"].(map[string]any)["sat"] == nil {
		t.Fatalf("template = %v", first)
	}

	// Replace whole: fewer lines, new name; the same positions are reused.
	body := templateBody(t, func(x *quoteTemplate) {
		x.ID, x.Name, x.Lines = int64(id), "Renamed", x.Lines[:2]
	})
	if resp := serveTemplateSave(req(editor, "", body)); resp.Status != 200 {
		t.Fatalf("replace -> %d %s", resp.Status, resp.Body)
	}
	if n := count(t, e, `SELECT count(*) FROM templates WHERE name = 'Renamed'`); n != 1 {
		t.Errorf("renamed rows = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM template_lines WHERE template_id = `+itoa(id)); n != 2 {
		t.Errorf("lines after replace = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM templates`); n != 1 {
		t.Errorf("templates = %d, a replace must not add one", n)
	}
	missing := templateBody(t, func(x *quoteTemplate) { x.ID = 99999 })
	if resp := serveTemplateSave(req(editor, "", missing)); resp.Status != 404 {
		t.Errorf("unknown id -> %d", resp.Status)
	}

	seed(t, e, `INSERT INTO templates (name) SELECT 'T' || g FROM generate_series(1, 199) g`)
	if resp := serveTemplateSave(req(editor, "", templateBody(t, nil))); resp.Status != 409 {
		t.Errorf("template 201 -> %d, want 409", resp.Status)
	}

	if resp := serveTemplateDelete(req(editor, itoa(id), "")); resp.Status != 200 {
		t.Fatalf("delete -> %d", resp.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM template_lines WHERE template_id = `+itoa(id)); n != 0 {
		t.Errorf("lines survived the delete: %d", n)
	}
	if resp := serveTemplateDelete(req(editor, itoa(id), "")); resp.Status != 404 {
		t.Errorf("second delete -> %d", resp.Status)
	}
}

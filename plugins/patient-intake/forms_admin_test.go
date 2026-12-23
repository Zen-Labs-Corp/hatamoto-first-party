package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// adminSend runs one request against a pattern; id fills {id} when not empty.
func adminSend(t *testing.T, method, pattern, id string, u *sdk.HTTPUser, body string) (int, map[string]any) {
	t.Helper()
	r := sdk.HTTPRequest{Method: method, Path: pattern, Pattern: pattern, User: u, Body: body}
	if id != "" {
		r.PathValues = map[string]string{"id": id}
		r.Path = strings.Replace(pattern, "{id}", id, 1)
	}
	return adminRequest(t, r)
}

const putBody = `{"title":"Intake","slug":"intake","retention_months":96,"valid_months":12,"definition":{"version":1,"steps":[{"title":"One","fields":[]}]}}`

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"New form":                "new-form",
		"  Hello,   World! 2 ":    "hello-world-2",
		"---":                     "",
		"Über":                    "ber",
		strings.Repeat("ab ", 40): strings.TrimRight(strings.Repeat("ab-", 40)[:60], "-"),
	} {
		got := slugify(in)
		if got != want {
			t.Errorf("slugify(%q) = %q, want %q", in, got, want)
		}
		if got != "" && !slugRe.MatchString(got) {
			t.Errorf("slugify(%q) = %q is not a valid address", in, got)
		}
	}
}

func TestFormWritesRefuseEditorAndAnonymous(t *testing.T) {
	h := newFakeHost(t)
	for _, c := range []struct{ method, pattern string }{
		{http.MethodPost, "/admin/forms"},
		{http.MethodPut, "/admin/forms/{id}"},
	} {
		for name, u := range map[string]*sdk.HTTPUser{"editor": asEditor, "nobody": nil} {
			if code, _ := adminSend(t, c.method, c.pattern, "1", u, putBody); code != http.StatusForbidden {
				t.Errorf("%s %s as %s = %d, want 403", c.method, c.pattern, name, code)
			}
		}
	}
	if len(h.calls) != 0 {
		t.Error("a refused write reached the database")
	}
}

func TestFormReadsRefuseAnonymous(t *testing.T) {
	h := newFakeHost(t)
	for _, p := range []string{"/admin/forms", "/admin/forms/{id}"} {
		if code, _ := adminSend(t, http.MethodGet, p, "1", nil, ""); code != http.StatusForbidden {
			t.Errorf("GET %s without a user = %d, want 403", p, code)
		}
	}
	if len(h.calls) != 0 {
		t.Error("a refused read reached the database")
	}
}

func TestFormBodiesAreChecked(t *testing.T) {
	h := newFakeHost(t)
	big := `{"title":"` + strings.Repeat("x", maxBodyBytes) + `"}`
	bigPut := `{"title":"A","definition":{"version":1,"steps":[],"pad":"` + strings.Repeat("x", maxFormBodyBytes) + `"}}`
	for name, c := range map[string]struct{ method, pattern, body string }{
		"post not json":       {http.MethodPost, "/admin/forms", `nope`},
		"post unknown key":    {http.MethodPost, "/admin/forms", `{"title":"A","extra":1}`},
		"post trailing":       {http.MethodPost, "/admin/forms", `{"title":"A"} {}`},
		"post oversized":      {http.MethodPost, "/admin/forms", big},
		"put not json":        {http.MethodPut, "/admin/forms/{id}", `[]`},
		"put unknown key":     {http.MethodPut, "/admin/forms/{id}", `{"title":"A","starter":true}`},
		"put oversized":       {http.MethodPut, "/admin/forms/{id}", bigPut},
		"put no definition":   {http.MethodPut, "/admin/forms/{id}", `{"title":"A","slug":"a","valid_months":12}`},
		"put unknown in form": {http.MethodPut, "/admin/forms/{id}", strings.Replace(putBody, `"fields":[]`, `"fields":[],"x":1`, 1)},
	} {
		code, body := adminSend(t, c.method, c.pattern, "1", asOwner, c.body)
		if code != http.StatusBadRequest || body["ok"] != false {
			t.Errorf("%s = %d %v, want 400", name, code, body)
		}
	}
	if len(h.calls) != 0 {
		t.Error("a refused body reached the database")
	}
}

func TestFormValidationMessagesSurface(t *testing.T) {
	newFakeHost(t)
	body := `{"title":"A","slug":"a","valid_months":12,"definition":{"version":1,"steps":[{"title":"One","fields":[
 {"type":"text","key":"Bad Key","label":"Q"},{"type":"choice","key":"c","label":"C","options":["only"]}]}]}}`
	code, out := adminSend(t, http.MethodPut, "/admin/forms/{id}", "1", asOwner, body)
	if code != http.StatusBadRequest {
		t.Fatalf("status %d: %v", code, out)
	}
	errs, _ := out["errors"].([]any)
	if len(errs) != 2 || out["error"] != errs[0] {
		t.Fatalf("errors = %v, error = %v", errs, out["error"])
	}
	if !strings.Contains(errs[0].(string), "Step 1, question 1") || !strings.Contains(errs[1].(string), "Step 1, question 2") {
		t.Errorf("messages lack positions: %v", errs)
	}
	for name, b := range map[string]string{
		"title":     `{"title":"","slug":"a","valid_months":12,"definition":{"version":1,"steps":[{"title":"s","fields":[]}]}}`,
		"slug":      `{"title":"A","slug":"Not Ok","valid_months":12,"definition":{"version":1,"steps":[{"title":"s","fields":[]}]}}`,
		"retention": `{"title":"A","slug":"a","retention_months":601,"valid_months":12,"definition":{"version":1,"steps":[{"title":"s","fields":[]}]}}`,
		"valid":     `{"title":"A","slug":"a","valid_months":0,"definition":{"version":1,"steps":[{"title":"s","fields":[]}]}}`,
	} {
		if code, _ := adminSend(t, http.MethodPut, "/admin/forms/{id}", "1", asOwner, b); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, code)
		}
	}
	if code, out := adminSend(t, http.MethodPost, "/admin/forms", "", asOwner, `{"title":"---"}`); code != http.StatusBadRequest || out["error"] != msgNoTitleLetters {
		t.Errorf("title without letters: %d %v", code, out)
	}
}

func TestFormPutGuards(t *testing.T) {
	for _, c := range []struct {
		name, row, body string
		code            int
	}{
		{"missing", `null`, putBody, http.StatusNotFound},
		{"starter", `{"starter":true,"status":"draft"}`, putBody, http.StatusConflict},
		{"archived", `{"starter":false,"status":"archived"}`, putBody, http.StatusConflict},
		{"live without retention", `{"starter":false,"status":"live"}`, strings.Replace(putBody, `"retention_months":96,`, "", 1), http.StatusConflict},
	} {
		h := newFakeHost(t)
		h.answer = func(call) (string, error) { return c.row, nil }
		code, body := adminSend(t, http.MethodPut, "/admin/forms/{id}", "1", asOwner, c.body)
		if code != c.code {
			t.Errorf("%s: %d %v, want %d", c.name, code, body, c.code)
		}
		if len(h.calls) != 1 {
			t.Errorf("%s: %d db calls, want only the read", c.name, len(h.calls))
		}
	}
}

func TestFormDatabaseErrorsAreQuiet(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: relation secret_detail"}
	}
	for _, c := range []struct{ method, pattern, body string }{
		{http.MethodGet, "/admin/forms", ""},
		{http.MethodGet, "/admin/forms/{id}", ""},
		{http.MethodPost, "/admin/forms", `{"title":"A"}`},
		{http.MethodPut, "/admin/forms/{id}", putBody},
	} {
		res, err := serve(sdk.HTTPRequest{Method: c.method, Path: c.pattern, Pattern: c.pattern,
			PathValues: map[string]string{"id": "1"}, User: asOwner, Body: c.body})
		if err != nil {
			t.Fatal(err)
		}
		if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "secret_detail") {
			t.Errorf("%s %s: %d %q", c.method, c.pattern, res.Status, res.Body)
		}
	}
}

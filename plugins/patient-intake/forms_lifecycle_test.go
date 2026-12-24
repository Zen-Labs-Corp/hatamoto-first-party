package main

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const draftOne = `{"version":1,"steps":[{"title":"One","fields":[{"type":"text","key":"a","label":"A"}]}]}`

// stateAnswer is a form row as formStateSQL returns it.
func stateAnswer(starter bool, status, retention, draft string) string {
	s := "false"
	if starter {
		s = "true"
	}
	return `{"title":"T","slug":"t","starter":` + s + `,"status":"` + status + `","retention_months":` + retention +
		`,"valid_months":12,"short_form":false,"site_start":false,"draft":` + draft + `,"live":null}`
}

func TestLifecycleRefusesEditorAndAnonymous(t *testing.T) {
	h := newFakeHost(t)
	for _, c := range []struct{ method, pattern string }{
		{http.MethodPost, "/admin/forms/{id}/clone"},
		{http.MethodPost, "/admin/forms/{id}/publish"},
		{http.MethodPost, "/admin/forms/{id}/archive"},
		{http.MethodDelete, "/admin/forms/{id}"},
	} {
		for name, u := range map[string]*sdk.HTTPUser{"editor": asEditor, "nobody": nil} {
			if code, _ := adminSend(t, c.method, c.pattern, "1", u, ""); code != http.StatusForbidden {
				t.Errorf("%s %s as %s = %d, want 403", c.method, c.pattern, name, code)
			}
		}
		if code, _ := adminSend(t, c.method, c.pattern, "zero", asOwner, ""); code != http.StatusNotFound {
			t.Errorf("%s %s with a bad id = %d, want 404", c.method, c.pattern, code)
		}
	}
	if len(h.calls) != 0 {
		t.Error("a refused request reached the database")
	}
}

func TestPublishGuardMessages(t *testing.T) {
	for _, c := range []struct {
		name, row string
		code      int
		want      string
	}{
		{"missing", `null`, http.StatusNotFound, "not found"},
		{"starter", stateAnswer(true, "draft", "null", draftOne), http.StatusConflict, "Copy it first"},
		{"archived", stateAnswer(false, "archived", "96", draftOne), http.StatusConflict, "archived"},
		{"no retention", stateAnswer(false, "draft", "null", draftOne), http.StatusConflict, "how long answers are kept"},
		{"no draft", stateAnswer(false, "live", "96", "null"), http.StatusConflict, "Nothing new to publish."},
		{"no question", stateAnswer(false, "draft", "96", `{"version":1,"steps":[{"title":"One","fields":[]}]}`), http.StatusBadRequest, "at least one question"},
	} {
		h := newFakeHost(t)
		h.answer = func(call) (string, error) { return c.row, nil }
		code, body := adminSend(t, http.MethodPost, "/admin/forms/{id}/publish", "1", asOwner, "")
		if code != c.code || !strings.Contains(jsonString(body), c.want) {
			t.Errorf("%s: %d %v, want %d with %q", c.name, code, body, c.code, c.want)
		}
		if len(h.calls) != 1 {
			t.Errorf("%s: %d db calls, want only the read", c.name, len(h.calls))
		}
	}
}

func TestPublishUnknownConsentTextIsRefused(t *testing.T) {
	h := newFakeHost(t)
	draft := `{"version":1,"steps":[{"title":"One","fields":[{"type":"consent","key":"c","label":"C","text":"gone"}]}]}`
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM pti_consent_texts") {
			return `{"v":{}}`, nil
		}
		return stateAnswer(false, "draft", "96", draft), nil
	}
	code, body := adminSend(t, http.MethodPost, "/admin/forms/{id}/publish", "1", asOwner, "")
	if code != http.StatusConflict || !strings.Contains(jsonString(body), "gone") {
		t.Errorf("%d %v", code, body)
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "UPDATE pti_form_versions") {
			t.Error("an unpinnable form was published")
		}
	}
}

// publishAnswers answers a publish of a draft with one consent text whose
// blanks query returns keys.
func publishAnswers(keys string) func(c call) (string, error) {
	draft := `{"version":1,"steps":[{"title":"One","fields":[{"type":"consent","key":"c","label":"C","text":"privacy"}]}]}`
	return func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "WITH v AS"):
			return `{"version":2}`, nil
		case strings.Contains(c.sql, "lower(t.body)"):
			return `{"keys":` + keys + `}`, nil
		case strings.Contains(c.sql, "jsonb_object_agg"):
			return `{"v":{"privacy":5}}`, nil
		}
		return stateAnswer(false, "live", "96", draft), nil
	}
}

func TestPublishRefusesBlankConsentText(t *testing.T) {
	h := newFakeHost(t)
	h.answer = publishAnswers(`["privacy"]`)
	code, body := adminSend(t, http.MethodPost, "/admin/forms/{id}/publish", "1", asOwner, "")
	if code != http.StatusConflict || body["ok"] != false || body["error"] != "consent text privacy still has blanks." {
		t.Fatalf("%d %v", code, body)
	}
	if errs, _ := body["errors"].([]any); len(errs) != 2 || errs[1] != msgFillBlanks {
		t.Errorf("errors = %v", body["errors"])
	}
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH v AS") {
			t.Error("a form with blank consent texts was published")
		}
	}
}

func TestPublishPins(t *testing.T) {
	h := newFakeHost(t)
	h.answer = publishAnswers(`[]`)
	code, body := adminSend(t, http.MethodPost, "/admin/forms/{id}/publish", "1", asOwner, "")
	if code != http.StatusOK || body["version"] != float64(2) {
		t.Fatalf("%d %v", code, body)
	}
	if w, ok := body["warnings"].([]any); !ok || len(w) != 0 {
		t.Errorf("warnings = %v", body["warnings"])
	}
	var published string
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH v AS") {
			published, _ = c.args[2].(string)
		}
	}
	if !strings.Contains(published, `"text_version":5`) {
		t.Errorf("published definition is not pinned: %s", published)
	}
}

func TestDeleteForeignKeyBackstop(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `database: update or delete on table "pti_forms" violates foreign key constraint`}
	}
	code, body := adminSend(t, http.MethodDelete, "/admin/forms/{id}", "1", asOwner, "")
	if code != http.StatusConflict || body["error"] != msgFormHasAnswers {
		t.Errorf("%d %v", code, body)
	}
}

func TestCopyNames(t *testing.T) {
	if got := copySlug("intake", 1); got != "intake-copy" {
		t.Errorf("copySlug 1 = %q", got)
	}
	if got := copySlug("intake", 3); got != "intake-copy-3" {
		t.Errorf("copySlug 3 = %q", got)
	}
	long := strings.Repeat("a", 59) + "-b"
	for n := 1; n <= maxCopyTries; n++ {
		if s := copySlug(long, n); len(s) > maxSlugLen || !slugRe.MatchString(s) {
			t.Errorf("copySlug(long, %d) = %q", n, s)
		}
	}
	if got := copyTitle("Intake"); got != "Intake (copy)" {
		t.Errorf("copyTitle = %q", got)
	}
	if got := copyTitle(strings.Repeat("é", 120)); len([]rune(got)) != 120 || !strings.HasSuffix(got, " (copy)") {
		t.Errorf("long copyTitle has %d runes", len([]rune(got)))
	}
}

// Only the starter blanks block a publish: a bracket in the owner's own text
// does not.
func TestBlankPatternMatchesStarterBlanksOnly(t *testing.T) {
	_, texts, err := loadStarters()
	if err != nil || len(texts) == 0 {
		t.Fatal(err)
	}
	re := regexp.MustCompile(blankPattern)
	for _, x := range texts {
		if !re.MatchString(strings.ToLower(x.Body)) {
			t.Errorf("starter %s: blank not matched", x.Key)
		}
	}
	for _, own := range []string{"Data Protection Act 2018 [s. 45] applies.", "See note [1] and [optional] wording."} {
		if re.MatchString(strings.ToLower(own)) {
			t.Errorf("%q matched", own)
		}
	}
}

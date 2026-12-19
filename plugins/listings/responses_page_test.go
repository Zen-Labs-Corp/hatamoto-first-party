package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const responsesRows = `{"name":"Entry One","mode":"","hour":8,"rows":[
 {"id":12,"submission_id":"5","form_slug":"apply","stage":"","note":"call back","file_field":"cv","received_at":"2999-01-02T10:00:00+00:00","declined":false},
 {"id":11,"submission_id":"6","form_slug":"apply","stage":"interview","note":"","file_field":"","received_at":"2999-01-01T10:00:00+00:00","declined":false},
 {"id":10,"submission_id":"404","form_slug":"apply","stage":"declined","note":"","file_field":"","received_at":"2999-01-01T09:00:00+00:00","declined":true}]}`

func responsesCtx(t *testing.T, key []byte, content map[string]any) (out string, lst map[string]any) {
	t.Helper()
	b := dashBlock("")
	for k, v := range content {
		b.Content[k] = v
	}
	p := dashCtx("", true, b)
	p.Query["t"] = signView(key, view{K: "responses", E: "p1", X: now().Add(editViewTTL).Unix()})
	res, _ := searchPage(p)
	return renderSection(t, "contributor_dashboard", res.Blocks[0].Content), dashLst(t, res)
}

func responsesHost(t *testing.T, box string) []byte {
	h, key := dashHost(t, true, box, "null", nil)
	_ = h
	withSubmissions(t, []string{"n5", "n6"}, nil)
	return key
}

func TestResponsesViewListsRowsNewestFirst(t *testing.T) {
	key := responsesHost(t, responsesRows)
	html, l := responsesCtx(t, key, nil)
	if l["responses"] == nil || l["message"] != nil {
		t.Fatalf("lst = %v", l)
	}
	for _, want := range []string{"Responses · Entry One", "call back", "x", `action="/p/listings/c/responses/12/stage"`, `action="/p/listings/c/responses/12/link"`,
		`action="/p/listings/c/responses/12/decline"`, `action="/p/listings/c/responses/all/digest"`, `/p/listings/c/responses.csv?e=p1`,
		`<option value="new" selected>New</option>`, `<option value="interview" selected>Interview</option>`, ">Download file</button>"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(html, `/responses/10/decline"`) || strings.Contains(html, `/responses/11/link"`) {
		t.Error("declined row offers decline, or a row without file offers a link")
	}
	if i, j := strings.Index(html, "/responses/12/"), strings.Index(html, "/responses/11/"); i < 0 || j < i {
		t.Error("rows are not newest first")
	}
}

func TestResponsesViewHidesRowsAGoneSubmissionLeft(t *testing.T) {
	key := responsesHost(t, responsesRows)
	html, _ := responsesCtx(t, key, nil)
	// Submission 404 is not in the complete list: its row is hidden.
	if strings.Contains(html, "/responses/10/") || !strings.Contains(html, "/responses/12/") || !strings.Contains(html, "/responses/11/") {
		t.Error("the row of a purged submission is shown, or a found row is hidden")
	}
}

func TestResponsesViewShowsEveryRowOnAReadError(t *testing.T) {
	_, key := dashHost(t, true, responsesRows, "null", nil)
	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnFormsSubmissions {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return inner(fn, args, out)
	}
	html, _ := responsesCtx(t, key, nil)
	for _, id := range []string{"12", "11", "10"} {
		if !strings.Contains(html, "/responses/"+id+"/") {
			t.Errorf("row %s hidden after a read error", id)
		}
	}
	if !strings.Contains(html, "Response from 2999-01-01") {
		t.Error("a row whose name is unknown has no date label")
	}
}

func TestResponsesViewStagesFromProp(t *testing.T) {
	key := responsesHost(t, responsesRows)
	html, _ := responsesCtx(t, key, map[string]any{"stages": []any{
		map[string]any{"id": "applied", "label": "Applied"}, map[string]any{"id": "interview", "label": "Talk"}}})
	for _, want := range []string{`<option value="applied" selected>Applied</option>`, `<option value="interview" selected>Talk</option>`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(html, ">Shortlisted<") {
		t.Error("default stages leak with a stages prop")
	}
	html, _ = responsesCtx(t, key, map[string]any{"stages": []any{map[string]any{"id": "Bad Id", "label": "x"}}})
	if !strings.Contains(html, `>Shortlisted<`) {
		t.Error("an invalid stage id does not fall back to the default")
	}
}

func TestResponsesViewOfAnotherEntryIsGone(t *testing.T) {
	key := responsesHost(t, "null")
	html, l := responsesCtx(t, key, nil)
	if l["responses"] != nil || l["message"] != "This entry is not available." {
		t.Fatalf("lst = %v", l)
	}
	if strings.Contains(html, "lst-dash-response") {
		t.Error("rows shown")
	}
}

func TestResponsesViewTextOverride(t *testing.T) {
	key := responsesHost(t, responsesRows)
	html, _ := responsesCtx(t, key, map[string]any{"text": map[string]any{"resp_title": "Applications · %s", "resp_decline": "Reject", "resp_file": "Download CV"}})
	if !strings.Contains(html, "Applications · Entry One") || !strings.Contains(html, ">Reject<") || !strings.Contains(html, ">Download CV</button>") {
		t.Error("text override not applied")
	}
}

func TestPGResponsesViewSQL(t *testing.T) {
	e, _, _, _ := pgSigninHost(t)
	a, _ := pgClaimer(t, e, "a@example.com")
	b, _ := pgClaimer(t, e, "b@example.com")
	seedManaged(t, e, entryOne, a, "open", "2999-01-01")
	for _, id := range []string{"1", "2"} {
		seed(t, e, `INSERT INTO lst_enquiries (submission_id, form_slug, entity_id, kind, routed) VALUES ($1, 'apply', $2, '', 'submitter')`, id, entryOne)
		seed(t, e, `INSERT INTO lst_responses (enquiry_id, entity_id, contributor_id, file_field) SELECT id, $1, $2, 'cv' FROM lst_enquiries WHERE submission_id = $3`, entryOne, a, id)
	}
	seed(t, e, `INSERT INTO lst_digest_prefs (contributor_id, mode, hour) VALUES ($1, 'daily', 6)`, a)
	withSubmissions(t, []string{"n2", "n1"}, nil)

	lst := map[string]any{}
	if !responsesView(lst, loadSettings(), &contributor{ID: a}, entryOne, dashText, defaultStages, "/account") || lst["responses"] == nil {
		t.Fatalf("owner view = %v", lst)
	}
	rb := lst["responses"].(map[string]any)
	if rows := rb["rows"].([]map[string]any); len(rows) != 2 || rows[0]["name"] != "x" {
		t.Errorf("rows = %v", rb["rows"])
	}
	if modes := rb["modes"].([]map[string]any); modes[1]["on"] != true {
		t.Errorf("daily preference not shown: %v", modes)
	}
	lst = map[string]any{}
	responsesView(lst, loadSettings(), &contributor{ID: b}, entryOne, dashText, defaultStages, "/account")
	if lst["responses"] != nil || lst["message"] != dashText["gone"] {
		t.Errorf("other contributor view = %v", lst)
	}
}

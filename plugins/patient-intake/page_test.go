package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

var pageNow = time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)

const pageDef = `{"version":1,"steps":[
 {"title":"About you","fields":[{"type":"date","key":"birth_date","label":"Birth date"},{"type":"text","key":"city","label":"City","required":true}]},
 {"title":"Details","fields":[{"type":"text","key":"allergy","label":"Allergy"},{"type":"consent","key":"agree","label":"I agree","text":"privacy","text_version":2},{"type":"consent","key":"news_ok","label":"News","text":"news","text_version":1}]},
 {"title":"Guardian","guardian_only":true,"fields":[{"type":"text","key":"g_name","label":"Guardian name"}]},
 {"title":"Last","fields":[{"type":"text","key":"extra","label":"Extra"}]}]}`

// pageFlow is a fake host answering the flow lookup with one response.
type pageFlow struct {
	h      *fakeHost
	status string
	draft  time.Time
	steps  map[int]answers
	email  string
	// prior, when set, is the answer to the prior-response lookup; priorErr
	// makes that lookup fail.
	prior    string
	priorErr bool
}

// newPageFlow installs the fake host. Saved steps are sealed under the real
// context of response 7.
func newPageFlow(t *testing.T, steps map[int]answers) *pageFlow {
	t.Helper()
	oldNow := now
	now = func() time.Time { return pageNow }
	t.Cleanup(func() { now = oldNow })
	pf := &pageFlow{h: newFakeHost(t), status: "started", draft: pageNow.Add(time.Hour), steps: steps}
	pf.h.answer = pf.answer
	return pf
}

func (pf *pageFlow) answer(c call) (string, error) {
	switch {
	case strings.Contains(c.sql, "p.kind = 'full'"):
		if pf.priorErr {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		if pf.prior == "" {
			return "null", nil
		}
		return pf.prior, nil
	case strings.Contains(c.sql, "FROM pti_links l"):
		if len(c.args) == 1 && c.args[0] != tokenHash(testTok) {
			return "null", nil
		}
		saved := map[string]string{}
		for n, a := range pf.steps {
			raw, _ := marshalAnswers(a)
			sealed, err := sealValue(responseStepContext(7, n), string(raw))
			if err != nil {
				return "", err
			}
			saved[fmt.Sprint(n)] = sealed
		}
		b, _ := json.Marshal(map[string]any{
			"response": 7, "person": 3, "form": 1, "form_version": 1, "status": pf.status, "slug": "new-visit",
			"definition": json.RawMessage(pageDef), "title": "Intake form", "person_name": "Jane Smith", "person_email": pf.email,
			"draft_until": pf.draft.Format(time.RFC3339), "link_expires": pf.draft.Format(time.RFC3339), "saved": saved,
		})
		return string(b), nil
	case strings.Contains(c.sql, "FROM pti_forms f"):
		b, _ := json.Marshal(map[string]any{"form": 1, "form_version": 1, "status": "live", "slug": "new-visit",
			"definition": json.RawMessage(pageDef), "title": "Intake form"})
		return string(b), nil
	case strings.Contains(c.sql, "FROM pti_meta"):
		raw := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("k", personKeyLen)))
		sealed, err := sealValue(personKeyContext, raw)
		return `{"v":"` + sealed + `"}`, err
	case strings.Contains(c.sql, "pti_response_steps"):
		return `{"ok":true}`, nil
	case strings.Contains(c.sql, "INSERT INTO pti_people"):
		return `{"response":7,"person":3}`, nil
	case strings.Contains(c.sql, "pti_consent_texts"):
		return `[{"key":"privacy","title":"Privacy","body":"Privacy text v2"}]`, nil
	}
	return "null", nil
}

const testTok = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ" // 43 characters

func pageOf(t *testing.T, path string, q map[string]string, blocks ...sdk.Block) sdk.PageContext {
	t.Helper()
	out, err := pageFilter(sdk.PageContext{Path: path, Query: q, Blocks: blocks})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func main1(out sdk.PageContext) sdk.Block { return out.Blocks[len(out.Blocks)-1] }

func TestPageUnknownTokenIsInvalidNotice(t *testing.T) {
	newPageFlow(t, nil)
	other := strings.Repeat("z", 43)
	for _, q := range []map[string]string{{qToken: other}, {qToken: "short"}, {}} {
		b := main1(pageOf(t, pathIntake, q))
		if b.Type != secNotice || b.Content["text"] != textInvalid {
			t.Errorf("query %v: %s %v", q, b.Type, b.Content)
		}
	}
	if b := main1(pageOf(t, pathDone, map[string]string{qToken: other})); b.Type != secNotice {
		t.Errorf("done with unknown token: %s", b.Type)
	}
}

func TestPageExpiredDraft(t *testing.T) {
	pf := newPageFlow(t, nil)
	pf.draft = pageNow.Add(-time.Minute)
	b := main1(pageOf(t, pathIntake, map[string]string{qToken: testTok}))
	if b.Type != secNotice || b.Content["title"] != "This form has expired" {
		t.Errorf("expired: %s %v", b.Type, b.Content)
	}
}

func TestPageDoneResponseShowsNoAnswers(t *testing.T) {
	pf := newPageFlow(t, map[int]answers{1: {"city": {"Springfield"}}})
	pf.status = "done"
	pf.email = "jane@example.com"
	out := pageOf(t, pathIntake, map[string]string{qToken: testTok, qStep: "1"})
	b := main1(out)
	raw, _ := json.Marshal(out.Blocks)
	if b.Type != secNotice || b.Content["title"] != "Your form was already sent" || b.Content["link"] != "/intake/done?t="+testTok ||
		strings.Contains(string(raw), "Springfield") {
		t.Errorf("sent: %s", raw)
	}
	if n := pf.h.seal.openCalls(); n != 0 {
		t.Errorf("%d answers opened for a done response", n)
	}
	d := main1(pageOf(t, pathDone, map[string]string{qToken: testTok}))
	if d.Type != secDone || d.Content["receipt"] == nil {
		t.Errorf("done page: %s %v", d.Type, d.Content)
	}
	pf.status = "started"
	if u := main1(pageOf(t, pathDone, map[string]string{qToken: testTok})); u.Type != secNotice || u.Content["link"] != "/intake?t="+testTok {
		t.Errorf("done page of a draft: %s %v", u.Type, u.Content)
	}
}

func TestPageResumesAtFirstUnsavedStep(t *testing.T) {
	newPageFlow(t, map[int]answers{1: {"city": {"Springfield"}}, 2: {"allergy": {"nuts"}}})
	// Without a step: step 3 is guardian only (no birth date) so step 4 is next.
	b := main1(pageOf(t, pathIntake, map[string]string{qToken: testTok}))
	if b.Type != secStep || b.Content["step"] != "4" || b.Content["pos"] != 3 || b.Content["total"] != 3 {
		t.Fatalf("resume: %s %v", b.Type, b.Content)
	}
	// step=2 shows the saved values of step 2 and the pinned consent text.
	b = main1(pageOf(t, pathIntake, map[string]string{qToken: testTok, qStep: "2"}))
	raw, _ := json.Marshal(b.Content)
	if b.Content["step"] != "2" || !strings.Contains(string(raw), `"value":"nuts"`) || !strings.Contains(string(raw), "Privacy text v2") ||
		strings.Contains(string(raw), "Springfield") {
		t.Errorf("step 2: %s", raw)
	}
	// A step that is not visible gives the nearest visible step.
	b = main1(pageOf(t, pathIntake, map[string]string{qToken: testTok, qStep: "3"}))
	if b.Content["step"] != "2" && b.Content["step"] != "4" {
		t.Errorf("hidden step 3 gave %v", b.Content["step"])
	}
	b = main1(pageOf(t, pathIntake, map[string]string{qToken: testTok, qStep: "9"}))
	if b.Content["step"] != "4" {
		t.Errorf("step 9 gave %v", b.Content["step"])
	}
}

func TestPageGuardianStepAndErrors(t *testing.T) {
	// Born 2018: under the guardian age, so step 3 shows.
	newPageFlow(t, map[int]answers{1: {"birth_date": {"2018-05-01"}}})
	b := main1(pageOf(t, pathIntake, map[string]string{qToken: testTok, qStep: "1e"}))
	if b.Content["total"] != 4 {
		t.Errorf("guardian total = %v, want 4", b.Content["total"])
	}
	errs, _ := b.Content["errors"].([]map[string]any)
	if len(errs) != 1 || errs[0]["id"] != "pti-city" {
		t.Errorf("errors = %v, want the missing city", b.Content["errors"])
	}
	last := main1(pageOf(t, pathIntake, map[string]string{qToken: testTok, qStep: "4e"}))
	if last.Content["sign_label"] != textSignParent || last.Content["sign_error"] == nil {
		t.Errorf("last step: %v", last.Content)
	}
}

func TestPageSiteStart(t *testing.T) {
	pf := newPageFlow(t, nil)
	b := main1(pageOf(t, pathIntake, map[string]string{qForm: "new-visit"}))
	if b.Type != secStep || b.Content["ask_name"] != true || b.Content["form"] != "new-visit" || b.Content["token"] != nil || b.Content["pos"] != 1 {
		t.Errorf("start: %s %v", b.Type, b.Content)
	}
	b = main1(pageOf(t, pathIntake, map[string]string{qForm: "new-visit", qStep: "1e"}))
	if b.Content["name_error"] != textNameMissing {
		t.Errorf("name error: %v", b.Content)
	}
	if b := main1(pageOf(t, pathIntake, map[string]string{qForm: "new-visit", qStep: "1busy"})); b.Type != secNotice || b.Content["title"] != "Please try again in a little while" {
		t.Errorf("busy: %s %v", b.Type, b.Content)
	}
	pf.h.answer = func(call) (string, error) { return "null", nil }
	if b := main1(pageOf(t, pathIntake, map[string]string{qForm: "new-visit"})); b.Type != secNotice || b.Content["title"] != "This form is not open" {
		t.Errorf("closed: %s %v", b.Type, b.Content)
	}
	if b := main1(pageOf(t, pathIntake, map[string]string{qForm: "Not A Slug"})); b.Content["title"] != "This form is not open" {
		t.Errorf("bad slug: %v", b.Content)
	}
	for _, c := range pf.h.calls {
		if !strings.HasPrefix(strings.TrimSpace(c.sql), "SELECT") {
			t.Errorf("a page view wrote: %.60s", c.sql)
		}
	}
}

func TestPagePlaceholderReplacedOrAppended(t *testing.T) {
	newPageFlow(t, nil)
	ph := sdk.Block{ID: "b1", Type: "placeholder", Title: "Form", Fields: map[string]any{"anchor": placeholderAnchor}}
	other := sdk.Block{ID: "b0", Type: "text"}
	out := pageOf(t, pathIntake, map[string]string{qForm: "new-visit"}, other, ph)
	if len(out.Blocks) != 2 || out.Blocks[1].ID != "b1" || out.Blocks[1].Type != secStep || out.Blocks[1].Title != "Form" || out.Blocks[0].ID != other.ID {
		t.Errorf("placeholder not replaced: %+v", out.Blocks)
	}
	out = pageOf(t, pathIntake, map[string]string{qForm: "new-visit"}, other)
	if len(out.Blocks) != 2 || out.Blocks[1].ID != mainBlockID || out.Blocks[1].Type != secStep {
		t.Errorf("block not appended: %+v", out.Blocks)
	}
}

func TestPageFailsOpen(t *testing.T) {
	pf := newPageFlow(t, nil)
	in := sdk.PageContext{Path: pathIntake, Query: map[string]string{qToken: testTok}, Blocks: []sdk.Block{{ID: "b", Type: "text"}}}
	check := func(what string) {
		t.Helper()
		out, err := pageFilter(in)
		if err != nil || len(out.Blocks) != 1 || out.Blocks[0].Type != "text" {
			t.Errorf("%s: page changed: %+v %v", what, out.Blocks, err)
		}
	}
	pf.h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
	check("host error")
	pf.h.answer = func(call) (string, error) { panic("boom") }
	check("panic")
	pf.h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "p.kind = 'full'") {
			return "null", nil
		}
		return `{"response":7,"status":"started","definition":{"version":1,"steps":[]}}`, nil
	}
	check("form without steps")
	pf.h.answer = pf.answer
	pf.h.seal.openErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "x"}
	pf.steps = map[int]answers{1: {"city": {"x"}}}
	check("answers that do not open")
}

const priorJSON = `{"response":5,"submitted_at":"2026-02-08T10:00:00Z","valid_months":12,"form_version":1}`

func TestPageUnchangedQuestion(t *testing.T) {
	pf := newPageFlow(t, nil)
	pf.prior = priorJSON
	b := main1(pageOf(t, pathIntake, map[string]string{qToken: testTok}))
	if b.Type != secUnchanged || b.Content["token"] != testTok || b.Content["welcome"] != "Welcome back, Jane" {
		t.Fatalf("returning person: %s %v", b.Type, b.Content)
	}
	if b := main1(pageOf(t, pathIntake, map[string]string{qToken: testTok, qStep: "1"})); b.Type != secStep {
		t.Errorf("step=1: %s", b.Type)
	}
	pf.priorErr = true
	if b := main1(pageOf(t, pathIntake, map[string]string{qToken: testTok})); b.Type != secStep {
		t.Errorf("lookup error: %s", b.Type)
	}
	pf.priorErr = false
	pf.steps = map[int]answers{1: {"city": {"Oslo"}}}
	if b := main1(pageOf(t, pathIntake, map[string]string{qToken: testTok})); b.Type != secStep {
		t.Errorf("saved step: %s", b.Type)
	}
}

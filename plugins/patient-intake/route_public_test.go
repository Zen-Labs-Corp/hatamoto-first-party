package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var formHeaders = map[string]string{"Content-Type": "application/x-www-form-urlencoded; charset=utf-8"}

func post(pattern string, v url.Values) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "POST", Path: pattern, Pattern: pattern, Headers: formHeaders, Body: v.Encode()}
}

func stepPost(step, goTo string, extra url.Values) sdk.HTTPRequest {
	v := url.Values{qToken: {testTok}, qStep: {step}, pGo: {goTo}}
	for k, vals := range extra {
		v[k] = vals
	}
	return post(routeStep, v)
}

// location is the Location header of a 303.
func location(t *testing.T, res sdk.HTTPResponse) string {
	t.Helper()
	if res.Status != http.StatusSeeOther || res.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("answer = %d %v %q, want a no-store 303", res.Status, res.Headers, res.Body)
	}
	return res.Headers["Location"]
}

// wrote lists the statements that changed or wrote a step.
func wrote(h *fakeHost) []string {
	var out []string
	for _, c := range h.calls {
		if strings.Contains(c.sql, "pti_response_steps") && !strings.Contains(c.sql, "FROM pti_links l") {
			out = append(out, c.sql)
		}
	}
	return out
}

func TestPublicPostRefusals(t *testing.T) {
	pf := newPageFlow(t, nil)
	bad := []struct {
		name string
		req  sdk.HTTPRequest
		code int
	}{
		{"content type", sdk.HTTPRequest{Method: "POST", Pattern: routeStep, Headers: map[string]string{"content-type": "application/json"}, Body: "{}"}, 415},
		{"no content type", sdk.HTTPRequest{Method: "POST", Pattern: routeStep, Body: "t=x"}, 415},
		{"base64 body", sdk.HTTPRequest{Method: "POST", Pattern: routeStep, Headers: formHeaders, BodyB64: "AAEC"}, 400},
		{"too large", sdk.HTTPRequest{Method: "POST", Pattern: routeStep, Headers: formHeaders, Body: "a.x=" + strings.Repeat("z", maxPublicBody)}, 413},
		{"no token", post(routeStep, url.Values{qStep: {"1"}}), 404},
		{"unknown token", post(routeStep, url.Values{qToken: {strings.Repeat("z", 43)}, qStep: {"1"}}), 404},
	}
	pf.h.settings = `{"contact_phone":"555-0100"}`
	for _, c := range bad {
		res, err := serve(c.req)
		if err != nil || res.Status != c.code {
			t.Errorf("%s: %d %v, want %d", c.name, res.Status, err, c.code)
			continue
		}
		if !strings.Contains(res.Body, "This link has expired or is not valid. Call 555-0100.") || res.Headers["Cache-Control"] != "no-store" ||
			!strings.HasPrefix(res.Headers["Content-Type"], "text/html") {
			t.Errorf("%s: not the friendly page: %v %q", c.name, res.Headers, res.Body)
		}
	}
	if w := wrote(pf.h); len(w) != 0 {
		t.Errorf("a refused post wrote: %v", w)
	}
}

func TestStepTooLongSavesNothing(t *testing.T) {
	pf := newPageFlow(t, nil)
	long := strings.Repeat("x", capShort+1)
	res, _ := serve(stepPost("1", goNext, url.Values{"a.city": {long}}))
	if got := location(t, res); got != "/intake?step=1big&t="+testTok {
		t.Errorf("Location = %q", got)
	}
	if w := wrote(pf.h); len(w) != 0 {
		t.Errorf("a too long step wrote: %v", w)
	}
	if pf.h.seal.sealedN != 0 {
		t.Error("a too long step was sealed")
	}
}

func TestStepNextSavesAndValidates(t *testing.T) {
	pf := newPageFlow(t, nil)
	// A required field is missing: saved, then back with errors.
	res, _ := serve(stepPost("1", goNext, url.Values{"a.birth_date": {"1990-02-03"}}))
	if got := location(t, res); got != "/intake?step=1e&t="+testTok {
		t.Errorf("Location = %q", got)
	}
	if len(wrote(pf.h)) != 1 {
		t.Errorf("step 1 must be saved once: %v", wrote(pf.h))
	}
	if _, ok := pf.h.seal.sealed[fakeSealText("response:7:1", `{"birth_date":["1990-02-03"]}`)]; !ok {
		t.Error("the step is not sealed under its response and step")
	}
	// Complete: on to the next visible step.
	res, _ = serve(stepPost("1", goNext, url.Values{"a.birth_date": {"1990-02-03"}, "a.city": {"Springfield"}}))
	if got := location(t, res); got != "/intake?step=2&t="+testTok {
		t.Errorf("Location = %q", got)
	}
	// Save: stay and say so.
	res, _ = serve(stepPost("2", goSave, nil))
	if got := location(t, res); got != "/intake?step=2s&t="+testTok {
		t.Errorf("Location = %q", got)
	}
	for _, line := range pf.h.logs {
		if strings.Contains(line, "Springfield") || strings.Contains(line, testTok) {
			t.Errorf("log line carries an answer or the token: %q", line)
		}
	}
}

func TestStepBackAndSkippedGuardianStep(t *testing.T) {
	agree := url.Values{"a.agree": {"yes"}}
	newPageFlow(t, nil)
	// From step 4 back: step 3 is for a guardian only, so step 2.
	res, _ := serve(stepPost("4", goBack, nil))
	if got := location(t, res); got != "/intake?step=2&t="+testTok {
		t.Errorf("back = %q", got)
	}
	// Forward from step 2 skips it too.
	res, _ = serve(stepPost("2", goNext, agree))
	if got := location(t, res); got != "/intake?step=4&t="+testTok {
		t.Errorf("next = %q", got)
	}
	// Under the guardian age the step shows.
	pf := newPageFlow(t, map[int]answers{1: {"birth_date": {"2018-05-01"}}})
	_ = pf
	res, _ = serve(stepPost("2", goNext, agree))
	if got := location(t, res); got != "/intake?step=3&t="+testTok {
		t.Errorf("next for a guardian = %q", got)
	}
}

func TestStepStateOfTheResponse(t *testing.T) {
	pf := newPageFlow(t, nil)
	pf.status = "done"
	res, _ := serve(stepPost("1", goNext, nil))
	if got := location(t, res); got != "/intake/done?t="+testTok {
		t.Errorf("done = %q", got)
	}
	pf.status = "started"
	pf.draft = pageNow.Add(-1)
	res, _ = serve(stepPost("1", goNext, nil))
	if got := location(t, res); got != "/intake?t="+testTok {
		t.Errorf("expired = %q", got)
	}
}

func TestSiteStartCreatesTheResponse(t *testing.T) {
	pf := newPageFlow(t, nil)
	v := url.Values{qForm: {"new-visit"}, qStep: {"1"}, pGo: {goNext}, pName: {"Jane Smith"}, "a.birth_date": {"1990-02-03"}, "a.city": {"Springfield"}}
	res, _ := serve(post(routeStep, v))
	loc := location(t, res)
	u, err := url.Parse(loc)
	if err != nil || u.Path != pathIntake || u.Query().Get(qStep) != "2" || !tokenRe.MatchString(u.Query().Get(qToken)) || u.Query().Get(qForm) != "" {
		t.Fatalf("Location = %q", loc)
	}
	tok := u.Query().Get(qToken)
	created := 0
	for _, c := range pf.h.calls {
		if strings.Contains(c.sql, "INSERT INTO pti_people") {
			created++
			if c.args[2] != "Jane Smith" || c.args[3] != tokenHash(tok) {
				t.Errorf("create args = %v", c.args)
			}
		}
		for _, a := range c.args {
			if a == tok {
				t.Error("the token itself reached the database")
			}
		}
	}
	if created != 1 || len(wrote(pf.h)) != 1 {
		t.Errorf("created %d, step writes %d, want 1 and 1", created, len(wrote(pf.h)))
	}
	// The birth date goes to the person as a key, never as the date.
	var keyed bool
	for _, c := range pf.h.calls {
		if strings.Contains(c.sql, "UPDATE pti_people") {
			keyed = true
			for _, a := range c.args {
				if a == "1990-02-03" {
					t.Error("the plain birth date reached the person row")
				}
			}
		}
	}
	if !keyed {
		t.Error("person keys not set")
	}
}

func TestSiteStartRefusals(t *testing.T) {
	pf := newPageFlow(t, nil)
	v := url.Values{qForm: {"new-visit"}, qStep: {"1"}, pGo: {goNext}, pName: {"  "}, "a.city": {"Springfield"}}
	res, _ := serve(post(routeStep, v))
	if got := location(t, res); got != "/intake?f=new-visit&step=1e" {
		t.Errorf("no name = %q", got)
	}
	v.Set(pName, "Jane")
	v.Set(qStep, "2")
	res, _ = serve(post(routeStep, v))
	if got := location(t, res); got != "/intake?f=new-visit&step=1" {
		t.Errorf("step 2 without a response = %q", got)
	}
	// The hourly cap.
	inner := pf.h.answer
	pf.h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "count(*)") {
			return `{"n":300}`, nil
		}
		return inner(c)
	}
	v.Set(qStep, "1")
	res, _ = serve(post(routeStep, v))
	if got := location(t, res); got != "/intake?f=new-visit&step=1busy" {
		t.Errorf("cap = %q", got)
	}
	for _, c := range pf.h.calls {
		if strings.Contains(c.sql, "INSERT") {
			t.Errorf("a refused start wrote: %.60s", c.sql)
		}
	}
}

func TestStartRoute(t *testing.T) {
	pf := newPageFlow(t, nil)
	get := func(q url.Values) sdk.HTTPResponse {
		res, err := serve(sdk.HTTPRequest{Method: "GET", Path: routeStart, Pattern: routeStart, Query: q})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if got := location(t, get(url.Values{qForm: {"new-visit"}})); got != "/intake?f=new-visit&step=1" {
		t.Errorf("live form = %q", got)
	}
	pf.h.answer = func(call) (string, error) { return "null", nil }
	if got := location(t, get(url.Values{qForm: {"unknown"}})); got != "/intake?f=unknown" {
		t.Errorf("unknown form = %q", got)
	}
	for _, q := range []url.Values{{"v": {"1"}, "d": {"x"}}, nil, {qForm: {"Not A Slug"}}} {
		res := get(q)
		if res.Status != 404 || !strings.Contains(res.Body, "not valid") || res.Headers["Cache-Control"] != "no-store" {
			t.Errorf("query %v = %d %q", q, res.Status, res.Body)
		}
	}
}

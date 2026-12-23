package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const coverageAreas = `{"items":[
	{"name":"Ashby","status":"published","attributes":{"towns":["Ashby","Upper Ashby"],"postcode_prefixes":["KF3"],"reply_time":"4 working hours."}},
	{"name":"Draft","status":"draft","attributes":{"postcode_prefixes":["KF9"]}}],"next_cursor":""}`

func covHost(t *testing.T) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"no_match_url":"/callback"}`
	h.list = func(map[string]any) (string, error) { return coverageAreas, nil }
	return h
}

func covReq(postcode string) sdk.PageContext {
	return sdk.PageContext{Path: "/coverage", Query: map[string]string{"postcode": postcode}, Blocks: []sdk.Block{
		{ID: "intro", Type: "text"},
		{ID: "slot", Type: "placeholder", Title: "Cover", Fields: map[string]any{"anchor": "quotes"}},
	}}
}

func noPostcodeLogged(t *testing.T, h *fakeHost, pc string) {
	t.Helper()
	if len(h.dbCalls()) != 0 {
		t.Error("the coverage page touched the db")
	}
	for _, l := range h.logs {
		if strings.Contains(strings.ToUpper(l), pc) {
			t.Errorf("log holds the postcode: %q", l)
		}
	}
}

func TestCoveragePageYes(t *testing.T) {
	h := covHost(t)
	out, err := pageFilter(covReq("kf3 2pl"))
	if err != nil || len(out.Blocks) != 3 {
		t.Fatalf("%+v, %v", out.Blocks, err)
	}
	form, res := out.Blocks[1], out.Blocks[2]
	if form.ID != "slot" || form.Type != "quotes_coverage" || form.Content["value"] != "KF3 2PL" {
		t.Errorf("form = %+v", form)
	}
	if res.ID != "quotes-coverage-result" || res.Type != "quotes_coverage_result" || res.Content["state"] != "yes" ||
		res.Content["code"] != "KF3" || res.Content["towns"] != "Ashby and Upper Ashby" ||
		res.Content["reply_time"] != "4 working hours" || res.Content["no_match_url"] != "/callback" {
		t.Errorf("result = %+v", res.Content)
	}
	noPostcodeLogged(t, h, "KF3")
}

func TestCoveragePageNo(t *testing.T) {
	h := covHost(t)
	out, _ := pageFilter(covReq("KF9 1AA"))
	res := out.Blocks[2].Content
	if res["state"] != "no" || res["code"] != "KF9" || res["no_match_url"] != "/callback" {
		t.Errorf("draft area must not match: %+v", res)
	}
	noPostcodeLogged(t, h, "KF9")
}

func TestCoveragePageEmptyPostcode(t *testing.T) {
	h := covHost(t)
	out, _ := pageFilter(covReq("  "))
	if len(out.Blocks) != 2 || out.Blocks[1].Type != "quotes_coverage" {
		t.Errorf("blocks = %+v", out.Blocks)
	}
	if len(h.other) != 0 || len(h.dbCalls()) != 0 {
		t.Errorf("host calls: %v", h.other)
	}
}

func TestCoveragePageExistingForm(t *testing.T) {
	covHost(t)
	in := covReq("KF3")
	in.Blocks = append([]sdk.Block{{ID: "form", Type: "quotes_coverage"}}, in.Blocks...)
	out, _ := pageFilter(in)
	forms := 0
	for _, b := range out.Blocks {
		if b.Type == "quotes_coverage" {
			forms++
		}
	}
	if forms != 1 || out.Blocks[len(out.Blocks)-1].Type != "quotes_coverage_result" || out.Blocks[len(out.Blocks)-1].ID != "slot" {
		t.Errorf("blocks = %+v", out.Blocks)
	}
	in.Query["postcode"] = ""
	if out, _ := pageFilter(in); len(out.Blocks) != 3 || out.Blocks[2].Type != "placeholder" {
		t.Errorf("no postcode must add no result: %+v", out.Blocks)
	}
}

func TestCoveragePageWithoutPlaceholder(t *testing.T) {
	covHost(t)
	in := covReq("KF3")
	in.Blocks = in.Blocks[:1]
	out, _ := pageFilter(in)
	if len(out.Blocks) != 3 || out.Blocks[1].ID != "quotes-coverage" || out.Blocks[2].ID != "quotes-coverage-result" {
		t.Errorf("blocks = %+v", out.Blocks)
	}
}

func TestCoveragePageUnavailable(t *testing.T) {
	h := covHost(t)
	h.list = func(map[string]any) (string, error) { return "", errors.New("down") }
	out, err := pageFilter(covReq("KF3"))
	if err != nil || len(out.Blocks) != 3 || out.Blocks[2].Content["state"] != "unavailable" || out.Blocks[2].Content["no_match_url"] != "/callback" {
		t.Errorf("%+v, %v", out.Blocks, err)
	}
	h.settings = ""
	out, _ = pageFilter(covReq("KF3"))
	if out.Blocks[2].Content["state"] != "unavailable" || out.Blocks[2].Content["no_match_url"] != "/contact" {
		t.Errorf("settings down: %+v", out.Blocks[2].Content)
	}
	noPostcodeLogged(t, h, "KF3")
}

func TestCoveragePageFailsOpen(t *testing.T) {
	covHost(t)
	in := covReq("KF3")
	callHost = func(string, any, any) error { panic("host exploded") }
	out, err := pageFilter(in)
	if err != nil || len(out.Blocks) != 2 || out.Blocks[1].Type != "placeholder" {
		t.Errorf("after a panic: %+v, %v", out.Blocks, err)
	}
}

func TestJoinTowns(t *testing.T) {
	for in, want := range map[string]string{"": "", "A": "A", "A,B": "A and B", "A,B,C": "A, B and C"} {
		var towns []string
		if in != "" {
			towns = strings.Split(in, ",")
		}
		if got := joinTowns(towns); got != want {
			t.Errorf("joinTowns(%q) = %q, want %q", in, got, want)
		}
	}
}

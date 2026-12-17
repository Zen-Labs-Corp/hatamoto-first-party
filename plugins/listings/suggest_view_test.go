package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// probeAnswers makes the suggestions probe answer err on the host the test
// already built.
func probeAnswers(err error) {
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnChangesetEntitySuggestions {
			return err
		}
		return inner(fn, args, out)
	}
}

func editToken(key []byte, entity string) string {
	return signView(key, view{K: "edit", E: entity, X: now().Add(editViewTTL).Unix()})
}

const editAttrs = `{"phone":"01234 567890","website":"https://example.com","summary":"Old","hours":[{"day":"Monday","opens":"07:30","closes":"17:30"},{"day":"Sunday","closed":true}],"categories":["11111111-1111-4111-8111-111111111111"],"name":"x"}`

func editHost(t *testing.T, manager string) (*fakeHost, []byte) {
	attrs := map[string]any{}
	if err := jsonInto(editAttrs, &attrs); err != nil {
		t.Fatal(err)
	}
	h, key := dashHost(t, true, "[]", manager, attrs)
	probeAnswers(&sdk.HostError{Code: sdk.ErrPhaseDenied, Message: "x"})
	return h, key
}

func TestDashShowsEditLinkForApprovedListing(t *testing.T) {
	rows := `[{"status":"approved","entity_id":"p1","schema":"listing","name":"Entry One","path":"/e/one","rating_avg":null,"rating_count":0,"messages":0},
{"status":"waiting","entity_id":"p2","schema":"listing","name":"Entry Two","path":"/e/two","rating_avg":null,"rating_count":0,"messages":0},
{"status":"approved","entity_id":"p3","schema":"offer","name":"Offer","path":"/e/three","rating_avg":null,"rating_count":0,"messages":0}]`
	_, key := dashHost(t, true, rows, "null", nil)
	out, _ := searchPage(dashCtx("", true, dashBlock("")))
	claims := dashLst(t, out)["dash"].(map[string]any)["claims"].([]map[string]any)
	edit, _ := claims[0]["edit"].(map[string]any)
	if edit == nil {
		t.Fatalf("approved listing has no edit link: %v", claims[0])
	}
	href, _ := edit["href"].(string)
	_, tok, ok := strings.Cut(href, "?t=")
	if v, vok := readView(key, tok); !ok || !vok || v.K != "edit" || v.E != "p1" {
		t.Errorf("href %q does not carry an edit view: %+v", href, v)
	}
	if claims[1]["edit"] != nil || claims[2]["edit"] != nil {
		t.Errorf("pending or non-listing rows got an edit link: %v %v", claims[1], claims[2])
	}
}

func TestDashEditFormShowsCurrentValues(t *testing.T) {
	h, key := editHost(t, "true")
	h.settings = `{"suggest_fields":"phone,website,hours,categories"}`
	out, _ := searchPage(dashCtx(editToken(key, "p1"), true, dashBlock("")))
	html := renderSection(t, "contributor_dashboard", out.Blocks[0].Content)
	for _, want := range []string{`action="/p/listings/c/suggest"`, `name="phone" value="01234 567890"`, `name="website" value="https://example.com"`,
		`name="hours_0_opens" value="07:30"`, `name="hours_0_closes" value="17:30"`, `name="hours_6_closed" value="1" checked`,
		`name="categories"`, `name="e" value="p1"`, `name="b"`, `name="c"`, "Edit Entry One", "Send changes for checking"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	for _, no := range []string{`name="name"`, `name="address_line"`, `name="summary"`, "lst-dash-off"} {
		if strings.Contains(html, no) {
			t.Errorf("html has %q", no)
		}
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(strings.ToUpper(c.sql), "UPDATE") || strings.Contains(strings.ToUpper(c.sql), "INSERT") {
			t.Errorf("render changed a row: %s", c.sql)
		}
	}

	h, key = editHost(t, "true")
	h.settings = `{"suggest_fields":"phone"}`
	out, _ = searchPage(dashCtx(editToken(key, "p1"), true, dashBlock("")))
	html = renderSection(t, "contributor_dashboard", out.Blocks[0].Content)
	if !strings.Contains(html, `name="phone"`) || strings.Contains(html, `name="website"`) || strings.Contains(html, "hours_0") {
		t.Errorf("suggest_fields=phone: %s", html)
	}
}

func TestDashEditFormShowsShortDayHours(t *testing.T) {
	attrs := map[string]any{}
	if err := jsonInto(`{"phone":"01234 567890","hours":[{"day":"mon","opens":"07:30","closes":"17:30"},{"day":"sun","closed":true}]}`, &attrs); err != nil {
		t.Fatal(err)
	}
	h, key := dashHost(t, true, "[]", "true", attrs)
	probeAnswers(&sdk.HostError{Code: sdk.ErrPhaseDenied, Message: "x"})
	h.settings = `{"suggest_fields":"phone,hours"}`
	out, _ := searchPage(dashCtx(editToken(key, "p1"), true, dashBlock("")))
	html := renderSection(t, "contributor_dashboard", out.Blocks[0].Content)
	for _, want := range []string{`name="hours_0_opens" value="07:30"`, `name="hours_6_closed" value="1" checked`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
}

func TestDashEditRefusesNonManager(t *testing.T) {
	for _, claim := range []string{"false", "null"} {
		_, key := editHost(t, claim)
		out, _ := searchPage(dashCtx(editToken(key, "p1"), true, dashBlock("")))
		if out.Blocks[0].Content["lst"] != nil {
			t.Errorf("claim %s: the block was filled", claim)
		}
	}
}

func TestDashEditsOffNote(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{&sdk.HostError{Code: sdk.ErrUnknownFunction, Message: "x"}, true},
		{&sdk.HostError{Code: sdk.ErrPhaseDenied, Message: "x"}, false},
	} {
		_, key := editHost(t, "true")
		probeAnswers(tc.err)
		out, _ := searchPage(dashCtx(editToken(key, "p1"), true, dashBlock("")))
		html := renderSection(t, "contributor_dashboard", out.Blocks[0].Content)
		if got := strings.Contains(html, dashText["edits_off"]); got != tc.want {
			t.Errorf("%v: off note shown = %v", tc.err, got)
		}
	}
}

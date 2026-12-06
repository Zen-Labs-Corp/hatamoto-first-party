package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const keysSettings = `{"stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"whsec_abcdefghij12"}`

func TestPageOtherPathUntouched(t *testing.T) {
	h := newFakeHost(t)
	for _, path := range []string{"/", "/rooms/double", "/book/other", "/p/stay-booking/book/hold"} {
		in := sdk.PageContext{Path: path, Blocks: []sdk.Block{{ID: "b1", Type: "text"}}}
		out, err := pageFilter(in)
		if err != nil || len(out.Blocks) != 1 || out.Blocks[0].Type != "text" {
			t.Errorf("%s: %+v %v", path, out, err)
		}
	}
	if len(h.calls)+len(h.entityCalls) != 0 {
		t.Errorf("host calls for untouched paths: %+v", h.calls)
	}
}

func TestPageFailsOpen(t *testing.T) {
	in := sdk.PageContext{Path: pathBook, Blocks: []sdk.Block{{ID: "b1", Type: "text"}}}

	// The settings read fails: the page is left as it was.
	newFakeHost(t)
	old := callHost
	callHost = func(fn string, args, out any) error {
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	}
	out, err := pageFilter(in)
	callHost = old
	if err != nil || len(out.Blocks) != 1 || out.Blocks[0].Type != "text" {
		t.Errorf("host error: %+v %v", out, err)
	}

	// A panic in a step is swallowed too.
	h := newFakeHost(t)
	h.settings = keysSettings
	callHost = func(fn string, args, out any) error { panic("boom") }
	out, err = pageFilter(in)
	if err != nil || len(out.Blocks) != 1 || out.Blocks[0].Type != "text" {
		t.Errorf("panic: %+v %v", out, err)
	}
}

func TestPlaceBlockReplacesOrAppends(t *testing.T) {
	c := map[string]any{"title": "x"}
	byAnchor := sdk.PageContext{Blocks: []sdk.Block{{ID: "a", Type: "text"},
		{ID: "ph", Type: "custom", Title: "T", Fields: map[string]any{"anchor": placeholderAnchor}}, {ID: "z", Type: "text"}}}
	out := placeBlock(byAnchor, "stay_notice", c)
	if len(out.Blocks) != 3 || out.Blocks[1].ID != "ph" || out.Blocks[1].Type != "stay_notice" || out.Blocks[1].Title != "T" {
		t.Errorf("anchor: %+v", out.Blocks)
	}
	if byAnchor.Blocks[1].Type != "custom" {
		t.Error("input page was changed")
	}
	byType := sdk.PageContext{Blocks: []sdk.Block{{ID: "ph", Type: placeholderType}}}
	if out = placeBlock(byType, "stay_notice", c); len(out.Blocks) != 1 || out.Blocks[0].Type != "stay_notice" {
		t.Errorf("type: %+v", out.Blocks)
	}
	out = placeBlock(sdk.PageContext{Blocks: []sdk.Block{{ID: "a", Type: "text"}}}, "stay_notice", c)
	if len(out.Blocks) != 2 || out.Blocks[1].ID != mainBlockID || out.Blocks[0].Type != "text" {
		t.Errorf("append: %+v", out.Blocks)
	}
	if out = placeBlock(sdk.PageContext{}, "stay_notice", c); len(out.Blocks) != 1 {
		t.Errorf("empty page: %+v", out.Blocks)
	}
}

func TestNoKeysNoHotelOpensSoon(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"contact_email":"desk@example.com","phone":"+39 055 123"}`
	for _, path := range []string{pathBook, pathDetails} {
		out, err := pageFilter(sdk.PageContext{Path: path, Query: map[string]string{"t": "x"}})
		if err != nil || len(out.Blocks) != 1 || out.Blocks[0].Type != "stay_notice" {
			t.Fatalf("%s: %+v %v", path, out, err)
		}
		c := out.Blocks[0].Content
		if c["title"] != "Online booking opens soon" || c["mailto"] != "desk@example.com" || c["tel"] != "+39055123" {
			t.Errorf("%s content = %+v", path, c)
		}
		html := renderSection(t, "stay_notice", c)
		if strings.Contains(html, "<form") || !strings.Contains(html, `href="mailto:desk@example.com"`) ||
			!strings.Contains(html, `href="tel:&#43;39055123"`) && !strings.Contains(html, `href="tel:+39055123"`) {
			t.Errorf("%s html = %s", path, html)
		}
	}
	for _, c := range h.calls {
		t.Errorf("db call without keys: %s", c.sql)
	}
}

// hotelPlanAnswer makes the fake host answer the "is there a pay at hotel plan"
// lookup with cell, and counts the lookups.
func hotelPlanAnswer(h *fakeHost, cell string) *int {
	n := new(int)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == hasHotelPlanSQL {
			*n++
			return cell, nil
		}
		if inner != nil {
			return inner(c)
		}
		return "null", nil
	}
	return n
}

func TestNoKeysNoHotelPlanOpensSoon(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"allow_pay_at_hotel":true}`
	n := hotelPlanAnswer(h, "false")
	for _, path := range []string{pathBook, pathDetails} {
		out, _ := pageFilter(sdk.PageContext{Path: path})
		if len(out.Blocks) != 1 || out.Blocks[0].Content["title"] != "Online booking opens soon" {
			t.Errorf("%s: %+v", path, out)
		}
	}
	if *n != 2 {
		t.Errorf("%d plan lookups", *n)
	}
}

func TestNoKeysHotelPlanRunsStep(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"allow_pay_at_hotel":true}`
	hotelPlanAnswer(h, "true")
	out, _ := pageFilter(sdk.PageContext{Path: pathBook})
	if len(out.Blocks) != 1 || out.Blocks[0].Content["title"] == "Online booking opens soon" {
		t.Errorf("out = %+v", out)
	}
}

func TestNoKeysPlanLookupFailsOpen(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"allow_pay_at_hotel":true}`
	h.answer = func(c call) (string, error) {
		if c.sql == hasHotelPlanSQL {
			return "", errors.New("db down")
		}
		return "null", nil
	}
	in := sdk.PageContext{Path: pathBook, Blocks: []sdk.Block{{ID: "b1", Type: "text"}}}
	if out, _ := pageFilter(in); len(out.Blocks) != 1 || out.Blocks[0].Type != "text" {
		t.Errorf("out = %+v", out)
	}
}

func TestPageWithKeysRunsStep(t *testing.T) {
	h := newFakeHost(t)
	h.settings = keysSettings
	out, _ := pageFilter(sdk.PageContext{Path: pathBook})
	if len(out.Blocks) != 1 || out.Blocks[0].Content["title"] == "Online booking opens soon" {
		t.Errorf("out = %+v", out)
	}
}

func TestNoticeKinds(t *testing.T) {
	for kind := range noticeText {
		out := notice(sdk.PageContext{}, flowSettings{}, kind)
		c := out.Blocks[0].Content
		if c["title"] == "" || c["back"] != pathBook {
			t.Errorf("%s: %+v", kind, c)
		}
		if h := renderSection(t, "stay_notice", c); !strings.Contains(h, `<a href="/book">Back to booking</a>`) {
			t.Errorf("%s html = %s", kind, h)
		}
	}
	if renderSection(t, "stay_notice", map[string]any{}) != "" {
		t.Error("an empty notice must render nothing")
	}
}

// The filter is registered under the SDK's render.page export.
func TestPageFilterRegistered(t *testing.T) {
	newFakeHost(t)
	in := []byte(`{"path":"/elsewhere","blocks":[]}`)
	if _, err := guest.Handle(sdk.RenderPage.Export(), in); err != nil {
		t.Fatal(err)
	}
}

// An owner who leaves the contact settings empty gets no contact lines, not placeholders.
func TestNoticeWithoutContact(t *testing.T) {
	for _, s := range []flowSettings{{}, {Phone: "n/a"}} {
		c := notice(sdk.PageContext{}, s, "no_rooms").Blocks[0].Content
		for _, k := range []string{"mailto", "tel", "phone"} {
			if _, ok := c[k]; ok {
				t.Errorf("%+v: %s = %v", s, k, c[k])
			}
		}
		if h := renderSection(t, "stay_notice", c); strings.Contains(h, "mailto:") || strings.Contains(h, "tel:") {
			t.Errorf("html = %s", h)
		}
	}
}

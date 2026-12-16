package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const testSessionID = "cs_test_a1"

// pageEnv is a checkout environment (keys set, entities known).
func pageEnv(t *testing.T) *fakeHost {
	h, _ := checkoutEnv(t, `,"currency":"GBP"`)
	return h
}

func donateContent(t *testing.T, p sdk.PageContext) map[string]any {
	t.Helper()
	out, err := pageFilter(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range out.Blocks {
		if b.Type == "donate_form" {
			return b.Content
		}
	}
	t.Fatalf("no donate_form block in %+v", out.Blocks)
	return nil
}

func donatePage(q map[string]string) sdk.PageContext {
	return sdk.PageContext{Path: "/donate", Query: q}
}

func checkedPreset(c map[string]any) string {
	for _, p := range c["presets"].([]map[string]any) {
		if p["checked"] == true {
			return p["value"].(string)
		}
	}
	return ""
}

func TestPageForeignPathMakesNoHostCall(t *testing.T) {
	h := pageEnv(t)
	n := 0
	inner := callHost
	callHost = func(fn string, a, o any) error { n++; return inner(fn, a, o) }
	out, err := pageFilter(sdk.PageContext{Path: "/about", Blocks: []sdk.Block{{ID: "b"}}})
	if err != nil || len(out.Blocks) != 1 || n != 0 || len(h.dbCalls()) != 0 {
		t.Fatalf("foreign path: err=%v blocks=%d calls=%d", err, len(out.Blocks), n)
	}
}

func TestPageNoKeysIsClosed(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{}`
	c := donateContent(t, donatePage(nil))
	if c["view"] != "closed" || c["presets"] != nil || len(h.dbCalls()) != 0 {
		t.Fatalf("content %v", c)
	}
}

func TestPageFormView(t *testing.T) {
	pageEnv(t)
	c := donateContent(t, donatePage(nil))
	if c["view"] != "form" || c["heading"] != "Make a gift" || c["currency_symbol"] != "£" || c["change_href"] != "/donate" {
		t.Fatalf("content %v", c)
	}
	if f := c["freqs"].([]map[string]any); len(f) != 3 || f[0]["value"] != "monthly" || f[0]["current"] != true || f[1]["current"] != false {
		t.Errorf("freqs %v", f)
	}
	if c["freq"] != "monthly" {
		t.Errorf("freq %v", c["freq"])
	}
	ps := c["presets"].([]map[string]any)
	if len(ps) != 3 || ps[0]["text"] != "£5" || ps[1]["sum"] != "£120 a year" || ps[1]["per"] != " a month" || checkedPreset(c) != "10" {
		t.Errorf("presets %v", ps)
	}
	if d := c["designation"].(map[string]any); d["label"] != fundDefaultLabel || d["note"] != "" {
		t.Errorf("designation %v", d)
	}
	if c := donateContent(t, donatePage(map[string]string{"amount": "25"})); checkedPreset(c) != "25" || c["other_amount"] != "" {
		t.Errorf("amount=50: %v", c)
	}
	c = donateContent(t, donatePage(map[string]string{"amount": "33"}))
	if checkedPreset(c) != "" || c["other_amount"] != "33" {
		t.Errorf("amount=33: %v", c)
	}
	c = donateContent(t, donatePage(map[string]string{"freq": "weekly"}))
	if c["freq"] != "monthly" {
		t.Errorf("weekly is off, freq = %v", c["freq"])
	}
	c = donateContent(t, donatePage(map[string]string{"freq": "one_off", "for": "/appeals/roof"}))
	ps = c["presets"].([]map[string]any)
	if c["freq"] != "one_off" || ps[0]["text"] != "£10" || ps[0]["sum"] != nil || ps[0]["per"] != "" {
		t.Errorf("one_off: %v", c)
	}
	if f := c["freqs"].([]map[string]any); f[0]["href"] != "/donate?for=%2Fappeals%2Froof&freq=monthly" {
		t.Errorf("freq href %v", f[0]["href"])
	}
	c = donateContent(t, donatePage(map[string]string{"for": "/appeals/roof"}))
	if d := c["designation"].(map[string]any); d["note"] != "" {
		t.Errorf("for ok has a note: %v", d)
	}
	if d := c["designation"].(map[string]any); d["label"] != "Roof" || d["value"] != "/appeals/roof" {
		t.Errorf("for ok: %v", d)
	}
	c = donateContent(t, donatePage(map[string]string{"for": "/about"}))
	if d := c["designation"].(map[string]any); d["label"] != fundDefaultLabel || d["value"] != "" || d["note"] != msgForFallback {
		t.Errorf("for refused: %v", d)
	}
}

func TestPageAnchorReplacedInPlace(t *testing.T) {
	pageEnv(t)
	p := donatePage(nil)
	p.Blocks = []sdk.Block{{ID: "a", Type: "hero"}, {ID: "slot", Type: "placeholder", Title: "Give",
		Fields: map[string]any{"anchor": "donations", "heading": "Give now"}}, {ID: "z", Type: "text"}}
	out, _ := pageFilter(p)
	if len(out.Blocks) != 3 || out.Blocks[1].ID != "slot" || out.Blocks[1].Type != "donate_form" ||
		out.Blocks[1].Title != "Give" || out.Blocks[1].Content["heading"] != "Give now" {
		t.Fatalf("blocks %+v", out.Blocks)
	}
	if p.Blocks[1].Type != "placeholder" {
		t.Error("input page was changed")
	}
}

func TestPageAnchorFromFullContent(t *testing.T) {
	pageEnv(t)
	p := donatePage(nil)
	p.Blocks = []sdk.Block{{ID: "slot", Type: "content", Content: map[string]any{"anchor": "donations", "heading": "Give now"}}}
	out, _ := pageFilter(p)
	if len(out.Blocks) != 1 || out.Blocks[0].ID != "slot" || out.Blocks[0].Type != "donate_form" ||
		out.Blocks[0].Content["heading"] != "Give now" {
		t.Fatalf("blocks %+v", out.Blocks)
	}
}

func TestPageNoAnchorAppends(t *testing.T) {
	pageEnv(t)
	p := donatePage(nil)
	p.Blocks = []sdk.Block{{ID: "a", Type: "hero"}}
	out, _ := pageFilter(p)
	if len(out.Blocks) != 2 || out.Blocks[1].ID != "donations-main" || out.Blocks[1].Type != "donate_form" {
		t.Fatalf("blocks %+v", out.Blocks)
	}
}

func TestPageSessionPendingContinues(t *testing.T) {
	h := pageEnv(t)
	url := "https://checkout.stripe.com/c/pay/cs_test_a1"
	h.answer = func(c call) (string, error) {
		return `{"status":"pending","checkout_url":"` + url + `","amount_minor":2500,"currency":"GBP"}`, nil
	}
	c := donateContent(t, donatePage(map[string]string{"session_id": testSessionID}))
	if c["view"] != "continue" || c["pay_href"] != url || c["amount_text"] != "£25" {
		t.Fatalf("content %v", c)
	}
	h.answer = func(c call) (string, error) {
		return `{"status":"pending","checkout_url":"https://evil.example/x","amount_minor":2500,"currency":"GBP"}`, nil
	}
	c = donateContent(t, donatePage(map[string]string{"session_id": testSessionID}))
	if c["view"] != "notice" || c["title"] != "This payment link has ended" {
		t.Fatalf("bad url: %v", c)
	}
	h.answer = func(c call) (string, error) {
		return `{"status":"paid","checkout_url":"","amount_minor":2500,"currency":"GBP"}`, nil
	}
	c = donateContent(t, donatePage(map[string]string{"session_id": testSessionID}))
	if c["title"] != "Your gift is complete" || !strings.Contains(c["href"].(string), "/donate/thanks?session_id=") {
		t.Fatalf("paid: %v", c)
	}
}

func TestPageGarbageSessionMakesNoDBCall(t *testing.T) {
	h := pageEnv(t)
	c := donateContent(t, donatePage(map[string]string{"session_id": "bad id!"}))
	if c["view"] != "notice" || len(h.dbCalls()) != 0 {
		t.Fatalf("content %v calls %d", c, len(h.dbCalls()))
	}
}

func TestPageSettingsErrorLeavesPageUnchanged(t *testing.T) {
	newFakeHost(t)
	inner := callHost
	callHost = func(fn string, a, o any) error {
		if fn == sdk.FnSettingsGet {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "x"}
		}
		return inner(fn, a, o)
	}
	p := donatePage(nil)
	p.Blocks = []sdk.Block{{ID: "a"}}
	out, err := pageFilter(p)
	if err != nil || len(out.Blocks) != 1 || out.Blocks[0].Type != "" {
		t.Fatalf("out %+v err %v", out.Blocks, err)
	}
}

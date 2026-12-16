package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func plansBlock(text map[string]any) sdk.Block {
	c := map[string]any{}
	if text != nil {
		c["text"] = text
	}
	return sdk.Block{ID: "pp", Type: plansType, Content: c}
}

// plansEnv is a fake host that answers the session (when in) and the plans
// document. One host per test keeps the signing key stable across renders.
type plansEnv struct {
	*fakeHost
	in  bool
	doc string
}

func plansHost(t *testing.T) *plansEnv {
	e := &plansEnv{fakeHost: newFakeHost(t)}
	h := e.fakeHost
	h.entities = func(fn string, args map[string]any) (string, error) {
		if args["id"] == "cafes" {
			return `{"id":"cafes","schema_slug":"category","name":"Cafes","status":"published"}`, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "gone"}
	}
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "lst_sessions"):
			if e.in {
				return `{"id":7,"email":"jo@shop.example.org"}`, nil
			}
		case strings.Contains(c.sql, "FROM lst_plans p"):
			return e.doc, nil
		}
		return "null", nil
	}
	return e
}

const plansDoc = `{"plans":[
 {"id":1,"title":"Category spot","kind":"category","scope_ids":["cafes"],"days":30,"price":4900,"currency":"GBP","spots":2,
  "live":[{"scope":"cafes","n":2,"until":"2027-01-14T10:00:00+00:00"}]},
 {"id":2,"title":"Front page","kind":"site","scope_ids":[],"days":7,"price":9900,"currency":"GBP","spots":3,"live":[]}],
 "claims":[{"entity":"p1","name":"Entry One","area_id":"","refs":["cafes"]}],
 "mine":[{"plan_id":2,"scope":"site","entity":"p1","status":"active","title":"Front page","name":"Entry One","amount":9900,"currency":"GBP","comp":false,"ends_at":"2027-01-06T12:00:00+00:00"}],
 "leave":null}`

func plansRender(e *plansEnv, in bool, doc, q string, b sdk.Block) (map[string]any, sdk.PageContext, *fakeHost) {
	e.in, e.doc = in, doc
	p := sdk.PageContext{Path: "/advertise", Query: map[string]string{}, Blocks: []sdk.Block{b}, Cookies: map[string]string{}}
	if q != "" {
		p.Query["t"] = q
	}
	if in {
		p.Cookies["sid"] = testSID
	}
	out, _ := searchPage(p)
	l, _ := out.Blocks[0].Content["lst"].(map[string]any)
	return l, out, e.fakeHost
}

func TestPlansAnonymousSeesPlansOnly(t *testing.T) {
	e := plansHost(t)
	l, out, h := plansRender(e, false, plansDoc, "", plansBlock(nil))
	if l == nil || l["offers"] != nil || l["c"] != nil || l["mine"] != nil {
		t.Fatalf("lst = %v", l)
	}
	html := renderSection(t, "placement_plans", out.Blocks[0].Content)
	for _, want := range []string{"Category spot", "£49", "Full until 14 Jan", "3 of 3 spots left", `never ratings or reviews`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, "<form") || strings.Contains(html, "<input") {
		t.Errorf("anonymous markup has a form:\n%s", html)
	}
	n := 0
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "FROM lst_plans p") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d plans selects, want 1", n)
	}
}

func TestPlansNonManagerHasNoOffers(t *testing.T) {
	e := plansHost(t)
	doc := strings.Replace(plansDoc, `"claims":[{"entity":"p1","name":"Entry One","area_id":"","refs":["cafes"]}]`, `"claims":[]`, 1)
	l, out, _ := plansRender(e, true, doc, "", plansBlock(nil))
	if offers, _ := l["offers"].([]map[string]any); len(offers) != 0 {
		t.Fatalf("offers = %v", l["offers"])
	}
	if html := renderSection(t, "placement_plans", out.Blocks[0].Content); strings.Contains(html, "<form") {
		t.Errorf("non-manager sees a buy form:\n%s", html)
	}
}

func TestPlansManagerOffersAndMine(t *testing.T) {
	e := plansHost(t)
	l, out, _ := plansRender(e, true, plansDoc, "", plansBlock(nil))
	offers, _ := l["offers"].([]map[string]any)
	if len(offers) != 1 {
		t.Fatalf("offers = %v", l["offers"])
	}
	html := renderSection(t, "placement_plans", out.Blocks[0].Content)
	for _, want := range []string{
		"Top of Cafes", "Full until 14 Jan", "lst-option-off", // full category plan is disabled
		"Already featured here", // the front page spot is already live
		"Featured until 6 January", "We will remind you 7 days before it ends. It does not renew by itself.", "Receipt sent by Stripe",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, `name="plan"`) {
		t.Errorf("a full or live option has a buy form:\n%s", html)
	}
	free := strings.Replace(strings.Replace(plansDoc, `"n":2`, `"n":1`, 1), `"mine":[{`, `"mine":[{"plan_id":9,"scope":"x","entity":"p1","status":"ended","title":"Old","name":"E","amount":100,"currency":"GBP","comp":false,"ends_at":null},{`, 1)
	_, out, _ = plansRender(e, true, free, "", plansBlock(nil))
	html = renderSection(t, "placement_plans", out.Blocks[0].Content)
	for _, want := range []string{`name="plan" value="1"`, `name="s" value="cafes"`, `action="/p/listings/checkout"`, `name="e" value="p1"`, `name="c"`, "Hold this spot and pay", "1 of 2 spots left", "Ended"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q:\n%s", want, html)
		}
	}
	for _, bad := range []string{`type="text"`, `card`, `<script`} {
		if strings.Contains(strings.ToLower(html), bad) {
			t.Errorf("markup has %q", bad)
		}
	}
}

func TestPlansLeavePanel(t *testing.T) {
	e := plansHost(t)
	key, _ := hmacSecret()
	tok := signView(key, view{K: "leave", M: "5", X: now().Add(viewMsgTTL).Unix()})
	withLeave := func(url string) string {
		return strings.Replace(plansDoc, `"leave":null`, `"leave":{"checkout_url":"`+url+`"}`, 1)
	}
	l, out, h := plansRender(e, true, withLeave("https://checkout.stripe.com/c/pay/cs_test_1"), tok, plansBlock(nil))
	if l["leave"] == nil {
		t.Fatalf("no leave panel: %v", l)
	}
	html := renderSection(t, "placement_plans", out.Blocks[0].Content)
	for _, want := range []string{`<a class="lst-leave" href="https://checkout.stripe.com/c/pay/cs_test_1"`, "Your spot is held for 30 minutes.", "You are leaving for secure checkout"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	var who, id any
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "FROM lst_plans p") {
			who, id = c.args[0], c.args[2]
		}
	}
	if who != int64(7) || id != int64(5) {
		t.Errorf("select args contributor=%v placement=%v", who, id)
	}
	// Another contributor's row: the select returns no leave row.
	if l, _, _ := plansRender(e, true, plansDoc, tok, plansBlock(nil)); l["leave"] != nil {
		t.Errorf("leave panel for a row that is not the contributor's")
	}
	// A leave view while signed out asks the database for nothing of the row.
	if l, _, _ := plansRender(e, false, withLeave("https://checkout.stripe.com/x"), tok, plansBlock(nil)); l["leave"] != nil {
		t.Errorf("leave panel for a signed-out visitor")
	}
	for _, bad := range []string{"https://evil.example.org/pay", "http://checkout.stripe.com/x", "https://checkout.stripe.com.evil.example.org/x"} {
		if l, _, _ := plansRender(e, true, withLeave(bad), tok, plansBlock(nil)); l["leave"] != nil {
			t.Errorf("leave link for %q", bad)
		}
	}
}

func TestPlansMessagesAndWords(t *testing.T) {
	e := plansHost(t)
	key, _ := hmacSecret()
	for view, want := range map[view]string{
		{K: "msg", M: "just_taken"}: "That spot was just taken.",
		{K: "paid", M: "5"}:         "Thank you. Your spot starts as soon as Stripe confirms the payment.",
		{K: "cancel", M: "5"}:       "Checkout was cancelled",
	} {
		view.X = now().Add(viewMsgTTL).Unix()
		l, _, _ := plansRender(e, true, plansDoc, signView(key, view), plansBlock(nil))
		if m, _ := l["message"].(string); !strings.Contains(m, want) {
			t.Errorf("view %+v message = %q, want %q", view, m, want)
		}
	}
	tok := signView(key, view{K: "msg", M: "just_taken", X: now().Add(viewMsgTTL).Unix()})
	l, _, _ := plansRender(e, true, plansDoc, tok, plansBlock(map[string]any{"just_taken": "Gone, sorry."}))
	if l["message"] != "Gone, sorry." {
		t.Errorf("text prop not applied: %v", l["message"])
	}
}

func TestPlansDBErrorLeavesBlock(t *testing.T) {
	e := plansHost(t)
	e.in, e.doc = true, plansDoc
	h := e.fakeHost
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM lst_plans p") {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return inner(c)
	}
	b := plansBlock(nil)
	out, _ := searchPage(sdk.PageContext{Path: "/advertise", Query: map[string]string{}, Blocks: []sdk.Block{b}, Cookies: map[string]string{"sid": testSID}})
	if out.Blocks[0].Content["lst"] != nil {
		t.Errorf("block filled on a db error: %v", out.Blocks[0].Content)
	}
}

func TestDashboardIgnoresPlacementViews(t *testing.T) {
	for _, k := range []string{"leave", "paid", "cancel"} {
		_, key := dashHost(t, true, "[]", "null", nil)
		tok := signView(key, view{K: k, M: "5", X: now().Add(viewMsgTTL).Unix()})
		out, _ := searchPage(dashCtx(tok, true, dashBlock("")))
		if l := dashLst(t, out); l["message"] != nil {
			t.Errorf("dashboard shows a message for a %q view: %v", k, l["message"])
		}
	}
}

func TestPlansSQLAvoidsGuardWords(t *testing.T) { assertGuardWords(t, plansSQL) }

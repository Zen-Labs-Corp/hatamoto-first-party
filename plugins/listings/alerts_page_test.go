package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func alertsBlock() sdk.Block {
	return sdk.Block{ID: "al", Type: alertsSectionType, Content: map[string]any{"text": map[string]any{"gone": "Deleted."}}}
}

func alertsCtx(t string, blocks ...sdk.Block) sdk.PageContext {
	q := map[string]string{}
	if t != "" {
		q["t"] = t
	}
	return sdk.PageContext{Path: "/alerts", Query: q, Blocks: blocks}
}

func alertsLst(t *testing.T, out sdk.PageContext) map[string]any {
	t.Helper()
	l, _ := out.Blocks[0].Content["lst"].(map[string]any)
	if l == nil {
		t.Fatalf("block not filled: %+v", out.Blocks[0])
	}
	return l
}

func TestAlertsPageSentinelMessages(t *testing.T) {
	h := newFakeHost(t)
	for tok, want := range map[string]string{"sent": "Check your inbox. Nothing is sent until you confirm.", "gone": "Deleted.",
		"confirmed": alertsText["confirmed"], "no_address": alertsText["no_address"], "stop-short": alertsText["expired"],
		"expired": alertsText["expired"], "limit": alertsText["limit"], "unavailable": alertsText["unavailable"], "bogus": alertsText["expired"]} {
		out, _ := searchPage(alertsCtx(tok, alertsBlock()))
		if m := alertsLst(t, out)["message"]; m != want {
			t.Errorf("t=%s: message %v, want %q", tok, m, want)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("a sentinel must not read the database")
	}
}

func TestAlertsPageWithoutTokenIsAllEntriesForm(t *testing.T) {
	newFakeHost(t)
	out, _ := searchPage(alertsCtx("", alertsBlock()))
	a, _ := alertsLst(t, out)["alert"].(map[string]any)
	if a == nil || a["title"] != "All listings" {
		t.Fatalf("alert = %v", a)
	}
	key, _ := hmacSecret()
	if _, ok := verifyFilters(key, a["s"].(string)); !ok {
		t.Error("s does not verify")
	}
	html := renderSection(t, "listing_alerts", out.Blocks[0].Content)
	for _, want := range []string{`<form method="post" action="/p/listings/alerts"`, `name="email"`, `name="s"`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
}

func TestAlertsPageFailsOpen(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
	b := alertsBlock()
	out, _ := searchPage(alertsCtx(strings.Repeat("a", 64), b))
	if out.Blocks[0].Content["lst"] != nil {
		t.Error("a database error must leave the block as it was")
	}
	// A bad path does not stop the alerts page.
	p := alertsCtx("gone", b)
	p.Path = "/alerts?x"
	if out, _ := searchPage(p); out.Blocks[0].Content["lst"] == nil {
		t.Error("alerts block must not depend on the path")
	}
}

func TestAlertsPageOnlyFirstBlockFilled(t *testing.T) {
	newFakeHost(t)
	b2 := alertsBlock()
	b2.ID = "al2"
	out, _ := searchPage(alertsCtx("sent", alertsBlock(), b2))
	if out.Blocks[0].Content["lst"] == nil || out.Blocks[1].Content["lst"] != nil {
		t.Error("only the first listing_alerts block is filled")
	}
}

func TestPGAlertsPageManageView(t *testing.T) {
	e := openPG(t)
	seedAlerts(t, e)
	seed(t, e, `UPDATE lst_alerts SET filters = '{"title":"2+ bed"}'::jsonb, email = 'jo@example.com' WHERE id < 3`)
	seed(t, e, `UPDATE lst_alerts SET status = 'active', renewal_sent_at = now() WHERE id = 2`)
	view := viewFor(t, tokA)
	out, _ := searchPage(alertsCtx(view, alertsBlock()))
	m, _ := alertsLst(t, out)["manage"].(map[string]any)
	if m == nil || m["email"] != "j***@example.com" {
		t.Fatalf("manage = %v", m)
	}
	items := m["alerts"].([]map[string]any)
	if len(items) != 2 || items[0]["title"] != "2+ bed" || items[0]["pending"] != true || items[1]["confirm_label"] != alertsText["renew"] {
		t.Fatalf("items = %v", items)
	}
	html := renderSection(t, "listing_alerts", out.Blocks[0].Content)
	if strings.Contains(html, "jo@example.com") || strings.Contains(html, "a@example.com") {
		t.Error("the full email is shown")
	}
	for _, want := range []string{`aria-label="How often: 2&#43; bed"`, `aria-label="Delete: 2&#43; bed"`, `action="/p/listings/alerts/update"`, `action="/p/listings/alerts/confirm"`, `action="/p/listings/alerts/unsubscribe"`,
		`<input type="hidden" name="all" value="1">`, `<input type="hidden" name="t" value="` + view + `">`, `<option value="daily" selected>`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if n := strings.Count(html, view); n != strings.Count(html, `name="t" value="`+view+`"`) {
		t.Error("the view token appears outside hidden inputs")
	}
	// The sibling of another mailbox is not listed.
	if strings.Contains(html, tokC) {
		t.Error("foreign data")
	}
}

func TestPGAlertsPageExpiredToken(t *testing.T) {
	e := openPG(t)
	seedAlerts(t, e)
	view := viewFor(t, tokA)
	seed(t, e, `UPDATE lst_alerts SET view_expires_at = now() - interval '1 second'`)
	out, _ := searchPage(alertsCtx(view, alertsBlock()))
	if alertsLst(t, out)["message"] != alertsText["expired"] || alertsLst(t, out)["manage"] != nil {
		t.Errorf("lst = %v", alertsLst(t, out))
	}
}

func TestPGAlertsPageStopView(t *testing.T) {
	e := openPG(t)
	seedAlerts(t, e)
	seed(t, e, `UPDATE lst_alerts SET filters = '{"title":"2+ bed"}'::jsonb WHERE id = 1`)
	view := viewFor(t, tokA)
	out, _ := searchPage(alertsCtx(stopPrefix+view, alertsBlock()))
	l := alertsLst(t, out)
	st, _ := l["stop"].(map[string]any)
	if st == nil || st["id"] != int64(1) || st["title"] != "2+ bed" || l["manage"] != nil {
		t.Fatalf("lst = %v", l)
	}
	for _, tok := range []string{stopPrefix + strings.Repeat("0", 64), stopPrefix + "x"} {
		out, _ = searchPage(alertsCtx(tok, alertsBlock()))
		if l := alertsLst(t, out); l["message"] != alertsText["expired"] || l["stop"] != nil {
			t.Errorf("%s: lst = %v", tok, l)
		}
	}
}

func TestPGAlertsPageConfirmView(t *testing.T) {
	e := openPG(t)
	seedAlerts(t, e)
	view := viewFor(t, tokA)
	out, _ := searchPage(alertsCtx(confirmPrefix+view, alertsBlock()))
	l := alertsLst(t, out)
	c, _ := l["confirm"].(map[string]any)
	if c == nil || c["id"] != int64(1) || c["title"] != alertsText["alert_all"] || l["manage"] != nil {
		t.Fatalf("lst = %v", l)
	}
	for _, tok := range []string{confirmPrefix + strings.Repeat("0", 64), confirmPrefix + "x"} {
		out, _ = searchPage(alertsCtx(tok, alertsBlock()))
		if l := alertsLst(t, out); l["message"] != alertsText["expired"] || l["confirm"] != nil {
			t.Errorf("%s: lst = %v", tok, l)
		}
	}
	seed(t, e, `UPDATE lst_alerts SET status = 'active' WHERE id = 1`)
	out, _ = searchPage(alertsCtx(confirmPrefix+view, alertsBlock()))
	if l := alertsLst(t, out); l["message"] != alertsText["confirmed"] || l["confirm"] != nil {
		t.Errorf("active alert: lst = %v", l)
	}
}

func TestSectionAlertsConfirmView(t *testing.T) {
	confirm := map[string]any{"t": "tok", "id": 7, "title": "2+ bed", "question": "Waiting", "button": "Confirm", "base": "/p/listings/alerts"}
	out := renderSection(t, "listing_alerts", map[string]any{"lst": map[string]any{"confirm": confirm}})
	if strings.Count(out, "<button") != 1 || !strings.Contains(out, `action="/p/listings/alerts/confirm"`) ||
		!strings.Contains(out, `name="next" value="confirmed"`) || strings.Contains(out, "Delete") {
		t.Errorf("confirm view: %s", out)
	}
}

func TestSectionAlertsStopView(t *testing.T) {
	stop := map[string]any{"t": "tok", "id": 7, "title": "2+ bed", "question": "Stop?", "button": "Unsubscribe", "base": "/p/listings/alerts",
		"manage_href": "/alerts?t=tok", "manage_text": "Change this alert instead"}
	out := renderSection(t, "listing_alerts", map[string]any{"lst": map[string]any{"stop": stop}})
	if strings.Count(out, "<button") != 1 || !strings.Contains(out, `action="/p/listings/alerts/unsubscribe"`) || strings.Contains(out, "Delete") {
		t.Errorf("stop view: %s", out)
	}
}

func TestSectionAlertsStates(t *testing.T) {
	out := renderSection(t, "listing_alerts", map[string]any{"lst": map[string]any{"message": "<b>x</b>"}})
	if !strings.Contains(out, "lst-alerts-message") || strings.Contains(out, "<b>") {
		t.Errorf("message state: %s", out)
	}
	if !strings.Contains(out, `id="lst-alerts-message"`) || !strings.Contains(out, `tabindex="-1"`) {
		t.Errorf("message lacks its id or tabindex: %s", out)
	}
	if strings.TrimSpace(renderSection(t, "listing_alerts", map[string]any{})) != "" {
		t.Error("empty content must render nothing")
	}
}

func TestAlertLinkWithMalformedTokenLandsOnExpired(t *testing.T) {
	h := newFakeHost(t)
	for _, pat := range []string{"/alerts/manage/{token}", "/alerts/confirm/{token}", "/alerts/unsubscribe/{token}"} {
		r, ok := serveAlerts(sdk.HTTPRequest{Method: "GET", Path: pat, Pattern: pat, PathValues: map[string]string{"token": "short"}})
		if !ok || r.Status != 303 || r.Headers["Location"] != "/alerts?t=expired#lst-alerts-message" {
			t.Errorf("GET %s: %d %v", pat, r.Status, r.Headers)
		}
	}
	r, _ := serveAlerts(sdk.HTTPRequest{Method: "POST", Path: "/alerts/unsubscribe/{token}", Pattern: "/alerts/unsubscribe/{token}", PathValues: map[string]string{"token": "short"}})
	if r.Status != 404 {
		t.Errorf("one-click POST with a bad token: %d", r.Status)
	}
	if len(h.dbCalls()) != 0 {
		t.Error("a malformed token must not read the database")
	}
}

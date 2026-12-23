package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const alertRow = `{"id":8,"product_id":"p1","variant_key":"moss","email":"sam@example.test"}`

// alertHost answers the recovery counts, the origin, the product and the claim
// of the confirm mails (one row per claim, then null).
func alertHost(t *testing.T, origin string, rows ...string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"currency":"GBP","shop_name":"Moss & Co"}`
	h.entities = func(a map[string]any) (string, error) {
		if a["path"] == pathCheckout {
			return `{"url":"` + origin + `/checkout"}`, nil
		}
		return routeProduct, nil
	}
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlRecoveryCounts:
			return `{"mails":0,"confirms":0}`, nil
		case sqlClaimConfirm:
			if len(rows) == 0 {
				return "null", nil
			}
			r := rows[0]
			rows = rows[1:]
			return r, nil
		}
		return "null", nil
	}
	return h
}

func TestConfirmMailHasTheLinkAndNoUnsubscribeHeader(t *testing.T) {
	h := alertHost(t, "https://shop.example.test", alertRow)
	recoverMail(never)
	if len(h.mails) != 1 {
		t.Fatalf("%d mails", len(h.mails))
	}
	m := h.mails[0]
	if _, ok := m["headers"]; ok {
		t.Errorf("the confirm mail has headers: %v", m["headers"])
	}
	hash, _ := h.execArgs(sqlClaimConfirm)[0][1].(string)
	text, _ := m["text"].(string)
	i := strings.Index(text, "https://shop.example.test/alert?t=")
	if i < 0 {
		t.Fatalf("no confirm link:\n%s", text)
	}
	token := text[i+len("https://shop.example.test/alert?t="):][:32]
	if tokenHash(token) != hash {
		t.Error("the link does not carry the token of the claim")
	}
	for _, want := range []string{"Tea towel (Moss)", "Moss & Co", "nothing more will be sent"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "unsubscribe") || strings.Contains(text, "/p/cart/") {
		t.Errorf("text has an unsubscribe or route link:\n%s", text)
	}
	if h.execArgs(sqlClaimConfirm)[0][0] != stamp(now()) {
		t.Error("claim time")
	}
	assertGuardWords(t, sqlClaimConfirm)
	for _, want := range []string{"ORDER BY created_at DESC, id DESC LIMIT 1 FOR UPDATE SKIP LOCKED", "confirm_sent_at = $1::timestamptz", "token_hash = $2"} {
		if !strings.Contains(sqlClaimConfirm, want) {
			t.Errorf("claim lacks %q", want)
		}
	}
}

func TestConfirmMailsStayWithinBothBudgets(t *testing.T) {
	for name, tc := range map[string]struct {
		counts string
		want   int
	}{
		"room for all":    {`{"mails":0,"confirms":0}`, 3},
		"confirms at 18":  {`{"mails":18,"confirms":18}`, 2},
		"confirms spent":  {`{"mails":20,"confirms":20}`, 0},
		"total at 119":    {`{"mails":119,"confirms":0}`, 1},
		"total spent":     {`{"mails":120,"confirms":0}`, 0},
		"others took all": {`{"mails":120,"confirms":5}`, 0},
	} {
		h := alertHost(t, "https://shop.example.test", alertRow, alertRow, alertRow)
		base := h.answer
		h.answer = func(c call) (string, error) {
			if c.sql == sqlRecoveryCounts {
				return tc.counts, nil
			}
			return base(c)
		}
		recoverMail(never)
		if len(h.mails) != tc.want {
			t.Errorf("%s: %d mails, want %d", name, len(h.mails), tc.want)
		}
	}
}

func TestConfirmClaimUndoneWhenNothingCanBeSent(t *testing.T) {
	// No site address: nothing is sent and the claim goes back.
	h := alertHost(t, "", alertRow, alertRow)
	h.entities = func(a map[string]any) (string, error) {
		if a["path"] == pathCheckout {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		return routeProduct, nil
	}
	recoverMail(never)
	if len(h.mails) != 0 || len(h.execArgs(sqlUnclaimConfirm)) != 1 {
		t.Errorf("mails %d, unclaims %d", len(h.mails), len(h.execArgs(sqlUnclaimConfirm)))
	}
	// The host limits mail: undone, the run stops.
	h = alertHost(t, "https://shop.example.test", alertRow, alertRow)
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnMailSend {
			return &sdk.HostError{Code: sdk.ErrRateLimited}
		}
		return orig(fn, args, out)
	}
	recoverMail(never)
	callHost = orig
	if un := h.execArgs(sqlUnclaimConfirm); len(un) != 1 || un[0][0] != int64(8) || len(h.execArgs(sqlClaimConfirm)) != 1 {
		t.Errorf("unclaims %v, claims %d", un, len(h.execArgs(sqlClaimConfirm)))
	}
	// Any other failure stays marked and goes on.
	h = alertHost(t, "https://shop.example.test", alertRow, alertRow)
	orig = callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnMailSend {
			return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "sam@example.test"}
		}
		return orig(fn, args, out)
	}
	recoverMail(never)
	callHost = orig
	if len(h.execArgs(sqlUnclaimConfirm)) != 0 || len(h.execArgs(sqlClaimConfirm)) != 3 || strings.Contains(strings.Join(h.logs, " "), "@") {
		t.Errorf("unclaims %d, claims %d, logs %v", len(h.execArgs(sqlUnclaimConfirm)), len(h.execArgs(sqlClaimConfirm)), h.logs)
	}
}

func TestConfirmDeletesTheAlertOfAGoneProduct(t *testing.T) {
	h := alertHost(t, "https://shop.example.test", alertRow, alertRow)
	h.entities = func(a map[string]any) (string, error) {
		if a["path"] == pathCheckout {
			return `{"url":"https://shop.example.test/checkout"}`, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound}
	}
	recoverMail(never)
	if len(h.mails) != 0 || len(h.execArgs(sqlDeleteAlert)) != 2 {
		t.Errorf("mails %d, deletes %d", len(h.mails), len(h.execArgs(sqlDeleteAlert)))
	}
}

func alertConfirmPost(t *testing.T, token string) sdk.HTTPResponse {
	t.Helper()
	return send(t, post{pattern: routeAlertConfirm, body: "t=" + token})
}

func TestAlertConfirmRouteAndPage(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlConfirmAlert {
			if c.args[0] == tokenHash(unsubToken) {
				return `"p1"`, nil
			}
			return "null", nil
		}
		return inner(c)
	}
	res := alertConfirmPost(t, unsubToken)
	c, _ := cookieNamed(res, cookieMsg)
	if res.Status != 303 || res.Headers["Location"] != towelPath || c.Value != "alertok1" {
		t.Errorf("confirmed = %d %v msg %q", res.Status, res.Headers, c.Value)
	}
	if got := messageFor("alertok", 1); !strings.Contains(got, "once when it is back") {
		t.Errorf("thanks = %q", got)
	}
	for _, tok := range []string{"ffffffffffffffffffffffffffffffff", "zz", ""} {
		res = alertConfirmPost(t, tok)
		c, _ = cookieNamed(res, cookieMsg)
		if res.Status != 303 || res.Headers["Location"] != pathShop || c.Value != "alertok" {
			t.Errorf("token %q = %d %v msg %q", tok, res.Status, res.Headers, c.Value)
		}
	}
	// A cross-site post is refused first.
	res = send(t, post{pattern: routeAlertConfirm, body: "t=" + unsubToken, headers: map[string]string{
		"content-type": "application/x-www-form-urlencoded", "sec-fetch-site": "cross-site"}})
	if res.Status != 403 {
		t.Errorf("cross-site = %d", res.Status)
	}
	assertGuardWords(t, sqlConfirmAlert)

	// The page only shows the button.
	h = newRouteHost(t, routeProduct)
	out := runFilter(t, sdk.PageContext{Path: pathAlert, Query: map[string]string{"t": unsubToken}})
	html := renderSection(t, "cart_notice", out.Blocks[0].Content)
	if !strings.Contains(html, `action="/p/cart/alert/confirm"`) || !strings.Contains(html, `value="`+unsubToken+`"`) || len(h.calls) != 0 {
		t.Errorf("page = %s, %d calls", html, len(h.calls))
	}
}

// backHost is alertHost with back in stock claims: confirm claims answer rows
// from confirm, back claims from back.
func backHost(t *testing.T, origin string, back []string, confirm ...string) *fakeHost {
	h := alertHost(t, origin, confirm...)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlClaimBack {
			if len(back) == 0 {
				return "null", nil
			}
			r := back[0]
			back = back[1:]
			return r, nil
		}
		return inner(c)
	}
	return h
}

func TestBackMailHasHeadersAndLinks(t *testing.T) {
	h := backHost(t, "https://shop.example.test", []string{alertRow})
	recoverMail(never)
	if len(h.mails) != 1 {
		t.Fatalf("%d mails", len(h.mails))
	}
	m := h.mails[0]
	hash, _ := h.execArgs(sqlClaimBack)[0][1].(string)
	hdr, _ := m["headers"].(map[string]string)
	token := strings.TrimSuffix(strings.TrimPrefix(hdr[sdk.HeaderListUnsubscribe], "<https://shop.example.test/p/cart/remind/unsubscribe?t="), ">")
	if tokenHash(token) != hash || hdr[sdk.HeaderListUnsubscribePost] != sdk.ListUnsubscribeOneClick {
		t.Fatalf("headers %v, claim hash %s", hdr, hash)
	}
	text, _ := m["text"].(string)
	for _, want := range []string{"Tea towel (Moss) is back in stock", "https://shop.example.test/products/waffle-tea-towel", "https://shop.example.test/unsubscribe?t=" + token} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if subject, _ := m["subject"].(string); subject != "Tea towel (Moss) is back in stock" {
		t.Errorf("subject = %q", subject)
	}
	// Over http there is no header, the body link stays.
	h = backHost(t, "http://shop.example.test", []string{alertRow})
	recoverMail(never)
	if _, ok := h.mails[0]["headers"]; ok {
		t.Error("headers over http")
	}
	assertGuardWords(t, sqlClaimBack)
	for _, want := range []string{"FOR UPDATE OF a SKIP LOCKED", "NOT s.tracked OR s.on_hand - s.reserved > 0", "a.consent_at IS NOT NULL", "a.unsubscribed_at IS NULL"} {
		if !strings.Contains(sqlClaimBack, want) {
			t.Errorf("claim lacks %q", want)
		}
	}
}

// Reminders go first, then back in stock, then confirms; the three share 120 an hour.
func TestRecoveryOrderAndSharedBudget(t *testing.T) {
	for name, tc := range map[string]struct {
		mails      int
		wantR      int
		wantB      int
		wantC      int
		wantTotal  int
		countsJSON string
	}{
		"all room":     {0, 1, 1, 1, 3, `{"mails":0,"confirms":0}`},
		"one slot":     {119, 1, 0, 0, 1, `{"mails":119,"confirms":0}`},
		"two slots":    {118, 1, 1, 0, 2, `{"mails":118,"confirms":0}`},
		"three slots":  {117, 1, 1, 1, 3, `{"mails":117,"confirms":0}`},
		"nothing left": {120, 0, 0, 0, 0, `{"mails":120,"confirms":0}`},
	} {
		h := backHost(t, "https://shop.example.test", []string{alertRow}, alertRow)
		base := h.answer
		h.answer = func(c call) (string, error) {
			switch c.sql {
			case sqlRecoveryCounts:
				return tc.countsJSON, nil
			case sqlClaimReminder:
				if len(h.execArgs(sqlClaimReminder)) > 1 {
					return "null", nil
				}
				return reminderRow, nil
			}
			return base(c)
		}
		recoverMail(never)
		if len(h.mails) != tc.wantTotal {
			t.Errorf("%s: %d mails, want %d", name, len(h.mails), tc.wantTotal)
		}
		kinds := ""
		for _, m := range h.mails {
			s, _ := m["subject"].(string)
			switch {
			case strings.Contains(s, "left something"):
				kinds += "R"
			case strings.Contains(s, "back in stock") && !strings.Contains(s, "confirm"):
				kinds += "B"
			default:
				kinds += "C"
			}
		}
		want := strings.Repeat("R", tc.wantR) + strings.Repeat("B", tc.wantB) + strings.Repeat("C", tc.wantC)
		if kinds != want {
			t.Errorf("%s: sent %q, want %q", name, kinds, want)
		}
	}
}

func TestBackDeletesTheAlertOfAGoneProductAndUnclaimsOnLimit(t *testing.T) {
	h := backHost(t, "https://shop.example.test", []string{alertRow, alertRow})
	inner := h.entities
	h.entities = func(a map[string]any) (string, error) {
		if a["path"] == pathCheckout {
			return inner(a)
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound}
	}
	recoverMail(never)
	if len(h.mails) != 0 || len(h.execArgs(sqlDeleteAlert)) != 2 {
		t.Errorf("mails %d, deletes %d", len(h.mails), len(h.execArgs(sqlDeleteAlert)))
	}
	h = backHost(t, "https://shop.example.test", []string{alertRow, alertRow})
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnMailSend {
			return &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		return orig(fn, args, out)
	}
	recoverMail(never)
	callHost = orig
	if un := h.execArgs(sqlUnclaimBack); len(un) != 1 || un[0][0] != int64(8) || len(h.execArgs(sqlClaimBack)) != 1 {
		t.Errorf("unclaims %v, claims %d", un, len(h.execArgs(sqlClaimBack)))
	}
}

package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// emailHandlers are called directly: the routes are wired in the manifest and adminRoutes later.
var emailHandlers = map[string]func(sdk.HTTPRequest) sdk.HTTPResponse{
	"GET /admin/emails":  serveEmails,
	"POST /admin/emails": serveEmailsPost,

	"GET /admin/emails/{name}/preview": serveEmailPreview,
	"POST /admin/emails/{name}/test":   serveEmailTest,
}

// emailCall runs an /admin/emails request as role and decodes the JSON answer.
func emailCall(t *testing.T, method, pattern, role, name, body string) (int, map[string]any) {
	t.Helper()
	r := adminRequest(method, pattern, role)
	r.Body = body
	if name != "" {
		r.PathValues = map[string]string{"name": name}
		r.Path = strings.Replace(pattern, "{name}", name, 1)
	}
	resp := emailHandlers[method+" "+pattern](r)
	var m map[string]any
	_ = json.Unmarshal([]byte(resp.Body), &m)
	return resp.Status, m
}

func emailsHost(t *testing.T, rows string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"owner_email":"owner@example.com"}`
	h.answer = func(c call) (string, error) {
		if c.sql == sqlMailTexts {
			return rows, nil
		}
		return "null", nil
	}
	return h
}

func TestAdminEmailsOwnerOnly(t *testing.T) {
	h := emailsHost(t, "{}")
	for _, role := range []string{"", "editor", "viewer"} {
		if code, _ := emailCall(t, "GET", "/admin/emails", role, "", ""); code != 403 {
			t.Errorf("GET as %q = %d, want 403", role, code)
		}
		if code, _ := emailCall(t, "POST", "/admin/emails", role, "", `{"name":"order_shipped","subject":"x"}`); code != 403 {
			t.Errorf("POST as %q = %d, want 403", role, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a refused request made %d db calls", len(h.calls))
	}
}

func TestAdminEmailsList(t *testing.T) {
	emailsHost(t, `{"order_shipped":{"subject":"On its way","intro":"Hi {name}","footer":"","updated_by":"u1","updated_at":"2027-01-01T12:00:00Z"}}`)
	code, m := emailCall(t, "GET", "/admin/emails", "owner", "", "")
	if code != 200 || m["ok"] != true || m["owner_email"] != "owner@example.com" {
		t.Fatalf("GET: %d %v", code, m)
	}
	list, _ := m["emails"].([]any)
	if len(list) != 22 {
		t.Fatalf("%d emails, want 22", len(list))
	}
	for i, in := range mailInfos {
		e := list[i].(map[string]any)
		if e["name"] != in.Name || e["to"] != in.To || e["label"] != in.Label {
			t.Errorf("email %d = %v, want %v", i, e, in)
		}
	}
	shipped := list[2].(map[string]any)
	if shipped["subject"] != "On its way" || shipped["intro"] != "Hi {name}" || shipped["edited_at"] != "2027-01-01T12:00:00Z" || shipped["edited_by"] != "u1" {
		t.Errorf("stored row = %v", shipped)
	}
	plain := list[0].(map[string]any)
	if plain["subject"] != "" || plain["intro"] != "" || plain["footer"] != "" || plain["edited_at"] != nil || plain["edited_by"] != "" {
		t.Errorf("unedited row = %v", plain)
	}
	if mx, _ := m["max"].(map[string]any); mx["subject"] != float64(150) || mx["intro"] != float64(2000) {
		t.Errorf("max = %v", m["max"])
	}
}

func TestAdminEmailsListHostError(t *testing.T) {
	h := emailsHost(t, "{}")
	h.answer = func(c call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	if code, _ := emailCall(t, "GET", "/admin/emails", "owner", "", ""); code != 503 {
		t.Errorf("GET = %d, want 503", code)
	}
}

func TestAdminEmailsSave(t *testing.T) {
	h := emailsHost(t, "{}")
	code, m := emailCall(t, "POST", "/admin/emails", "owner", "", `{"name":"order_shipped","subject":"  On its way  ","intro":"Hi {name}\r\nLine two","footer":"Bye"}`)
	if code != 200 || m["ok"] != true {
		t.Fatalf("POST: %d %v", code, m)
	}
	if len(h.calls) != 1 || h.calls[0].sql != sqlSaveMailText {
		t.Fatalf("calls = %+v", h.calls)
	}
	want := []any{"order_shipped", "On its way", "Hi {name}\nLine two", "Bye", "u1", "2027-01-01T12:00:00Z"}
	for i, w := range want {
		if h.calls[0].args[i] != w {
			t.Errorf("arg %d = %v, want %v", i, h.calls[0].args[i], w)
		}
	}
	e, _ := m["email"].(map[string]any)
	if e["name"] != "order_shipped" || e["subject"] != "On its way" || e["edited_by"] != "u1" {
		t.Errorf("email = %v", e)
	}
}

func TestAdminEmailsResetOnAllEmpty(t *testing.T) {
	h := emailsHost(t, "{}")
	code, m := emailCall(t, "POST", "/admin/emails", "owner", "", `{"name":"order_shipped","subject":" ","intro":"","footer":"\n"}`)
	if code != 200 || m["ok"] != true {
		t.Fatalf("POST: %d %v", code, m)
	}
	if len(h.calls) != 1 || h.calls[0].sql != sqlResetMailText || h.calls[0].args[0] != "order_shipped" {
		t.Fatalf("calls = %+v", h.calls)
	}
	if e, _ := m["email"].(map[string]any); e["edited_at"] != nil {
		t.Errorf("reset email = %v", e)
	}
}

func TestAdminEmailsRefusals(t *testing.T) {
	long := func(n int) string { return strings.Repeat("é", n) }
	cases := []struct{ name, body string }{
		{"unknown name", `{"name":"order_lost","subject":"x"}`},
		{"unknown key", `{"name":"order_shipped","subject":"x","html":"<b>"}`},
		{"subject 151", `{"name":"order_shipped","subject":"` + long(151) + `"}`},
		{"subject 201 bytes", `{"name":"order_shipped","subject":"` + long(101) + `"}`},
		{"subject newline", `{"name":"order_shipped","subject":"a\nb"}`},
		{"intro 2001", `{"name":"order_shipped","intro":"` + long(2001) + `"}`},
		{"footer www", `{"name":"order_shipped","footer":"see www.example.com"}`},
		{"intro url", `{"name":"order_shipped","intro":"HTTPS://example.com"}`},
		{"intro mailto", `{"name":"order_shipped","intro":"MailTo:a@example.com"}`},
		{"not json", `nope`},
	}
	for _, c := range cases {
		h := emailsHost(t, "{}")
		code, m := emailCall(t, "POST", "/admin/emails", "owner", "", c.body)
		if code != 400 || m["ok"] != false {
			t.Errorf("%s: %d %v, want 400", c.name, code, m)
		}
		if len(h.calls) != 0 {
			t.Errorf("%s: wrote to the db", c.name)
		}
	}
	// the longest allowed texts pass (100 é is 200 bytes, the subject byte cap)
	h := emailsHost(t, "{}")
	if code, m := emailCall(t, "POST", "/admin/emails", "owner", "", `{"name":"order_shipped","subject":"`+long(100)+`","intro":"`+long(2000)+`","footer":"`+long(2000)+`"}`); code != 200 {
		t.Errorf("limits: %d %v", code, m)
	}
	_ = h
}

func TestAdminEmailsRefusalListsEveryField(t *testing.T) {
	emailsHost(t, "{}")
	_, m := emailCall(t, "POST", "/admin/emails", "owner", "", `{"name":"order_shipped","subject":"www.a.b","intro":"://","footer":"mailto:x"}`)
	errs, _ := m["errors"].([]any)
	if len(errs) != 3 || m["error"] != errs[0] {
		t.Errorf("errors = %v", m)
	}
}

func TestAdminEmailsSaveHostError(t *testing.T) {
	h := emailsHost(t, "{}")
	h.answer = func(c call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	if code, _ := emailCall(t, "POST", "/admin/emails", "owner", "", `{"name":"order_shipped","subject":"x"}`); code != 503 {
		t.Errorf("POST = %d, want 503", code)
	}
}

func TestEmailSQLGuardWords(t *testing.T) {
	for _, s := range []string{sqlMailTexts, sqlSaveMailText, sqlResetMailText} {
		assertGuardWords(t, s)
	}
}

// previewHost answers the saved text of every email with row ("null" for none) and the limit counter with hits.
func previewHost(t *testing.T, row string, hits int) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"currency":"GBP","order_prefix":"HL-","shop_name":"Waffle & Co","owner_email":"owner@example.com"}`
	h.entities = func(map[string]any) (string, error) { return `{"url":"https://shop.example/checkout"}`, nil }
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlMailText:
			return row, nil
		case sqlHitLimit:
			return strconv.Itoa(hits), nil
		}
		return "null", nil
	}
	return h
}

// noRealData fails when a call read an order, parcel, withdrawal, stock or lookup row.
func noRealData(t *testing.T, h *fakeHost) {
	t.Helper()
	for _, c := range h.calls {
		switch c.sql {
		case sqlOrderByID, sqlOrderByToken, sqlParcel, sqlWithdrawalOf, sqlLowStock, sqlLookupOrders:
			t.Errorf("read real data: %.60q", c.sql)
		}
	}
}

func TestAdminEmailPreviewEveryEmail(t *testing.T) {
	h := previewHost(t, "null", 1)
	for _, in := range mailInfos {
		code, m := emailCall(t, "GET", "/admin/emails/{name}/preview", "owner", in.Name, "")
		subject, _ := m["subject"].(string)
		text, _ := m["text"].(string)
		if code != 200 || m["to"] != in.To || m["name"] != in.Name || subject == "" || text == "" {
			t.Errorf("%s: %d %v", in.Name, code, m)
			continue
		}
		if in.Name != mailOwnerLowStock && in.Name != mailOrdersLookup && in.Name != mailGiftCardSent && in.Name != mailOwnerGiftAlarm && in.Name != mailCheckoutReminder && in.Name != mailStockAlertConfirm && in.Name != mailStockAlertBack && in.Name != mailReviewRequest && !strings.Contains(subject+text, "HL-1001") {
			t.Errorf("%s: the sample order number is missing:\n%s\n%s", in.Name, subject, text)
		}
		switch in.Name {
		case mailCheckoutReminder, mailStockAlertConfirm, mailStockAlertBack, mailReviewRequest:
			if !strings.Contains(text, "Sample product") || !strings.Contains(text, "https://shop.example/") {
				t.Errorf("%s: sample item or link missing:\n%s", in.Name, text)
			}
		}
		if in.Name == mailOrdersLookup && !strings.Contains(text, "HL-1001") {
			t.Errorf("lookup preview lists no order:\n%s", text)
		}
	}
	noRealData(t, h)
	if len(h.mails) != 0 {
		t.Errorf("a preview sent %d mails", len(h.mails))
	}
}

func TestAdminEmailPreviewAppliesSavedText(t *testing.T) {
	previewHost(t, `{"subject":"Shipped {order} by {shop}","intro":"Hi {name}","footer":"Bye"}`, 1)
	_, m := emailCall(t, "GET", "/admin/emails/{name}/preview", "owner", "order_shipped", "")
	if m["subject"] != "Shipped HL-1001 by Waffle & Co" {
		t.Errorf("subject = %v", m["subject"])
	}
	text, _ := m["text"].(string)
	if !strings.HasPrefix(text, "Hi Alex Sample\n\n") || !strings.HasSuffix(text, "Bye\n\n") {
		t.Errorf("text = %q", text)
	}
}

func TestAdminEmailPreviewIsTextNotHTML(t *testing.T) {
	previewHost(t, `{"intro":"<b>hi</b>"}`, 1)
	_, m := emailCall(t, "GET", "/admin/emails/{name}/preview", "owner", "order_shipped", "")
	if text, _ := m["text"].(string); !strings.Contains(text, "<b>hi</b>") {
		t.Errorf("text = %q", text)
	}
	if _, has := m["html"]; has {
		t.Errorf("the preview carries html")
	}
}

func TestAdminEmailPreviewAndTestRefusals(t *testing.T) {
	h := previewHost(t, "null", 1)
	for _, ep := range []struct{ method, pattern string }{{"GET", "/admin/emails/{name}/preview"}, {"POST", "/admin/emails/{name}/test"}} {
		if code, m := emailCall(t, ep.method, ep.pattern, "owner", "order_lost", ""); code != 404 || m["ok"] != false {
			t.Errorf("%s unknown name: %d %v, want 404", ep.pattern, code, m)
		}
		for _, role := range []string{"", "editor", "viewer"} {
			if code, _ := emailCall(t, ep.method, ep.pattern, role, "order_shipped", ""); code != 403 {
				t.Errorf("%s as %q = %d, want 403", ep.pattern, role, code)
			}
		}
	}
	if len(h.calls) != 0 || len(h.mails) != 0 {
		t.Errorf("a refused request touched the host: %d calls, %d mails", len(h.calls), len(h.mails))
	}
}

func TestAdminEmailTestSend(t *testing.T) {
	h := previewHost(t, `{"subject":"Shipped {order}"}`, 1)
	for _, in := range mailInfos {
		h.mails, h.calls = nil, nil
		code, m := emailCall(t, "POST", "/admin/emails/{name}/test", "owner", in.Name, "{}")
		if code != 200 || m["to"] != "owner@example.com" {
			t.Fatalf("%s: %d %v", in.Name, code, m)
		}
		if len(h.mails) != 1 {
			t.Fatalf("%s: %d mails", in.Name, len(h.mails))
		}
		to, _ := h.mails[0]["to"].([]string)
		if len(to) != 1 || to[0] != "owner@example.com" {
			t.Errorf("%s: to = %v", in.Name, h.mails[0]["to"])
		}
		if s, _ := h.mails[0]["subject"].(string); !strings.HasPrefix(s, "Test: ") {
			t.Errorf("%s: subject = %q", in.Name, s)
		}
		for _, c := range h.calls {
			if c.sql == sqlMailEvent || strings.Contains(c.sql, "mail_queue") {
				t.Errorf("%s: a test send wrote %.40q", in.Name, c.sql)
			}
		}
		noRealData(t, h)
		if len(h.calls) < 1 || h.calls[0].sql != sqlHitLimit || h.calls[0].args[0] != scopeTest {
			t.Errorf("%s: first call = %+v", in.Name, h.calls)
		}
	}
}

func TestAdminEmailTestSendSubject(t *testing.T) {
	h := previewHost(t, `{"subject":"Shipped {order}"}`, 1)
	emailCall(t, "POST", "/admin/emails/{name}/test", "owner", "order_shipped", "")
	if s := h.mails[0]["subject"]; s != "Test: Shipped HL-1001" {
		t.Errorf("subject = %v", s)
	}
}

func TestAdminEmailTestSendNoOwnerEmail(t *testing.T) {
	h := previewHost(t, "null", 1)
	h.settings = `{}`
	code, m := emailCall(t, "POST", "/admin/emails/{name}/test", "owner", "order_shipped", "")
	if code != 400 || m["error"] != "Set the owner email in Settings first." {
		t.Errorf("%d %v", code, m)
	}
	for _, c := range h.calls {
		if c.sql == sqlHitLimit {
			t.Errorf("a refused test counted against the limit")
		}
	}
	if len(h.mails) != 0 {
		t.Errorf("sent without an owner email")
	}
}

func TestAdminEmailTestSendLimit(t *testing.T) {
	h := previewHost(t, "null", 5)
	if code, _ := emailCall(t, "POST", "/admin/emails/{name}/test", "owner", "order_shipped", ""); code != 200 {
		t.Errorf("5th test = %d, want 200", code)
	}
	h = previewHost(t, "null", 6)
	code, m := emailCall(t, "POST", "/admin/emails/{name}/test", "owner", "order_shipped", "")
	if code != 429 || m["error"] != testLimited || len(h.mails) != 0 {
		t.Errorf("6th test = %d %v, %d mails", code, m, len(h.mails))
	}
}

func TestAdminEmailTestSendBadBody(t *testing.T) {
	h := previewHost(t, "null", 1)
	for _, b := range []string{`{"to":"x@example.com"}`, `nope`, `[]`} {
		if code, _ := emailCall(t, "POST", "/admin/emails/{name}/test", "owner", "order_shipped", b); code != 400 {
			t.Errorf("body %q = %d, want 400", b, code)
		}
	}
	if len(h.mails) != 0 || len(h.calls) != 0 {
		t.Errorf("a bad body reached the host")
	}
}

func TestAdminEmailTestSendHostErrors(t *testing.T) {
	for code, want := range map[string]int{sdk.ErrUnavailable: 503, sdk.ErrRateLimited: 429} {
		h := previewHost(t, "null", 1)
		orig := callHost
		callHost = func(fn string, args, out any) error {
			if fn == sdk.FnMailSend {
				return &sdk.HostError{Code: code, Message: "boom owner@example.com"}
			}
			return orig(fn, args, out)
		}
		got, m := emailCall(t, "POST", "/admin/emails/{name}/test", "owner", "order_shipped", "")
		if got != want || m["ok"] != false {
			t.Errorf("%s: %d %v, want %d", code, got, m, want)
		}
		for _, l := range h.logs {
			if strings.Contains(l, "@") {
				t.Errorf("log holds an address: %q", l)
			}
		}
		callHost = orig
	}
}

func TestPGMailTextsRoundTrip(t *testing.T) {
	e := openPG(t)
	e.settings = `{"owner_email":"owner@example.com"}`
	emailHandlers := map[string]func(sdk.HTTPRequest) sdk.HTTPResponse{"GET": serveEmails, "POST": serveEmailsPost}
	call := func(method, body string) map[string]any {
		r := adminRequest(method, "/admin/emails", "owner")
		r.Body = body
		resp := emailHandlers[method](r)
		var m map[string]any
		_ = json.Unmarshal([]byte(resp.Body), &m)
		if resp.Status != 200 {
			t.Fatalf("%s: %d %s", method, resp.Status, resp.Body)
		}
		return m
	}
	shipped := func() map[string]any {
		for _, e := range call("GET", "")["emails"].([]any) {
			if e.(map[string]any)["name"] == mailOrderShipped {
				return e.(map[string]any)
			}
		}
		return nil
	}
	if s := shipped(); s["edited_at"] != nil || s["subject"] != "" {
		t.Fatalf("before save: %v", s)
	}
	call("POST", `{"name":"order_shipped","subject":"On its way","intro":"Hi {name}","footer":"Bye"}`)
	s := shipped()
	if s["subject"] != "On its way" || s["intro"] != "Hi {name}" || s["footer"] != "Bye" || s["edited_by"] != "u1" || s["edited_at"] == nil {
		t.Fatalf("after save: %v", s)
	}
	tx, err := loadMailText(mailOrderShipped)
	if err != nil || tx.Subject != "On its way" {
		t.Errorf("loadMailText = %+v, %v", tx, err)
	}
	call("POST", `{"name":"order_shipped","subject":"Shipped","intro":"","footer":""}`)
	if s := shipped(); s["subject"] != "Shipped" || s["intro"] != "" {
		t.Errorf("after update: %v", s)
	}
	call("POST", `{"name":"order_shipped","subject":"","intro":"","footer":""}`)
	if s := shipped(); s["edited_at"] != nil || s["subject"] != "" {
		t.Errorf("after reset: %v", s)
	}
}

func TestAdminEmailPreviewOfTheGiftCardMails(t *testing.T) {
	previewHost(t, "null", 1)
	for name, want := range map[string][]string{
		mailGiftCardSent:    {"A gift card from Alex Sample", "K7QM-2XRP-9WDA-4HTE", "No expiry."},
		mailGiftCardReceipt: {"Your gift cards", "Gift card for friend@example.com, sends", "Gift card for you, sends", "£50.00", "£25.00"},
		mailOwnerGiftAlarm:  {"Many wrong gift card codes were tried in the last hour."},
	} {
		_, m := emailCall(t, "GET", "/admin/emails/{name}/preview", "owner", name, "")
		text, _ := m["subject"].(string)
		text += "\n" + m["text"].(string)
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("%s preview lacks %q:\n%s", name, w, text)
			}
		}
	}
}

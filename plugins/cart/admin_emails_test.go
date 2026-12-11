package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// emailHandlers are called directly: the routes are wired in the manifest and adminRoutes later.
var emailHandlers = map[string]func(sdk.HTTPRequest) sdk.HTTPResponse{
	"GET /admin/emails":  serveEmails,
	"POST /admin/emails": serveEmailsPost,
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
	if len(list) != 14 {
		t.Fatalf("%d emails, want 14", len(list))
	}
	for i, in := range mailInfos {
		e := list[i].(map[string]any)
		if e["name"] != in.Name || e["to"] != in.To || e["label"] != in.Label {
			t.Errorf("email %d = %v, want %v", i, e, in)
		}
	}
	shipped := list[1].(map[string]any)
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
	// the longest allowed texts pass
	h := emailsHost(t, "{}")
	if code, m := emailCall(t, "POST", "/admin/emails", "owner", "", `{"name":"order_shipped","subject":"`+long(150)+`","intro":"`+long(2000)+`","footer":"`+long(2000)+`"}`); code != 200 {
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
		return call("GET", "")["emails"].([]any)[1].(map[string]any)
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

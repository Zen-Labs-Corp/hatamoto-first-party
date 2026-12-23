package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func (e *clientEnv) printReq(token string) sdk.HTTPResponse {
	resp, err := serve(sdk.HTTPRequest{Method: http.MethodGet, Pattern: "/q/print", Query: map[string][]string{"t": {token}}})
	if err != nil {
		e.t.Fatal(err)
	}
	return resp
}

func TestClientPrintShowsTheAcceptedQuote(t *testing.T) {
	e := newClientEnv(t, `{"id":3,"version":2,"state":"accepted","ticked":[4],"typed_name":"Priya Shah"}`)
	e.status, e.version.SentAt = "accepted", "2027-01-05T09:00:00Z"
	resp := e.printReq(e.token)
	if resp.Status != http.StatusOK || !strings.HasPrefix(resp.Headers["Content-Type"], "text/html") || resp.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("status %d, headers %v", resp.Status, resp.Headers)
	}
	for _, want := range []string{"Quote Q-1042", "£8,568", "£1,713.60", "VAT 20%", "optional, included"} {
		if !strings.Contains(resp.Body, want) {
			t.Errorf("print lacks %q", want)
		}
	}
	if strings.Contains(resp.Body, `class="draft"`) {
		t.Error("a customer copy is marked draft")
	}
}

func TestClientPrintIsTokenScoped(t *testing.T) {
	e := newClientEnv(t, draftAcceptance)
	if resp := e.printReq(e.token); resp.Status != http.StatusNotFound {
		t.Errorf("a quote not accepted: status %d", resp.Status)
	}
	e.status = "accepted"
	for name, tok := range map[string]string{"empty": "", "short": "abc", "bad chars": strings.Repeat("!", 43)} {
		if resp := e.printReq(tok); resp.Status != http.StatusNotFound {
			t.Errorf("%s token: status %d", name, resp.Status)
		}
	}
	// No quote behind a well-formed token.
	e.answer = func(c call) (string, error) { return "null", nil }
	if resp := e.printReq(e.token); resp.Status != http.StatusNotFound {
		t.Errorf("unknown token: status %d", resp.Status)
	}
}

func TestClientPrintFitsAPhone(t *testing.T) {
	e := newClientEnv(t, `{"id":3,"version":2,"state":"accepted","ticked":[4],"typed_name":"Priya Shah"}`)
	e.status = "accepted"
	body := e.printReq(e.token).Body
	for _, want := range []string{`<meta name="viewport" content="width=device-width, initial-scale=1">`, "max-width: 190mm", "padding: 4mm"} {
		if !strings.Contains(body, want) {
			t.Errorf("print lacks %q", want)
		}
	}
}

func TestClientPrintShowsTheAcceptanceRecord(t *testing.T) {
	e := newClientEnv(t, `{"id":3,"version":2,"state":"accepted","ticked":[4],"typed_name":"Priya Shah","accepted_at":"2027-01-09T10:30:00Z","early_start":true,"early_start_text":"Start before the cancellation period ends."}`)
	e.status = "accepted"
	body := e.printReq(e.token).Body
	for _, want := range []string{"Accepted by Priya Shah on 9 Jan, 10:30.", "Early start requested: Start before the cancellation period ends."} {
		if !strings.Contains(body, want) {
			t.Errorf("print lacks %q", want)
		}
	}
	e = newClientEnv(t, `{"id":3,"version":2,"state":"accepted","ticked":[4],"typed_name":"Priya Shah","accepted_at":"2027-01-09T10:30:00Z"}`)
	e.status = "accepted"
	if body := e.printReq(e.token).Body; strings.Contains(body, "Early start") {
		t.Error("early start shown when not ticked")
	}
}

func TestClientPrintMoneyReadsLikeThePage(t *testing.T) {
	e := newClientEnv(t, `{"id":3,"version":2,"state":"accepted","ticked":[4],"typed_name":"Priya Shah"}`)
	e.status = "accepted"
	body := e.printReq(e.token).Body
	if strings.Contains(body, "GBP") || strings.Contains(body, "Tax 20%") {
		t.Error("print copy uses the plain money or tax label")
	}
}

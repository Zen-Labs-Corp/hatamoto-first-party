package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const getURL = "GET https://api.stripe.com/v1/checkout/sessions/" + testSessionID

func thanksPage(id string) sdk.PageContext {
	return sdk.PageContext{Path: "/donate/thanks", Query: map[string]string{"session_id": id}}
}

func thanksEnv(t *testing.T, status string) (*fakeHost, *stripeFake) {
	h, f := checkoutEnv(t, "")
	h.answer = func(c call) (string, error) {
		return `{"status":"` + status + `","first_name":"Amira","email":"amira@example.org","amount_minor":2500,"currency":"GBP","label":"Where most needed"}`, nil
	}
	return h, f
}

func noUpdate(t *testing.T, h *fakeHost) {
	t.Helper()
	for _, c := range h.dbCalls() {
		if strings.Contains(strings.ToUpper(c.sql), "UPDATE") {
			t.Errorf("page wrote: %s", c.sql)
		}
	}
}

func TestThanksPaidMakesNoStripeCall(t *testing.T) {
	h, f := thanksEnv(t, "paid")
	c := donateContent(t, thanksPage(testSessionID))
	if c["view"] != "thanks" || c["first_name"] != "Amira" || c["amount_text"] != "£25" ||
		c["designation_label"] != "Where most needed" || c["email"] != "amira@example.org" {
		t.Fatalf("content %v", c)
	}
	out := renderDonateForm(t, c)
	if !strings.Contains(out, "Thank you, Amira.") || !strings.Contains(out, "£25") {
		t.Errorf("render: %s", out)
	}
	if len(f.calls) != 0 {
		t.Errorf("stripe calls %d", len(f.calls))
	}
	noUpdate(t, h)
}

func TestThanksPendingStripePaid(t *testing.T) {
	h, f := thanksEnv(t, "pending")
	f.answers[getURL] = [2]string{"200", `{"id":"cs_test_a1","status":"complete","payment_status":"paid","amount_total":2500,"currency":"gbp"}`}
	c := donateContent(t, thanksPage(testSessionID))
	if c["view"] != "thanks" {
		t.Fatalf("content %v", c)
	}
	if len(f.calls) != 1 || f.calls[0].timeoutMS == 0 || f.calls[0].timeoutMS > 3000 {
		t.Errorf("stripe calls %+v", f.calls)
	}
	noUpdate(t, h)
	f.answers[getURL] = [2]string{"200", `{"status":"complete","payment_status":"paid","amount_total":100,"currency":"gbp"}`}
	if c := donateContent(t, thanksPage(testSessionID)); c["view"] == "thanks" {
		t.Errorf("amount mismatch shown as thanks")
	}
}

func TestThanksPendingStripeOpen(t *testing.T) {
	_, f := thanksEnv(t, "pending")
	f.answers[getURL] = [2]string{"200", `{"status":"open","payment_status":"unpaid","amount_total":2500,"currency":"gbp"}`}
	c := donateContent(t, thanksPage(testSessionID))
	if c["view"] != "notice" || c["title"] != "Payment not finished" || c["href"] != "/donate" {
		t.Fatalf("content %v", c)
	}
	f.answers[getURL] = [2]string{"200", `{"status":"complete","payment_status":"unpaid","amount_total":2500,"currency":"gbp"}`}
	if c := donateContent(t, thanksPage(testSessionID)); c["view"] != "processing" {
		t.Fatalf("complete unpaid: %v", c)
	}
}

func TestThanksStripeErrorIsProcessing(t *testing.T) {
	_, f := thanksEnv(t, "pending")
	f.answers[getURL] = [2]string{"503", `{"error":"down"}`}
	if c := donateContent(t, thanksPage(testSessionID)); c["view"] != "processing" {
		t.Fatalf("content %v", c)
	}
}

func TestThanksBadSessionMakesNoDBCall(t *testing.T) {
	h, _ := thanksEnv(t, "paid")
	c := donateContent(t, thanksPage("bad id!"))
	if c["view"] != "notice" || c["title"] != "Gift not found" || len(h.dbCalls()) != 0 {
		t.Fatalf("content %v calls %d", c, len(h.dbCalls()))
	}
	c = donateContent(t, sdk.PageContext{Path: "/donate/thanks"})
	if c["title"] != "Gift not found" || len(h.dbCalls()) != 0 {
		t.Fatalf("missing id: %v", c)
	}
}

func TestThanksUnknownSessionIsNotice(t *testing.T) {
	h, _ := thanksEnv(t, "paid")
	h.answer = func(c call) (string, error) { return "", errNoRows }
	c := donateContent(t, thanksPage(testSessionID))
	if c["view"] != "notice" || c["title"] != "Gift not found" || c["text"] != "Please use the link in your receipt email." {
		t.Fatalf("content %v", c)
	}
}

func TestThanksShowsFreshDesignationTotal(t *testing.T) {
	h, _ := thanksEnv(t, "paid")
	h.answer = func(c call) (string, error) {
		if c.sql == statsSQL {
			return `{"raised":641000,"donors":212}`, nil
		}
		return `{"status":"paid","first_name":"Amira","email":"amira@example.org","amount_minor":2500,"currency":"GBP","label":"Roof","kind":"entry","ref":"/campaigns/roof"}`, nil
	}
	c := donateContent(t, thanksPage(testSessionID))
	if c["designation_total"] != "£6,410" {
		t.Fatalf("content %v", c)
	}
	calls := h.dbCalls()
	if len(calls) != 2 || calls[1].sql != statsSQL || calls[1].args[0] != "entry" || calls[1].args[1] != "/campaigns/roof" || calls[1].args[2] != "GBP" {
		t.Fatalf("db calls %+v", calls)
	}
	if out := renderDonateForm(t, c); !strings.Contains(out, "£6,410 raised so far for Roof.") {
		t.Errorf("render: %s", out)
	}
	donateContent(t, thanksPage(testSessionID))
	if n := len(h.dbCalls()); n != 4 {
		t.Errorf("the thanks page used a cached total: %d db calls", n)
	}
	noUpdate(t, h)
}

func TestThanksStatsErrorLeavesTotalOut(t *testing.T) {
	h, _ := thanksEnv(t, "paid")
	h.answer = func(c call) (string, error) {
		if c.sql == statsSQL {
			return "", errNoRows
		}
		return `{"status":"paid","first_name":"Amira","amount_minor":2500,"currency":"GBP","label":"Roof","kind":"fund","ref":"roof"}`, nil
	}
	c := donateContent(t, thanksPage(testSessionID))
	if _, ok := c["designation_total"]; ok || c["view"] != "thanks" {
		t.Fatalf("content %v", c)
	}
}

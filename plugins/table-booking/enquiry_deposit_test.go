package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const depositPattern = "/admin/enquiries/{id}/deposit"

const depositStartAnswer = `{"found":true,"open":true,"area_ok":true,"row":9,"old_sessions":[],"email":"ada@example.com","day":"2027-01-16","party":12,"space_name":"The Cellar"}`

// depositHost is a fake host with Stripe keys, a site address and a started
// deposit row.
func depositHost(t *testing.T) (*fakeHost, *fakeStripe) {
	t.Helper()
	h := newFakeHost(t)
	f := withFakeStripeHost(t, h)
	h.entities = func(string, map[string]any) (string, error) {
		return `{"url":"https://restaurant.example/reserve"}`, nil
	}
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "'old_sessions'") {
			return depositStartAnswer, nil
		}
		return `{}`, nil
	}
	return h, f
}

func TestDepositAmountFromOwner(t *testing.T) {
	h, f := depositHost(t)
	code, body := adminPost(t, depositPattern, enquiryOne, asEditor, `{"amount_cents":20000}`)
	if code != http.StatusOK || body["status"] != "deposit_requested" || body["mailed"] != true {
		t.Fatalf("got %d %v", code, body)
	}
	reqs := f.calls("POST /v1/checkout/sessions")
	if len(reqs) != 1 {
		t.Fatalf("%d session calls", len(reqs))
	}
	form := reqs[0].Form
	if form.Get("line_items[0][price_data][unit_amount]") != "20000" || form.Get("metadata[tb_kind]") != "enquiry" || form.Get("metadata[tb_enquiry]") != "5" {
		t.Errorf("form %v", form)
	}
	if reqs[0].Idem != "tb-"+testSite+"-enquiry-9-0" {
		t.Errorf("idem %q", reqs[0].Idem)
	}
	for k, v := range form {
		if joined := k + strings.Join(v, ""); strings.Contains(joined, "Ada") || strings.Contains(joined, "ada@") || strings.Contains(joined, "tb_booking") {
			t.Errorf("form holds guest data or a booking key: %s", k)
		}
	}
	if label := form.Get("line_items[0][price_data][product_data][name]"); label != "Deposit: The Cellar, Sat 16 Jan" {
		t.Errorf("label %q", label)
	}
	if len(h.mails) != 1 || h.mails[0].To[0] != "ada@example.com" || !strings.Contains(h.mails[0].Text, "€200") || !strings.Contains(h.mails[0].Text, "https://checkout.stripe.com/") {
		t.Errorf("mails %+v", h.mails)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "checkout.stripe.com") || strings.Contains(l, "ada@") {
			t.Errorf("log holds link or email: %q", l)
		}
	}
}

func TestDepositNeedsKeys(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) {
		return `{"url":"https://restaurant.example/reserve"}`, nil
	}
	h.answer = func(c call) (string, error) { return depositStartAnswer, nil }
	code, body := adminPost(t, depositPattern, enquiryOne, asOwner, `{"amount_cents":20000}`)
	if code != http.StatusConflict || body["error"] != "payments not set up" {
		t.Errorf("got %d %v", code, body)
	}
	if len(h.calls) != 0 || len(h.mails) != 0 {
		t.Errorf("%d calls, %d mails without keys", len(h.calls), len(h.mails))
	}
}

func TestDepositBodyStrict(t *testing.T) {
	h, f := depositHost(t)
	for _, b := range []string{`{}`, `{"amount_cents":49}`, `{"amount_cents":100000000}`, `{"amount_cents":-5}`, `{"amount_cents":2000,"currency":"USD"}`,
		`{"amount_cents":2000,"area_id":-1}`, `{"amount":2000}`, `{"amount_cents":"2000"}`} {
		if code, _ := adminPost(t, depositPattern, enquiryOne, asOwner, b); code != http.StatusBadRequest {
			t.Errorf("%s got %d", b, code)
		}
	}
	if len(h.calls) != 0 || f.total() != 0 {
		t.Errorf("%d database calls, %d provider calls for refused bodies", len(h.calls), f.total())
	}
	for _, u := range []*sdk.HTTPUser{nil, {ID: "v", Role: "viewer"}} {
		if code, _ := adminPost(t, depositPattern, enquiryOne, u, `{"amount_cents":2000}`); code != http.StatusForbidden {
			t.Errorf("%v got %d", u, code)
		}
	}
}

func TestDepositMailFailsStill200(t *testing.T) {
	h, _ := depositHost(t)
	h.mailErr = func(int) error { return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "mail down"} }
	code, body := adminPost(t, depositPattern, enquiryOne, asOwner, `{"amount_cents":20000}`)
	if code != http.StatusOK || body["mailed"] != false || !strings.HasPrefix(body["checkout_url"].(string), "https://checkout.stripe.com/") {
		t.Errorf("got %d %v", code, body)
	}
}

func TestDepositProviderFailureClosesRow(t *testing.T) {
	h, f := depositHost(t)
	f.failPath("POST /v1/checkout/sessions", 500, `{}`)
	code, _ := adminPost(t, depositPattern, enquiryOne, asOwner, `{"amount_cents":20000}`)
	if code != http.StatusBadGateway {
		t.Fatalf("got %d", code)
	}
	closed := false
	for _, c := range h.calls {
		closed = closed || strings.Contains(c.sql, "SET status = 'expired'") && len(c.args) == 1
	}
	if !closed || len(h.mails) != 0 {
		t.Errorf("row closed %v, %d mails", closed, len(h.mails))
	}
}

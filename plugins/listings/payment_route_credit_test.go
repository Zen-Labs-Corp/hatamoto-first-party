package main

import (
	"net/http"
	"strings"
	"testing"
)

func creditHost(t *testing.T, settingsJSON string) *fakeHost {
	t.Helper()
	h := payHost(t)
	h.settings = settingsJSON
	h.answer = func(c call) (string, error) {
		if hasArg(c.args, "e1") {
			return payRowJSON("1299500", "null"), nil
		}
		if hasArg(c.args, "e2") {
			return payRowJSON("1299500", `"month"`), nil
		}
		return "null", nil
	}
	return h
}

func creditGet(q map[string]string) (int, string) {
	q["disclosure"] = "full"
	res, _ := serve(payRequest(http.MethodGet, q))
	return res.Status, res.Body
}

func TestServeCreditEntry(t *testing.T) {
	h := creditHost(t, `{"credit_apr":9.9,"credit_statement":"Credit is subject to status.","credit_frn":"123456"}`)
	for _, extra := range []map[string]string{{}, {"rate": "1", "fees": "0", "price": "1", "final": "0"}} {
		q := map[string]string{"entry": "e1", "deposit": "1500", "term": "48"}
		for k, v := range extra {
			q[k] = v
		}
		status, body := creditGet(q)
		if status != http.StatusOK {
			t.Fatalf("%d %s", status, body)
		}
		for _, want := range []string{"47 monthly payments of", "£288.67", "Last monthly payment", "£288.47", "£15,355.96", "5.13%", "9.9%", "£11,495.00",
			"Credit is subject to status. FRN 123456", `<a href="/for-sale/seaview#lst-pay">`} {
			if !strings.Contains(body, want) {
				t.Errorf("missing %q in %s", want, body)
			}
		}
		if strings.Contains(strings.ToLower(body), "<script") || strings.Contains(body, "<form") || strings.Contains(body, "<strong") {
			t.Errorf("script, form or bold in %s", body)
		}
	}
	assertNoWrites(t, h)
}

func TestServeCreditClampNotes(t *testing.T) {
	creditHost(t, `{"credit_apr":9.9,"credit_statement":"Example Motors is a credit broker, not a lender."}`)
	_, body := creditGet(map[string]string{"entry": "e1", "deposit": "10", "term": "50"})
	for _, want := range []string{"raised to the minimum", "The term was set to 48 months.", "48 months"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in %s", want, body)
		}
	}
}

func TestServeCreditPriceOnly(t *testing.T) {
	creditHost(t, `{"credit_apr":0,"credit_statement":"Example Motors is a credit broker, not a lender."}`)
	status, body := creditGet(map[string]string{"price": "10000", "term": "48"})
	if status != http.StatusOK || !strings.Contains(body, "£187.50") {
		t.Errorf("%d %s", status, body)
	}
}

func TestServeCreditErrors(t *testing.T) {
	creditHost(t, `{}`)
	if status, _ := creditGet(map[string]string{"entry": "e1"}); status != http.StatusNotFound {
		t.Errorf("APR unset: %d", status)
	}
	creditHost(t, `{"credit_apr":9.9,"credit_statement":"Example Motors is a credit broker, not a lender."}`)
	for name, tc := range map[string]struct {
		q    map[string]string
		want int
	}{
		"unknown entry": {map[string]string{"entry": "zz"}, http.StatusNotFound},
		"rent":          {map[string]string{"entry": "e2"}, http.StatusBadRequest},
		"bad price":     {map[string]string{"price": "abc"}, http.StatusBadRequest},
		"no price":      {map[string]string{}, http.StatusBadRequest},
	} {
		if status, body := creditGet(tc.q); status != tc.want {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
}

func TestServeCreditSimpleModeUnchanged(t *testing.T) {
	creditHost(t, `{"credit_apr":9.9,"credit_statement":"Example Motors is a credit broker, not a lender."}`)
	res, _ := serve(payRequest(http.MethodGet, map[string]string{"entry": "e1"}))
	if res.Status != http.StatusOK || !strings.Contains(res.Body, "a month") || strings.Contains(res.Body, "Representative") {
		t.Errorf("%d %s", res.Status, res.Body)
	}
}

func TestServeCreditNoStatement(t *testing.T) {
	creditHost(t, `{"credit_apr":9.9}`)
	status, body := creditGet(map[string]string{"price": "10000"})
	if status != http.StatusNotFound || strings.Contains(body, "APR") {
		t.Fatalf("no statement: got %d %q", status, body)
	}
}

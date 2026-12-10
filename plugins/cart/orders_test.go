package main

import (
	"strings"
	"testing"
)

const goodToken = "0123456789abcdef0123456789abcdef"

func TestOrderByTokenBadTokenNoCall(t *testing.T) {
	h := newFakeHost(t)
	for _, tok := range []string{"", "xyz", strings.ToUpper(goodToken), goodToken + "0", "' OR 1=1 --"} {
		o, err := loadOrderByToken(tok)
		if o != nil || err != nil {
			t.Errorf("token %q: %v %v", tok, o, err)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d db calls for malformed tokens", len(h.calls))
	}
}

func TestOrderByTokenReadsRowAndLines(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `{"id":7,"number":1042,"token":"` + goodToken + `","status":"paid","hold_state":"sold","hold_until":"2027-01-01T12:31:00+00:00",
"method":"collection","pickup":{"name":"Shop"},"currency":"GBP","items_total":3295,"shipping_total":0,"total":3295,"paid_amount":3295,
"email":null,"paid_at":"2027-01-01T12:05:00+00:00",
"lines":[{"pos":1,"product_id":"p1","name":"Tea towel","unit_amount":1647,"qty":2,"tracked":true}]}`, nil
	}
	o, err := loadOrderByToken(goodToken)
	if err != nil || o == nil {
		t.Fatalf("o=%v err=%v", o, err)
	}
	if o.ID != 7 || o.Number != 1042 || o.Total != 3295 || o.PaidAmount == nil || *o.PaidAmount != 3295 || o.Email != "" || o.Pickup.Name != "Shop" {
		t.Errorf("order = %+v", o)
	}
	if len(o.Lines) != 1 || o.Lines[0].Unit != 1647 || o.Lines[0].Qty != 2 {
		t.Errorf("lines = %+v", o.Lines)
	}
	if !o.HoldUntil.Equal(now().Add(31 * 60 * 1e9)) {
		t.Errorf("hold_until = %v", o.HoldUntil)
	}
	if len(h.calls) != 1 || h.calls[0].args[0] != goodToken {
		t.Errorf("calls = %+v", h.calls)
	}
	assertGuardWords(t, h.calls[0].sql)
}

func TestOrderNotFound(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return "null", nil }
	if o, err := loadOrderByToken(goodToken); o != nil || err != nil {
		t.Errorf("token: %v %v", o, err)
	}
	if o, err := loadOrder(9); o != nil || err != nil {
		t.Errorf("id: %v %v", o, err)
	}
}

func TestNewTokenShape(t *testing.T) {
	a, err := newToken()
	b, _ := newToken()
	if err != nil || !validToken(a) || a == b {
		t.Errorf("tokens %q %q err %v", a, b, err)
	}
}

func TestSaveCountry(t *testing.T) {
	h := newFakeHost(t)
	if err := saveCountry(liveID, "DE"); err != nil {
		t.Fatal(err)
	}
	c := h.calls[0]
	if c.sql != sqlSetCountry || c.args[1] != "DE" {
		t.Errorf("call = %+v", c)
	}
	assertGuardWords(t, c.sql)
}

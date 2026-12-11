package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func deskPost(t *testing.T, action string, id string, user *sdk.HTTPUser, body string) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/bookings/{id}/"+action, map[string]string{"id": id}, user, body)
}

// markHost answers markSQL with the given cell.
func markHost(t *testing.T, cell string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return cell, nil }
	return h
}

func TestDeskMarksRefuseViewerAndNobody(t *testing.T) {
	h := markHost(t, `{"changed":1,"status":"confirmed"}`)
	viewer := &sdk.HTTPUser{ID: "v", Role: "viewer"}
	for _, a := range []string{"arrived", "done", "paid", "no-show"} {
		for _, u := range []*sdk.HTTPUser{viewer, nil} {
			if code, _ := deskPost(t, a, "1", u, `{}`); code != http.StatusForbidden {
				t.Errorf("%s as %v = %d, want 403", a, u, code)
			}
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("a refused request reached the database")
	}
}

func TestDeskMarksBadID404(t *testing.T) {
	markHost(t, `{"changed":1}`)
	for _, a := range []string{"arrived", "done", "paid", "no-show"} {
		if code, _ := deskPost(t, a, "abc", asOwner, `{}`); code != http.StatusNotFound {
			t.Errorf("%s with a bad id = %d, want 404", a, code)
		}
	}
}

func TestDeskMarkAnswers(t *testing.T) {
	for _, c := range []struct {
		name, cell string
		want       int
	}{
		{"changed", `{"changed":1,"status":"confirmed"}`, http.StatusOK},
		{"repeat", `{"changed":0,"status":"arrived"}`, http.StatusOK},
		{"missing", `{"changed":0,"status":null}`, http.StatusNotFound},
		{"other status", `{"changed":0,"status":"cancelled"}`, http.StatusConflict},
	} {
		markHost(t, c.cell)
		if code, _ := deskPost(t, "arrived", "3", asEditor, `{}`); code != c.want {
			t.Errorf("%s = %d, want %d", c.name, code, c.want)
		}
	}
}

func TestDeskMarkSQLArgsAndGuard(t *testing.T) {
	h := markHost(t, `{"changed":1,"status":"confirmed"}`)
	deskPost(t, "done", "7", asEditor, ``)
	c := h.dbCalls()
	if len(c) != 1 {
		t.Fatalf("%d db calls, want 1", len(c))
	}
	assertGuardWords(t, c[0].sql)
	if !strings.Contains(c[0].sql, "INSERT INTO sbk_audit") {
		t.Error("the audit row is not in the mark statement")
	}
	if c[0].args[1] != "editor" || c[0].args[2] != "done" || c[0].args[4] != "{confirmed,arrived}" {
		t.Errorf("args = %v", c[0].args)
	}
	// Done and no-show may start at most now (the fixed clock); arrived until the end of the day.
	if c[0].args[3] != "2027-01-01T12:00:00Z" {
		t.Errorf("done bound = %v", c[0].args[3])
	}
	deskPost(t, "arrived", "7", asEditor, `{}`)
	if got := h.dbCalls()[1].args[3]; got != "2027-01-01T23:59:59Z" {
		t.Errorf("arrived bound = %v, want the last second of the day", got)
	}
}

func TestDeskPaidValidation(t *testing.T) {
	h := markHost(t, `{"changed":1,"status":"done","paid_cents":100}`)
	for name, body := range map[string]string{
		"cheque":     `{"method":"cheque","amount_cents":100,"seen_paid_cents":0}`,
		"zero":       `{"method":"cash","amount_cents":0,"seen_paid_cents":0}`,
		"negative":   `{"method":"cash","amount_cents":-5,"seen_paid_cents":0}`,
		"over cap":   `{"method":"cash","amount_cents":100000001,"seen_paid_cents":0}`,
		"no method":  `{"amount_cents":100,"seen_paid_cents":0}`,
		"unknown":    `{"method":"cash","amount_cents":100,"seen_paid_cents":0,"x":1}`,
		"fraction":   `{"method":"cash","amount_cents":10.5,"seen_paid_cents":0}`,
		"seen minus": `{"method":"cash","amount_cents":100,"seen_paid_cents":-1}`,
		"empty":      ``,
	} {
		if code, _ := deskPost(t, "paid", "1", asOwner, body); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("an invalid payment reached the database")
	}
	if code, _ := deskPost(t, "paid", "1", asOwner, `{"method":"cash","amount_cents":100000000,"seen_paid_cents":0}`); code != http.StatusOK {
		t.Errorf("the cap itself = %d, want 200", code)
	}
	c := h.dbCalls()
	assertGuardWords(t, c[0].sql)
	if c[0].args[2] != int64(100000000) || c[0].args[4] != "cash" {
		t.Errorf("args = %v", c[0].args)
	}
}

func TestDeskPaidByVoucherNeedsAVoucher(t *testing.T) {
	h := markHost(t, `{"changed":1,"status":"done","paid_cents":100}`)
	for _, body := range []string{
		`{"method":"voucher","amount_cents":100,"seen_paid_cents":0}`,
		`{"method":"voucher","amount_cents":100,"seen_paid_cents":0,"voucher_code":"  "}`,
	} {
		if code, _ := deskPost(t, "paid", "1", asOwner, body); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", body, code)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("a voucher payment without a voucher reached the database")
	}
}

func TestDeskPaidAnswers(t *testing.T) {
	for _, c := range []struct {
		cell string
		want int
	}{
		{`{"changed":0,"status":"confirmed"}`, http.StatusConflict},
		{`{"changed":0,"status":"cancelled"}`, http.StatusConflict},
		{`{"changed":0,"status":null}`, http.StatusNotFound},
	} {
		markHost(t, c.cell)
		code, body := deskPost(t, "paid", "1", asOwner, `{"method":"cash","amount_cents":5,"seen_paid_cents":0}`)
		if code != c.want {
			t.Errorf("%s = %d %v, want %d", c.cell, code, body, c.want)
		}
	}
}

func TestDeskNoShowBodyRules(t *testing.T) {
	h := markHost(t, `{"changed":1,"status":"confirmed"}`)
	calls := 0
	orig := chargeNoShowFn
	chargeNoShowFn = func(int64, string) (noShowResult, error) { calls++; return noShowResult{Outcome: feeCharged}, nil }
	defer func() { chargeNoShowFn = orig }()

	for _, body := range []string{``, `{}`, `{"charge":false}`} {
		if code, _ := deskPost(t, "no-show", "2", asEditor, body); code != http.StatusOK {
			t.Errorf("body %q = %d, want 200", body, code)
		}
	}
	if calls != 0 {
		t.Errorf("chargeNoShow called %d times without charge:true", calls)
	}
	if code, _ := deskPost(t, "no-show", "2", asEditor, `{"charge":true,"amount":1}`); code != http.StatusBadRequest {
		t.Errorf("an unknown key = %d, want 400", code)
	}
	if code, _ := deskPost(t, "no-show", "2", asEditor, `{"charge":"yes"}`); code != http.StatusBadRequest {
		t.Errorf("a non-boolean charge = %d, want 400", code)
	}
	if n := len(h.dbCalls()); n != 3 {
		t.Errorf("%d db calls, want 3 (the refused bodies make none)", n)
	}
	code, body := deskPost(t, "no-show", "2", asEditor, `{"charge":true}`)
	fee, _ := body["fee"].(map[string]any)
	if code != http.StatusOK || calls != 1 || fee["outcome"] != feeCharged {
		t.Errorf("charge = %d %v after %d calls", code, body, calls)
	}
}

func TestDeskNoShowMissingOrWrongStatusNeverCharges(t *testing.T) {
	orig := chargeNoShowFn
	calls := 0
	chargeNoShowFn = func(int64, string) (noShowResult, error) { calls++; return noShowResult{}, nil }
	defer func() { chargeNoShowFn = orig }()
	for cell, want := range map[string]int{
		`{"changed":0,"status":null}`:        http.StatusNotFound,
		`{"changed":0,"status":"cancelled"}`: http.StatusConflict,
		`{"changed":0,"status":"done"}`:      http.StatusConflict,
	} {
		markHost(t, cell)
		if code, _ := deskPost(t, "no-show", "2", asOwner, `{"charge":true}`); code != want {
			t.Errorf("%s = %d, want %d", cell, code, want)
		}
	}
	if calls != 0 {
		t.Errorf("chargeNoShow called %d times for a booking that is not a no-show", calls)
	}
}

func TestDeskNoShowChargeErrorKeepsTheMark(t *testing.T) {
	h := markHost(t, `{"changed":1,"status":"confirmed"}`)
	orig := chargeNoShowFn
	chargeNoShowFn = func(int64, string) (noShowResult, error) {
		return noShowResult{}, &sdk.HostError{Code: sdk.ErrUnavailable, Message: "boom: private detail"}
	}
	defer func() { chargeNoShowFn = orig }()
	code, body := deskPost(t, "no-show", "2", asOwner, `{"charge":true}`)
	fee, _ := body["fee"].(map[string]any)
	if code != http.StatusOK || fee["outcome"] != feeUnavailable {
		t.Errorf("answer = %d %v", code, body)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "private") {
			t.Errorf("log carries the error text: %q", l)
		}
	}
}

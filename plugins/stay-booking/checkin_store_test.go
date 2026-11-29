package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestCheckinTokensJunkMakesNoHostCall(t *testing.T) {
	h := newCheckinHost(t)
	for _, tok := range []string{"", "abc", "zz" + strings.Repeat("0", 30) + "." + strings.Repeat("0", 32), tokenOfKind(kindCheckin) + "0"} {
		if v, ok := checkinBySecretToken(tok); ok || v != nil {
			t.Errorf("token %q accepted", tok)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d host calls for junk tokens", len(h.calls))
	}
}

func TestCheckinTokensKindAndMAC(t *testing.T) {
	h := newCheckinHost(t)
	h.db = bookingDB(bookingDoc("confirmed"))
	for _, kind := range []string{kindBooking, kindICS} {
		if _, ok := checkinBySecretToken(tokenOfKind(kind)); ok {
			t.Errorf("a %s token opened check-in", kind)
		}
	}
	tampered := tokenOfKind(kindCheckin)
	tampered = tampered[:len(tampered)-1] + map[bool]string{true: "1", false: "0"}[tampered[len(tampered)-1] == '0']
	if _, ok := checkinBySecretToken(tampered); ok {
		t.Error("tampered MAC accepted")
	}
	for _, c := range h.callsOf(sdk.FnDBQuery) {
		if strings.Contains(c.sql, "stay_room_types") {
			t.Error("view read for a token that does not verify")
		}
	}
	v, ok := checkinBySecretToken(tokenOfKind(kindCheckin))
	if !ok || v.BookingID != 42 || v.Code != "CA-4K7Q" || v.Room != "Courtyard Double" || v.Adults != 2 || v.C.Status != ckNone {
		t.Fatalf("view = %+v ok %v", v, ok)
	}
	if v.Token != tokenOfKind(kindCheckin) {
		t.Error("view lost its token")
	}
}

func TestCheckinTokensUnknownBooking(t *testing.T) {
	h := newCheckinHost(t)
	h.db = bookingDB("null")
	if _, ok := checkinBySecretToken(tokenOfKind(kindCheckin)); ok {
		t.Error("unknown booking accepted")
	}
}

func TestCheckinTokensUsable(t *testing.T) {
	cases := []struct {
		status, today string
		want          bool
	}{
		{"confirmed", "2027-06-10", true},
		{"confirmed", "2027-06-15", true},
		{"confirmed", "2027-06-16", false},
		{"arrived", "2027-06-13", true},
		{"cancelled", "2027-06-10", false},
		{"departed", "2027-06-14", false},
		{"held", "2027-06-10", false},
		{"expired", "2027-06-10", false},
		{"attention", "2027-06-10", false},
		{"no_show", "2027-06-10", false},
	}
	for _, c := range cases {
		v := &checkinView{Status: c.status, CheckOut: "2027-06-15"}
		if got := v.usable(c.today); got != c.want {
			t.Errorf("%s on %s: usable = %v", c.status, c.today, got)
		}
	}
}

func TestCheckinTokensViewHasNoSecrets(t *testing.T) {
	if strings.Contains(checkinViewSQL, "fields_sealed,") || strings.Contains(checkinViewSQL, "'fields_sealed'") {
		t.Error("the view selects sealed fields")
	}
	if !strings.Contains(checkinViewSQL, "- 'secret' - 'pay_code'") {
		t.Error("the view returns the booking secret or pay code")
	}
	assertGuardWords(t, checkinViewSQL)
}

func TestSaveArrival(t *testing.T) {
	h := newCheckinHost(t)
	ok, err := saveArrival(42, "es", "18:00", "ABC\n123", strings.Repeat("q", 600))
	if !ok || err != nil {
		t.Fatalf("ok %v err %v", ok, err)
	}
	execs := h.callsOf(sdk.FnDBExec)
	if len(execs) != 1 {
		t.Fatalf("%d exec calls", len(execs))
	}
	a := execs[0].args
	if a[0] != int64(42) || a[1] != "es" || a[2] != "18:00" || a[3] != "ABC 123" || len([]rune(a[4].(string))) != 500 {
		t.Errorf("args = %v", a)
	}
	assertGuardWords(t, execs[0].sql)
	if _, err := saveArrival(42, "es", "after 6pm", "", ""); err == nil || len(h.callsOf(sdk.FnDBExec)) != 1 {
		t.Error("a bad time was written")
	}
}

func TestSaveArrivalAfterDone(t *testing.T) {
	h := newCheckinHost(t)
	h.affected = func(call) int64 { return 0 }
	if ok, err := saveArrival(42, "es", "18:00", "", ""); ok || err != nil {
		t.Errorf("ok %v err %v", ok, err)
	}
}

func TestSaveCheckinGuest(t *testing.T) {
	h := newCheckinHost(t)
	err := saveCheckinGuest(42, 1, guestBasic{"Marta", "Lindqvist", "Sweden", "1988-03-04"}, "fake-seal:abc", false,
		map[string]string{"document_no": "•••••4821"}, true)
	if err != nil {
		t.Fatal(err)
	}
	execs := h.callsOf(sdk.FnDBExec)
	if len(execs) != 1 || !strings.Contains(execs[0].sql, "ON CONFLICT (booking_id, guest_no) DO UPDATE") {
		t.Fatalf("calls %+v", execs)
	}
	a := execs[0].args
	if a[6] != "fake-seal:abc" || a[9] != false || a[7] != `{"document_no":"•••••4821"}` {
		t.Errorf("args = %v", a)
	}
	assertGuardWords(t, execs[0].sql)
}

func TestSignCheckinIsIdempotent(t *testing.T) {
	h := newCheckinHost(t)
	at := time.Date(2027, 6, 10, 14, 2, 0, 0, time.UTC)
	ok, err := signCheckin(42, "Marta Lindqvist", at)
	if !ok || err != nil {
		t.Fatalf("first sign: %v %v", ok, err)
	}
	h.affected = func(call) int64 { return 0 }
	ok, err = signCheckin(42, "Marta Lindqvist", at)
	if ok || err != nil {
		t.Errorf("second sign: %v %v", ok, err)
	}
	if a := h.callsOf(sdk.FnDBExec)[0].args; a[2] != "2027-06-10T14:02:00Z" {
		t.Errorf("signed_at arg %v", a[2])
	}
}

func TestCheckinStatusFor(t *testing.T) {
	h := newCheckinHost(t)
	h.db = func(c call) (string, error) {
		return `[{"id":1,"status":"done"},{"id":2,"status":"partial"},{"id":3,"status":"sealed-by-mistake"}]`, nil
	}
	got, err := checkinStatusFor([]int64{1, 2, 3, 4})
	if err != nil || got[1] != "done" || got[2] != "partial" || got[3] != "none" || got[4] != "none" {
		t.Errorf("got %v err %v", got, err)
	}
	n := len(h.calls)
	if got, _ := checkinStatusFor(nil); len(got) != 0 || len(h.calls) != n {
		t.Error("empty input called the host")
	}
}

func TestArrivalPrefill(t *testing.T) {
	cases := []struct {
		saved, booking, want string
	}{{"", "after 6pm", ""}, {"", "18:30", "18:30"}, {"19:00", "18:30", "19:00"}}
	for _, c := range cases {
		v := &checkinView{BookingArrival: c.booking, C: checkinRow{ArrivalTime: c.saved}}
		if got := arrivalPrefill(v); got != c.want {
			t.Errorf("saved %q booking %q = %q", c.saved, c.booking, got)
		}
	}
}

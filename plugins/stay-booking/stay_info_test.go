package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestStayInfoSealContext(t *testing.T) {
	got := stayInfoSealContext("h1", stayFieldAccessCode)
	if got != "stayinfo:h1:access_code" {
		t.Errorf("context = %q", got)
	}
	if !sdk.ValidSealContext(got) {
		t.Errorf("host refuses context %q", got)
	}
}

func TestSealStayFieldEmptyMakesNoHostCall(t *testing.T) {
	h := newCheckinHost(t)
	got, err := sealStayField("h1", stayFieldAccessCode, "")
	if err != nil || got != "" {
		t.Fatalf("got %q, %v", got, err)
	}
	if len(h.calls) != 0 {
		t.Errorf("host calls = %d, want 0", len(h.calls))
	}
}

func TestSealOpenStayField(t *testing.T) {
	h := newCheckinHost(t)
	sealed, err := sealStayField("h1", stayFieldAccessCode, "4819")
	if err != nil || sealed == "" || strings.Contains(sealed, "4819") {
		t.Fatalf("sealed = %q, %v", sealed, err)
	}
	if got, ok := openStayField("h1", stayFieldAccessCode, sealed); !ok || got != "4819" {
		t.Errorf("open = %q, %v", got, ok)
	}
	// Another home or another field does not open the blob.
	if _, ok := openStayField("h2", stayFieldAccessCode, sealed); ok {
		t.Error("blob opened for another home")
	}
	if _, ok := openStayField("h1", stayFieldWifiPassword, sealed); ok {
		t.Error("blob opened for another field")
	}
	if _, ok := openStayField("h1", stayFieldAccessCode, ""); ok {
		t.Error("empty blob opened")
	}
	h.openErr = errors.New("no key")
	if got, ok := openStayField("h1", stayFieldAccessCode, sealed); ok || got != "" {
		t.Errorf("open failure answered %q, %v", got, ok)
	}
}

func TestSealStayFieldErrors(t *testing.T) {
	h := newCheckinHost(t)
	h.sealErr = errors.New("sealing off")
	if got, err := sealStayField("h1", stayFieldWifiPassword, "pw"); err == nil || got != "" {
		t.Errorf("seal error answered %q, %v", got, err)
	}
	h.sealErr = nil
	if _, err := sealStayField("bad id with spaces\n", stayFieldWifiPassword, "pw"); err == nil {
		t.Error("invalid context was sealed")
	}
}

func TestMaskLast2(t *testing.T) {
	for in, want := range map[string]string{"4819": "•••• 19", "abc": "•••• bc", "ab": "••••", "": "••••", "ä1é9": "•••• é9", "4 8 1 9": "•••• 19", " 4819 ": "•••• 19"} {
		if got := maskLast2(in); got != want {
			t.Errorf("maskLast2(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReadStayInfo(t *testing.T) {
	h := newCheckinHost(t)
	h.db = func(c call) (string, error) {
		return `{"room_type_id":"h1","address":"1 Larch Lane","arrival_window":"16:00-20:00","directions":"Turn left","access_code_sealed":"fake-seal:aa","wifi_name":"Larch","wifi_password_sealed":"","updated_at":"2027-01-02T03:04:05Z"}`, nil
	}
	in, err := readStayInfo("h1")
	if err != nil || in == nil {
		t.Fatalf("got %v, %v", in, err)
	}
	if in.Address != "1 Larch Lane" || in.AccessCodeSealed != "fake-seal:aa" || in.WifiPasswordSealed != "" || in.WifiName != "Larch" {
		t.Errorf("row = %+v", in)
	}
	h.db = func(call) (string, error) { return "null", nil }
	if in, err := readStayInfo("h1"); in != nil || err != nil {
		t.Errorf("no row gave %v, %v", in, err)
	}
}

func TestHasStayInfo(t *testing.T) {
	h := newCheckinHost(t)
	h.db = func(call) (string, error) { return "true", nil }
	if ok, err := hasStayInfo("h1"); !ok || err != nil {
		t.Errorf("got %v, %v", ok, err)
	}
	h.db = func(call) (string, error) { return "", errors.New("down") }
	if ok, err := hasStayInfo("h1"); ok || err == nil {
		t.Errorf("host error gave %v, %v", ok, err)
	}
}

func TestSaveStayInfoPassesKeepAsNull(t *testing.T) {
	h := newCheckinHost(t)
	h.affected = func(call) int64 { return 0 }
	found, err := saveStayInfo(stayInfo{RoomTypeID: "h1", Address: "a", WifiPasswordSealed: "fake-seal:w"}, false, true)
	if err != nil || found {
		t.Errorf("found = %v, %v", found, err)
	}
	c := h.callsOf(sdk.FnDBExec)[0]
	if c.args[5] != nil || c.args[6] != "fake-seal:w" || c.args[7] != false || c.args[8] != true {
		t.Errorf("args = %v", c.args)
	}
}

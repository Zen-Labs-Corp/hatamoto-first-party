package main

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestSealContextFormat(t *testing.T) {
	ctx := sealContext(42, 2)
	if ctx != "checkin:42:2" || !sdk.ValidSealContext(ctx) {
		t.Errorf("context %q", ctx)
	}
	h := newCheckinHost(t)
	if _, err := sealGuest(42, 2, map[string]string{"document_no": "ZX-90210-SEAL"}); err != nil {
		t.Fatal(err)
	}
	sealed := h.callsOf(sdk.FnDataSeal)
	if len(sealed) != 1 || sealed[0].args[0].(sdk.DataSealArgs).Context != ctx {
		t.Errorf("seal calls = %+v", sealed)
	}
}

func TestSealGuestRoundTrip(t *testing.T) {
	newCheckinHost(t)
	in := map[string]string{"document_no": "ZX-90210-SEAL", "address_street": "Calle Secreta 77"}
	blob, err := sealGuest(7, 1, in)
	if err != nil || blob == "" || strings.Contains(blob, "ZX-90210") {
		t.Fatalf("blob %q err %v", blob, err)
	}
	out, ok := openGuest(7, 1, blob)
	if !ok || out["document_no"] != "ZX-90210-SEAL" || out["address_street"] != "Calle Secreta 77" {
		t.Errorf("open = %v %v", out, ok)
	}
}

func TestSealGuestEmptyMakesNoHostCall(t *testing.T) {
	h := newCheckinHost(t)
	blob, err := sealGuest(7, 1, map[string]string{})
	if blob != "" || err != nil || len(h.calls) != 0 {
		t.Errorf("blob %q err %v calls %d", blob, err, len(h.calls))
	}
	if out, ok := openGuest(7, 1, ""); ok || out != nil || len(h.calls) != 0 {
		t.Errorf("open of an empty blob called the host")
	}
}

func TestSealGuestHostError(t *testing.T) {
	h := newCheckinHost(t)
	h.sealErr = &sdk.HostError{Code: sdk.ErrUnknownFunction, Message: "no such function"}
	if blob, err := sealGuest(7, 1, map[string]string{"k": "v"}); err == nil || blob != "" {
		t.Errorf("blob %q err %v", blob, err)
	}
	h.sealErr = errors.New("boom")
	if _, err := sealGuest(7, 1, map[string]string{"k": "v"}); err == nil {
		t.Error("no error")
	}
}

func TestOpenGuestOtherContext(t *testing.T) {
	newCheckinHost(t)
	blob, _ := sealGuest(7, 1, map[string]string{"document_no": "ZX-90210-SEAL"})
	for _, c := range []struct {
		bid int64
		no  int
	}{{7, 2}, {8, 1}} {
		if out, ok := openGuest(c.bid, c.no, blob); ok || out != nil {
			t.Errorf("blob of 7:1 opened for %d:%d", c.bid, c.no)
		}
	}
}

func TestOpenGuestHostError(t *testing.T) {
	h := newCheckinHost(t)
	blob, _ := sealGuest(7, 1, map[string]string{"k": "v"})
	h.openErr = &sdk.HostError{Code: sdk.ErrUnavailable}
	if _, ok := openGuest(7, 1, blob); ok {
		t.Error("opened on a host error")
	}
}

func TestMaskTail(t *testing.T) {
	for in, want := range map[string]string{"": "•••••", "abcd": "•••••", "abcde": "•••••bcde", "ZX-90210-4821": "•••••4821", "Ñandú12345": "•••••2345"} {
		if got := maskTail(in); got != want {
			t.Errorf("maskTail(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCheckinLogIsFixed(t *testing.T) {
	h := newCheckinHost(t)
	checkinLog(9, "guest")
	checkinLog(9, "ZX-90210-SEAL")
	checkinLog(9, "reveal owner")
	want := regexp.MustCompile(`^checkin (guest|other|reveal owner) booking=9$`)
	if len(h.logs) != 3 {
		t.Fatalf("logs %v", h.logs)
	}
	for _, l := range h.logs {
		if !want.MatchString(l) {
			t.Errorf("log %q", l)
		}
	}
}

package main

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func qrRequest(tok string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "GET", Pattern: routeCheckinQR, Path: "/qr/" + tok, PathValues: map[string]string{"token": tok}}
}

func decodePNG(t *testing.T, b64 string) (w, h int) {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return img.Bounds().Dx(), img.Bounds().Dy()
}

func TestCheckinQRServesPNG(t *testing.T) {
	h := newCheckinHost(t)
	h.db = bookingDB(bookingDoc("confirmed"))
	atDay(t, 2027, 6, 10)
	for _, method := range []string{"GET", "HEAD"} {
		r := qrRequest(tokenOfKind(kindCheckin))
		r.Method = method
		res, err := serve(r)
		if err != nil || res.Status != http.StatusOK {
			t.Fatalf("%s: %d %v", method, res.Status, err)
		}
		if res.Headers["Content-Type"] != "image/png" || res.Headers["Cache-Control"] != "no-store" {
			t.Errorf("headers %v", res.Headers)
		}
		if w, hgt := decodePNG(t, res.BodyB64); w != qrSize || hgt != qrSize {
			t.Errorf("size %dx%d", w, hgt)
		}
	}
}

func TestCheckinQRRefusals(t *testing.T) {
	h := newCheckinHost(t)
	h.db = bookingDB(bookingDoc("cancelled"))
	atDay(t, 2027, 6, 10)
	for name, tok := range map[string]string{"cancelled": tokenOfKind(kindCheckin), "booking kind": tokenOfKind(kindBooking), "junk": "junk", "empty": ""} {
		res := serveCheckinQR(qrRequest(tok))
		if res.Status != http.StatusNotFound || res.BodyB64 != "" || res.Body != "not found" {
			t.Errorf("%s: %d %q", name, res.Status, res.Body)
		}
	}
	h.db = bookingDB(bookingDoc("confirmed"))
	atDay(t, 2027, 6, 16)
	if res := serveCheckinQR(qrRequest(tokenOfKind(kindCheckin))); res.Status != http.StatusNotFound {
		t.Errorf("after check-out: %d", res.Status)
	}
}

func TestCheckinDoneURL(t *testing.T) {
	if got := checkinDoneURL("https://casa-albero.example", "a.b"); got != "https://casa-albero.example/check-in/done?t=a.b" {
		t.Errorf("url %q", got)
	}
	if uri := qrDataURI("https://casa-albero.example/check-in/done?t=x"); !strings.HasPrefix(uri, "data:image/png;base64,") {
		t.Errorf("data uri %.30q", uri)
	} else {
		decodePNG(t, strings.TrimPrefix(uri, "data:image/png;base64,"))
	}
}

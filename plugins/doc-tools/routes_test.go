package main

import (
	"errors"
	"testing"

	"hatamoto.dev/sdk"
)

func TestPing(t *testing.T) {
	settingsHost(t, `{"feedback_retention_days":30,"feedback_comment":false}`)
	for _, method := range []string{"GET", "HEAD"} {
		res, err := serve(sdk.HTTPRequest{Method: method, Pattern: "/ping"})
		if err != nil {
			t.Fatal(err)
		}
		if res.Status != 200 || res.Body != `{"feedback":{"retention_days":30,"comment":false}}` {
			t.Fatalf("%s: got %d %q", method, res.Status, res.Body)
		}
		if res.Headers["Content-Type"] != "application/json; charset=utf-8" || res.Headers["Cache-Control"] != "public, max-age=300" {
			t.Fatalf("%s: headers %v", method, res.Headers)
		}
	}
	newFakeHost(t, func(call, any) error { return errors.New("down") })
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/ping"})
	if res.Status != 200 || res.Body != `{"feedback":{"retention_days":180,"comment":true}}` {
		t.Fatalf("settings error: got %d %q", res.Status, res.Body)
	}
}

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// printGet calls the print route and returns the raw reply.
func printGet(t *testing.T, u *sdk.HTTPUser, id string) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(sdk.HTTPRequest{Method: http.MethodGet, Path: "/admin/responses/" + id + "/print", Pattern: "/admin/responses/{id}/print",
		PathValues: map[string]string{"id": id}, User: u})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestPGPrintLogsAndServesAStandalonePage(t *testing.T) {
	e := openPG(t)
	base := time.Date(2027, 1, 14, 9, 30, 0, 0, time.UTC)
	fixedClock(t, base)
	appt := time.Date(2027, 1, 14, 10, 0, 0, 0, time.UTC)
	resp, _ := seedSubmitted(t, e, "Ann Reader", &appt)
	res := printGet(t, asOwner, fmt.Sprint(resp))
	if res.Status != http.StatusOK {
		t.Fatalf("print = %d %s", res.Status, res.Body)
	}
	if res.Headers["Content-Type"] != "text/html; charset=utf-8" || res.Headers["Cache-Control"] != "no-store, private" {
		t.Errorf("headers = %v", res.Headers)
	}
	if len(res.Headers) != 2 {
		t.Errorf("extra headers: %v", res.Headers)
	}
	for _, want := range []string{"<!doctype html>", "<main>", "noindex", "Ann Reader-city", "born 04/03/1988", "Thu 14 Jan 10:00", "(flag)", "Consents privacy v1"} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, bad := range []string{"/plugin-ui/", "<script", "Content-Disposition"} {
		if strings.Contains(res.Body, bad) {
			t.Errorf("page holds %q", bad)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_log WHERE action = 'print' AND response_id = $1 AND user_id = 'u-owner'`, resp); n != 1 {
		t.Errorf("%d print rows, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_log`); n != 1 {
		t.Errorf("%d log rows, want 1", n)
	}
}

func TestPGPrintAsNonReaderRefused(t *testing.T) {
	e := openPG(t)
	resp, _ := seedSubmitted(t, e, "Ann Reader", nil)
	res := printGet(t, asEditor, fmt.Sprint(resp))
	if res.Status != http.StatusForbidden || !strings.Contains(res.Body, `"ask":true`) {
		t.Fatalf("print = %d %s", res.Status, res.Body)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_log`); n != 0 {
		t.Errorf("%d log rows, want 0", n)
	}
}

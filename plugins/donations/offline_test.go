package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func offlineEnv(t *testing.T) *fakeHost {
	t.Helper()
	h := entityHost(t, map[string]string{
		"0b9c1f4e-3d2a-4c55-8a10-2f6b7e9d1a33": `{"schema_slug":"campaign","name":"Roof","status":"published","path":"/campaigns/roof","attributes":{"goal_amount":5000}}`,
	})
	h.settings = `{"currency":"GBP"}`
	h.answer = func(c call) (string, error) { return `{"id":42}`, nil }
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC) }
	return h
}

func offlineReq(role, body string) sdk.HTTPRequest {
	r := sdk.HTTPRequest{Method: "POST", Pattern: "/admin/gifts/offline", Path: "/admin/gifts/offline", Body: body}
	if role != "" {
		r.User = &sdk.HTTPUser{ID: "u1", Role: role}
	}
	return r
}

func offlineBodyJSON(extra string) string {
	return `{"amount":"25.50","date":"2026-12-10","for":"","method":"cash"` + extra + `}`
}

func TestOfflineRoles(t *testing.T) {
	h := offlineEnv(t)
	for _, role := range []string{"", "viewer", "author"} {
		if res, _ := serve(offlineReq(role, offlineBodyJSON(""))); res.Status != http.StatusForbidden {
			t.Errorf("role %q: status %d", role, res.Status)
		}
	}
	for _, role := range []string{"owner", "editor"} {
		if res, _ := serve(offlineReq(role, offlineBodyJSON(""))); res.Status != http.StatusCreated {
			t.Errorf("role %q: status %d %s", role, res.Status, res.Body)
		}
	}
	if len(h.dbCalls()) != 2 {
		t.Errorf("db calls %d", len(h.dbCalls()))
	}
}

func TestOfflineRefusals(t *testing.T) {
	h := offlineEnv(t)
	good := func(k, v string) string {
		var m map[string]any
		_ = json.Unmarshal([]byte(offlineBodyJSON("")), &m)
		m[k] = v
		b, _ := json.Marshal(m)
		return string(b)
	}
	cases := map[string]string{
		"unknown field":        offlineBodyJSON(`,"extra":1`),
		"trailing data":        offlineBodyJSON("") + `{}`,
		"not json":             `nope`,
		"future date":          good("date", "2026-12-17"),
		"too old":              good("date", "2016-12-15"),
		"bad date":             good("date", "10/12/2026"),
		"bad method":           good("method", "card"),
		"zero amount":          good("amount", "0"),
		"too much":             good("amount", "1000001"),
		"three decimals":       good("amount", "1.234"),
		"refused for":          good("for", "/about"),
		"bad email":            good("email", "not-an-email"),
		"receipt without mail": offlineBodyJSON(`,"send_receipt":true`),
	}
	for name, body := range cases {
		if res, _ := serve(offlineReq("owner", body)); res.Status != http.StatusBadRequest {
			t.Errorf("%s: status %d %s", name, res.Status, res.Body)
		}
	}
	r := offlineReq("owner", offlineBodyJSON(""))
	r.BodyB64 = "e30="
	if res, _ := serve(r); res.Status != http.StatusBadRequest {
		t.Errorf("base64: status %d", res.Status)
	}
	if len(h.dbCalls()) != 0 || len(h.mails) != 0 {
		t.Errorf("a refused gift reached the database or the mail: %d, %d", len(h.dbCalls()), len(h.mails))
	}
}

func TestOfflineCashGiftWithoutEmail(t *testing.T) {
	h := offlineEnv(t)
	res, _ := serve(offlineReq("owner", offlineBodyJSON("")))
	var out map[string]string
	_ = json.Unmarshal([]byte(res.Body), &out)
	if res.Status != 201 || out["id"] != "G-42" || out["amount"] != "£25.50" || out["to"] != fundDefaultLabel || out["receipt"] != "none" {
		t.Fatalf("reply %d %s", res.Status, res.Body)
	}
	if len(h.dbCalls()) != 1 || len(h.mails) != 0 {
		t.Fatalf("db %d, mails %d", len(h.dbCalls()), len(h.mails))
	}
	a := h.dbCalls()[0].args
	if a[0] != "" || a[1] != int64(2550) || a[2] != "GBP" || a[3] != "fund" || a[4] != "where_most_needed" ||
		a[6] != "2026-12-10T12:00:00Z" || a[7] != "cash" || a[8] != "u1" || a[9] != false {
		t.Errorf("args %v", a)
	}
	assertGuardWords(t, insertOfflineSQL)
}

func TestOfflineReceipt(t *testing.T) {
	h := offlineEnv(t)
	res, _ := serve(offlineReq("editor", offlineBodyJSON(`,"email":"a@example.org","send_receipt":true,"method":"bank"`)))
	if res.Status != 201 || !strings.Contains(res.Body, `"receipt":"sent"`) {
		t.Fatalf("reply %d %s", res.Status, res.Body)
	}
	if len(h.mails) != 1 || h.mails[0]["to"].([]string)[0] != "a@example.org" {
		t.Fatalf("mails %v", h.mails)
	}
	c := h.dbCalls()
	if len(c) != 2 || c[0].args[0] != "a@example.org" || c[0].args[9] != true || c[1].sql != receiptSentSQL {
		t.Errorf("db calls %+v", c)
	}
}

func TestOfflineReceiptFailureIsQueued(t *testing.T) {
	h := offlineEnv(t)
	h.mailErr = &sdk.HostError{Code: sdk.ErrUnavailable}
	res, _ := serve(offlineReq("owner", offlineBodyJSON(`,"email":"a@example.org","send_receipt":true`)))
	if res.Status != 201 || !strings.Contains(res.Body, `"receipt":"queued"`) {
		t.Fatalf("reply %d %s", res.Status, res.Body)
	}
	if c := h.dbCalls(); len(c) != 2 || c[1].sql != receiptFailedSQL {
		t.Errorf("db calls %+v", c)
	}
}

func TestOfflineEmailWithoutReceiptSendsNothing(t *testing.T) {
	h := offlineEnv(t)
	res, _ := serve(offlineReq("owner", offlineBodyJSON(`,"email":"a@example.org"`)))
	if res.Status != 201 || len(h.mails) != 0 || h.dbCalls()[0].args[0] != "a@example.org" || h.dbCalls()[0].args[9] != false {
		t.Errorf("reply %d, mails %d, args %v", res.Status, len(h.mails), h.dbCalls()[0].args)
	}
}

func TestOfflineEntryByID(t *testing.T) {
	h := offlineEnv(t)
	res, _ := serve(offlineReq("owner", `{"amount":"10","date":"2026-12-16","for":"0b9c1f4e-3d2a-4c55-8a10-2f6b7e9d1a33","method":"cheque"}`))
	if res.Status != 201 {
		t.Fatalf("reply %d %s", res.Status, res.Body)
	}
	if a := h.dbCalls()[0].args; a[3] != "entry" || a[4] != "/campaigns/roof" || a[5] != "Roof" || a[7] != "cheque" {
		t.Errorf("args %v", a)
	}
}

func TestOfflineDBErrorIsOpaque(t *testing.T) {
	h := offlineEnv(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret detail"}
	}
	res, _ := serve(offlineReq("owner", offlineBodyJSON("")))
	if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "secret") {
		t.Errorf("reply %d %s", res.Status, res.Body)
	}
}

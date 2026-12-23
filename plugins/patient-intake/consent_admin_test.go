package main

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestConsentRoutesRefuseEditorAndAnonymous(t *testing.T) {
	h := newFakeHost(t)
	for name, u := range map[string]*sdk.HTTPUser{"editor": asEditor, "nobody": nil} {
		if code, _ := adminGet(t, "/admin/consent-texts", u); code != http.StatusForbidden {
			t.Errorf("GET as %s = %d, want 403", name, code)
		}
		if code, _ := adminSend(t, http.MethodPost, "/admin/consent-texts", "", u, `{"key":"a","title":"T","body":"B"}`); code != http.StatusForbidden {
			t.Errorf("POST as %s = %d, want 403", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Error("a refused request reached the database")
	}
}

func TestConsentAddIsValidated(t *testing.T) {
	h := newFakeHost(t)
	long := strings.Repeat("é", maxConsentBodyRunes+1)
	for name, body := range map[string]string{
		"not json":    `nope`,
		"unknown key": `{"key":"a","title":"T","body":"B","by":"x"}`,
		"trailing":    `{"key":"a","title":"T","body":"B"} 1`,
		"oversized":   `{"key":"a","title":"T","body":"` + strings.Repeat("x", maxConsentBodyBytes) + `"}`,
		"bad key":     `{"key":"Privacy","title":"T","body":"B"}`,
		"long key":    `{"key":"a` + strings.Repeat("b", 40) + `","title":"T","body":"B"}`,
		"no title":    `{"key":"a","title":" ","body":"B"}`,
		"long title":  `{"key":"a","title":"` + strings.Repeat("t", 121) + `","body":"B"}`,
		"no body":     `{"key":"a","title":"T","body":"  "}`,
		"long body":   `{"key":"a","title":"T","body":"` + long + `"}`,
	} {
		if code, _ := adminSend(t, http.MethodPost, "/admin/consent-texts", "", asOwner, body); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Error("an invalid text reached the database")
	}
}

func TestConsentAddRetriesOnceOnRace(t *testing.T) {
	for _, c := range []struct {
		name  string
		fails int
		code  int
		calls int
	}{{"first try", 0, http.StatusCreated, 1}, {"one race", 1, http.StatusCreated, 2}, {"two races", 2, http.StatusConflict, 2}} {
		h := newFakeHost(t)
		n := 0
		h.answer = func(call) (string, error) {
			n++
			if n <= c.fails {
				return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `database: duplicate key value violates unique constraint "pti_consent_texts_pkey"`}
			}
			return `{"version":3}`, nil
		}
		code, body := adminSend(t, http.MethodPost, "/admin/consent-texts", "", asOwner, `{"key":"privacy","title":"T","body":"B"}`)
		if code != c.code || len(h.calls) != c.calls {
			t.Errorf("%s: %d %v after %d calls, want %d after %d", c.name, code, body, len(h.calls), c.code, c.calls)
		}
		if code == http.StatusCreated && (body["version"] != float64(3) || body["key"] != "privacy") {
			t.Errorf("%s: body %v", c.name, body)
		}
	}
}

func TestConsentOtherErrorIsQuiet(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: secret_detail"}
	}
	res, _ := serve(sdk.HTTPRequest{Method: http.MethodPost, Pattern: "/admin/consent-texts", User: asOwner, Body: `{"key":"a","title":"T","body":"B"}`})
	if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "secret_detail") || len(h.calls) != 1 {
		t.Errorf("%d %q after %d calls", res.Status, res.Body, len(h.calls))
	}
}

func TestLatestConsentVersions(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"v":{"privacy":3}}`, nil }
	got, err := latestConsentVersions([]string{"privacy", "gone"})
	if err != nil || !reflect.DeepEqual(got, map[string]int{"privacy": 3}) {
		t.Errorf("got %v, %v", got, err)
	}
	if len(h.calls) != 1 || h.calls[0].args[0] != `["privacy","gone"]` {
		t.Errorf("calls %+v", h.calls)
	}
	if got, err := latestConsentVersions(nil); err != nil || len(got) != 0 || len(h.calls) != 1 {
		t.Errorf("no keys: %v %v, %d calls", got, err, len(h.calls))
	}
}

func httpGet(pattern string, u *sdk.HTTPUser, query map[string][]string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: http.MethodGet, Path: pattern, Pattern: pattern, User: u, Query: query}
}

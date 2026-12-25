package main

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const meAnswer = `{"room_types":[{"id":"courtyard","name":"Courtyard double","active":true,"kind":"room","units":[{"id":4,"label":"104","active":true}]},
 {"id":"loft","name":"Loft","active":false,"kind":"entire_place","units":[]}],
 "rate_plans":[{"id":1,"code":"std","name":"Standard","payment_mode":"full","active":true}]}`

func TestMeAnswersRoleAndCatalogue(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"currency":"GBP","timezone":"Europe/Madrid"}`
	h.answer = func(call) (string, error) { return meAnswer, nil }
	for _, role := range []string{"owner", "editor"} {
		user := asOwner
		if role == "editor" {
			user = asEditor
		}
		status, body := adminGet(t, "/admin/me", user, nil)
		if status != http.StatusOK || body["role"] != role || body["currency"] != "GBP" ||
			body["timezone"] != "Europe/Madrid" || body["today"] != "2027-01-01" {
			t.Fatalf("%s: %d %v", role, status, body)
		}
		cat, _ := body["catalogue"].(map[string]any)
		rts, _ := cat["room_types"].([]any)
		plans, _ := cat["rate_plans"].([]any)
		if len(rts) != 2 || len(plans) != 1 {
			t.Fatalf("catalogue = %v", cat)
		}
		if first, _ := rts[0].(map[string]any); first["id"] != "courtyard" || len(first["units"].([]any)) != 1 {
			t.Errorf("first room type = %v", first)
		}
		if kinds := []any{rts[0].(map[string]any)["kind"], rts[1].(map[string]any)["kind"]}; kinds[0] != "room" || kinds[1] != "entire_place" {
			t.Errorf("kinds = %v", kinds)
		}
	}
	for _, c := range h.dbCalls() {
		assertGuardWords(t, c.sql)
	}
}

func TestMeRefusesNoUserAndHidesDBError(t *testing.T) {
	h := newFakeHost(t)
	if status, _ := adminGet(t, "/admin/me", nil, nil); status != http.StatusForbidden || len(h.dbCalls()) != 0 {
		t.Errorf("no user: %d, %d db calls", status, len(h.dbCalls()))
	}
	h.answer = func(call) (string, error) { return "", errors.New("database: relation is missing") }
	r := statusRequest(asEditor)
	r.Pattern, r.Path = "/admin/me", "/admin/me"
	res, _ := serve(r)
	if res.Status != http.StatusServiceUnavailable || strings.Contains(strings.ToLower(res.Body), "database") {
		t.Errorf("%d %q", res.Status, res.Body)
	}
}

func TestMeEmptyCatalogueIsLists(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"room_types":null,"rate_plans":null}`, nil }
	_, body := adminGet(t, "/admin/me", asOwner, nil)
	cat, _ := body["catalogue"].(map[string]any)
	if _, ok := cat["room_types"].([]any); !ok {
		t.Errorf("room_types = %v", cat["room_types"])
	}
	if _, ok := cat["rate_plans"].([]any); !ok {
		t.Errorf("rate_plans = %v", cat["rate_plans"])
	}
}

func TestDecodeBody(t *testing.T) {
	type in struct {
		A string `json:"a"`
	}
	for body, want := range map[string]string{
		`{"a":"x"}`: "", `{"a":"x","b":1}`: "bad request", `{"a":"x"} {}`: "bad request",
		``: "bad request", `[]`: "bad request", `{"a":"` + strings.Repeat("x", maxBodyBytes) + `"}`: "bad request",
	} {
		var v in
		if got := decodeBody(sdk.HTTPRequest{Body: body}, &v); got != want {
			t.Errorf("decodeBody(%.30q) = %q, want %q", body, got, want)
		}
	}
}

// TestMeCatalogueSQLSelectsKind pins that the catalogue statement reads the stay kind.
func TestMeCatalogueSQLSelectsKind(t *testing.T) {
	if !strings.Contains(meCatalogueSQL, "'kind', rt.stay_kind") {
		t.Error("catalogue SQL does not select stay_kind")
	}
}

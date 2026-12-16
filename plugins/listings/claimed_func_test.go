package main

import (
	"encoding/json/jsontext"
	"html/template"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func claimedAnswer(h *fakeHost, cell string) {
	h.answer = func(call) (string, error) { return cell, nil }
}

func TestClaimedFunc(t *testing.T) {
	h := newFakeHost(t)
	claimedAnswer(h, "true")
	if got, err := claimedFunc([]jsontext.Value{jsontext.Value(`"p1"`)}); got != "1" || err != nil {
		t.Fatalf("approved = %q, %v", got, err)
	}
	c := h.dbCalls()[0]
	if len(c.args) != 1 || c.args[0] != "p1" || !strings.Contains(c.sql, "lst_claims") || !strings.Contains(c.sql, "'approved'") {
		t.Errorf("call = %+v", c)
	}
	assertGuardWords(t, c.sql)
	claimedAnswer(h, "false")
	if got, _ := claimedFunc([]jsontext.Value{jsontext.Value(`"p1"`)}); got != "" {
		t.Errorf("unclaimed = %q", got)
	}
}

func TestClaimedFuncFailsEmpty(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
	for name, args := range map[string][]jsontext.Value{
		"db error":   {jsontext.Value(`"p1"`)},
		"no args":    nil,
		"two args":   {jsontext.Value(`"p1"`), jsontext.Value(`"p2"`)},
		"not string": {jsontext.Value(`5`)},
		"empty id":   {jsontext.Value(`""`)},
		"long id":    {jsontext.Value(`"` + strings.Repeat("a", 65) + `"`)},
		"bad chars":  {jsontext.Value(`"a b"`)},
	} {
		if got, err := claimedFunc(args); got != "" || err != nil {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
	}
	claimedAnswer(h, "true")
	before := len(h.dbCalls())
	claimedFunc([]jsontext.Value{jsontext.Value(`"` + strings.Repeat("a", 65) + `"`)})
	if len(h.dbCalls()) != before {
		t.Error("an over-long id reached the database")
	}
}

func renderBadge(t *testing.T, claimed bool, id string) string {
	t.Helper()
	tpl, err := template.New("claim_badge").Funcs(template.FuncMap{
		"plugin_listings_claimed": func(string) string {
			if claimed {
				return "1"
			}
			return ""
		},
	}).ParseFiles("partials/claim_badge.html")
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := tpl.ExecuteTemplate(&sb, "plugin/listings/claim_badge", map[string]any{"id": id}); err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

func TestClaimBadgePartial(t *testing.T) {
	if got := renderBadge(t, true, "p1"); !strings.Contains(got, `class="lst-claimed"`) || strings.Contains(got, "/claim") {
		t.Errorf("claimed = %s", got)
	}
	got := renderBadge(t, false, "p1")
	if !strings.Contains(got, `href="/claim?t=p1"`) {
		t.Errorf("unclaimed = %s", got)
	}
	if got := renderBadge(t, false, `a"><b`); strings.Contains(got, "<b") {
		t.Errorf("id is not escaped: %s", got)
	}
}

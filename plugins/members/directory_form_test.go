package main

import (
	"strings"
	"testing"
)

func listingHost(t *testing.T, own, consent string) *fakeHost {
	h := newFakeHost(t)
	h.db[sqlSessionInfo] = func([]any) (string, int64, error) { return `{"name":""}`, 0, nil }
	h.db[sqlListingOwn] = func([]any) (string, int64, error) { return own, 0, nil }
	h.db[sqlConsentLatest] = func([]any) (string, int64, error) { return consent, 0, nil }
	return h
}

func TestListingContent(t *testing.T) {
	s := settings{DirectoryEnabled: true, DirectoryConsentVersion: 2, DirectoryFields: []directoryField{
		{Key: "sector", Label: "Sector", Kind: "select", Options: []string{"a", "b"}, Visibility: "public"},
		{Key: "tags", Label: "Tags", Kind: "multi_select", Options: []string{"x", "y"}, Visibility: "public"},
		{Key: "about", Label: "About", Kind: "long_text", Visibility: "public"},
	}}
	own := `{"name":"Oak Co","state":"listed","slug":"oak-co","values":[{"key":"sector","value":"b"},{"key":"tags","value":"x"},{"key":"tags","value":"y"},{"key":"about","value":"Hi \"there\""}]}`
	v := dirViewer{MemberID: 7, Current: true, CSRF: "tok"}

	listingHost(t, own, `{"version":1}`)
	c := listingContent(v, s)
	form := c["form"].(map[string]any)
	if c["state"] != "listed" || c["edit_url"] != "/account#listing" || form["consent_needed"] != true || form["csrf"] != "tok" {
		t.Fatalf("a raised consent version must ask again without unlisting: %+v", c)
	}
	html := renderSection(t, "members_account", map[string]any{"state": "member", "listing": c})
	for _, want := range []string{
		`name="directory" value="profile"`, `name="directory" value="withdraw"`, `name="listing_name"`, `name="consent" value="1" required`,
		`<option value="b" selected>`, `name="v_tags" value="x" checked`, `name="v_tags" value="y" checked`, `name="v_about" maxlength="2000"`,
		`name="csrf" value="tok"`, `id="listing"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q in\n%s", want, html)
		}
	}
	if strings.Contains(html, "<textarea") {
		t.Error("textarea in the form")
	}

	listingHost(t, own, `{"version":2}`)
	if f := listingContent(v, s)["form"].(map[string]any); f["consent_needed"] != false {
		t.Errorf("consent at the current version must not be asked again: %+v", f)
	}

	listingHost(t, `{}`, `{}`)
	c = listingContent(v, s)
	if c["state"] != "none" || c["form"].(map[string]any)["consent_needed"] != true {
		t.Errorf("first listing: %+v", c)
	}
	out := renderSection(t, "members_welcome", map[string]any{"state": "member", "csrf": "tok", "directory": c})
	if !strings.Contains(out, "Get listed in the member directory") || !strings.Contains(out, "You choose what shows.") ||
		!strings.Contains(out, "<span>Listing name</span>") || strings.Contains(out, "Remove my listing") {
		t.Errorf("welcome: %s", out)
	}
}

func TestListingContentNotEligible(t *testing.T) {
	listingHost(t, `{}`, `{}`)
	c := listingContent(dirViewer{MemberID: 7, CSRF: "tok"}, settings{DirectoryEnabled: true})
	if c["state"] != "not_eligible" || c["form"] != nil || c["withdraw_only"] != nil {
		t.Errorf("a free sign-up gets no form and no Remove button: %+v", c)
	}
	out := renderSection(t, "members_account", map[string]any{"state": "member", "listing": c})
	if strings.Contains(out, "name=\"directory\"") {
		t.Errorf("form shown: %s", out)
	}
}

func TestListingContentLapsedMemberCanWithdraw(t *testing.T) {
	listingHost(t, `{"name":"Oak Co","state":"listed","slug":"oak-co","values":[]}`, `{"version":1}`)
	c := listingContent(dirViewer{MemberID: 7, CSRF: "tok"}, settings{DirectoryEnabled: true})
	if c["form"] != nil || c["withdraw_only"] != true {
		t.Fatalf("%+v", c)
	}
	out := renderSection(t, "members_account", map[string]any{"state": "member", "listing": c})
	if !strings.Contains(out, `name="directory" value="withdraw"`) || !strings.Contains(out, `name="csrf" value="tok"`) || strings.Contains(out, `value="profile"`) {
		t.Errorf("a lapsed member needs a Remove button and no listing form: %s", out)
	}
}

func TestDirectoryOffLeavesAccountAndWelcomeAlone(t *testing.T) {
	h := newFakeHost(t)
	h.db[sqlListsForMember] = func([]any) (string, int64, error) { return `[]`, 0, nil }
	c := welcomeContent("", &session{MemberID: 1, Status: "active"}, settings{})
	if c["directory"] != nil {
		t.Errorf("%+v", c)
	}
}

func TestListingNamePrefilledFromMemberName(t *testing.T) {
	s := settings{DirectoryEnabled: true}
	v := dirViewer{MemberID: 7, Current: true, CSRF: "tok"}

	h := listingHost(t, `{}`, `{}`)
	h.db[sqlSessionInfo] = func([]any) (string, int64, error) { return `{"name":"Ada Oak","saved":0}`, 0, nil }
	if f := listingContent(v, s)["form"].(map[string]any); f["name"] != "Ada Oak" {
		t.Errorf("a first listing should start from the member's name: %+v", f)
	}

	h.db[sqlListingOwn] = func([]any) (string, int64, error) { return `{"name":"Oak Co","state":"listed"}`, 0, nil }
	if f := listingContent(v, s)["form"].(map[string]any); f["name"] != "Oak Co" {
		t.Errorf("an existing listing keeps its own name: %+v", f)
	}
}

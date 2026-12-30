package main

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func validPost() url.Values {
	return url.Values{
		"title": {"Shipping view transitions"}, "abstract": {"What we learned."},
		"name": {"Ada Example"}, "email": {"Ada@Example.org"}, "consent": {"on"},
	}
}

func listedSettings() settings {
	s := defaultSettings()
	s.Formats = []format{{"Talk", 30}, {"Workshop", 90}}
	s.Levels = []string{"Beginner", "Advanced"}
	s.Tracks = []track{{Name: "Frontend"}, {Name: "Backend"}}
	return s
}

func TestCleanProposalMinimal(t *testing.T) {
	in, ok := cleanOK(validPost(), defaultSettings(), false)
	want := proposalInput{Title: "Shipping view transitions", Abstract: "What we learned.", Name: "Ada Example",
		Email: "ada@example.org", Links: []string{}}
	if !ok || !reflect.DeepEqual(in, want) {
		t.Errorf("in = %+v, ok = %v", in, ok)
	}
}

func TestCleanProposalCaps(t *testing.T) {
	for _, c := range []struct {
		key string
		max int
	}{{"title", maxTitle}, {"abstract", maxAbstract}, {"notes", maxNotes}, {"name", maxName}, {"bio", maxBio}} {
		v := validPost()
		v.Set(c.key, strings.Repeat("é", c.max))
		if _, ok := cleanOK(v, defaultSettings(), false); !ok {
			t.Errorf("%s at the cap: ok = %v", c.key, ok)
		}
		v.Set(c.key, strings.Repeat("é", c.max+1))
		if _, ok := cleanOK(v, defaultSettings(), false); ok {
			t.Errorf("%s over the cap accepted", c.key)
		}
	}
	v := validPost()
	v.Set("email", strings.Repeat("a", maxEmail)+"@example.org")
	if _, ok := cleanOK(v, defaultSettings(), false); ok {
		t.Error("email over the cap accepted")
	}
}

func TestCleanProposalRequired(t *testing.T) {
	for _, key := range []string{"title", "abstract", "name", "email", "consent"} {
		v := validPost()
		v.Set(key, "   ")
		if _, ok := cleanOK(v, defaultSettings(), false); ok {
			t.Errorf("empty %s accepted", key)
		}
	}
	// Optional fields may be empty.
	v := validPost()
	v.Set("bio", "")
	v.Set("notes", "")
	if _, ok := cleanOK(v, defaultSettings(), false); !ok {
		t.Error("empty bio and notes refused")
	}
}

func TestCleanProposalLists(t *testing.T) {
	s := listedSettings()
	v := validPost()
	v.Set("format", "talk")
	v.Set("level", "ADVANCED")
	v.Set("track", " frontend ")
	in, ok := cleanOK(v, s, false)
	if !ok || in.Format != "Talk" || in.Level != "Advanced" || in.Track != "Frontend" {
		t.Errorf("canonical = %+v, ok = %v", in, ok)
	}
	for _, bad := range [][2]string{{"track", "Hardware"}, {"track", ""}, {"format", "Keynote"}, {"level", ""}} {
		v := url.Values{"format": {"Talk"}, "level": {"Beginner"}, "track": {"Backend"}}
		for k, val := range validPost() {
			v[k] = val
		}
		v.Set(bad[0], bad[1])
		if _, ok := cleanOK(v, s, false); ok {
			t.Errorf("%s = %q accepted", bad[0], bad[1])
		}
	}
	// Empty lists: the fields do not exist, whatever is posted is dropped.
	v = validPost()
	v.Set("track", "Anything")
	if in, ok := cleanOK(v, defaultSettings(), false); !ok || in.Track != "" {
		t.Errorf("empty list: track = %q, ok = %v", in.Track, ok)
	}
}

func TestCleanProposalEmail(t *testing.T) {
	for _, bad := range []string{"Ada <a@example.org>", "a@example.org, b@example.org", "no-at-sign", "a@example.org\nBcc: x@example.org"} {
		v := validPost()
		v.Set("email", bad)
		if _, ok := cleanOK(v, defaultSettings(), false); ok {
			t.Errorf("email %q accepted", bad)
		}
	}
}

func TestCleanProposalLinks(t *testing.T) {
	v := validPost()
	v.Set("links", " https://example.org/a \n http://example.org/b ")
	in, ok := cleanOK(v, defaultSettings(), false)
	if !ok || !reflect.DeepEqual(in.Links, []string{"https://example.org/a", "http://example.org/b"}) {
		t.Errorf("links = %v, ok = %v", in.Links, ok)
	}
	v.Set("links", "https://e.org/1 https://e.org/2 https://e.org/3 https://e.org/4 https://e.org/5")
	if _, ok := cleanOK(v, defaultSettings(), false); !ok {
		t.Error("5 links refused")
	}
	for _, bad := range []string{
		"https://e.org/1 https://e.org/2 https://e.org/3 https://e.org/4 https://e.org/5 https://e.org/6",
		"javascript:alert(1)", "ftp://example.org/x", "example.org", "https://", "https://example.org/" + strings.Repeat("x", maxLinkLen),
	} {
		v.Set("links", bad)
		if _, ok := cleanOK(v, defaultSettings(), false); ok {
			t.Errorf("links %.40q accepted", bad)
		}
	}
}

func TestCleanProposalControlCharacters(t *testing.T) {
	v := validPost()
	v.Set("title", "Line\none\x00two")
	in, ok := cleanOK(v, defaultSettings(), false)
	if !ok || in.Title != "Line one two" {
		t.Errorf("title = %q, ok = %v", in.Title, ok)
	}
}

func TestCleanProposalForEdit(t *testing.T) {
	v := validPost()
	v.Del("consent")
	v.Set("email", "not an address")
	in, ok := cleanOK(v, defaultSettings(), true)
	if !ok || in.Email != "" {
		t.Errorf("edit: email = %q, ok = %v", in.Email, ok)
	}
}

// cleanOK is cleanProposal as a pass/fail answer.
func cleanOK(v url.Values, s settings, forEdit bool) (proposalInput, bool) {
	in, bad := cleanProposal(v, s, forEdit)
	return in, len(bad) == 0
}

func TestCleanProposalNamesFields(t *testing.T) {
	post := func(set map[string]string) url.Values {
		v := validPost()
		v.Set("format", "Talk")
		for k, x := range set {
			v.Set(k, x)
		}
		return v
	}
	s := defaultSettings()
	s.Formats = []format{{Name: "Talk", Minutes: 30}}
	for _, c := range []struct {
		name    string
		v       url.Values
		forEdit bool
		want    []string
	}{
		{"valid", post(nil), false, nil},
		{"title and email", post(map[string]string{"title": "", "email": "not-an-email"}), false, []string{"title", "email"}},
		{"consent", post(map[string]string{"consent": ""}), false, []string{"consent"}},
		{"edit skips email and consent", post(map[string]string{"email": "bad", "consent": ""}), true, nil},
		{"format", post(map[string]string{"format": "Opera"}), false, []string{"format"}},
		{"links", post(map[string]string{"links": "javascript:alert(1)"}), false, []string{"links"}},
		{"form order", post(map[string]string{"name": "", "abstract": "", "title": ""}), false, []string{"title", "abstract", "name"}},
	} {
		if _, bad := cleanProposal(c.v, s, c.forEdit); !reflect.DeepEqual(bad, c.want) {
			t.Errorf("%s: bad = %v, want %v", c.name, bad, c.want)
		}
	}
}

// Abstract, notes and bio come from text areas: their line breaks stay, other
// control characters still become spaces. The one-line fields lose both.
func TestCleanProposalKeepsLineBreaksOfTextAreas(t *testing.T) {
	v := validPost()
	v.Set("abstract", "  First line.\r\n\r\nSecond\tline.\rThird\x00 ")
	v.Set("notes", "a\nb")
	v.Set("bio", "x\r\ny")
	v.Set("title", "One\ntwo")
	in, ok := cleanOK(v, defaultSettings(), false)
	if !ok {
		t.Fatal("refused")
	}
	if in.Abstract != "First line.\n\nSecond line.\nThird" || in.Notes != "a\nb" || in.Bio != "x\ny" || in.Title != "One two" {
		t.Errorf("abstract %q notes %q bio %q title %q", in.Abstract, in.Notes, in.Bio, in.Title)
	}
}

func TestDefaultConsentMentionsNoPhoto(t *testing.T) {
	if strings.Contains(strings.ToLower(defaultConsent), "photo") {
		t.Errorf("consent line names a photo field the form does not have: %q", defaultConsent)
	}
}

// Text-direction controls can make a title read backwards next to other text.
func TestCleanProposalDropsBidiControls(t *testing.T) {
	v := validPost()
	v.Set("title", "Safe \u202Egnp.exe\u2069 talk")
	v.Set("abstract", "Line\u200F one\nline\u2066 two")
	in, ok := cleanOK(v, defaultSettings(), false)
	if !ok || in.Title != "Safe gnp.exe talk" || in.Abstract != "Line one\nline two" {
		t.Errorf("title %q abstract %q ok %v", in.Title, in.Abstract, ok)
	}
}

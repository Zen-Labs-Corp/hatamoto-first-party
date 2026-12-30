package main

import (
	"net/mail"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxTitle    = 150
	maxAbstract = 3000
	maxNotes    = 2000
	maxName     = 120
	maxEmail    = 254
	maxBio      = 1000
	maxLinks    = 5
	maxLinkLen  = 300
)

// proposalInput is a proposal post after cleaning.
type proposalInput struct {
	Title, Abstract, Format, Level, Track, Notes string
	Name, Email, Bio                             string
	Links                                        []string
}

// bidiControl reports the invisible characters that reorder the text around
// them (marks, embeddings, overrides, isolates). A title or name must not be
// able to make the text next to it read backwards.
func bidiControl(r rune) bool {
	return r == 0x061C || r == 0x200E || r == 0x200F || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069)
}

// singleLine turns control characters into spaces, drops text-direction
// controls and trims s.
func singleLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case bidiControl(r):
			return -1
		case unicode.IsControl(r):
			return ' '
		}
		return r
	}, s))
}

// multiLine keeps the line breaks of a text area (as "\n"), turns other
// control characters into spaces, drops text-direction controls and trims s.
func multiLine(s string) string {
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s)
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case bidiControl(r):
			return -1
		case r != '\n' && unicode.IsControl(r):
			return ' '
		}
		return r
	}, s))
}

// field cleans one form field. ok is false when it is longer than max runes
// (never cut: the sender is told to shorten it) or, with required, empty.
func field(v url.Values, key string, max int, required bool) (string, bool) {
	return clean(v, key, max, required, singleLine)
}

// textField is field for a text area: line breaks are kept.
func textField(v url.Values, key string, max int, required bool) (string, bool) {
	return clean(v, key, max, required, multiLine)
}

func clean(v url.Values, key string, max int, required bool, tidy func(string) string) (string, bool) {
	if len(v.Get(key)) > 4*max { // far over the cap: do not scan it
		return "", false
	}
	s := tidy(v.Get(key))
	if utf8.RuneCountInString(s) > max || (required && s == "") {
		return "", false
	}
	return s, true
}

// pick finds value in a settings list, ignoring case. An empty list accepts
// only "": the field does not exist. A listed field is required.
func pick(list []string, value string) (string, bool) {
	if len(list) == 0 {
		return "", true
	}
	for _, name := range list {
		if strings.EqualFold(name, value) {
			return name, true
		}
	}
	return "", false
}

// plainEmail reports whether s is one bare address, no display name.
func plainEmail(s string) bool {
	if s == "" || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s
}

// cleanLinks splits the links field on white space: at most maxLinks http(s)
// URLs of at most maxLinkLen characters.
func cleanLinks(raw string) ([]string, bool) {
	if len(raw) > maxLinks*(maxLinkLen+1)*4 {
		return nil, false
	}
	parts := strings.Fields(raw)
	if len(parts) > maxLinks {
		return nil, false
	}
	links := []string{}
	for _, p := range parts {
		u, err := url.Parse(p)
		if utf8.RuneCountInString(p) > maxLinkLen || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, false
		}
		links = append(links, p)
	}
	return links, true
}

// cfpFields are the form fields in form order: the only names an error
// redirect may carry.
var cfpFields = []string{"title", "format", "level", "track", "abstract", "notes", "name", "email", "bio", "links", "consent"}

// cleanProposal reads the form fields title, abstract, format, level, track,
// notes, name, email, bio, links and consent. bad names, in form order, the
// fields that are invalid, and is empty when the post is valid: a required
// field is empty, a value is over its cap, format, level or track is not in a
// non-empty settings list, a link is not an http(s) URL, the email is not one
// plain address or (for a new proposal) consent is missing. With forEdit the
// email is not read (it is not editable) and consent is not asked again.
func cleanProposal(v url.Values, s settings, forEdit bool) (in proposalInput, bad []string) {
	failed := map[string]bool{}
	take := func(dst *string, key string, max int, required bool, get func(url.Values, string, int, bool) (string, bool)) {
		var good bool
		if *dst, good = get(v, key, max, required); !good {
			failed[key] = true
		}
	}
	take(&in.Title, "title", maxTitle, true, field)
	take(&in.Abstract, "abstract", maxAbstract, true, textField)
	take(&in.Notes, "notes", maxNotes, false, textField)
	take(&in.Name, "name", maxName, true, field)
	take(&in.Bio, "bio", maxBio, false, textField)

	formats := make([]string, len(s.Formats))
	for i, f := range s.Formats {
		formats[i] = f.Name
	}
	tracks := make([]string, len(s.Tracks))
	for i, t := range s.Tracks {
		tracks[i] = t.Name
	}
	for _, c := range []struct {
		dst  *string
		key  string
		list []string
	}{{&in.Format, "format", formats}, {&in.Level, "level", s.Levels}, {&in.Track, "track", tracks}} {
		name, good := pick(c.list, singleLine(v.Get(c.key)))
		if !good {
			failed[c.key] = true
		}
		*c.dst = name
	}

	var good bool
	if in.Links, good = cleanLinks(v.Get("links")); !good {
		failed["links"] = true
	}
	if !forEdit {
		var email string
		if email, good = field(v, "email", maxEmail, true); !good {
			failed["email"] = true
		}
		in.Email = strings.ToLower(email)
		if !plainEmail(in.Email) {
			failed["email"] = true
		}
		if strings.TrimSpace(v.Get("consent")) == "" {
			failed["consent"] = true
		}
	}
	for _, f := range cfpFields {
		if failed[f] {
			bad = append(bad, f)
		}
	}
	return in, bad
}

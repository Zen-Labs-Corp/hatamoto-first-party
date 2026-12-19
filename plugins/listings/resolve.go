package main

import (
	"net/url"
	"slices"
	"strings"
	"unicode"

	"hatamoto.dev/sdk"
)

const (
	contactEmailAttr = "email"
	maxSourcePath    = 512
	maxRefID         = 64
)

// entryRef is the part of an entry an enquiry needs: the card, the link and
// the contact reference.
type entryRef struct {
	ID         string         `json:"id"`
	SchemaSlug string         `json:"schema_slug"`
	Name       string         `json:"name"`
	Status     string         `json:"status"`
	URL        string         `json:"url"`
	Attributes map[string]any `json:"attributes"`
}

// normPath turns a client-supplied source_path into a site path, or false. Only
// the path of a full URL is kept: the lookup is always on this site. Query and
// fragment are dropped; control characters, spaces, backslashes, empty and dot
// segments are refused. The front page is no entry.
func normPath(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxSourcePath {
		return "", false
	}
	if strings.HasPrefix(raw, "//") || strings.Contains(raw, ":") {
		u, err := url.Parse(raw)
		if err != nil {
			return "", false
		}
		raw = u.Path
	} else if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i]
	}
	p, err := url.PathUnescape(raw)
	if err != nil || !strings.HasPrefix(p, "/") || strings.ContainsAny(p, " \\") || strings.Contains(p, "//") {
		return "", false
	}
	for _, r := range p {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	p = strings.TrimSuffix(p, "/")
	if p == "" {
		return "", false
	}
	for _, seg := range strings.Split(p[1:], "/") {
		if seg == "." || seg == ".." {
			return "", false
		}
	}
	return p, true
}

// resolveEntry returns the published entry of a configured content type that
// lives at sourcePath, or nil.
func resolveEntry(s settings, sourcePath string) *entryRef {
	p, ok := normPath(sourcePath)
	if !ok {
		return nil
	}
	var e entryRef
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": p}, &e); err != nil {
		return nil
	}
	if e.ID == "" || !s.accepts(e.SchemaSlug) || e.Status != "published" {
		return nil
	}
	return &e
}

// contactOf returns the id and address of the published contact person an
// entry references, or ("", ""). The reference is an array whose first item is
// an id; a plain string, an object or a number is no reference. The contact's
// content type is not compared by name: published with a valid address is the
// gate.
func contactOf(s settings, e *entryRef) (string, string) {
	var id string
	switch refs := e.Attributes[s.attr("contact_attr")].(type) {
	case []any:
		if len(refs) > 0 {
			id, _ = refs[0].(string)
		}
	case []string:
		if len(refs) > 0 {
			id = refs[0]
		}
	}
	if id == "" || len(id) > maxRefID {
		return "", ""
	}
	var c entryRef
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &c); err != nil || c.Status != "published" {
		return "", ""
	}
	email, _ := c.Attributes[contactEmailAttr].(string)
	if !validEmail(email) {
		return "", ""
	}
	return id, email
}

// route is the staff recipients of one enquiry. Kind is submitter,
// contributors, contact, owner or none; Managers is set for contributors and
// holds the managers other than the submitter for a submitter.
type route struct {
	Kind        string
	To          string
	ContactID   string
	EntityID    string
	SubmitterID int64
	Managers    []string
}

// reportKind is the enquiry kind of a report about an entry; it never goes to
// the entry's managers.
const reportKind = "report"

// appliesElsewhere reports an entry that takes its responses on another site:
// an apply_mode role value other than on_site (contract section 27). Such an
// entry gets no response through this site.
func appliesElsewhere(e *entryRef) bool {
	m, ok := e.Attributes["apply_mode"].(string)
	return ok && strings.TrimSpace(m) != "" && m != "on_site"
}

// routeFor decides who is mailed. The submitter of a posted entry comes first,
// then the verified managers of the entry (neither for a report), then its
// contact person, then the site owner. An entry that takes responses on
// another site skips the submitter, the managers and the contact for anything
// but a report, so the enquiry goes to the owner and no response row is
// written. It
// takes no submission fields: a recipient never comes from what the enquirer
// typed. A failed submitter or managers read falls through, so the enquiry
// still reaches someone.
func routeFor(s settings, sourcePath, kind string) (route, *entryRef) {
	e := resolveEntry(s, sourcePath)
	rt := route{Kind: "owner", To: s.OwnerEmail}
	if e != nil {
		rt.EntityID = e.ID
		away := kind != reportKind && appliesElsewhere(e)
		if kind != reportKind && !away {
			if sub, err := submitterOf(e.ID); err == nil && sub != nil {
				managers, _ := managersOf(e.ID)
				managers = slices.DeleteFunc(managers, func(m string) bool { return strings.EqualFold(m, sub.Email) })
				return route{Kind: "submitter", To: sub.Email, SubmitterID: sub.ID, EntityID: e.ID, Managers: managers}, e
			}
			if m, err := managersOf(e.ID); err == nil && len(m) > 0 {
				return route{Kind: "contributors", Managers: m, EntityID: e.ID}, e
			}
		}
		if id, email := contactOf(s, e); id != "" && !away {
			return route{Kind: "contact", To: email, ContactID: id, EntityID: e.ID}, e
		}
	}
	if rt.To == "" {
		rt.Kind = "none"
	}
	return rt, e
}

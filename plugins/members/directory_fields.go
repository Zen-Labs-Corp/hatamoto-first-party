package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// directoryField is one detail a listing can carry (plugin.json directory_fields).
type directoryField struct {
	Key        string   `json:"key"`
	Label      string   `json:"label"`
	Kind       string   `json:"kind"`
	Options    []string `json:"options"`
	Visibility string   `json:"visibility"`
	Filter     bool     `json:"filter"`

	// Scope "" is a listing field. "payer" and "each_person" make it a
	// registration question: asked once per membership or for every person,
	// never part of a listing. OfficeOnly questions are answered by the
	// office; Sensitive answers are sealed.
	Scope      string `json:"scope"`
	OfficeOnly bool   `json:"office_only"`
	Sensitive  bool   `json:"sensitive"`
}

// Scopes of a registration question; the empty scope is a listing field.
const (
	scopePayer      = "payer"
	scopeEachPerson = "each_person"
)

// maxDirectoryFields is how many fields a listing can carry.
const maxDirectoryFields = 16

var (
	directoryFieldKeyRe = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)
	directoryKinds      = []string{"text", "long_text", "url", "email", "phone", "select", "multi_select"}
)

// dirFields is the effective field list: what the owner wrote, cleaned.
type dirFields struct {
	All      []directoryField
	F1, F2   *directoryField // the filter slots, in list order
	Problems []string        // plain sentences for the Fields tab
}

// normaliseFields drops fields with a bad or repeated key or an unknown kind,
// keeps at most 16, and honours filter on the first two public fields that
// ask for it. It never fails: every problem becomes a sentence.
func normaliseFields(in []directoryField) dirFields {
	var d dirFields
	seen := map[string]bool{}
	filters := 0
	for i, f := range in {
		label := strings.TrimSpace(f.Label)
		switch {
		case len(d.All) >= maxDirectoryFields:
			d.Problems = append(d.Problems, fmt.Sprintf("Only %d fields are used, the rest are ignored from entry %d.", maxDirectoryFields, i+1))
			return d.slots()
		case !directoryFieldKeyRe.MatchString(f.Key):
			d.Problems = append(d.Problems, fmt.Sprintf("Entry %d has no valid key (lowercase letters, digits and underscore) and is ignored.", i+1))
			continue
		case seen[f.Key]:
			d.Problems = append(d.Problems, fmt.Sprintf("The key %q is used twice; the second one is ignored.", f.Key))
			continue
		case !slices.Contains(directoryKinds, f.Kind):
			d.Problems = append(d.Problems, fmt.Sprintf("The field %q has an unknown kind and is ignored.", f.Key))
			continue
		case f.Scope != "" && f.Scope != scopePayer && f.Scope != scopeEachPerson:
			d.Problems = append(d.Problems, fmt.Sprintf("The field %q has an unknown scope and is ignored.", f.Key))
			continue
		}
		seen[f.Key] = true
		if label == "" {
			label = f.Key
		}
		if len([]rune(label)) > 80 {
			label = string([]rune(label)[:80])
		}
		f.Label = label
		if f.Visibility != "members" {
			f.Visibility = "public"
		}
		f.Options = cleanOptions(f)
		if f.Scope == "" && (f.Sensitive || f.OfficeOnly) {
			d.Problems = append(d.Problems, fmt.Sprintf("Sensitive and office only apply to registration questions, not to the listing field %s.", f.Label))
			f.Sensitive, f.OfficeOnly = false, false
		}
		if f.Scope == scopePayer && f.OfficeOnly {
			d.Problems = append(d.Problems, fmt.Sprintf("Office only does not apply to a question asked once per membership, nobody could answer it: %s.", f.Label))
			f.OfficeOnly = false
		}
		switch {
		case !f.Filter:
		case f.Scope != "":
			d.Problems = append(d.Problems, fmt.Sprintf("A filter on a registration question is ignored: %s.", f.Label))
			f.Filter = false
		case f.Visibility == "members":
			d.Problems = append(d.Problems, fmt.Sprintf("A filter on a members-only field is ignored: %s.", f.Label))
			f.Filter = false
		case filters >= 2:
			d.Problems = append(d.Problems, fmt.Sprintf("A third filter field is ignored: %s.", f.Label))
			f.Filter = false
		default:
			filters++
		}
		d.All = append(d.All, f)
	}
	return d.slots()
}

// listing is the fields of the member listing, in list order: those with no scope.
func (d dirFields) listing() []directoryField {
	var out []directoryField
	for _, f := range d.All {
		if f.Scope == "" {
			out = append(out, f)
		}
	}
	return out
}

// registration is the registration questions of one scope, in list order.
func (d dirFields) registration(scope string) []directoryField {
	var out []directoryField
	for _, f := range d.All {
		if scope != "" && f.Scope == scope {
			out = append(out, f)
		}
	}
	return out
}

// slots points F1 and F2 at the first two fields that filter.
func (d dirFields) slots() dirFields {
	var got []*directoryField
	for i := range d.All {
		if d.All[i].Filter {
			got = append(got, &d.All[i])
		}
	}
	if len(got) > 0 {
		d.F1 = got[0]
	}
	if len(got) > 1 {
		d.F2 = got[1]
	}
	return d
}

// cleanOptions keeps the options of a select field: trimmed, not empty, not
// repeated, at most 50 of at most 80 characters.
func cleanOptions(f directoryField) []string {
	if f.Kind != "select" && f.Kind != "multi_select" {
		return nil
	}
	var out []string
	for _, o := range f.Options {
		o = strings.TrimSpace(o)
		if o == "" || slices.Contains(out, o) || len(out) >= 50 {
			continue
		}
		if len([]rune(o)) > 80 {
			o = string([]rune(o)[:80])
		}
		out = append(out, o)
	}
	return out
}

// visibleKeys are the field keys a viewer may read: the public ones, the
// members-only ones for a member on a current plan, and never an email or a
// phone number for an anonymous visitor.
func (d dirFields) visibleKeys(current, anonymous bool) []string {
	keys := []string{}
	for _, f := range d.listing() {
		if f.Visibility == "members" && !current {
			continue
		}
		if anonymous && (f.Kind == "email" || f.Kind == "phone") {
			continue
		}
		keys = append(keys, f.Key)
	}
	return keys
}

// suggestedFields is the set the Fields tab offers to copy into Settings.
var suggestedFields = []directoryField{
	{Key: "sector", Label: "Sector", Kind: "select", Visibility: "public", Filter: true},
	{Key: "region", Label: "Region", Kind: "select", Visibility: "public", Filter: true},
	{Key: "website", Label: "Website", Kind: "url", Visibility: "public"},
	{Key: "phone", Label: "Phone", Kind: "phone", Visibility: "members"},
	{Key: "email", Label: "Email", Kind: "email", Visibility: "members"},
	{Key: "contacts", Label: "Contacts", Kind: "long_text", Visibility: "members"},
}

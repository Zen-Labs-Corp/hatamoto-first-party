package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// A form definition is the JSON stored in pti_form_versions.definition.
// Marshalling uses omitempty, so a definition read back is equal to the one
// that was sent.

// maxDefinitionBytes is the largest definition JSON accepted.
const maxDefinitionBytes = 256 << 10

// Limits of a definition.
const (
	maxSteps          = 12
	maxFieldsPerStep  = 40
	maxTitleRunes     = 120
	maxLabelRunes     = 300
	maxHelpRunes      = 600
	maxOptionRunes    = 120
	maxBucketRunes    = 60
	minOptions        = 2
	maxOptions        = 30
	minBuckets        = 2
	maxBuckets        = 11
	definitionVersion = 1
)

type definition struct {
	Version int        `json:"version"`
	Steps   []formStep `json:"steps"`
}

type formStep struct {
	Title        string  `json:"title"`
	GuardianOnly bool    `json:"guardian_only,omitempty"`
	Fields       []field `json:"fields"`
}

type field struct {
	Type        string   `json:"type"`
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Help        string   `json:"help,omitempty"`
	Required    bool     `json:"required,omitempty"`
	FlagIf      string   `json:"flag_if,omitempty"`
	Options     []string `json:"options,omitempty"`
	MoreOn      string   `json:"more_on,omitempty"`
	Buckets     []string `json:"buckets,omitempty"`
	Text        string   `json:"text,omitempty"`
	TextVersion int      `json:"text_version,omitempty"`
}

// fieldTypes lists the 13 field types in the order of the contract.
var fieldTypes = []string{
	typeText, typeTextarea, typeChoice, typeMulti, typeYesNo, typeDate, typeNumber,
	typePhone, typeEmail, typeAddress, typeScale, typeConsent, typeSignature,
}

var (
	fieldKeyRe   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	consentKeyRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)
)

// decodeDefinition reads a definition: no unknown key, no trailing data, at
// most 256 KiB.
func decodeDefinition(raw []byte) (definition, error) {
	var d definition
	if len(raw) > maxDefinitionBytes {
		return d, errors.New("The form is too large.")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return definition{}, errors.New("The form could not be read: " + err.Error())
	}
	if _, err := dec.Token(); err != io.EOF {
		return definition{}, errors.New("The form could not be read: unexpected data after it.")
	}
	return d, nil
}

// propsOf lists the optional properties a field uses, by name.
func propsOf(f field) []string {
	var p []string
	if f.FlagIf != "" {
		p = append(p, "flag_if")
	}
	if len(f.Options) > 0 {
		p = append(p, "options")
	}
	if f.MoreOn != "" {
		p = append(p, "more_on")
	}
	if len(f.Buckets) > 0 {
		p = append(p, "buckets")
	}
	if f.Text != "" {
		p = append(p, "text")
	}
	return p
}

// allowedProps is what each type may carry beyond type, key, label, help and
// required. text_version is handled apart: only a publish sets it.
func allowedProps(t string) []string {
	switch t {
	case typeChoice, typeMulti:
		return []string{"options", "flag_if"}
	case typeYesNo:
		return []string{"more_on", "flag_if"}
	case typeScale:
		return []string{"buckets", "flag_if"}
	case typeConsent:
		return []string{"text"}
	}
	return nil
}

// validateDefinition returns friendly messages with the step and question
// position; none means the definition is fine. publish adds the rules for a
// form that goes live. allowPinned accepts text_version (a published
// definition); a draft sent by the owner never carries one.
func validateDefinition(d definition, publish, allowPinned bool) []string {
	var msgs []string
	add := func(format string, a ...any) { msgs = append(msgs, fmt.Sprintf(format, a...)) }
	if d.Version != definitionVersion {
		add("The form version must be %d.", definitionVersion)
	}
	if n := len(d.Steps); n < 1 || n > maxSteps {
		add("A form has 1 to %d steps.", maxSteps)
	}
	keys := map[string]bool{}
	total := 0
	for i, s := range d.Steps {
		if !runesBetween(s.Title, 1, maxTitleRunes) {
			add("Step %d: the title needs 1 to %d characters.", i+1, maxTitleRunes)
		}
		if len(s.Fields) > maxFieldsPerStep {
			add("Step %d: at most %d questions.", i+1, maxFieldsPerStep)
		}
		total += len(s.Fields)
		for j, f := range s.Fields {
			where := fmt.Sprintf("Step %d, question %d", i+1, j+1)
			for _, m := range validateField(f, keys, allowPinned) {
				add("%s: %s", where, m)
			}
		}
	}
	if publish && total < 1 {
		add("Add at least one question before publishing.")
	}
	return msgs
}

// validateField checks one field; keys collects the keys seen in the form.
func validateField(f field, keys map[string]bool, allowPinned bool) []string {
	var msgs []string
	add := func(format string, a ...any) { msgs = append(msgs, fmt.Sprintf(format, a...)) }
	if !slices.Contains(fieldTypes, f.Type) {
		add("the type is not known.")
		return msgs
	}
	switch {
	case !fieldKeyRe.MatchString(f.Key):
		add("the key must be lower-case letters, digits and _, starting with a letter (at most 40).")
	case keys[f.Key]:
		add("the key %q is used twice.", f.Key)
	}
	keys[f.Key] = true
	if !runesBetween(f.Label, 1, maxLabelRunes) {
		add("the label needs 1 to %d characters.", maxLabelRunes)
	}
	if utf8.RuneCountInString(f.Help) > maxHelpRunes {
		add("the help text is longer than %d characters.", maxHelpRunes)
	}
	allowed := allowedProps(f.Type)
	for _, p := range propsOf(f) {
		if !slices.Contains(allowed, p) {
			add("%s is not used by %s.", p, f.Type)
		}
	}
	if f.TextVersion != 0 && (!allowPinned || f.Type != typeConsent) {
		add("text_version is set when the form is published.")
	}
	switch f.Type {
	case typeChoice, typeMulti:
		msgs = append(msgs, validateList("options", f.Options, minOptions, maxOptions, maxOptionRunes, f.FlagIf)...)
	case typeScale:
		msgs = append(msgs, validateList("buckets", f.Buckets, minBuckets, maxBuckets, maxBucketRunes, f.FlagIf)...)
	case typeYesNo:
		if f.FlagIf != "" && f.FlagIf != "yes" && f.FlagIf != "no" {
			add("flag_if must be yes or no.")
		}
		if !slices.Contains([]string{"", "yes", "no", "none"}, f.MoreOn) {
			add("more_on must be yes, no or none.")
		}
	case typeConsent:
		if !consentKeyRe.MatchString(f.Text) {
			add("a consent question needs the key of a consent text.")
		}
	}
	return msgs
}

// validateList checks options or buckets and that flagIf names one of them.
func validateList(name string, items []string, lo, hi, maxRunes int, flagIf string) []string {
	var msgs []string
	if len(items) < lo || len(items) > hi {
		return []string{fmt.Sprintf("%s needs %d to %d entries.", name, lo, hi)}
	}
	seen := map[string]bool{}
	for _, it := range items {
		switch {
		case !runesBetween(it, 1, maxRunes):
			msgs = append(msgs, fmt.Sprintf("each of %s needs 1 to %d characters.", name, maxRunes))
		case seen[it]:
			msgs = append(msgs, fmt.Sprintf("%s has %q twice.", name, it))
		}
		seen[it] = true
	}
	if flagIf != "" && !seen[flagIf] {
		msgs = append(msgs, "flag_if must be one of "+name+".")
	}
	return msgs
}

// runesBetween reports whether the trimmed s has lo..hi characters.
func runesBetween(s string, lo, hi int) bool {
	n := utf8.RuneCountInString(s)
	return strings.TrimSpace(s) != "" && n >= lo && n <= hi
}

// copyDefinition copies the steps and fields so a caller can change them.
func copyDefinition(d definition) definition {
	out := definition{Version: d.Version, Steps: make([]formStep, len(d.Steps))}
	for i, s := range d.Steps {
		s.Fields = slices.Clone(s.Fields)
		out.Steps[i] = s
	}
	return out
}

// pinConsents sets text_version on every consent field to the latest version
// of its text. A key without a text gives a message. d is not changed.
func pinConsents(d definition, latest map[string]int) (definition, []string) {
	out := copyDefinition(d)
	var msgs []string
	for i := range out.Steps {
		for j := range out.Steps[i].Fields {
			f := &out.Steps[i].Fields[j]
			if f.Type != typeConsent {
				continue
			}
			v, ok := latest[f.Text]
			if !ok || v < 1 {
				msgs = append(msgs, fmt.Sprintf("Step %d, question %d: there is no consent text %q.", i+1, j+1, f.Text))
				continue
			}
			f.TextVersion = v
		}
	}
	return out, msgs
}

// stripPins returns d without the pinned text versions (for a copy).
func stripPins(d definition) definition {
	out := copyDefinition(d)
	for i := range out.Steps {
		for j := range out.Steps[i].Fields {
			out.Steps[i].Fields[j].TextVersion = 0
		}
	}
	return out
}

// consentKeys lists the consent text keys a definition uses, once each, in
// order of appearance.
func consentKeys(d definition) []string {
	keys := []string{}
	for _, s := range d.Steps {
		for _, f := range s.Fields {
			if f.Type == typeConsent && f.Text != "" && !slices.Contains(keys, f.Text) {
				keys = append(keys, f.Text)
			}
		}
	}
	return keys
}

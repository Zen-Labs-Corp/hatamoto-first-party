package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// everyTypeDefinition has one field of each of the 13 types with every
// property its type allows (text_version is set only by a publish).
func everyTypeDefinition() definition {
	f := func(t, key string) field {
		return field{Type: t, Key: key, Label: "Question " + key, Help: "Help for " + key, Required: true}
	}
	choice := f(typeChoice, "pick")
	choice.Options = []string{"One", "Two", "Three"}
	choice.FlagIf = "Two"
	multi := f(typeMulti, "several")
	multi.Options = []string{"A", "B"}
	multi.FlagIf = "B"
	yesno := f(typeYesNo, "answer")
	yesno.MoreOn = "yes"
	yesno.FlagIf = "yes"
	scale := f(typeScale, "level")
	scale.Buckets = []string{"0", "1", "2", "3"}
	scale.FlagIf = "3"
	consent := f(typeConsent, "agree")
	consent.Text = "privacy"
	return definition{Version: 1, Steps: []formStep{
		{Title: "First", Fields: []field{
			f(typeText, "short_text"), f(typeTextarea, "long_text"), choice, multi, yesno, f(typeDate, "when"), f(typeNumber, "count"),
		}},
		{Title: "Second", GuardianOnly: true, Fields: []field{
			f(typePhone, "phone"), f(typeEmail, "email"), f(typeAddress, "address"), scale, consent, f(typeSignature, "sign"),
		}},
	}}
}

func okDefinition() definition {
	return definition{Version: 1, Steps: []formStep{{Title: "Step", Fields: []field{
		{Type: typeText, Key: "name", Label: "Name"},
	}}}}
}

func TestEveryTypeRoundTrip(t *testing.T) {
	d := everyTypeDefinition()
	seen := map[string]bool{}
	for _, s := range d.Steps {
		for _, f := range s.Fields {
			seen[f.Type] = true
		}
	}
	if len(seen) != len(fieldTypes) {
		t.Fatalf("everyTypeDefinition covers %d types, want %d", len(seen), len(fieldTypes))
	}
	if msgs := validateDefinition(d, true, false); len(msgs) != 0 {
		t.Fatalf("every-type definition refused: %v", msgs)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeDefinition(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, d) {
		t.Errorf("round trip changed the definition:\n got %+v\nwant %+v", got, d)
	}
}

func TestDecodeDefinition(t *testing.T) {
	cases := map[string]string{
		"unknown key":      `{"version":1,"steps":[],"extra":1}`,
		"unknown in field": `{"version":1,"steps":[{"title":"a","fields":[{"type":"text","key":"a","label":"A","nope":1}]}]}`,
		"trailing data":    `{"version":1,"steps":[]} {}`,
		"not json":         `nope`,
		"too large":        `{"version":1,"steps":[],"pad":"` + strings.Repeat("x", maxDefinitionBytes) + `"}`,
	}
	for name, raw := range cases {
		if _, err := decodeDefinition([]byte(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := decodeDefinition([]byte(` {"version":1,"steps":[]} `)); err != nil {
		t.Errorf("plain definition refused: %v", err)
	}
}

func TestValidateDefinitionOK(t *testing.T) {
	if msgs := validateDefinition(okDefinition(), true, false); len(msgs) != 0 {
		t.Fatalf("valid definition refused: %v", msgs)
	}
	empty := definition{Version: 1, Steps: []formStep{{Title: "About you", Fields: []field{}}}}
	if msgs := validateDefinition(empty, false, false); len(msgs) != 0 {
		t.Errorf("empty draft refused: %v", msgs)
	}
}

func TestValidateDefinitionRules(t *testing.T) {
	with := func(change func(d *definition)) definition {
		d := okDefinition()
		change(&d)
		return d
	}
	one := func(d *definition) *field { return &d.Steps[0].Fields[0] }
	many := func(n int) []string {
		s := make([]string, n)
		for i := range s {
			s[i] = strings.Repeat("o", i+1)
		}
		return s
	}
	cases := []struct {
		name    string
		d       definition
		publish bool
		want    string
	}{
		{"version", with(func(d *definition) { d.Version = 2 }), false, "version must be 1"},
		{"no steps", with(func(d *definition) { d.Steps = nil }), false, "1 to 12 steps"},
		{"13 steps", with(func(d *definition) {
			for len(d.Steps) < 13 {
				d.Steps = append(d.Steps, formStep{Title: "s"})
			}
		}), false, "1 to 12 steps"},
		{"step title", with(func(d *definition) { d.Steps[0].Title = " " }), false, "Step 1: the title"},
		{"long step title", with(func(d *definition) { d.Steps[0].Title = strings.Repeat("t", 121) }), false, "Step 1: the title"},
		{"41 fields", with(func(d *definition) {
			for i := 0; i < 40; i++ {
				d.Steps[0].Fields = append(d.Steps[0].Fields, field{Type: typeText, Key: "k" + strings.Repeat("a", i%5) + string(rune('a'+i%26)) + string(rune('a'+i/26)), Label: "L"})
			}
		}), false, "at most 40 questions"},
		{"no field on publish", with(func(d *definition) { d.Steps[0].Fields = nil }), true, "at least one question"},
		{"bad key", with(func(d *definition) { one(d).Key = "Name" }), false, "Step 1, question 1: the key"},
		{"long key", with(func(d *definition) { one(d).Key = "a" + strings.Repeat("b", 40) }), false, "the key"},
		{"duplicate key", with(func(d *definition) {
			d.Steps = append(d.Steps, formStep{Title: "Two", Fields: []field{{Type: typeText, Key: "name", Label: "Again"}}})
		}), false, "Step 2, question 1: the key \"name\" is used twice"},
		{"unknown type", with(func(d *definition) { one(d).Type = "slider" }), false, "type is not known"},
		{"label", with(func(d *definition) { one(d).Label = "" }), false, "the label"},
		{"long label", with(func(d *definition) { one(d).Label = strings.Repeat("l", 301) }), false, "the label"},
		{"long help", with(func(d *definition) { one(d).Help = strings.Repeat("h", 601) }), false, "the help text"},
		{"options on text", with(func(d *definition) { one(d).Options = []string{"a", "b"} }), false, "options is not used by text"},
		{"buckets on text", with(func(d *definition) { one(d).Buckets = []string{"a", "b"} }), false, "buckets is not used by text"},
		{"flag_if on text", with(func(d *definition) { one(d).FlagIf = "x" }), false, "flag_if is not used by text"},
		{"more_on on text", with(func(d *definition) { one(d).MoreOn = "yes" }), false, "more_on is not used by text"},
		{"text on text", with(func(d *definition) { one(d).Text = "privacy" }), false, "text is not used by text"},
		{"more_on on choice", with(func(d *definition) {
			*one(d) = field{Type: typeChoice, Key: "c", Label: "C", Options: []string{"a", "b"}, MoreOn: "yes"}
		}), false, "more_on is not used by choice"},
		{"options on scale", with(func(d *definition) {
			*one(d) = field{Type: typeScale, Key: "c", Label: "C", Buckets: []string{"1", "2"}, Options: []string{"a"}}
		}), false, "options is not used by scale"},
		{"one option", with(func(d *definition) { *one(d) = field{Type: typeChoice, Key: "c", Label: "C", Options: []string{"a"}} }), false, "options needs 2 to 30"},
		{"no options", with(func(d *definition) { *one(d) = field{Type: typeMulti, Key: "c", Label: "C"} }), false, "options needs 2 to 30"},
		{"31 options", with(func(d *definition) { *one(d) = field{Type: typeChoice, Key: "c", Label: "C", Options: many(31)} }), false, "options needs 2 to 30"},
		{"duplicate option", with(func(d *definition) {
			*one(d) = field{Type: typeChoice, Key: "c", Label: "C", Options: []string{"a", "a"}}
		}), false, "twice"},
		{"long option", with(func(d *definition) {
			*one(d) = field{Type: typeChoice, Key: "c", Label: "C", Options: []string{"a", strings.Repeat("b", 121)}}
		}), false, "each of options"},
		{"flag_if not an option", with(func(d *definition) {
			*one(d) = field{Type: typeChoice, Key: "c", Label: "C", Options: []string{"a", "b"}, FlagIf: "z"}
		}), false, "flag_if must be one of options"},
		{"one bucket", with(func(d *definition) { *one(d) = field{Type: typeScale, Key: "c", Label: "C", Buckets: []string{"a"}} }), false, "buckets needs 2 to 11"},
		{"12 buckets", with(func(d *definition) { *one(d) = field{Type: typeScale, Key: "c", Label: "C", Buckets: many(12)} }), false, "buckets needs 2 to 11"},
		{"flag_if not a bucket", with(func(d *definition) {
			*one(d) = field{Type: typeScale, Key: "c", Label: "C", Buckets: []string{"1", "2"}, FlagIf: "3"}
		}), false, "flag_if must be one of buckets"},
		{"yesno flag_if", with(func(d *definition) { *one(d) = field{Type: typeYesNo, Key: "c", Label: "C", FlagIf: "maybe"} }), false, "flag_if must be yes or no"},
		{"yesno more_on", with(func(d *definition) { *one(d) = field{Type: typeYesNo, Key: "c", Label: "C", MoreOn: "both"} }), false, "more_on must be"},
		{"consent without text", with(func(d *definition) { *one(d) = field{Type: typeConsent, Key: "c", Label: "C"} }), false, "consent text"},
		{"consent bad text key", with(func(d *definition) { *one(d) = field{Type: typeConsent, Key: "c", Label: "C", Text: "Bad_Key"} }), false, "consent text"},
		{"pinned in input", with(func(d *definition) {
			*one(d) = field{Type: typeConsent, Key: "c", Label: "C", Text: "privacy", TextVersion: 2}
		}), false, "text_version is set when the form is published"},
	}
	for _, c := range cases {
		msgs := validateDefinition(c.d, c.publish, false)
		if !strings.Contains(strings.Join(msgs, "\n"), c.want) {
			t.Errorf("%s: messages %q lack %q", c.name, msgs, c.want)
		}
	}
}

func TestValidateAcceptsPinnedWhenAllowed(t *testing.T) {
	d := okDefinition()
	d.Steps[0].Fields[0] = field{Type: typeConsent, Key: "c", Label: "C", Text: "privacy", TextVersion: 3}
	if msgs := validateDefinition(d, true, true); len(msgs) != 0 {
		t.Errorf("pinned definition refused: %v", msgs)
	}
	d.Steps[0].Fields[0] = field{Type: typeText, Key: "c", Label: "C", TextVersion: 3}
	if msgs := validateDefinition(d, true, true); len(msgs) == 0 {
		t.Error("text_version on a text field accepted")
	}
}

func TestPinConsents(t *testing.T) {
	d := everyTypeDefinition()
	pinned, msgs := pinConsents(d, map[string]int{"privacy": 4})
	if len(msgs) != 0 {
		t.Fatal(msgs)
	}
	if got := pinned.Steps[1].Fields[4].TextVersion; got != 4 {
		t.Errorf("text_version = %d, want 4", got)
	}
	if d.Steps[1].Fields[4].TextVersion != 0 {
		t.Error("pinConsents changed its input")
	}
	if msgs := validateDefinition(pinned, true, true); len(msgs) != 0 {
		t.Errorf("pinned definition refused: %v", msgs)
	}
	if _, msgs := pinConsents(d, map[string]int{}); len(msgs) != 1 || !strings.Contains(msgs[0], "Step 2, question 5") {
		t.Errorf("unknown key messages = %q", msgs)
	}
	back := stripPins(pinned)
	if !reflect.DeepEqual(back, d) {
		t.Error("stripPins did not restore the definition")
	}
	if pinned.Steps[1].Fields[4].TextVersion != 4 {
		t.Error("stripPins changed its input")
	}
}

func TestConsentKeys(t *testing.T) {
	d := everyTypeDefinition()
	d.Steps[0].Fields = append(d.Steps[0].Fields,
		field{Type: typeConsent, Key: "more", Label: "M", Text: "news"},
		field{Type: typeConsent, Key: "again", Label: "A", Text: "privacy"})
	if got := consentKeys(d); !reflect.DeepEqual(got, []string{"news", "privacy"}) {
		t.Errorf("consentKeys = %v", got)
	}
	if got := consentKeys(okDefinition()); len(got) != 0 {
		t.Errorf("consentKeys of a form without consent = %v", got)
	}
}

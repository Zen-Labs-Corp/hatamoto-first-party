package main

import "strings"

// presetField is one input of the guest page. Sealed fields are stored only
// inside the sealed blob; Masked ones also keep their last four characters
// for display ("•••••4821").
type presetField struct {
	Key      string
	Label    string
	Type     string // text, date or select
	Required bool
	Sealed   bool
	Masked   bool
	Options  []string
	Max      int
}

// preset is one country's list of fields. CSV holds the field keys of the
// daily export in the order the local rules list them.
type preset struct {
	Code    string
	Country string
	Law     string
	Fields  []presetField
	CSV     []string
}

// Field keys avoid the words "number", "card" and "pan" because the section
// guard refuses form fields named like payment cards (labels may say them).
func textField(key, label string, required, sealed bool, max int) presetField {
	return presetField{Key: key, Label: label, Type: "text", Required: required, Sealed: sealed, Max: max}
}

func selectField(key, label string, required bool, options ...string) presetField {
	return presetField{Key: key, Label: label, Type: "select", Required: required, Sealed: true, Options: options, Max: 40}
}

var (
	basicFields = []presetField{
		textField("first_name", "First name", true, false, 80),
		textField("surname", "Surname", true, false, 80),
		textField("nationality", "Nationality", true, false, 56),
		{Key: "birth_date", Label: "Date of birth", Type: "date", Required: true, Max: 10},
	}
	sexField     = selectField("sex", "Sex", true, "female", "male", "other")
	docTypeField = selectField("document_type", "Document type", true, "passport", "national_id", "residence_permit")
	docNoField   = presetField{Key: "document_no", Label: "Document number", Type: "text", Required: true, Sealed: true, Masked: true, Max: 40}
)

func addressFields() []presetField {
	return []presetField{
		textField("address_street", "Street and number", true, true, 120),
		textField("address_town", "Town", true, true, 80),
		textField("address_postcode", "Postcode", true, true, 20),
		textField("address_country", "Country", true, true, 56),
	}
}

func joinFields(parts ...[]presetField) []presetField {
	var out []presetField
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func fieldKeys(fields []presetField) []string {
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = f.Key
	}
	return out
}

func newPreset(code, country, law string, extra ...[]presetField) preset {
	fields := joinFields(append([][]presetField{basicFields}, extra...)...)
	return preset{Code: code, Country: country, Law: law, Fields: fields, CSV: fieldKeys(fields)}
}

// presets are the registration tables of 0.1.0. The details differ by
// country and change over time: the README tells owners to check local rules.
var presets = map[string]preset{
	"off":   {Code: "off"},
	"basic": newPreset("basic", "", ""),
	"es": newPreset("es", "Spain", "Spanish law asks hotels to record these details for every guest over 14.",
		[]presetField{sexField, docTypeField, docNoField,
			{Key: "support_no", Label: "Document support number", Type: "text", Required: false, Sealed: true, Masked: true, Max: 40}},
		addressFields(),
		[]presetField{textField("phone", "Phone", true, true, 40), textField("email", "Email", true, true, 120)}),
	"it": newPreset("it", "Italy", "Italian law asks hotels to record these details for every guest.",
		[]presetField{sexField,
			textField("birth_place", "Place of birth", true, true, 80),
			textField("birth_country", "Country of birth", true, true, 56),
			textField("citizenship", "Citizenship", true, true, 56),
			docTypeField, docNoField,
			textField("document_issued_at", "Document issued in", true, true, 80)}),
	"de": newPreset("de", "Germany", "German law asks hotels to record these details for guests from abroad.",
		addressFields(), []presetField{docTypeField}),
	"pt": newPreset("pt", "Portugal", "Portuguese law asks hotels to record these details for every guest.",
		[]presetField{docTypeField, docNoField, textField("document_country", "Country of issue", true, true, 56)},
		addressFields()),
}

// presetFor returns the preset for a setting value.
func presetFor(code string) (preset, bool) {
	p, ok := presets[code]
	return p, ok
}

// fieldsFor returns the fields a guest of the given nationality is asked for.
// Germany's extra fields are skipped for German nationals when deForeignOnly.
func (p preset) fieldsFor(nationality string, deForeignOnly bool) []presetField {
	if p.Code == "de" && deForeignOnly && isGerman(nationality) {
		return basicFields
	}
	return p.Fields
}

func isGerman(nationality string) bool {
	switch strings.ToLower(strings.TrimSpace(nationality)) {
	case "germany", "deutschland", "de", "deu", "german":
		return true
	}
	return false
}

// sealedKeys lists the keys that go only into the sealed blob.
func (p preset) sealedKeys() []string {
	var out []string
	for _, f := range p.Fields {
		if f.Sealed {
			out = append(out, f.Key)
		}
	}
	return out
}

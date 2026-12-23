package main

import (
	"bytes"
	"encoding/json"

	"hatamoto.dev/sdk"
)

// fieldMap names the form field that holds each part of a request. An empty
// role is not mapped.
type fieldMap struct {
	Name     string   `json:"name"`
	Email    string   `json:"email"`
	Phone    string   `json:"phone"`
	Postcode string   `json:"postcode"`
	Service  string   `json:"service"`
	Message  string   `json:"message"`
	Urgency  string   `json:"urgency"`
	Consent  string   `json:"consent"`
	Photos   []string `json:"photos"`
}

// requestForm is one watched form and its field mapping.
type requestForm struct {
	Form string   `json:"form"`
	Map  fieldMap `json:"map"`
}

// settings is the saved configuration of this part.
type settings struct {
	RequestForms           []requestForm
	NotifyEmail            string
	RetentionOpenMonths    int
	RetentionAcceptedYears int
}

// defaultRequestForms is the fallback of the request_forms setting; it equals
// the manifest default (the kit's form ids equal the roles).
var defaultRequestForms = []requestForm{
	{Form: "quote-request", Map: fieldMap{
		Name: "name", Email: "email", Phone: "phone", Postcode: "postcode",
		Service: "service", Message: "message", Urgency: "urgency", Consent: "consent",
		Photos: []string{"photo_1", "photo_2", "photo_3"},
	}},
	{Form: "callback", Map: fieldMap{Name: "name", Phone: "phone", Postcode: "postcode", Consent: "consent"}},
}

// loadSettings reads the settings. request_forms that is missing, null or not
// a list of objects falls back to the defaults; an explicit empty list turns
// intake off.
func loadSettings() (settings, error) {
	var raw struct {
		RequestForms           json.RawMessage `json:"request_forms"`
		NotifyEmail            string          `json:"notify_email"`
		RetentionOpenMonths    int             `json:"retention_open_months"`
		RetentionAcceptedYears int             `json:"retention_accepted_years"`
	}
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		return settings{}, err
	}
	s := settings{
		RequestForms:           decodeRequestForms(raw.RequestForms),
		NotifyEmail:            raw.NotifyEmail,
		RetentionOpenMonths:    raw.RetentionOpenMonths,
		RetentionAcceptedYears: raw.RetentionAcceptedYears,
	}
	if s.RetentionOpenMonths <= 0 {
		s.RetentionOpenMonths = 12
	}
	if s.RetentionAcceptedYears <= 0 {
		s.RetentionAcceptedYears = 6
	}
	return s, nil
}

func decodeRequestForms(raw json.RawMessage) []requestForm {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return defaultRequestForms
	}
	var items []map[string]json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return defaultRequestForms
	}
	forms := make([]requestForm, 0, len(items))
	for _, it := range items {
		if it == nil {
			return defaultRequestForms
		}
		var f requestForm
		b, _ := json.Marshal(it)
		if json.Unmarshal(b, &f) != nil {
			return defaultRequestForms
		}
		forms = append(forms, f)
	}
	return forms
}

// formFor returns the watched form with this slug; the first match wins.
func (s settings) formFor(slug string) (requestForm, bool) {
	for _, f := range s.RequestForms {
		if f.Form == slug && slug != "" {
			return f, true
		}
	}
	return requestForm{}, false
}

// mapped is the set of every field id a role uses, photos included.
func (m fieldMap) mapped() map[string]bool {
	set := map[string]bool{}
	for _, id := range append([]string{m.Name, m.Email, m.Phone, m.Postcode, m.Service, m.Message, m.Urgency, m.Consent}, m.Photos...) {
		if id != "" {
			set[id] = true
		}
	}
	return set
}

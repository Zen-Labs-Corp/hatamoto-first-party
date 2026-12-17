package main

import (
	"net/url"
	"strings"
	"testing"
)

// postBack is the form a browser sends when the manager changes nothing: every
// offered field with the value it shows. A text input loses line breaks.
func postBack(fields []map[string]any) url.Values {
	form := url.Values{}
	for _, f := range fields {
		name := f["name"].(string)
		switch f["kind"] {
		case "input":
			form.Set(name, strings.NewReplacer("\r", "", "\n", "").Replace(f["value"].(string)))
		case "lines":
			form[name] = f["lines"].([]string)
		case "refs":
			form[name] = []string{}
			for _, r := range f["refs"].([]map[string]any) {
				form.Add(name, r["id"].(string))
			}
		case "hours":
			for _, r := range f["hours"].([]map[string]any) {
				form.Set(r["opens_name"].(string), strOf(r["opens"]))
				form.Set(r["closes_name"].(string), strOf(r["closes"]))
				if c, _ := r["closed"].(bool); c {
					form.Set(r["closed_name"].(string), "1")
				}
			}
		}
	}
	return form
}

func strOf(v any) string {
	s, _ := v.(string)
	return s
}

func TestEditFormPostedBackUnchangedIsNoChange(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	long := strings.Repeat("x", maxSuggestLong+1)
	cases := []struct {
		name  string
		attrs string
		gone  []string // keys the form must not offer
	}{
		{"plain", `{"phone":"01234 567890","website":"https://example.com","summary":"Short","body":"One line","hours_note":"By appointment","features":["Parking","Wifi"],"categories":["` + id + `"],"hours":[{"day":"Monday","opens":"09:00","closes":"17:00"},{"day":"Sunday","closed":true}]}`, nil},
		{"multi-line body", `{"body":"Para1\n\nPara2","summary":"A\r\nB","phone":"01234 567890"}`, []string{"body", "summary"}},
		{"padded text", `{"body":"  spaced  ","hours_note":"\tTue\u00a0only "}`, nil},
		{"body over the cap", `{"body":"` + long + `"}`, []string{"body"}},
		{"note over the cap", `{"hours_note":"` + strings.Repeat("n", maxSuggestText+1) + `","price_range":"$$"}`, []string{"hours_note"}},
		{"short day keys", `{"hours":[{"day":"mon","opens":"09:00","closes":"17:00"},{"day":"sun","closed":true}]}`, nil},
		{"short day names", `{"hours":[{"day":"Mon","opens":"09:00","closes":"17:00"}]}`, []string{"hours"}},
		{"split shift", `{"hours":[{"day":"Monday","opens":"09:00","closes":"12:00"},{"day":"Monday","opens":"13:00","closes":"17:00"}]}`, []string{"hours"}},
		{"unsorted with closed false", `{"hours":[{"day":"Tuesday","opens":"09:00","closes":"17:00","closed":false},{"day":"Monday","opens":"08:00","closes":"16:00"}]}`, nil},
		{"four categories", `{"categories":["` + id + `","22222222-2222-4222-8222-222222222222","33333333-3333-4333-8333-333333333333","44444444-4444-4444-8444-444444444444"]}`, []string{"categories"}},
		{"twenty-one lines", `{"features":["` + strings.Join(strings.Split(strings.Repeat("f,", 21), ",")[:21], `","`) + `"]}`, []string{"features"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			attrs := map[string]any{}
			if err := jsonInto(c.attrs, &attrs); err != nil {
				t.Fatal(err)
			}
			newFakeHost(t) // answers the category name lookups
			s := settings{SuggestFields: suggestAllow}
			var fields []map[string]any
			offered := map[string]bool{}
			for _, k := range suggestKeys(s) {
				if f := editField(k, attrs[k]); f != nil {
					fields = append(fields, f)
					offered[k] = true
				}
			}
			for _, k := range c.gone {
				if offered[k] {
					t.Errorf("%s is offered but cannot survive the round trip", k)
				}
			}
			if got := readSuggestForm(s, postBack(fields), attrs); len(got) != 0 {
				t.Errorf("posting back unchanged suggests %v", got)
			}
			// the server also drops a mangled value of a field it never offers
			if _, ok := attrs["body"].(string); ok && strings.Contains(attrs["body"].(string), "\n") {
				if got := readSuggestForm(s, url.Values{"body": {"Para1Para2"}}, attrs); len(got) != 0 {
					t.Errorf("suggested a body the form cannot edit: %v", got)
				}
			}
		})
	}
}

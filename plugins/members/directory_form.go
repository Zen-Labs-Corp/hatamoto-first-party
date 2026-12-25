package main

import "slices"

// listingContent is the listing block of the welcome and account sections:
// the member's listing state and, for a member who may list, the form. It
// reads only the member's own listing. A member who may not list but has a
// listing gets withdraw_only and the CSRF token, for the Remove button.
func listingContent(v dirViewer, s settings) map[string]any {
	c := map[string]any{"state": "not_eligible", "edit_url": pathAccount + "#listing"}
	own, err := loadOwnListing(v.MemberID)
	if err != nil {
		logWarn("directory: own listing " + hostCode(err))
		return c
	}
	if !canList(v) {
		// A lapsed member keeps the listing row, so may still withdraw it.
		if own.State != "" {
			c["withdraw_only"], c["csrf"] = true, v.CSRF
		}
		return c
	}
	var latest struct {
		Version int `json:"version"`
	}
	if err := dbJSON(sqlConsentLatest, &latest, v.MemberID); err != nil {
		logWarn("directory: consent " + hostCode(err))
		return c
	}
	c["state"] = "none"
	if own.State != "" {
		c["state"] = own.State
	}
	have := map[string][]string{}
	for _, x := range own.Values {
		have[x.Key] = append(have[x.Key], x.Value)
	}
	d := normaliseFields(s.DirectoryFields)
	fields := make([]map[string]any, len(d.All))
	for i, f := range d.All {
		got := have[f.Key]
		field := map[string]any{"key": f.Key, "label": f.Label, "kind": f.Kind, "value": ""}
		if len(got) > 0 {
			field["value"] = got[0]
		}
		if len(f.Options) > 0 {
			opts := make([]map[string]any, len(f.Options))
			for j, o := range f.Options {
				opts[j] = map[string]any{"value": o, "on": slices.Contains(got, o)}
			}
			field["options"] = opts
		}
		fields[i] = field
	}
	c["form"] = map[string]any{
		"name": own.Name, "fields": fields, "csrf": v.CSRF,
		"consent_text": s.dirConsentText(), "consent_needed": latest.Version != s.dirConsentVersion(),
	}
	return c
}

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
	listing := d.listing()
	fields := make([]map[string]any, len(listing))
	for i, f := range listing {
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
	name := own.Name
	if name == "" {
		name = memberName(v.MemberID)
	}
	c["form"] = map[string]any{
		"name": name, "fields": fields, "csrf": v.CSRF,
		"consent_text": s.dirConsentText(), "consent_needed": latest.Version != s.dirConsentVersion(),
	}
	return c
}

// memberName is the name the member gave, to prefill a first listing's name;
// "" when there is none or it cannot be read.
func memberName(memberID int64) string {
	var info struct {
		Name string `json:"name"`
	}
	if err := dbJSON(sqlSessionInfo, &info, memberID); err != nil {
		logWarn("directory: member name " + hostCode(err))
		return ""
	}
	return oneLine(info.Name)
}

package main

import (
	"strconv"
	"strings"
)

// Screens 2 and 3 of the guest's check-in: one page per adult, then the
// registration card. Nothing here reads a sealed value: the page shows the
// masked hint saved with the guest and empty document inputs.

// optionLabels are the visible names of the select values.
var optionLabels = map[string]string{
	"female": "Female", "male": "Male", "other": "Other",
	"passport": "Passport", "national_id": "National ID card", "residence_permit": "Residence permit",
}

// guestPageNo reads the guest number of a guest step: 1 to the booking's
// adults, else 0.
func guestPageNo(v *checkinView, raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > v.Adults {
		return 0
	}
	return n
}

// guestPreset is the preset the guest pages follow, with ok false when the
// owner left check-in on "off" (the flow then goes to the card).
func guestPreset(s checkinSettings) (preset, bool) {
	p, ok := presetFor(s.Preset)
	return p, ok && len(p.Fields) > 0
}

// retentionText says how long the details are kept, from the setting.
func retentionText(days int) string {
	if days == 1 {
		return "1 day"
	}
	return strconv.Itoa(days) + " days"
}

// guestContent is the page of guest n (1 to the booking's adults).
func guestContent(v *checkinView, s checkinSettings, n int, step string) map[string]any {
	p, _ := presetFor(s.Preset)
	g := v.guest(n)
	asked := p.fieldsFor(g.Nationality, s.DEForeignOnly)
	values := map[string]string{"first_name": g.FirstName, "surname": g.Surname, "nationality": g.Nationality, "birth_date": g.BirthDate}
	fields := make([]map[string]any, 0, len(asked))
	for _, f := range asked {
		// Germany's extra fields are required for guests from abroad. Until the
		// nationality is saved the page cannot tell, so it marks them in the
		// label instead of blocking a German guest in the browser.
		deUnknown := p.Code == "de" && s.DEForeignOnly && f.Sealed && g.Nationality == ""
		// A guest with saved details may leave the sealed fields empty to keep
		// them (the server takes them all or none).
		fc := map[string]any{"key": f.Key, "label": f.Label, "type": f.Type, "max": f.Max,
			"required": f.Required && !deUnknown && !(f.Sealed && g.HasSealed)}
		if deUnknown && f.Required {
			fc["label"] = f.Label + " (required for guests from abroad)"
		}
		if f.Sealed {
			// A sealed value is never shown back: the hint, or just "saved".
			if hint := g.Masked[f.Key]; hint != "" {
				fc["masked"] = hint
			} else if g.HasSealed {
				fc["masked"] = "saved"
			}
		} else {
			fc["value"] = values[f.Key]
		}
		if f.Type == "select" {
			opts := make([]map[string]string, len(f.Options))
			for i, o := range f.Options {
				opts[i] = map[string]string{"value": o, "label": optionLabels[o]}
			}
			fc["options"] = opts
		}
		fields = append(fields, fc)
	}
	next := "Next: review"
	if n < v.Adults {
		next = "Next: guest " + strconv.Itoa(n+1)
	}
	back := "arrival"
	if n > 1 {
		back = strconv.Itoa(n - 1)
	}
	c := map[string]any{
		"token": v.Token, "code": v.Code, "n": n, "of": v.Adults, "fields": fields,
		"next_label": next, "back": back, "privacy": privacyLine(p, s.RetentionDays),
	}
	if p.Country != "" {
		c["preset_label"] = p.Country + " preset"
	}
	if m := stepMessages[step]; m != "" {
		c["message"] = m
	}
	return c
}

// privacyLine names the country's rule and the owner's retention days.
func privacyLine(p preset, days int) string {
	keep := "We delete these details " + retentionText(days) + " after you leave."
	if len(p.sealedKeys()) > 0 {
		keep = "We keep them encrypted and delete them " + retentionText(days) + " after you leave."
	}
	if p.Law != "" {
		return p.Law + " " + keep
	}
	return keep
}

// cardContent is the registration card: names only, never a document number.
func cardContent(v *checkinView, s checkinSettings, step string) map[string]any {
	var names []string
	for _, g := range v.Guests {
		if full := strings.TrimSpace(g.FirstName + " " + g.Surname); full != "" {
			names = append(names, plainText(full, false))
		}
	}
	if len(names) == 0 {
		names = []string{plainText(v.GuestName, false)}
	}
	c := map[string]any{
		"token": v.Token, "code": v.Code, "stay": dateRange(v.CheckIn, v.CheckOut),
		"room": v.Room, "guests": strings.Join(names, ", "),
	}
	if _, ok := guestPreset(s); ok {
		c["back"] = strconv.Itoa(v.Adults)
	} else {
		c["back"] = "arrival"
	}
	if v.Balance > 0 {
		c["balance"] = formatMoney(v.Balance, v.Currency)
	}
	if s.Flow.Base.CityTaxCollect == "hotel" && v.CityTax > 0 {
		c["city_tax"] = formatMoney(v.CityTax, v.Currency)
	}
	if v.Kind == kindHome {
		c["room_label"] = "Home"
		c["at"] = nounsOf(v.Kind).AtPlace
	}
	if m := stepMessages[step]; m != "" {
		c["message"] = m
	}
	return c
}

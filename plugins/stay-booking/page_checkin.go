package main

import (
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// The guest's check-in pages: /check-in (arrival, one page per adult, the
// registration card) and /check-in/done. They answer HTTP 200 with a block
// (render.page cannot redirect), so a bad link is a neutral notice that shows
// nothing about any booking.

// checkinPage handles the two check-in paths. It never needs Stripe keys.
func checkinPage(p sdk.PageContext) sdk.PageContext {
	if p.Path == pathCheckInDone {
		return pageCheckinDone(p)
	}
	return pageCheckin(p)
}

// loadCheckinView reads the settings and the booking behind the link. ok is
// false when the host did not answer: the page is then left alone. v is nil
// when the link does not open check-in.
func loadCheckinView(p sdk.PageContext) (s checkinSettings, v *checkinView, ok bool) {
	s, ok = loadCheckinSettings()
	if !ok {
		return s, nil, false
	}
	v, found := checkinBySecretToken(p.Query[qToken])
	if !found || !v.usable(hotelToday(s.Flow.Loc)) {
		return s, nil, true
	}
	return s, v, true
}

// pageCheckin is /check-in?t=<token>[&step=..&guest=..].
func pageCheckin(p sdk.PageContext) sdk.PageContext {
	s, v, ok := loadCheckinView(p)
	if !ok {
		return p
	}
	if v == nil {
		return checkinInvalid(p, s)
	}
	if v.C.Status == ckDone {
		return checkinDonePage(p, v, s)
	}
	step := p.Query[qStep]
	switch {
	case strings.HasPrefix(step, "guest"):
		if _, ok := guestPreset(s); ok {
			if n := guestPageNo(v, p.Query[qGuest]); n > 0 {
				return placeBlock(p, "stay_checkin_guest", guestContent(v, s, n, step))
			}
		}
	case strings.HasPrefix(step, "card"):
		return placeBlock(p, "stay_checkin_card", cardContent(v, s, step))
	}
	return placeBlock(p, "stay_checkin_arrival", arrivalContent(v, s, step))
}

// checkinInvalid is the page for a link that does not open check-in: wrong,
// expired, another booking's, cancelled or past check-out. It shows no booking,
// guest, room or date.
func checkinInvalid(p sdk.PageContext, s checkinSettings) sdk.PageContext {
	c := map[string]any{
		"title": "This link is not valid or has expired",
		"text":  "Please call the hotel and we will check you in at the desk.",
		"back":  "/", "back_label": "Home page",
	}
	if s.Flow.ContactEmail != "" {
		c["mailto"] = s.Flow.ContactEmail
	}
	if tel := telDigits(s.Flow.Phone); tel != "" {
		c["tel"], c["phone"] = tel, s.Flow.Phone
	}
	return placeBlock(p, "stay_notice", c)
}

// stepMessages are the fixed texts the step key can ask for.
var stepMessages = map[string]string{
	"arrival_bad":   "Please give the arrival time as hours and minutes, for example 18:00.",
	"guest_missing": "Please fill in every field marked required.",
	"guest_retype":  "To change the document details, type them all again. Leave them empty to keep what we saved.",
	"guest_later":   "We could not store the document details online. Please bring the document to the desk.",
	"card_missing":  "Please type your full name and tick the box to sign.",
}

// arrivalContent is the first screen: arrival time, car plate, requests.
func arrivalContent(v *checkinView, s checkinSettings, step string) map[string]any {
	next := "Next: guest details"
	if p, ok := presetFor(s.Preset); !ok || len(p.Fields) == 0 {
		next = "Next: review"
	}
	c := map[string]any{
		"token": v.Token, "code": v.Code, "first_name": firstNameOf(v.GuestName),
		"arrive_on": arriveOn(v.CheckIn), "arrival": arrivalPrefill(v),
		"plate": v.C.CarPlate, "requests": v.C.Requests, "next_label": next,
	}
	if m := stepMessages[step]; m != "" {
		c["message"] = m
	}
	return c
}

// firstNameOf is the guest's first name, as the mail greets them.
func firstNameOf(full string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(full), " ")
	return plainText(capRunes(first, 40), false)
}

// arriveOn writes 2027-06-12 as "Saturday 12 June".
func arriveOn(day string) string {
	d, err := time.Parse(dateLayout, day)
	if err != nil {
		return day
	}
	return d.Format("Monday 2 January")
}

// pageCheckinDone is /check-in/done: stubbed here and replaced with the done
// screen in a later change.
func pageCheckinDone(p sdk.PageContext) sdk.PageContext {
	s, v, ok := loadCheckinView(p)
	if !ok {
		return p
	}
	if v == nil {
		return checkinInvalid(p, s)
	}
	return checkinDonePage(p, v, s)
}

// checkinDonePage shows the checked-in message (stub).
func checkinDonePage(p sdk.PageContext, v *checkinView, s checkinSettings) sdk.PageContext {
	return placeBlock(p, "stay_notice", map[string]any{"title": "You're checked in", "text": "See you on " + arriveOn(v.CheckIn) + ".", "back": "/", "back_label": "Home page"})
}

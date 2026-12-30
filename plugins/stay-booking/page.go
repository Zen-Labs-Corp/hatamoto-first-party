package main

import (
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderPage, pageFilter) }

const mainBlockID = "stay-booking-main"

// pageFilter fills the four booking pages, the stay page and the two check-in pages (the
// latter work without Stripe keys). Every other path returns at once, before
// any host call: the hook runs on every public page view of the site. It never
// fails a render: a host error or a panic leaves the page as it was.
func pageFilter(p sdk.PageContext) (out sdk.PageContext, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = p, nil
		}
	}()
	if p.Path == pathCheckIn || p.Path == pathCheckInDone {
		return checkinPage(p), nil
	}
	step := stepPage(p.Path)
	if step == nil {
		return p, nil
	}
	s, ok := readFlowSettings()
	if !ok {
		return p, nil
	}
	syncRoomsIfDue(p.Path)
	if !s.stripeReady() && (p.Path == pathBook || p.Path == pathDetails) {
		// Existing bookings stay reachable without keys (as the cancel route).
		if !s.Base.AllowPayAtHotel {
			return notice(p, s, "opens_soon"), nil // no DB call
		}
		has, err := hasHotelPlan()
		if err != nil {
			return p, nil // fail open
		}
		if !has {
			return notice(p, s, "opens_soon"), nil
		}
	}
	return step(p, s), nil
}

const hasHotelPlanSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM stay_rate_plans WHERE active AND payment_mode = 'pay_at_hotel'))`

// hasHotelPlan reports whether an active pay at hotel plan exists, the only
// kind that can be sold without Stripe keys.
func hasHotelPlan() (bool, error) {
	var has bool
	err := dbJSON(hasHotelPlanSQL, &has)
	return has, err
}

// stepPage is the handler of a booking page path, nil for any other path.
func stepPage(path string) func(sdk.PageContext, flowSettings) sdk.PageContext {
	switch path {
	case pathBook:
		return pageBook
	case pathDetails:
		return pageDetails
	case pathConfirmed:
		return pageConfirmed
	case pathManage:
		return pageManage
	case pathStay:
		return pageStay
	}
	return nil
}

// placeBlock puts a section on the page: it replaces the placeholder block
// (anchor or type, CONTRACT.md section 19) and keeps its id and title, else it
// appends one block. p is not changed.
func placeBlock(p sdk.PageContext, typ string, content map[string]any) sdk.PageContext {
	blocks := append([]sdk.Block(nil), p.Blocks...)
	for i, b := range blocks {
		if b.Fields["anchor"] == placeholderAnchor || b.Type == placeholderType {
			blocks[i] = sdk.Block{ID: b.ID, Type: typ, Title: b.Title, Content: content}
			p.Blocks = blocks
			return p
		}
	}
	p.Blocks = append(blocks, sdk.Block{ID: mainBlockID, Type: typ, Content: content})
	return p
}

// noticeText is the fixed English title and text of each notice kind.
var noticeText = map[string][2]string{
	"opens_soon": {"Online booking opens soon", "We are not taking online bookings yet. Please contact us to book a room."},
	"bad_link":   {"This link does not work", "The link is incomplete or has expired. Please start a new search."},
	"no_rooms":   {"No rooms available", "We have no room for those dates and guests. Please try other dates."},
	"hold_ended": {"Your room is no longer held", "The time ran out and the room was released. Please choose it again."},
	"not_found":  {"Booking not found", "We could not find that booking. Please use the link in your confirmation email."},
	"no_token":   {"Use your booking link", "This page opens from the link in your booking email. Please use that link to see your stay and the house guide."},
	"error":      {"Something went wrong", "Please try again in a moment."},
	"confirmed":  {"Your booking is confirmed", "Thank you. Your booking is confirmed."},
	"cancelled":  {"This booking was cancelled", "This booking is cancelled. You are welcome to book again."},
	"attention":  {"We are checking your booking", "Something needs a look on our side. Please contact us and we will sort it out."},
}

// notice shows a fixed message with the hotel contact and a link back to /book.
func notice(p sdk.PageContext, s flowSettings, kind string) sdk.PageContext {
	return noticeBack(p, s, kind, pathBook)
}

// noticeBack is notice with its own link target, a same-site path.
func noticeBack(p sdk.PageContext, s flowSettings, kind, back string) sdk.PageContext {
	return noticeLink(p, s, kind, back, "")
}

// noticeLink is noticeBack with its own link text ("" keeps "Back to booking").
func noticeLink(p sdk.PageContext, s flowSettings, kind, back, label string) sdk.PageContext {
	t, ok := noticeText[kind]
	if !ok {
		t = noticeText["error"]
	}
	return noticeWith(p, s, t[0], t[1], back, label)
}

// noticeRule says which stay rule the dates break, with a link back to the search.
func noticeRule(p sdk.PageContext, s flowSettings, text, back string) sdk.PageContext {
	return noticeWith(p, s, "These dates do not work", text, back, "")
}

// noticeWith is the stay_notice block of a title and a text.
func noticeWith(p sdk.PageContext, s flowSettings, title, text, back, label string) sdk.PageContext {
	c := map[string]any{"title": title, "text": text, "back": back}
	if label != "" {
		c["back_label"] = label
	}
	if s.ContactEmail != "" {
		c["mailto"] = s.ContactEmail
	}
	if tel := telDigits(s.Phone); tel != "" {
		c["tel"], c["phone"] = tel, s.Phone
	}
	return placeBlock(p, "stay_notice", c)
}

// telDigits keeps the characters a tel: link needs.
func telDigits(phone string) string {
	var b strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' || r == '+' && b.Len() == 0 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

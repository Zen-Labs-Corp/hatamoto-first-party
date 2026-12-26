package main

import (
	"fmt"
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderPage, pageFilter) }

const (
	placeholderAnchor = "table-booking"
	mainBlockID       = "table-booking-main"
)

// pageFilter fills the booking pages. Every other path returns at once,
// before any host call: the hook runs on every public page view of the site.
// It never fails a render: a host error or a panic leaves the page as it was,
// with the fallback text of its kit page.
func pageFilter(p sdk.PageContext) (out sdk.PageContext, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = p, nil
		}
	}()
	step := stepPage(p.Path)
	if step == nil {
		return p, nil
	}
	s, err := readEngineSettings()
	if err != nil {
		return p, nil
	}
	return step(p, s), nil
}

// stepPage is the handler of a booking page path, nil for any other path.
func stepPage(path string) func(sdk.PageContext, engineSettings) sdk.PageContext {
	switch path {
	case pathReserve:
		return pageReserve
	case pathDetails:
		return pageDetails
	case pathConfirmed:
		return pageConfirmed
	case pathManage:
		return pageManage
	case pathEnquire:
		return pageEnquire
	case pathEnquireSent:
		return pageEnquirySent
	case pathGiftCards:
		return pageGiftBuy
	case pathGiftThanks:
		return pageGiftThanks
	case pathGiftCard:
		return pageGiftCard
	case pathGiftBalance:
		return pageGiftBalance
	}
	return nil
}

// placeBlock puts a section on the page: it replaces the placeholder block
// (anchor "table-booking") and keeps its id and title, else it appends one
// block. p is not changed.
func placeBlock(p sdk.PageContext, typ string, content map[string]any) sdk.PageContext {
	blocks := append([]sdk.Block(nil), p.Blocks...)
	for i, b := range blocks {
		if b.Fields["anchor"] == placeholderAnchor {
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
	"not_found":   {"Booking not found", "We could not find that booking. Please use the link in your confirmation email."},
	"hold_ended":  {"Your table is no longer held", "The time ran out and the table was released. Please choose a time again."},
	"confirmed":   {"Your booking is confirmed", "Thank you. Your booking is confirmed."},
	"cancelled":   {"This booking was cancelled", "This booking is cancelled. You are welcome to book again."},
	"held":        {"Almost done", "Please give your details to finish the booking."},
	"large_group": {"Larger groups", "For larger groups please ask us and we will arrange it with you."},
	"large":       {"Larger parties", "For larger parties please ask about private dining and we will arrange it with you."},
	"too_late":    {"This booking can no longer be changed online", "It is too close to the booking time. Please contact us."},
	"error":       {"Something went wrong", "Please try again in a moment."},
	"exp_gone":    {"Not available", "This experience cannot be booked online right now. Please contact us."},
	// paid_pending: the payment is in, the confirmation follows.
	"paid_pending": {"Payment received", "Payment received, we are confirming your table. Refresh this page in a moment."},
}

// notice shows a fixed message with the venue contact and a link, a
// same-site path.
func notice(p sdk.PageContext, s engineSettings, kind, back, label string) sdk.PageContext {
	t, ok := noticeText[kind]
	if !ok {
		t = noticeText["error"]
	}
	c := map[string]any{"title": t[0], "text": t[1]}
	if back != "" {
		c["back"] = back
		if label != "" {
			c["back_label"] = label
		}
	}
	var contact []string
	if s.Phone != "" {
		contact = append(contact, "Phone "+s.Phone)
	}
	if s.Contact != "" {
		contact = append(contact, "Email "+s.Contact)
	}
	if len(contact) > 0 {
		c["contact"] = strings.Join(contact, ", ")
	}
	return placeBlock(p, "tb_notice", c)
}

// venueName is the name shown in the header of a flow section.
func venueName(s engineSettings) string {
	if s.Venue != "" {
		return s.Venue
	}
	return "Book a table"
}

// flowName is the header of a flow section: the venue, else a fallback for
// tables or experiences.
func flowName(s engineSettings, exp bool) string {
	if s.Venue != "" {
		return s.Venue
	}
	if exp {
		return "Book online"
	}
	return "Book a table"
}

// partyLabel is "Table for 4, inside" for a table and "4 guests" for an experience.
func partyLabel(b *bookingView) string {
	if b.ExperienceCode != "" {
		return fmt.Sprintf("%d guests", b.Party)
	}
	return fmt.Sprintf("Table for %d%s", b.Party, areaSuffix(b))
}

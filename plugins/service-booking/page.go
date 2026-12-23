package main

import (
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderPage, pageFilter) }

const (
	placeholderAnchor = "service-booking"
	mainBlockID       = "service-booking-main"
)

// pageFilter fills the four booking pages and the two voucher pages. Every
// other path returns at once, before any host call: the hook runs on every
// public page view of the site. It never fails a render: a host error or a
// panic leaves the page as it was.
func pageFilter(p sdk.PageContext) (out sdk.PageContext, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = p, nil
		}
	}()
	var step func(sdk.PageContext, settings) sdk.PageContext
	switch p.Path {
	case pathSlots:
		step = pageSlots
	case pathDetails:
		step = pageDetails
	case pathConfirmed:
		step = pageConfirmed
	case pathManage:
		step = pageManage
	case pathGifts:
		step = pageGifts
	case pathVoucher:
		step = pageVoucherView
	default:
		return p, nil
	}
	set := settings{}
	if err := callHost("settings.get", struct{}{}, &set); err != nil {
		return p, nil // fail open
	}
	if set.BadTimezone != "" || set.Loc == nil {
		return notice(p, set, "closed", "", ""), nil
	}
	return step(p, set), nil
}

// placeBlock puts a section on the page: it replaces the placeholder block
// (anchor service-booking) and keeps its id and title, else it appends one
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
	"call":              {"Call to book", "These services are booked by phone. Call us and we will find a time."},
	"closed":            {"Online booking is not open", "We are not taking online bookings right now. Please contact us to book."},
	"not_found":         {"Booking not found", "We could not find that booking. Please use the link in your confirmation email."},
	"use_link":          {"Use the link in your email", "Your booking page opens from the link in your confirmation email."},
	"gone":              {"This time is no longer held", "The time ran out or was taken. Please choose a time again."},
	"error":             {"Something went wrong", "Please try again in a moment."},
	"cancelled":         {"This booking was cancelled", "This booking is cancelled. You are welcome to book again."},
	"confirmed":         {"Your booking is confirmed", "Thank you. Your booking is confirmed."},
	"gifts_call":        {"Gift vouchers", "We cannot take gift voucher orders online right now. Please call or email us to buy one."},
	"voucher_not_found": {"Voucher not found", "We could not find that voucher. Please use the link in your email."},
	"no_services":       {"No services to book online", "There is nothing to book online right now. Please contact us."},
	"outside_area":      {"Outside the areas we cover", "Sorry, that postcode is outside the areas we cover. Ask us to call you back."},
}

// notice shows a fixed message with the salon's contact and a link ("" keeps
// the way back to /appointments). The link text "" keeps "Book an appointment".
func notice(p sdk.PageContext, set settings, kind, back, label string) sdk.PageContext {
	return noticeWith(p, set, kind, back, label, "")
}

// noticeWith is notice with its own text in place of the fixed one ("" keeps
// the fixed text).
func noticeWith(p sdk.PageContext, set settings, kind, back, label, text string) sdk.PageContext {
	t, ok := noticeText[kind]
	if !ok {
		t = noticeText["error"]
	}
	if back == "" {
		back = pathSlots
	}
	if label == "" {
		label = "Book an appointment"
	}
	if text != "" {
		t[1] = text
	}
	c := map[string]any{"title": t[0], "text": t[1], "back": back, "back_label": label}
	if set.ContactEmail != "" {
		c["mailto"] = set.ContactEmail
	}
	if tel := telDigits(set.Phone); tel != "" {
		c["tel"], c["phone"] = tel, set.Phone
	}
	if kind == "outside_area" {
		c["callback"] = c["tel"] != nil || c["mailto"] != nil // the button uses the phone, else the email
	}
	return placeBlock(p, "sbk_notice", c)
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

// flowSteps is the step list of the three client steps; n is the current one
// (1 to 3, or 0 for none). A paid visit's third step is the pay step.
func flowSteps(n int, paid bool) []map[string]any {
	labels := []string{"Book", "Your details", "You're booked"}
	if paid {
		labels[2] = "Secure your booking"
	}
	out := make([]map[string]any, 0, len(labels))
	for i, l := range labels {
		out = append(out, map[string]any{"label": l, "of": strconv.Itoa(i+1) + " of 3", "current": i+1 == n})
	}
	return out
}

// minutesText is "45 min", "1 h" or "1 h 30".
func minutesText(m int) string {
	switch {
	case m < 60:
		return strconv.Itoa(m) + " min"
	case m%60 == 0:
		return strconv.Itoa(m/60) + " h"
	}
	return strconv.Itoa(m/60) + " h " + strconv.Itoa(m%60)
}

// whenText is "Fri 11 Dec, 11:15".
func whenText(t time.Time, loc *time.Location) string { return t.In(loc).Format("Mon 2 Jan, 15:04") }

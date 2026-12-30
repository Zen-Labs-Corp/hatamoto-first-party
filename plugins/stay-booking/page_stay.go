package main

import (
	"cmp"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// stayWindow is the first and last hotel day (YYYY-MM-DD, inclusive) on which
// the private part of the stay page shows: daysBefore days before check-in
// until the day after check-out. Dates that do not parse give an empty window.
func stayWindow(checkIn, checkOut string, daysBefore int) (from, until string) {
	in, err1 := time.Parse(dateLayout, checkIn)
	out, err2 := time.Parse(dateLayout, checkOut)
	if err1 != nil || err2 != nil {
		return "", ""
	}
	return in.AddDate(0, 0, -daysBefore).Format(dateLayout), out.AddDate(0, 0, 1).Format(dateLayout)
}

// pageStay is /my-stay?t=<token>: the arrival card of a whole-home booking and
// the home's house guide. The token is the booking's own (as /my-booking). The
// private part (address, door code, wifi) shows only for a confirmed or
// arrived booking inside the window; the guide shows for every known booking.
// A bad token, a held booking and a hotel room get a notice and no values.
func pageStay(p sdk.PageContext, s flowSettings) sdk.PageContext {
	st, problem := stateFromQuery(p.Query, hotelToday(s.Loc), newNightLimit(s.Base))
	if problem == "" && st.Token == "" && p.Query["t"] == "" { // no link at all
		return notice(p, s, "no_token")
	}
	if problem != "" || st.Token == "" {
		return notice(p, s, "bad_link")
	}
	b, ok := bookingByToken(st.Token, kindBooking)
	if !ok {
		return notice(p, s, "not_found")
	}
	if b.Status == "held" {
		return noticeLink(p, s, "bad_link", pathDetails+"?"+stepState{Token: st.Token}.query().Encode(), "Back to your booking")
	}
	f := factFor(b.RoomTypeID)
	if !f.home() { // a hotel room has no stay page
		return notice(p, s, "not_found")
	}
	p = placeBlock(p, sectionStayAccess, stayAccessContent(s, b, f, hotelToday(s.Loc)))
	if len(f.Guide) > 0 {
		p.Blocks = append(p.Blocks, sdk.Block{ID: "stay-booking-guide", Type: sectionStayGuide,
			Content: map[string]any{"home": f.Name, "parts": guideContent(f.Guide)}})
	}
	return p
}

// stayAccessContent is the content of the stay_access section. The home and the
// arrival line always show. The private keys are set only for a confirmed or
// arrived booking whose window holds today, and only for what the stay info
// has: a failed read or a secret that does not open leaves that key out.
// Outside the window a fixed note says so.
func stayAccessContent(s flowSettings, b *bookingView, f roomFact, today string) map[string]any {
	c := map[string]any{
		"home":    f.Name,
		"arrival": arriveOn(b.CheckIn) + ", from " + cmp.Or(f.CheckInFrom, s.Base.CheckinFrom),
	}
	from, until := stayWindow(b.CheckIn, b.CheckOut, int(s.Base.GuideDaysBefore))
	switch {
	case b.Status != "confirmed" && b.Status != "arrived", from == "", today > until:
		c["ended_note"] = "Your arrival details are no longer shown."
		return c
	case today < from:
		c["locked_note"] = "Your arrival details (address, door code, wifi) appear here from " + fullDate(from) + "."
		return c
	}
	info, err := readStayInfo(b.RoomTypeID)
	if err != nil || info == nil {
		return c
	}
	for k, v := range map[string]string{"address": info.Address, "arrival_window": info.ArrivalWindow,
		"directions": info.Directions, "wifi_name": info.WifiName} {
		if v != "" {
			c[k] = v
		}
	}
	if code, ok := openStayField(b.RoomTypeID, stayFieldAccessCode, info.AccessCodeSealed); ok && code != "" {
		c["access_code"] = spacedDigits(code)
	}
	if pw, ok := openStayField(b.RoomTypeID, stayFieldWifiPassword, info.WifiPasswordSealed); ok && pw != "" {
		c["wifi_password"] = pw
	}
	c["window_note"] = "The code and wifi are shown from " + fullDate(from) + " to " + fullDate(until) + ", only through your booking link."
	return c
}

// spacedDigits writes a code of digits with a space between them ("4 8 1 9")
// so it is easy to read at a door; any other code is returned as it is.
func spacedDigits(code string) string {
	if strings.Trim(code, "0123456789") != "" {
		return code
	}
	return strings.Join(strings.Split(code, ""), " ")
}

// guideContent is the guide parts as the template reads them (title and lines).
func guideContent(parts []guidePart) []map[string]any {
	out := make([]map[string]any, 0, len(parts))
	for _, part := range parts {
		out = append(out, map[string]any{"title": part.Title, "lines": part.Lines})
	}
	return out
}

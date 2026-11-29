package main

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
)

// doneContent is Screen 4: the QR code, the hotel's address and the owner's
// arrival notes. Nothing here comes from the guest's registration.
func doneContent(v *checkinView, s checkinSettings) map[string]any {
	var notes []string
	for _, line := range strings.Split(s.ArrivalNotes, "\n") {
		if line = plainText(line, false); line != "" {
			notes = append(notes, line)
		}
	}
	c := map[string]any{
		"title": "You're checked in", "see_you": "See you on " + arriveOn(v.CheckIn) + ".",
		"qr_token": v.Token, "code": v.Code, "rooms_from": "Rooms from " + s.Flow.Base.CheckinFrom + ".",
		"hotel": s.Flow.Base.HotelName, "address": s.Flow.Address, "notes": notes,
	}
	if s.Flow.Address != "" {
		c["map_q"] = url.QueryEscape(s.Flow.Address)
	}
	if tel := telDigits(s.Flow.Phone); tel != "" {
		c["tel"], c["phone"] = tel, s.Flow.Phone
	}
	return c
}

// pageCheckinDone is /check-in/done?t=<token>. A guest who has not signed yet
// is sent back to check-in.
func pageCheckinDone(p sdk.PageContext) sdk.PageContext {
	s, v, ok := loadCheckinView(p)
	if !ok {
		return p
	}
	if v == nil {
		return checkinInvalid(p, s)
	}
	if v.C.Status == ckDone {
		return placeBlock(p, "stay_checkin_done", doneContent(v, s))
	}
	return placeBlock(p, "stay_notice", map[string]any{
		"title": "You have not checked in yet", "text": "Finish the steps to check in online.",
		"back": pathCheckIn + "?" + qToken + "=" + url.QueryEscape(v.Token), "back_label": "Continue check-in",
	})
}

// serveCheckinQR is GET /qr/{token}: the PNG of the done link. Anything wrong
// with the token answers the same 404 with no booking data.
func serveCheckinQR(r sdk.HTTPRequest) sdk.HTTPResponse {
	notFound := plain(http.StatusNotFound, "not found")
	s, ok := loadCheckinSettings()
	if !ok {
		return notFound
	}
	v, found := checkinBySecretToken(r.PathValues["token"])
	if !found || !v.usable(hotelToday(s.Flow.Loc)) {
		return notFound
	}
	origin := v.SiteOrigin
	if origin == "" {
		origin = siteOrigin()
	}
	if origin == "" {
		return notFound
	}
	png, err := qrPNG(checkinDoneURL(origin, v.Token), qrSize)
	if err != nil {
		return notFound
	}
	return sdk.HTTPResponse{Status: http.StatusOK, BodyB64: base64.StdEncoding.EncodeToString(png),
		Headers: map[string]string{"Content-Type": "image/png", "Cache-Control": "no-store"}}
}

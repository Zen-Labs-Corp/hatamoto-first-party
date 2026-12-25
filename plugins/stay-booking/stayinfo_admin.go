package main

import (
	"cmp"
	"net/http"

	"hatamoto.dev/sdk"
)

// stayInfoReply is what the stay info routes answer. The door code and the
// wifi password are never in it, only a hint of each.
type stayInfoReply struct {
	RoomTypeID       string  `json:"room_type_id"`
	Name             string  `json:"name"`
	Address          string  `json:"address"`
	ArrivalWindow    string  `json:"arrival_window"`
	Directions       string  `json:"directions"`
	WifiName         string  `json:"wifi_name"`
	AccessCodeHint   string  `json:"access_code_hint"`   // last two characters masked; "" = none; "sealed" = cannot be opened
	WifiPasswordHint string  `json:"wifi_password_hint"` // same
	HasAccessCode    bool    `json:"has_access_code"`
	HasWifiPassword  bool    `json:"has_wifi_password"`
	CheckInFrom      string  `json:"check_in_from"`
	CheckOutBy       string  `json:"check_out_by"`
	GuideDaysBefore  int64   `json:"guide_days_before"`
	UpdatedAt        *string `json:"updated_at"`
}

// stayInfoIn is the POST body. A secret that is nil or empty keeps the stored
// one; a clear flag removes it.
type stayInfoIn struct {
	Address           string  `json:"address"`
	ArrivalWindow     string  `json:"arrival_window"`
	Directions        string  `json:"directions"`
	WifiName          string  `json:"wifi_name"`
	AccessCode        *string `json:"access_code"`
	WifiPassword      *string `json:"wifi_password"`
	ClearAccessCode   bool    `json:"clear_access_code"`
	ClearWifiPassword bool    `json:"clear_wifi_password"`
}

// homeNameSQL returns the name of an entire_place room type as a JSON string,
// or null. $1 is the room type id.
const homeNameSQL = `SELECT COALESCE((SELECT to_jsonb(name) FROM stay_room_types WHERE id = $1 AND stay_kind = 'entire_place'), 'null'::jsonb)`

// stayHomeName returns the name of a whole home. ok is false when the id is
// malformed or not a whole home; err is a host error.
func stayHomeName(id string) (name string, ok bool, err error) {
	if !roomTypeIDRe.MatchString(id) {
		return "", false, nil
	}
	var n *string
	if err := dbJSON(homeNameSQL, &n, id); err != nil {
		return "", false, err
	}
	if n == nil {
		return "", false, nil
	}
	return *n, true, nil
}

// stayHint is the owner's view of a sealed secret: the masked tail, "sealed"
// when it cannot be opened, "" when there is none.
func stayHint(id, field, sealed string) string {
	if sealed == "" {
		return ""
	}
	if v, ok := openStayField(id, field, sealed); ok {
		return maskLast2(v)
	}
	return "sealed"
}

// stayInfoReplyFor builds the reply of one home from its stored row (nil =
// none yet) and the times of its entry.
func stayInfoReplyFor(id, name string, row *stayInfo) stayInfoReply {
	s := loadFlowSettings()
	f := factFor(id)
	rep := stayInfoReply{
		RoomTypeID: id, Name: name, GuideDaysBefore: s.Base.GuideDaysBefore,
		CheckInFrom: cmp.Or(f.CheckInFrom, s.Base.CheckinFrom), CheckOutBy: cmp.Or(f.CheckOutBy, s.Base.CheckoutBy),
	}
	if row == nil {
		return rep
	}
	rep.Address, rep.ArrivalWindow, rep.Directions, rep.WifiName = row.Address, row.ArrivalWindow, row.Directions, row.WifiName
	rep.AccessCodeHint = stayHint(id, stayFieldAccessCode, row.AccessCodeSealed)
	rep.WifiPasswordHint = stayHint(id, stayFieldWifiPassword, row.WifiPasswordSealed)
	rep.HasAccessCode, rep.HasWifiPassword = row.AccessCodeSealed != "", row.WifiPasswordSealed != ""
	if row.UpdatedAt != "" {
		rep.UpdatedAt = &row.UpdatedAt
	}
	return rep
}

// serveStayInfoGet is GET /admin/stayinfo/{room_type} (owner): the stay info
// of one whole home with hints for the two secrets, never their values.
func serveStayInfoGet(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	id := r.PathValues["room_type"]
	name, ok, err := stayHomeName(id)
	switch {
	case err != nil:
		return unavailable()
	case !ok:
		return failReply(http.StatusNotFound, "home not found")
	}
	row, err := readStayInfo(id)
	if err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "stay_info": stayInfoReplyFor(id, name, row)})
}

// serveStayInfoPost is POST /admin/stayinfo/{room_type} (owner): stores the
// text fields and seals the secrets that were typed. Both secrets are sealed
// before the single upsert, so a seal failure stores nothing.
func serveStayInfoPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var in stayInfoIn
	if msg := decodeBody(r, &in); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	id := r.PathValues["room_type"]
	name, ok, err := stayHomeName(id)
	switch {
	case err != nil:
		return unavailable()
	case !ok:
		return failReply(http.StatusNotFound, "home not found")
	}
	row := stayInfo{
		RoomTypeID:    id,
		Address:       capRunes(plainText(in.Address, false), maxStayAddress),
		ArrivalWindow: capRunes(plainText(in.ArrivalWindow, false), maxStayArrival),
		Directions:    capRunes(plainText(in.Directions, true), maxStayDirections),
		WifiName:      capRunes(plainText(in.WifiName, false), maxStayWifiName),
	}
	if row.AccessCodeSealed, err = sealTyped(id, stayFieldAccessCode, in.AccessCode); err != nil {
		return unavailable()
	}
	if row.WifiPasswordSealed, err = sealTyped(id, stayFieldWifiPassword, in.WifiPassword); err != nil {
		return unavailable()
	}
	found, err := saveStayInfo(row, in.ClearAccessCode, in.ClearWifiPassword)
	switch {
	case err != nil:
		return unavailable()
	case !found:
		return failReply(http.StatusNotFound, "home not found")
	}
	stored, err := readStayInfo(id)
	if err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "stay_info": stayInfoReplyFor(id, name, stored)})
}

// sealTyped seals a secret the owner typed. nil or empty means nothing was
// typed and returns "" without a host call.
func sealTyped(id, field string, typed *string) (string, error) {
	if typed == nil {
		return "", nil
	}
	return sealStayField(id, field, capRunes(plainText(*typed, false), maxStaySecret))
}

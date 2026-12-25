package main

import (
	"errors"
	"strings"

	"hatamoto.dev/sdk"
)

// Stay info is the private arrival detail of a whole home: address, directions,
// door code and wifi. The code and the wifi password are sealed by the host
// and never leave this file in clear except through openStayField.

// The sealed fields of a stay info row.
const (
	stayFieldAccessCode   = "access_code"
	stayFieldWifiPassword = "wifi_password"
)

// Field limits in runes; they match the CHECKs of migration 008.
const (
	maxStayAddress    = 300
	maxStayArrival    = 60
	maxStayDirections = 2000
	maxStayWifiName   = 64
	maxStaySecret     = 128 // runes of a code or password before sealing
)

// stayInfo is one home's stay info row. The sealed texts are opaque and are
// never put in a reply.
type stayInfo struct {
	RoomTypeID, Address, ArrivalWindow, Directions, WifiName string
	AccessCodeSealed, WifiPasswordSealed                     string
	UpdatedAt                                                string
}

// stayInfoSealContext is the context a stay secret is sealed and opened with.
// It is built from the room type id and the field name only, so a blob copied
// to another home or field does not open.
func stayInfoSealContext(roomTypeID, field string) string {
	return "stayinfo:" + roomTypeID + ":" + field
}

// sealStayField seals one secret of a home. An empty plaintext returns ""
// without a host call: the host refuses an empty plaintext.
func sealStayField(roomTypeID, field, plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	ctx := stayInfoSealContext(roomTypeID, field)
	if !sdk.ValidSealContext(ctx) {
		return "", errors.New("seal context refused")
	}
	if len(plain) > sdk.MaxSealPlaintextBytes {
		return "", errors.New("secret too large")
	}
	var res sdk.DataSealResult
	if err := callHost(sdk.FnDataSeal, sdk.DataSealArgs{Plaintext: plain, Context: ctx}, &res); err != nil {
		return "", err
	}
	if res.Sealed == "" {
		return "", errors.New("seal returned nothing")
	}
	return res.Sealed, nil
}

// openStayField opens a stay secret with its own context. Any failure (no
// sealing on this host, a changed key, another row's blob) answers "", false.
func openStayField(roomTypeID, field, sealed string) (string, bool) {
	if sealed == "" {
		return "", false
	}
	ctx := stayInfoSealContext(roomTypeID, field)
	if !sdk.ValidSealContext(ctx) {
		return "", false
	}
	var res sdk.DataOpenResult
	if err := callHost(sdk.FnDataOpen, sdk.DataOpenArgs{Sealed: sealed, Context: ctx}, &res); err != nil {
		return "", false
	}
	return res.Plaintext, true
}

// maskLast2 shows the last two characters of a secret, ignoring spaces:
// "•••• 19" for "4819" and for "4 8 1 9". A value shorter than three
// characters shows no tail.
func maskLast2(v string) string {
	r := []rune(strings.Join(strings.Fields(v), ""))
	if len(r) < 3 {
		return "••••"
	}
	return "•••• " + string(r[len(r)-2:])
}

// readStayInfoSQL reads the stay info row of a home as one jsonb document, or
// null. $1 is the room type id.
const readStayInfoSQL = `SELECT COALESCE((SELECT jsonb_build_object(
    'room_type_id', room_type_id, 'address', address, 'arrival_window', arrival_window,
    'directions', directions, 'access_code_sealed', COALESCE(access_code_sealed, ''),
    'wifi_name', wifi_name, 'wifi_password_sealed', COALESCE(wifi_password_sealed, ''),
    'updated_at', updated_at)
  FROM stay_info WHERE room_type_id = $1), 'null'::jsonb)`

// readStayInfo returns the stay info of a home, or nil, nil when there is none.
func readStayInfo(roomTypeID string) (*stayInfo, error) {
	var row *struct {
		RoomTypeID         string `json:"room_type_id"`
		Address            string `json:"address"`
		ArrivalWindow      string `json:"arrival_window"`
		Directions         string `json:"directions"`
		AccessCodeSealed   string `json:"access_code_sealed"`
		WifiName           string `json:"wifi_name"`
		WifiPasswordSealed string `json:"wifi_password_sealed"`
		UpdatedAt          string `json:"updated_at"`
	}
	if err := dbJSON(readStayInfoSQL, &row, roomTypeID); err != nil {
		return nil, err
	}
	if row == nil {
		return nil, nil
	}
	return &stayInfo{
		RoomTypeID: row.RoomTypeID, Address: row.Address, ArrivalWindow: row.ArrivalWindow,
		Directions: row.Directions, WifiName: row.WifiName,
		AccessCodeSealed: row.AccessCodeSealed, WifiPasswordSealed: row.WifiPasswordSealed,
		UpdatedAt: row.UpdatedAt,
	}, nil
}

// hasStayInfoSQL asks whether a home has a stay info row. $1 is the room type id.
const hasStayInfoSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM stay_info WHERE room_type_id = $1))`

// hasStayInfo reports whether a home has a stay info row.
func hasStayInfo(roomTypeID string) (bool, error) {
	var ok bool
	if err := dbJSON(hasStayInfoSQL, &ok, roomTypeID); err != nil {
		return false, err
	}
	return ok, nil
}

// saveStayInfoSQL upserts the stay info of an entire_place room type.
// $1 room type id, $2 address, $3 arrival window, $4 directions, $5 wifi name,
// $6 sealed access code (NULL keeps the stored one), $7 sealed wifi password
// (NULL keeps the stored one), $8 clear the access code, $9 clear the wifi
// password. A clear flag wins over a new value. A room type of another kind
// inserts nothing.
const saveStayInfoSQL = `INSERT INTO stay_info (room_type_id, address, arrival_window, directions, wifi_name,
    access_code_sealed, wifi_password_sealed)
  SELECT rt.id, $2, $3, $4, $5,
    CASE WHEN $8::bool THEN NULL ELSE $6::text END,
    CASE WHEN $9::bool THEN NULL ELSE $7::text END
  FROM stay_room_types rt WHERE rt.id = $1 AND rt.stay_kind = 'entire_place'
  ON CONFLICT (room_type_id) DO UPDATE SET
    address = EXCLUDED.address, arrival_window = EXCLUDED.arrival_window,
    directions = EXCLUDED.directions, wifi_name = EXCLUDED.wifi_name,
    access_code_sealed = CASE WHEN $8::bool THEN NULL ELSE COALESCE($6::text, stay_info.access_code_sealed) END,
    wifi_password_sealed = CASE WHEN $9::bool THEN NULL ELSE COALESCE($7::text, stay_info.wifi_password_sealed) END,
    updated_at = now()`

// saveStayInfo stores the stay info of a whole home. An empty sealed value
// keeps the stored secret; a clear flag removes it. found is false when the
// room type is not an entire_place one.
func saveStayInfo(in stayInfo, clearCode, clearWifi bool) (found bool, err error) {
	var code, wifi any // nil = keep
	if in.AccessCodeSealed != "" {
		code = in.AccessCodeSealed
	}
	if in.WifiPasswordSealed != "" {
		wifi = in.WifiPasswordSealed
	}
	n, err := dbExecN(saveStayInfoSQL, in.RoomTypeID, in.Address, in.ArrivalWindow, in.Directions, in.WifiName,
		code, wifi, clearCode, clearWifi)
	return n > 0, err
}

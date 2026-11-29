package main

import (
	"encoding/json"
	"errors"
	"strconv"

	"hatamoto.dev/sdk"
)

// A guest's document and address fields are sealed by the host, one JSON
// object per guest, and stored only in stay_checkin_guests.fields_sealed. The
// sealed text is opaque: this file never parses or inspects it.

// sealContext is the context a guest's blob is sealed and opened with. It is
// built from row ids only, so a blob copied to another row does not open.
func sealContext(bookingID int64, guestNo int) string {
	return "checkin:" + strconv.FormatInt(bookingID, 10) + ":" + strconv.Itoa(guestNo)
}

// sealGuest seals the guest's sealed fields. An empty map returns "" without
// a host call: the host refuses an empty plaintext, and there is nothing to
// protect.
func sealGuest(bookingID int64, guestNo int, fields map[string]string) (string, error) {
	if len(fields) == 0 {
		return "", nil
	}
	ctx := sealContext(bookingID, guestNo)
	if !sdk.ValidSealContext(ctx) {
		return "", errors.New("seal context refused")
	}
	plain, err := json.Marshal(fields)
	if err != nil || len(plain) > sdk.MaxSealPlaintextBytes {
		return "", errors.New("sealed fields too large")
	}
	var res sdk.DataSealResult
	if err := callHost(sdk.FnDataSeal, sdk.DataSealArgs{Plaintext: string(plain), Context: ctx}, &res); err != nil {
		return "", err
	}
	if res.Sealed == "" {
		return "", errors.New("seal returned nothing")
	}
	return res.Sealed, nil
}

// openGuest opens a guest's blob with the row's own context. Only the owner
// and editor admin routes call it, never a page or a public route. Any
// failure (no sealing on this host, a changed key, another row's blob) answers
// false.
func openGuest(bookingID int64, guestNo int, sealed string) (map[string]string, bool) {
	if sealed == "" {
		return nil, false
	}
	ctx := sealContext(bookingID, guestNo)
	if !sdk.ValidSealContext(ctx) {
		return nil, false
	}
	var res sdk.DataOpenResult
	if err := callHost(sdk.FnDataOpen, sdk.DataOpenArgs{Sealed: sealed, Context: ctx}, &res); err != nil {
		return nil, false
	}
	var fields map[string]string
	if json.Unmarshal([]byte(res.Plaintext), &fields) != nil {
		return nil, false
	}
	return fields, true
}

// maskTail shows the last four characters of a value: "•••••4821". A value
// shorter than five characters shows no tail.
func maskTail(v string) string {
	r := []rune(v)
	if len(r) < 5 {
		return "•••••"
	}
	return "•••••" + string(r[len(r)-4:])
}

// checkinSteps are the only words checkinLog writes.
var checkinSteps = map[string]bool{
	"arrival": true, "guest": true, "sign": true, "reveal owner": true, "reveal editor": true,
}

// checkinLog writes one line with the booking id and a fixed step word. It is
// the only log helper check-in code uses: it never takes guest data, errors
// or request bodies.
func checkinLog(bookingID int64, step string) {
	if !checkinSteps[step] {
		step = "other"
	}
	_ = callHost(sdk.FnLog, map[string]any{"level": "info", "message": "checkin " + step + " booking=" + strconv.FormatInt(bookingID, 10)}, nil)
}

// checkinExportLog writes one line per owner export: the preset code, the
// date and how many bookings the file covers. Both words are validated before
// they get here, and no guest value or booking id is ever passed in.
func checkinExportLog(preset, date string, bookings int) {
	_ = callHost(sdk.FnLog, map[string]any{"level": "info", "message": "checkin export preset=" + preset + " date=" + date + " bookings=" + strconv.Itoa(bookings)}, nil)
}

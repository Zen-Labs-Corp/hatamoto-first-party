package main

import (
	"encoding/json"
	"encoding/json/jsontext"

	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFunc("room_from_price", roomFromPriceFunc) }

// roomFromPriceSQL is the hour price of the enabled, active room linked to the
// space entry $1, null when there is none.
const roomFromPriceSQL = `SELECT (SELECT h.hour_price FROM cb_room_hours h JOIN cb_rooms r ON r.id = h.room_id WHERE h.entry_id = $1 AND h.enabled AND r.active)`

// roomFromPriceFunc is the template func `plugin_class_booking_room_from_price
// <space entry id>`: "from EUR 25 an hour", "" when no hourly room is linked to
// the entry (or it is free). It is cached with the page, so it is only a price:
// never availability. A host failure is logged and returned so the host does
// not cache an empty answer; a panic or a bad argument gives "".
func roomFromPriceFunc(args []jsontext.Value) (out string, err error) {
	defer func() {
		if recover() != nil {
			out, err = "", nil
		}
	}()
	if len(args) != 1 {
		return "", nil
	}
	var id string
	if json.Unmarshal(args[0], &id) != nil || !entryIDRe.MatchString(id) {
		return "", nil
	}
	s, err := loadSettings()
	if err != nil {
		logStep("func settings", err)
		return "", err
	}
	var cents *int64
	if err := dbJSON(roomFromPriceSQL, &cents, id); err != nil {
		logStep("func room price", err)
		return "", err
	}
	if cents == nil || *cents <= 0 {
		return "", nil
	}
	return "from " + shortMoney(*cents, s.Currency) + " an hour", nil
}

package main

import (
	"encoding/json"

	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFunc(funcFromPrice, fromPriceFunc) }

// fromPriceFunc is the template func `plugin_stay_booking_from_price <room
// entry id>`: "from EUR 139", the lowest nightly price of the room with the tax
// included. It needs no Stripe keys. An unknown room, a room without a price,
// a bad argument or any host trouble renders nothing, never an error (a func
// that fails three times is paused).
func fromPriceFunc(args []json.RawMessage) (out string, err error) {
	defer func() {
		if recover() != nil {
			out, err = "", nil
		}
	}()
	if len(args) != 1 {
		return "", nil
	}
	var id string
	if json.Unmarshal(args[0], &id) != nil || !roomIDRe.MatchString(id) {
		return "", nil
	}
	s, ok := readFlowSettings()
	if !ok {
		return "", nil
	}
	cents, ok, err := minNightly(id, s.Base)
	if err != nil || !ok {
		return "", nil
	}
	return "from " + formatWhole(cents, s.Base.Currency), nil
}

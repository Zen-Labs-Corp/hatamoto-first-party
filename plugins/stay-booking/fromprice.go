package main

import (
	"encoding/json"
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFunc(funcFromPrice, fromPriceFunc) }

// roomPathRe is a site path a theme passes for a room card (a list item has
// only its URL): ASCII segments, no dots, so no "..".
var roomPathRe = regexp.MustCompile(`^/[A-Za-z0-9/_-]+$`)

const maxRoomPath = 200

// roomIDOf returns the room entry id for an id or a site path, "" when the
// argument is neither, the path is not a published room entry, or the host fails.
func roomIDOf(arg string) string {
	if roomIDRe.MatchString(arg) {
		return arg
	}
	if len(arg) > maxRoomPath || !roomPathRe.MatchString(arg) ||
		strings.Contains(arg, "//") || strings.Contains(arg, "..") {
		return ""
	}
	var e struct {
		ID         string `json:"id"`
		SchemaSlug string `json:"schema_slug"`
	}
	if callHost(sdk.FnEntitiesGet, map[string]any{"path": arg}, &e) != nil ||
		e.SchemaSlug != roomSchema || !roomIDRe.MatchString(e.ID) {
		return ""
	}
	return e.ID
}

// fromPriceFunc is the template func `plugin_stay_booking_from_price <room
// entry id | room path>`: "from EUR 139", the lowest nightly price of the room
// with the tax included. A path is resolved with entities.get and must be a
// room entry. It needs no Stripe keys. An unknown room, a room without a price,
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
	var arg string
	if json.Unmarshal(args[0], &arg) != nil {
		return "", nil
	}
	id := roomIDOf(arg)
	if id == "" {
		return "", nil
	}
	s, ok := readFlowSettings()
	if !ok {
		return "", nil
	}
	if !s.stripeReady() && !s.Base.AllowPayAtHotel {
		return "", nil
	}
	cents, ok, err := minNightly(id, s.Base, !s.stripeReady())
	if err != nil || !ok {
		return "", nil
	}
	return "from " + formatWhole(cents, s.Base.Currency), nil
}

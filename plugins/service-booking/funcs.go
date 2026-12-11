package main

import (
	"encoding/json"

	"hatamoto.dev/sdk/guest"
)

// The scaffold declares the template funcs of the contract; the menu part
// implements them.
const (
	funcPriceLine = "price_line"
	funcBookable  = "bookable"
	funcStaffLine = "staff_line"
)

func init() {
	for _, n := range []string{funcPriceLine, funcBookable, funcStaffLine} {
		guest.OnFunc(n, stubFunc)
	}
}

// stubFunc renders nothing until the menu part ships: empty text, never an
// error (a func that fails three times is paused).
func stubFunc(args []json.RawMessage) (string, error) { return "", nil }

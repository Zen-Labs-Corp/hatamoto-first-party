package main

import (
	"encoding/json"
	"encoding/json/jsontext"
	"strconv"

	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFunc(funcAvailability, availabilityFunc) }

// availabilityFunc is the template func `plugin_cart_availability <product id>`:
// "Sold out", "Only N left" or "". It never returns an error, whatever goes
// wrong (a func that fails three times is paused); a bad argument, a product
// that cannot be sold and a host failure all render nothing. The argument is
// the entry id, never a path.
func availabilityFunc(args []jsontext.Value) (text string, err error) {
	defer func() {
		if recover() != nil {
			text, err = "", nil
		}
	}()
	if len(args) == 0 {
		return "", nil
	}
	var id string
	if json.Unmarshal(args[0], &id) != nil || !validProductID(id) {
		return "", nil
	}
	s, err := readSettings()
	if err != nil {
		return "", nil
	}
	p, code := getProduct(id, s.Currency)
	if code != "" {
		return "", nil
	}
	stock, err := stockFor([]string{id})
	if err != nil {
		return "", nil
	}
	switch lvl := stockState(p, stock[id], s.NewStock, s.LowStock); lvl.State {
	case stockSoldOut:
		return "Sold out", nil
	case stockLow:
		return "Only " + strconv.Itoa(lvl.Left) + " left", nil
	}
	return "", nil
}

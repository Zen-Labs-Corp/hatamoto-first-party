package main

import (
	"encoding/json"
	"strconv"
	"time"

	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFunc(funcSearchDate, searchDateFunc) }

const maxDateOffset = 365

// searchDateFunc is the template func `plugin_stay_booking_search_date <days>`:
// the hotel's today plus 0 to 365 days as YYYY-MM-DD, for the dates a search
// form starts with. A missing or bad argument renders nothing, never an error
// (a func that fails three times is paused).
func searchDateFunc(args []json.RawMessage) (string, error) {
	if len(args) != 1 {
		return "", nil
	}
	days, ok := dayOffset(args[0])
	if !ok {
		return "", nil
	}
	s, ok := readFlowSettings()
	if !ok {
		return "", nil
	}
	today, err := time.Parse(dateLayout, hotelToday(s.Loc))
	if err != nil {
		return "", nil
	}
	return today.AddDate(0, 0, days).Format(dateLayout), nil
}

// dayOffset reads a JSON string or number holding a whole number 0..365.
func dayOffset(raw json.RawMessage) (int, bool) {
	var str string
	if json.Unmarshal(raw, &str) != nil {
		var n int
		if json.Unmarshal(raw, &n) != nil {
			return 0, false
		}
		str = strconv.Itoa(n)
	}
	return boundedInt(str, 0, maxDateOffset)
}

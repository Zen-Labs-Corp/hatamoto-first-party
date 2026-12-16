package main

import (
	"encoding/json"
	"strconv"

	"hatamoto.dev/sdk/guest"
)

// statFuncs are the template funcs of the manifest. Each takes one argument,
// an entry id, an entry path or "fund:<slug>", and returns plain text.
var statFuncs = map[string]func([]json.RawMessage) (string, error){
	"raised": statFunc(func(st stats) string { return formatAmount(st.RaisedMinor, st.Currency) }),
	"percent": statFunc(func(st stats) string {
		if st.GoalMinor <= 0 || st.RaisedMinor <= 0 {
			return "0"
		}
		return strconv.FormatInt(min(st.RaisedMinor*100/st.GoalMinor, 100), 10)
	}),
	"donors": statFunc(func(st stats) string { return strconv.FormatInt(st.Donors, 10) }),
	"days_left": statFunc(func(st stats) string {
		n, ok := daysLeft(st.EndsOn, siteToday())
		if !ok {
			return ""
		}
		return strconv.Itoa(n)
	}),
	"goal": statFunc(func(st stats) string {
		if st.GoalMinor <= 0 {
			return ""
		}
		return formatAmount(st.GoalMinor, st.Currency)
	}),
}

func init() {
	for name, f := range statFuncs {
		guest.OnFunc(name, f)
	}
}

// statFunc decodes one JSON string argument (anything else renders nothing),
// looks the figures up and formats them. It never returns an error, because a
// func that fails three times is paused: a failure renders nothing.
func statFunc(f func(stats) string) func([]json.RawMessage) (string, error) {
	return func(args []json.RawMessage) (out string, _ error) {
		defer func() {
			if recover() != nil {
				out = ""
			}
		}()
		var arg string
		if len(args) != 1 || json.Unmarshal(args[0], &arg) != nil {
			return "", nil
		}
		st, ok := designationStats(arg)
		if !ok {
			return "", nil
		}
		return f(st), nil
	}
}

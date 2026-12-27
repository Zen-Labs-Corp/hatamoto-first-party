package main

import (
	"encoding/json"
	"encoding/json/jsontext"
	"strconv"
	"strings"

	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnFunc("next_sessions", nextSessionsFunc)
	guest.OnFunc("teaches", teachesFunc)
	guest.OnFunc("from_price", fromPriceFunc)
	guest.OnFunc("day_pass_price", dayPassPriceFunc)
}

const (
	nextSessionsLimit = 5
	teachesLimit      = 8
)

// upcomingSQL lists the scheduled sessions of one class or instructor that
// start in the next seven days. col is one of two constants, never input.
func upcomingSQL(col string) string {
	return `SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY x.starts_at), '[]'::jsonb) FROM (SELECT s.id, s.class_id, s.class_name, r.name AS room_name, s.starts_at, s.ends_at FROM cb_sessions s JOIN cb_rooms r ON r.id = s.room_id WHERE s.kind = 'class' AND s.` + col + ` = $1 AND s.status = 'scheduled' AND s.starts_at > now() AND s.starts_at <= now() + interval '7 days' ORDER BY s.starts_at LIMIT $2) x`
}

// loadUpcoming reads at most limit upcoming sessions of a class
// (col "class_id") or an instructor (col "instructor_id") with one query.
func loadUpcoming(col, id string, limit int) ([]sessionRow, error) {
	var rows []sessionRow
	err := dbJSON(upcomingSQL(col), &rows, id, limit)
	return rows, err
}

// upcomingText runs a func: one entry id argument, the sessions as text. A bad
// argument or a panic gives "" and no error. A host failure is logged and
// returned with "", so the host does not cache the page with an empty answer.
// line writes one session.
func upcomingText(args []jsontext.Value, col string, limit int, line func(sessionRow, string) string) (out string, err error) {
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
	rows, err := loadUpcoming(col, id, limit)
	if err != nil {
		logStep("func sessions", err)
		return "", err
	}
	parts := make([]string, 0, len(rows))
	for _, r := range rows {
		parts = append(parts, line(r, r.StartsAt.In(s.Loc).Format("Mon 15:04")))
	}
	return strings.Join(parts, ", "), nil
}

// nextSessionsFunc is the template func `plugin_class_booking_next_sessions
// <class entry id>`: "Mon 07:00, Wed 07:00".
func nextSessionsFunc(args []jsontext.Value) (string, error) {
	return upcomingText(args, "class_id", nextSessionsLimit, func(_ sessionRow, when string) string { return when })
}

// teachesFunc is the template func `plugin_class_booking_teaches <instructor
// entry id>`: "Reformer Foundations Mon 07:00, Reformer Strength Mon 18:00".
func teachesFunc(args []jsontext.Value) (string, error) {
	return upcomingText(args, "instructor_id", teachesLimit, func(r sessionRow, when string) string { return r.ClassName + " " + when })
}

// dayPassPriceFunc is the template func `plugin_class_booking_day_pass_price`:
// the day pass on sale as text, "EUR 25 a day", with the cheapest day pack
// after it, "EUR 25 a day or 10 days for EUR 210"; "" when no day pass is on
// sale. It is cached with the page, so it is only prices: never spaces left,
// arrival text or anything of the visitor. A host failure is logged and
// returned so the host does not cache an empty answer; a panic gives "".
func dayPassPriceFunc(args []jsontext.Value) (out string, err error) {
	defer func() {
		if recover() != nil {
			out, err = "", nil
		}
	}()
	ps, err := loadProducts()
	if err != nil {
		logStep("func products", err)
		return "", err
	}
	return dayPassPriceText(ps), nil
}

// dayPassPriceText picks the cheapest active day drop-in, and the active day
// pack with the lowest price per day, from the products.
func dayPassPriceText(ps []product) string {
	var day, pack *product
	for i, p := range ps {
		if !p.Active || p.AppliesTo != appliesDay {
			continue
		}
		switch {
		case p.Kind == "drop-in" && (day == nil || p.PriceCents < day.PriceCents):
			day = &ps[i]
		case p.Kind == "pack" && p.Credits != nil && *p.Credits > 1 && (pack == nil || p.PriceCents*int64(*pack.Credits) < pack.PriceCents*int64(*p.Credits)):
			pack = &ps[i]
		}
	}
	if day == nil {
		return ""
	}
	out := shortMoney(day.PriceCents, day.Currency) + " a day"
	if pack != nil {
		out += " or " + strconv.Itoa(*pack.Credits) + " days for " + shortMoney(pack.PriceCents, pack.Currency)
	}
	return out
}

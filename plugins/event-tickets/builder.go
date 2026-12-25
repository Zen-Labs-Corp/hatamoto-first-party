package main

import (
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// sourceTickets lists the ticket types on sale for the page's own event.
const (
	sourceTickets = "ext.event-tickets.tickets"
	sourceNext    = "ext.event-tickets.next"
	sourceTimes   = "ext.event-tickets.times"
	sourceEntries = "ext.event-tickets.entries"
)

func init() { guest.OnFilter(sdk.BuilderData, answerBuilder) }

var errTicketsUnavailable = errors.New("builder data unavailable")

// answerBuilder answers the tickets source and leaves other requests alone.
// It reads one table and never the event itself, so no event attribute (the
// join link above all) can reach a cached page. Counts may be as old as the
// page cache; the RSVP route re-checks capacity atomically. When the table
// cannot be read the filter fails (without the database error): the host
// renders the page with empty props and keeps it out of the page cache.
func answerBuilder(r sdk.BuilderDataRequest) (sdk.BuilderDataRequest, error) {
	var types []ticketType
	currency := ""
	loaded := false
	failed := false
	for _, q := range r.Requests {
		res := sdk.BuilderDataResult{ID: q.ID}
		switch q.Source {
		case sourceTickets:
			if r.EntityID != "" {
				if !loaded {
					loaded = true
					currency = loadSettings().Currency
					all, err := listTypes(r.EntityID)
					if err != nil {
						failed = true
					} else {
						for _, t := range all {
							if t.OnSale {
								types = append(types, t)
							}
						}
					}
				}
				for _, t := range types[:min(len(types), limitOf(q.Limit))] {
					res.Items = append(res.Items, ticketItem(t, currency))
				}
			}
		case sourceNext:
			items, err := nextItems(r.EntityID, limitOf(q.Limit))
			failed = failed || err != nil
			res.Items = items
		case sourceTimes:
			v, err := timesValue(r.EntityID)
			failed = failed || err != nil
			res.Value = v
		case sourceEntries:
			items, err := entriesItems(paramString(q.Params, "type"), limitOf(q.Limit))
			failed = failed || err != nil
			res.Items = items
		default:
			continue
		}
		r.Results = append(r.Results, res)
	}
	if failed {
		return r, errTicketsUnavailable
	}
	return r, nil
}

// limitOf clamps a query's item limit to what the host accepts.
func limitOf(limit int) int {
	if limit <= 0 || limit > sdk.MaxBuilderDataItems {
		return sdk.MaxBuilderDataItems
	}
	return limit
}

// paramString reads a text param of a loop query, empty when absent.
func paramString(params map[string]any, key string) string {
	s, _ := params[key].(string)
	return strings.TrimSpace(s)
}

func ticketItem(t ticketType, currency string) sdk.BuilderDataItem {
	left := max(t.Capacity-t.Taken, 0)
	attrs := map[string]string{
		"type_id":  strconv.FormatInt(t.ID, 10),
		"event_id": t.EventID,
		"price":    formatMoney(t.Price, currency),
		"left":     strconv.Itoa(left),
		"sold_out": "",
		"waitlist": "",
	}
	if left == 0 {
		attrs["sold_out"] = "1"
		if t.Waitlist {
			attrs["waitlist"] = "1"
		}
	}
	attrs["sale_state"] = t.saleState(now())
	if t.SaleStartsAt != nil {
		attrs["sale_starts_at"] = t.SaleStartsAt.UTC().Format(time.RFC3339)
	}
	if t.SaleEndsAt != nil {
		attrs["sale_ends_at"] = t.SaleEndsAt.UTC().Format(time.RFC3339)
	}
	return sdk.BuilderDataItem{Title: capString(t.Name), Attrs: attrs}
}

// capString shortens s to at most sdk.MaxBuilderDataString bytes on a rune
// boundary, replacing invalid UTF-8.
func capString(s string) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) <= sdk.MaxBuilderDataString {
		return s
	}
	s = s[:sdk.MaxBuilderDataString]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

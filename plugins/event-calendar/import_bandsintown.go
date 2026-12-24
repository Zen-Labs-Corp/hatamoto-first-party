package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// The bandsintown source reads one profile's upcoming events from the
// service's public API with one request, no paging. The key goes into the
// request address (the service takes it no other way) and nowhere else: never
// into a reason, a progress line, the summary, the buffer or a stored link.
// The service echoes the key inside the links it returns; stripKey removes it.

const (
	bandsintownAPI    = "https://rest.bandsintown.com/artists/"
	maxImportLineup   = 12
	bandsintownKeyArg = "app_id"
)

// bitEvent is the part of an event the import reads from the answer.
type bitEvent struct {
	ID             string `json:"id"`
	URL            string `json:"url"`
	Datetime       string `json:"datetime"`
	OnSaleDatetime string `json:"on_sale_datetime"`
	Title          string `json:"title"`
	Description    string `json:"description"`
	Venue          struct {
		Name          string `json:"name"`
		City          string `json:"city"`
		Region        string `json:"region"`
		Country       string `json:"country"`
		StreetAddress string `json:"street_address"`
		PostalCode    string `json:"postal_code"`
	} `json:"venue"`
	Lineup []string `json:"lineup"`
	Offers []struct {
		Type   string `json:"type"`
		URL    string `json:"url"`
		Status string `json:"status"`
	} `json:"offers"`
}

// bandsintownKey reads the key; empty when none is set.
func bandsintownKey() string {
	var raw struct {
		Key string `json:"bandsintown_key"`
	}
	_ = callHost(sdk.FnSettingsGet, struct{}{}, &raw)
	return strings.TrimSpace(raw.Key)
}

// bandsintownPath escapes a profile name for the address path. The service
// wants a few characters escaped twice.
func bandsintownPath(name string) string {
	return strings.NewReplacer("%2F", "%252F", "%3F", "%253F", "%2A", "%252A", "%22", "%27C").Replace(url.PathEscape(name))
}

// fetchBandsintown reads a profile's upcoming events; the reason is short and
// holds neither the address nor the key.
func fetchBandsintown(name, key string, loc *time.Location) ([]importEvent, string) {
	return fetchBandsintownWithin(name, key, loc, now(), importFetchMs)
}

// fetchBandsintownWithin is fetchBandsintown with the moment that tells a past
// on-sale time from a future one and the fetch timeout in milliseconds.
func fetchBandsintownWithin(name, key string, loc *time.Location, at time.Time, timeoutMs int) ([]importEvent, string) {
	switch {
	case key == "":
		return nil, "no Bandsintown key is set"
	case name == "":
		return nil, "the source has no profile name"
	}
	addr := bandsintownAPI + bandsintownPath(name) + "/events?" + bandsintownKeyArg + "=" + url.QueryEscape(key) + "&date=upcoming"
	var res fetched
	err := callHost(sdk.FnHTTPFetch, map[string]any{
		"method": "GET", "url": addr, "timeout_ms": timeoutMs,
		"headers": map[string]string{"Accept": "application/json", "User-Agent": "hatamoto-event-calendar"},
	}, &res)
	switch {
	case err != nil:
		return nil, "the address could not be fetched"
	case res.Truncated:
		return nil, "the answer was too large"
	case res.Status == 401 || res.Status == 403:
		return nil, "the Bandsintown key was refused"
	case res.Status == 404:
		return nil, "the profile name was not found"
	case res.Status != 200:
		return nil, fmt.Sprintf("the answer was status %d", res.Status)
	}
	var list []bitEvent
	if json.Unmarshal([]byte(res.Body), &list) != nil {
		var failure struct {
			Message string `json:"errorMessage"`
		}
		if json.Unmarshal([]byte(res.Body), &failure) == nil && failure.Message != "" {
			return nil, "the profile name was not found"
		}
		return nil, "the answer was not Bandsintown data"
	}
	var out []importEvent
	for _, e := range list {
		if ev, ok := e.importEvent(key, loc, at); ok {
			out = append(out, ev)
		}
	}
	return out, ""
}

// importEvent maps one answer event; false when it has no id, no start or no
// title to show.
func (e bitEvent) importEvent(key string, loc *time.Location, at time.Time) (importEvent, bool) {
	start, err := time.ParseInLocation("2006-01-02T15:04:05", strings.TrimSpace(e.Datetime), loc)
	if err != nil || e.ID == "" || len(e.ID) > maxImportUID {
		return importEvent{}, false
	}
	ev := importEvent{
		UID: "bandsintown:" + e.ID, Start: start,
		Description: cleanText(e.Description, maxImportText, true),
		Venue:       cleanText(e.Venue.Name, maxImportTitle, false),
		City:        cleanText(e.Venue.City, maxImportTitle, false),
	}
	var parts []string
	for _, p := range []string{e.Venue.StreetAddress, e.Venue.PostalCode, e.Venue.Region, e.Venue.Country} {
		if p = cleanText(p, maxImportTitle, false); p != "" {
			parts = append(parts, p)
		}
	}
	ev.Address = strings.Join(parts, ", ")
	for _, n := range e.Lineup {
		if n = cleanText(n, maxImportTitle, false); n != "" && len(ev.Lineup) < maxImportLineup {
			ev.Lineup = append(ev.Lineup, n)
		}
	}
	ev.Title = cleanText(e.Title, maxImportTitle, false)
	if ev.Title == "" {
		ev.Title = ev.City
	}
	if ev.Title == "" {
		ev.Title = ev.Venue
	}
	if ev.Title == "" && len(ev.Lineup) > 0 {
		ev.Title = ev.Lineup[0]
	}
	if ev.Title == "" {
		return importEvent{}, false
	}

	link, status := e.URL, ""
	for _, o := range e.Offers {
		if strings.EqualFold(strings.TrimSpace(o.Type), "Tickets") {
			link, status = o.URL, o.Status
			break
		}
	}
	if link = stripKey(link, key); isAbsoluteURL(link) && len(link) <= maxImportURLLen {
		ev.TicketURL = link
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "available":
		ev.Availability = "on_sale"
	case "sold out":
		ev.Availability = "sold_out"
	}
	if t, err := time.ParseInLocation("2006-01-02T15:04:05", strings.TrimSpace(e.OnSaleDatetime), loc); err == nil {
		ev.OnSale = t
		if t.After(at) {
			ev.Availability = "not_yet"
		}
	}
	return ev, true
}

// stripKey removes the key argument from a link the service returned. It is
// empty when the link does not parse or still holds the key afterwards.
func stripKey(raw, key string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || raw == "" {
		return ""
	}
	q := u.Query()
	q.Del(bandsintownKeyArg)
	u.RawQuery = q.Encode()
	out := u.String()
	if key != "" && (strings.Contains(out, key) || strings.Contains(out, url.QueryEscape(key))) {
		return ""
	}
	return out
}

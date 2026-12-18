package main

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/url"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	routeFeed    = "/feed" // the route pattern; feedRoute is the public path
	feedItems    = 50
	feedNotFound = "not found"
)

// serveFeed is GET /feed?s=<token>: the 50 newest entries of a saved search as
// RSS 2.0. The search comes from the signed snapshot that the search section
// links (a route has no page props to read), signed under its own domain, so
// no other field of this plugin is accepted as a token. It answers 404 for a
// missing, bad or tampered token. The answer is cached for five minutes.
func serveFeed(r sdk.HTTPRequest) sdk.HTTPResponse {
	token := ""
	if v := r.Query["s"]; len(v) > 0 {
		token = v[0]
	}
	key, err := hmacSecret()
	if err != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	raw, ok := verifyFeed(key, token)
	var snap alertFilters
	if !ok || json.Unmarshal(raw, &snap) != nil || snap.V != alertSnapshotV || sitePath(snap.Path) == "" {
		return plain(http.StatusNotFound, feedNotFound)
	}
	s, ok := readSettings()
	if !ok {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	spec, q := snap.spec()
	b := buildSearch(spec, q, s, false)
	sql, args := feedSQL(b)
	var res struct {
		Rows []feedRow `json:"rows"`
	}
	if err := dbJSON(sql, &res, args...); err != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	var site struct {
		URL string `json:"url"`
	}
	err = callHost(sdk.FnEntitiesGet, map[string]any{"path": snap.Path}, &site)
	if isNotFound(err) { // the page was deleted or unpublished
		return plain(http.StatusNotFound, feedNotFound)
	}
	if err != nil || originOf(site.URL) == "" {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	origin := originOf(site.URL)
	body, err := feedXML(origin, snap, token, res.Rows)
	if err != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Headers: map[string]string{
		"Content-Type":  "application/rss+xml; charset=utf-8",
		"Cache-Control": "public, max-age=300",
	}, Body: body}
}

type feedRow struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	ListedAt  string `json:"listed_at"`
	Address   any    `json:"address"`
	Town      any    `json:"town"`
	Precision string `json:"precision"`
}

// feedSQL selects the newest entries within the conditions of the search
// (which leave out hidden and archived statuses). Every value is bound.
func feedSQL(b searchSQL) (string, []any) {
	var a argList
	w := where(&a, b.Base, b.User)
	col := [2]string{a.add(b.cols[0]), a.add(b.cols[1])} // address and town
	sql := `SELECT jsonb_build_object('rows', COALESCE((SELECT jsonb_agg(jsonb_build_object('name', h.name, 'path', h.path,
    'listed_at', h.listed_at, 'address', h.facets -> ` + col[0] + `::text, 'town', h.facets -> ` + col[1] + `::text, 'precision', h.location_precision) ORDER BY h.listed_at DESC, h.entity_id)
  FROM (SELECT * FROM lst_entries WHERE ` + w + ` ORDER BY listed_at DESC, entity_id LIMIT ` + a.add(feedItems) + `::int) h), '[]'::jsonb))`
	return sql, a.args
}

type rssDoc struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Atom    string     `xml:"xmlns:atom,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Self        rssSelf   `xml:"atom:link"`
	Items       []rssItem `xml:"item"`
}

type rssSelf struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

type rssItem struct {
	Title       string  `xml:"title"`
	Link        string  `xml:"link"`
	GUID        rssGUID `xml:"guid"`
	PubDate     string  `xml:"pubDate,omitempty"`
	Description string  `xml:"description,omitempty"`
}

type rssGUID struct {
	PermaLink string `xml:"isPermaLink,attr"`
	Value     string `xml:",chardata"`
}

// feedXML writes the RSS document. encoding/xml escapes every text.
func feedXML(origin string, snap alertFilters, token string, rows []feedRow) (string, error) {
	title := plainText(snap.Title, false)
	if title == "" {
		title = "All entries"
	}
	ch := rssChannel{
		Title: title, Link: origin + sitePath(snap.Path), Description: title,
		Self: rssSelf{Href: origin + feedRoute + "?s=" + url.QueryEscape(token), Rel: "self", Type: "application/rss+xml"},
	}
	for _, r := range rows {
		path := sitePath(r.Path)
		if path == "" {
			continue
		}
		link := origin + path
		it := rssItem{Title: plainText(r.Name, false), Link: link, GUID: rssGUID{PermaLink: "true", Value: link}}
		if t, err := time.Parse(time.RFC3339Nano, r.ListedAt); err == nil {
			it.PubDate = t.UTC().Format(time.RFC1123Z)
		}
		var place []string
		for _, v := range []any{streetFor(r.Precision, r.Address), r.Town} {
			if p := plainText(attrText(v), false); p != "" {
				place = append(place, p)
			}
		}
		it.Description = strings.Join(place, ", ")
		ch.Items = append(ch.Items, it)
	}
	out, err := xml.MarshalIndent(rssDoc{Version: "2.0", Atom: "http://www.w3.org/2005/Atom", Channel: ch}, "", " ")
	if err != nil {
		return "", err
	}
	return xml.Header + string(out), nil
}

package main

import (
	"net/http"
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("GET /admin/menus", serveMenus) }

const maxPosterMenus = 50

var posterSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

type posterJSON struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	URL  string `json:"url"`
	QR   string `json:"qr"`
}

// serveMenus is GET /admin/menus: every published menu (not only today's, the
// owner prints ahead) with its address and a QR code as a data: URI, plus the
// code of the /menu page. No address ever carries a query: a printed code
// must hit the page cache. Nothing is fetched from outside.
func serveMenus(_ sdk.HTTPRequest) sdk.HTTPResponse {
	es, err := listEntries(menuSchema)
	if err != nil {
		logStep("menus", err)
		return unavailable()
	}
	sortMenus(es)
	base := plainAddress(menuPageURL())
	rows := []posterJSON{}
	for _, e := range es {
		if len(rows) >= maxPosterMenus {
			break
		}
		if !posterSlugRe.MatchString(e.Slug) {
			continue
		}
		u := ""
		switch {
		case base != "":
			u = base + "#" + e.Slug
		case isAbsoluteURL(plainAddress(e.URL)):
			u = plainAddress(e.URL)
		}
		row := posterJSON{Slug: e.Slug, Name: strings.TrimSpace(e.Name), URL: u}
		if u != "" {
			row.QR = qrDataURI(u)
		}
		rows = append(rows, row)
	}
	noAddress := base == ""
	for _, r := range rows {
		if r.URL != "" {
			noAddress = false
		}
	}
	qrMenu := ""
	if base != "" {
		qrMenu = qrDataURI(base)
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "menu_url": base, "qr": qrMenu, "menus": rows, "no_address": noAddress,
	})
}

// plainAddress drops a query and a fragment from an address.
func plainAddress(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	return u
}

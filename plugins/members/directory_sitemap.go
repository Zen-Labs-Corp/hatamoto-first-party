package main

import (
	"net/url"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.SitemapURLsF, sitemapFilter) }

// maxSitemapProfiles keeps the directory entry and its profiles under the
// 5,000 rows one plugin may add to a sitemap file.
const maxSitemapProfiles = 4999

// sqlDirectorySitemap is the listed profiles of members on a current plan:
// slug and last change as a date, in slug order. Arguments: 1 now, 2 grace days.
var sqlDirectorySitemap = `SELECT coalesce(jsonb_agg(jsonb_build_object('slug', t.slug, 'lastmod', t.lastmod) ORDER BY t.slug), '[]'::jsonb) FROM (` +
	`SELECT l.slug, to_char(coalesce(l.changed_at, l.approved_at, l.created_at), 'YYYY-MM-DD') AS lastmod ` +
	`FROM listings l JOIN members m ON m.id = l.member_id WHERE l.state = 'listed' AND l.slug IS NOT NULL AND ` + currentPlan("$1::timestamptz", "$2::int") + ` ` +
	`ORDER BY l.slug LIMIT 4999) t`

// sitemapFilter adds the directory page and one row per listed profile to the
// misc sitemap, in public mode with the directory on. Core merges the rows
// as they are, so they are absolute: the base is the URL core gives the
// /directory entry. It fails open: any problem returns v as it came.
func sitemapFilter(v sdk.SitemapURLs) (out sdk.SitemapURLs, err error) {
	if v.Group != "misc" || v.Segment != "" {
		return v, nil
	}
	defer func() {
		if recover() != nil {
			out, err = v, nil
		}
	}()
	s, serr := loadSettings()
	if serr != nil || !s.DirectoryEnabled || s.dirMode() != "public" {
		return v, nil
	}
	var e struct {
		URL string `json:"url"`
	}
	if callHost(sdk.FnEntitiesGet, map[string]string{"path": pathDirectory}, &e) != nil {
		return v, nil
	}
	u, perr := url.Parse(e.URL)
	if perr != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return v, nil
	}
	u.RawQuery, u.Fragment = "", ""
	base := u.String()
	var rows []struct {
		Slug    string `json:"slug"`
		LastMod string `json:"lastmod"`
	}
	if dbJSON(sqlDirectorySitemap, &rows, timeArg(now()), s.graceDays()) != nil {
		return v, nil
	}
	add := append([]sdk.SitemapURL{}, v.Add...)
	room := sdk.MaxSitemapAdditions - len(add)
	push := func(row sdk.SitemapURL) {
		if room > 0 {
			add = append(add, row)
			room--
		}
	}
	push(sdk.SitemapURL{Loc: base})
	for _, r := range rows[:min(len(rows), maxSitemapProfiles)] {
		push(sdk.SitemapURL{Loc: base + "?member=" + url.QueryEscape(r.Slug), LastMod: r.LastMod})
	}
	v.Add = add
	return v, nil
}

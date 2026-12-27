package main

import (
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"hatamoto.dev/sdk"
)

const (
	directoryType = "members_directory"
	profileType   = "members_profile"
	maxDirPage    = 1000
	maxDirQuery   = 100
)

var dirLetterRe = regexp.MustCompile(`^[A-Z]$`)

// directoryPage fills /directory: the search and the results, or, with
// ?member=<slug>, one profile in place of the directory block. With the
// directory off the page is returned after the settings read, untouched. It
// never fails a render: a host error or a panic leaves the page as it was.
func directoryPage(p sdk.PageContext) (out sdk.PageContext, err error) {
	out = p
	defer func() {
		if recover() != nil {
			out, err = p, nil
		}
	}()
	s, err := loadSettings()
	if err != nil || !s.DirectoryEnabled || !s.signInEnabled() {
		return p, nil
	}
	sess, cookies, ok := currentSession(p.Cookies[sessionCookie])
	if !ok {
		sess, cookies = nil, nil
	}
	v := directoryViewer(sess, s)
	d := normaliseFields(s.DirectoryFields)
	slug := p.Query["member"]
	q := dirQuery{Q: p.Query["q"], Type: p.Query["type"], Letter: p.Query["letter"], F1: p.Query["f1"], F2: p.Query["f2"]}
	q.Page, _ = strconv.Atoi(p.Query["page"])
	if slug != "" {
		out = placeBlock(swapDirectoryBlock(p), profileType, profileContent(slug, v, d, s))
	} else {
		out = placeBlock(p, directoryType, directoryContent(q, v, d, s))
	}
	out.SetCookies = append(append([]sdk.SetCookie(nil), p.SetCookies...), cookies...)
	return out, nil
}

// swapDirectoryBlock retypes the first directory block to a profile block, so
// the page never shows both.
func swapDirectoryBlock(p sdk.PageContext) sdk.PageContext {
	blocks := append([]sdk.Block(nil), p.Blocks...)
	for i, b := range blocks {
		if b.Type == directoryType {
			blocks[i].Type = profileType
			break
		}
	}
	p.Blocks = blocks
	return p
}

// dirOption is one choice of a filter, for the template.
type dirOption = map[string]any

func directoryContent(q dirQuery, v dirViewer, d dirFields, s settings) map[string]any {
	c := map[string]any{"mode": s.dirMode(), "intro": oneLine(s.DirectoryIntro), "title": "Find a member"}
	if s.dirMode() == "members" && !v.Current {
		c["locked"] = true
		c["signin_url"] = "/signin?from=" + url.QueryEscape(pathDirectory)
		return c
	}
	tiers, err := loadTierNames()
	if err != nil {
		logWarn("directory: tiers " + hostCode(err))
		tiers = map[string]string{}
	}
	q = cleanDirQuery(q, d, tiers)
	var pg dirPage
	if pg, err = loadDirectoryPage(q, d, s); err != nil {
		logWarn("directory: page " + hostCode(err))
	}
	ids := make([]int64, len(pg.Rows))
	for i, r := range pg.Rows {
		ids[i] = r.MemberID
	}
	vals, err := loadDirectoryValues(ids, d, v.Current, v.Anonymous)
	if err != nil {
		logWarn("directory: values " + hostCode(err))
	}
	byMember := map[int64]map[string][]string{}
	for _, x := range vals {
		if byMember[x.MemberID] == nil {
			byMember[x.MemberID] = map[string][]string{}
		}
		byMember[x.MemberID][x.Key] = append(byMember[x.MemberID][x.Key], x.Value)
	}
	results := make([]map[string]any, len(pg.Rows))
	for i, r := range pg.Rows {
		var line []string
		for _, f := range []*directoryField{d.F1, d.F2} {
			if f != nil && f.Visibility == "public" {
				line = append(line, byMember[r.MemberID][f.Key]...)
			}
		}
		if t := dirTierName(r.Tier, tiers); t != "" {
			line = append(line, t)
		}
		res := map[string]any{"slug": r.Slug, "name": r.Name, "initials": initials(r.Name), "line": strings.Join(line, " · "),
			"tier": dirTierName(r.Tier, tiers), "href": dirHref(dirQuery{}, "member", r.Slug)}
		if r.Since != nil {
			res["since"] = *r.Since
		}
		results[i] = res
	}
	size := s.dirPageSize()
	pages := max((pg.Count+size-1)/size, 1)
	page := max(q.Page, 1)
	c["query"], c["count"], c["page"], c["pages"] = q.Q, pg.Count, page, pages
	c["count_text"] = dirCountText(pg.Count)
	c["has_pages"] = pages > 1 // a bool: JSON numbers reach the template as float64, which gt cannot compare with 1
	c["filters"] = dirFilters(q, d, tiers)
	c["letters"] = dirLetters(q)
	c["results"] = results
	c["pages_links"], c["prev_href"], c["next_href"] = dirPageLinks(q, page, pages)
	if q != (dirQuery{Page: q.Page}) {
		c["reset_href"] = pathDirectory
	}
	return c
}

// cleanDirQuery drops what the visitor may not ask for: a long search, a
// letter that is not A-Z, a page out of range, a filter value that is not an
// option of its field, a type that is not a tier.
func cleanDirQuery(q dirQuery, d dirFields, tiers map[string]string) dirQuery {
	q.Q = strings.TrimSpace(q.Q)
	if len([]rune(q.Q)) > maxDirQuery {
		q.Q = string([]rune(q.Q)[:maxDirQuery])
	}
	if !dirLetterRe.MatchString(q.Letter) {
		q.Letter = ""
	}
	q.Page = min(max(q.Page, 1), maxDirPage)
	if _, ok := tiers[q.Type]; !ok {
		q.Type = ""
	}
	if d.F1 == nil || !slices.Contains(d.F1.Options, q.F1) {
		q.F1 = ""
	}
	if d.F2 == nil || !slices.Contains(d.F2.Options, q.F2) {
		q.F2 = ""
	}
	return q
}

// dirHref is the /directory link of a query, with one key changed. Keys at
// their default are left out, so the links stay short and stable.
func dirHref(q dirQuery, key, val string) string {
	u := url.Values{}
	set := func(k, v string) {
		if v != "" {
			u.Set(k, v)
		}
	}
	set("q", q.Q)
	set("type", q.Type)
	set("letter", q.Letter)
	set("f1", q.F1)
	set("f2", q.F2)
	if q.Page > 1 {
		u.Set("page", strconv.Itoa(q.Page))
	}
	if val == "" {
		u.Del(key)
	} else {
		u.Set(key, val)
	}
	if enc := u.Encode(); enc != "" {
		return pathDirectory + "?" + enc
	}
	return pathDirectory
}

// dirFilterHref is a link that changes the letter or the page: the page
// resets when the letter changes.
func dirFilterHref(q dirQuery, key, val string) string {
	if key == "letter" {
		q.Page = 1
	}
	return dirHref(q, key, val)
}

func dirFilters(q dirQuery, d dirFields, tiers map[string]string) []map[string]any {
	out := []map[string]any{}
	for i, f := range []*directoryField{d.F1, d.F2} {
		if f == nil || len(f.Options) == 0 {
			continue
		}
		opts := make([]dirOption, len(f.Options))
		for j, o := range f.Options {
			opts[j] = dirOption{"value": o, "label": o}
		}
		sel := q.F1
		if i == 1 {
			sel = q.F2
		}
		out = append(out, map[string]any{"key": "f" + strconv.Itoa(i+1), "label": f.Label, "options": opts, "selected": sel})
	}
	if len(tiers) > 0 {
		slugs := make([]string, 0, len(tiers))
		for slug := range tiers {
			slugs = append(slugs, slug)
		}
		slices.SortFunc(slugs, func(a, b string) int { return strings.Compare(strings.ToLower(tiers[a]), strings.ToLower(tiers[b])) })
		opts := make([]dirOption, len(slugs))
		for i, slug := range slugs {
			opts[i] = dirOption{"value": slug, "label": tiers[slug]}
		}
		out = append(out, map[string]any{"key": "type", "label": "Type", "options": opts, "selected": q.Type})
	}
	return out
}

// dirLetters is A to Z; the chosen letter's link clears it.
func dirLetters(q dirQuery) []map[string]any {
	out := make([]map[string]any, 26)
	for i := range out {
		l := string(rune('A' + i))
		on := q.Letter == l
		href := dirFilterHref(q, "letter", l)
		if on {
			href = dirFilterHref(q, "letter", "")
		}
		out[i] = map[string]any{"letter": l, "href": href, "on": on}
	}
	return out
}

// dirPageLinks are the numbered links around the current page, and the
// previous and next links ("" at the ends).
func dirPageLinks(q dirQuery, page, pages int) (links []map[string]any, prev, next string) {
	for n := max(page-4, 1); n <= min(page+4, pages); n++ {
		links = append(links, map[string]any{"n": n, "href": dirHref(withPage(q, n), "", ""), "on": n == page})
	}
	if page > 1 {
		prev = dirHref(withPage(q, page-1), "", "")
	}
	if page < pages {
		next = dirHref(withPage(q, page+1), "", "")
	}
	return links, prev, next
}

func withPage(q dirQuery, n int) dirQuery { q.Page = n; return q }

func dirTierName(slug string, tiers map[string]string) string {
	if slug == "" {
		return ""
	}
	if n := tiers[slug]; n != "" {
		return n
	}
	return slug
}

// initials are the first letter or digit of the first two words of a name that
// have one; punctuation such as the "&" in "Ash & Kiln" is skipped.
func initials(name string) string {
	var out []rune
	for _, w := range strings.Fields(name) {
		if len(out) == 2 {
			break
		}
		for _, r := range w {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				out = append(out, unicode.ToUpper(r))
				break
			}
		}
	}
	return string(out)
}

// profileContent is the profile section content for a slug. Every case that is
// not a current, listed member gives the same not_listed content. Members-only
// values are read only for a viewer on a current plan.
func profileContent(slug string, v dirViewer, d dirFields, s settings) map[string]any {
	gone := map[string]any{"not_listed": true, "back_href": pathDirectory}
	if s.dirMode() == "members" && !v.Current {
		return gone
	}
	row, err := loadDirectoryProfile(slug, s)
	if err != nil {
		logWarn("directory: profile " + hostCode(err))
		return gone
	}
	if row == nil {
		return gone
	}
	vals, err := loadDirectoryValues([]int64{row.MemberID}, d, v.Current, v.Anonymous)
	if err != nil {
		logWarn("directory: values " + hostCode(err))
	}
	tiers, err := loadTierNames()
	if err != nil {
		logWarn("directory: tiers " + hostCode(err))
	}
	c := map[string]any{"name": row.Name, "tier": dirTierName(row.Tier, tiers), "current": true, "back_href": pathDirectory}
	if row.Since != nil {
		c["since"] = *row.Since
	}
	fields := []map[string]any{}
	hidden := false
	for _, f := range d.listing() {
		var got []string
		for _, x := range vals {
			if x.Key == f.Key && x.Value != "" && (f.Kind != "url" || httpURL(x.Value)) {
				got = append(got, x.Value)
			}
		}
		if f.Visibility == "members" && !v.Current {
			hidden = true
		}
		if len(got) > 0 {
			fields = append(fields, map[string]any{"label": f.Label, "value": strings.Join(got, ", "), "kind": f.Kind})
		}
	}
	c["fields"] = fields
	if hidden {
		c["members_only_hidden"] = true
		c["signin_url"] = "/signin?from=" + url.QueryEscape(pathDirectory+"?member="+url.QueryEscape(slug))
	}
	return c
}

// httpURL says whether s is an http or https URL with a host.
func httpURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// dirCountText is the result line: "1 member matches", "7 members match".
func dirCountText(n int) string {
	if n == 1 {
		return "1 member matches"
	}
	return strconv.Itoa(n) + " members match"
}

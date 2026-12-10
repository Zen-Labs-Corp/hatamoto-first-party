package main

import (
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"hatamoto.dev/sdk"
)

const (
	maxQuery       = 100
	maxResults     = 10
	excerptLen     = 160
	excerptLead    = 40
	scoreTitle     = 3
	scoreDesc      = 2
	scoreText      = 1
	searchCacheSec = 60
)

type searchResult struct {
	Title   string `json:"title"`
	Section string `json:"section"`
	Group   string `json:"group"`
	Path    string `json:"path"`
	Excerpt string `json:"excerpt"`
}

type searchReply struct {
	Results []searchResult `json:"results"`
	AllURL  string         `json:"all_url"`
}

// first returns the first value of a query parameter, or "".
func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

// handleSearch answers the reader's query from the cached index. It never
// fails: an index that cannot be built gives an empty result.
func handleSearch(r sdk.HTTPRequest) sdk.HTTPResponse {
	q := strings.TrimSpace(first(r.Query["q"]))
	if runes := []rune(q); len(runes) > maxQuery {
		q = strings.TrimSpace(string(runes[:maxQuery]))
	}
	empty := searchReply{Results: []searchResult{}}
	if q == "" {
		return replyCached(http.StatusOK, empty, searchCacheSec)
	}
	limit := maxResults
	if n, err := strconv.Atoi(first(r.Query["limit"])); err == nil && n >= 1 && n < limit {
		limit = n
	}
	cfg := loadConfig()
	out := searchReply{
		Results: []searchResult{},
		AllURL:  "/search?type=" + url.QueryEscape(cfg.slug) + "&q=" + url.QueryEscape(q),
	}
	entries, err := loadIndex(cfg.slug)
	if err != nil {
		logf("warn", "search index unavailable: %v", err)
		return replyCached(http.StatusOK, out, searchCacheSec)
	}
	terms := strings.Fields(lower(q))
	for _, e := range rank(entries, terms, limit) {
		out.Results = append(out.Results, searchResult{
			Title: e.Title, Section: e.Section, Group: e.Group, Path: e.Path, Excerpt: excerpt(e, terms),
		})
	}
	return replyCached(http.StatusOK, out, searchCacheSec)
}

// lower keeps the rune count, so positions found in the lower-cased text hold
// in the original.
func lower(s string) string { return strings.Map(unicode.ToLower, s) }

// rank returns the entries that contain every term, best first, at most limit.
// A term scores 3 in the title, 2 in the description and 1 in the body text.
func rank(entries []searchEntry, terms []string, limit int) []indexEntry {
	type hit struct {
		e     indexEntry
		title string // lower-cased, for the tie-break
		score int
	}
	var hits []hit
	for i := range entries {
		e := &entries[i]
		if !e.prepared {
			l := lowerEntry(e.indexEntry)
			e = &l
		}
		text, title, desc := e.text, e.title, e.text[:e.descEnd]
		total := 0
		for _, t := range terms {
			s := 0
			switch {
			case strings.Contains(title, t):
				s = scoreTitle
			case strings.Contains(desc, t):
				s = scoreDesc
			case strings.Contains(text, t):
				s = scoreText
			}
			if s == 0 {
				total = 0
				break
			}
			total += s
		}
		if total > 0 {
			hits = append(hits, hit{e.indexEntry, e.title, total})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].title < hits[j].title
	})
	out := make([]indexEntry, 0, min(limit, len(hits)))
	for _, h := range hits[:min(limit, len(hits))] {
		out = append(out, h.e)
	}
	return out
}

// excerpt is a plain text window of at most 160 runes around the first term
// found in the body text, cut on word boundaries. Without a hit (the title
// matched) it is the start of the text, which begins with the description.
func excerpt(e indexEntry, terms []string) string {
	src := e.Text
	runes := []rune(src)
	low := []rune(lower(src))
	hit := -1
	for _, t := range terms {
		if i := indexRunes(low, []rune(t)); i >= 0 && (hit < 0 || i < hit) {
			hit = i
		}
	}
	start := 0
	if hit > excerptLead {
		start = hit - excerptLead
		for start < hit && runes[start-1] != ' ' {
			start++
		}
	}
	end := start + excerptLen
	if end >= len(runes) {
		return strings.TrimSpace(string(runes[start:]))
	}
	if runes[end] != ' ' {
		for i := end - 1; i > start; i-- {
			if runes[i] == ' ' {
				end = i
				break
			}
		}
	}
	return strings.TrimSpace(string(runes[start:end]))
}

func indexRunes(s, sub []rune) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if string(s[i:i+len(sub)]) == string(sub) {
			return i
		}
	}
	return -1
}

package main

import (
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	sourcePrefix     = "ext.listings."
	maxBuilderString = 2048 // the host's byte limit for a builder string (exclusive)
)

func init() { guest.OnFilter(sdk.BuilderData, handleBuilder) }

// builderRow is one row a source statement answers.
type builderRow struct {
	searchRow
	Market   string `json:"market"`
	ListedAt string `json:"listed_at"`
}

// handleBuilder answers the six listings sources. It never fails the page: an
// unknown source, a foreign prefix or a host error is an empty result without
// an error string, and a panic hands the request back unchanged.
func handleBuilder(req sdk.BuilderDataRequest) (out sdk.BuilderDataRequest, err error) {
	defer func() {
		if recover() != nil {
			out, err = req, nil
		}
	}()
	s, settingsOK := readSettings()
	queries := req.Requests
	if len(queries) > sdk.MaxBuilderDataRequests {
		queries = queries[:sdk.MaxBuilderDataRequests]
	}
	for _, q := range queries {
		res := sdk.BuilderDataResult{ID: q.ID}
		// Without the settings the hidden statuses are unknown: no rows.
		if name, ok := strings.CutPrefix(q.Source, sourcePrefix); ok && settingsOK {
			p := readParams(q.Params, q.Limit, req.EntityID)
			if sql, args, ok := sourceSQL(name, p, s); ok {
				var rows []builderRow
				if err := dbJSON(sql, &rows, args...); err != nil {
					logID("builder: db", q.ID)
				} else {
					if len(rows) > p.Limit {
						rows = rows[:p.Limit]
					}
					var placed map[string]bool
					if name == "by_ref" && p.PlacedFirst {
						if first, err := placedRows(p.Entry, p, s); err != nil {
							logID("builder: placements", q.ID)
						} else if len(first) > 0 {
							rows, placed = placeFirst(first, rows, p.Limit)
						}
					}
					for _, r := range rows {
						it := itemFor(r)
						if placed[r.ID] {
							it.Attrs["placement"] = featuredLabel
							// Templates written before placements render Excerpt, not attrs.
							if it.Excerpt == "" {
								it.Excerpt = featuredLabel
							} else {
								it.Excerpt = featuredLabel + " · " + it.Excerpt
							}
						}
						res.Items = append(res.Items, it)
					}
				}
			}
		}
		req.Results = append(req.Results, res)
	}
	return req, nil
}

// itemFor maps one row to a builder item: at most eight attrs, no empty one,
// every string below the host's limit.
func itemFor(r builderRow) sdk.BuilderDataItem {
	place := make([]string, 0, 2)
	for _, v := range []any{r.street(), r.Town} {
		if p := plainText(attrText(v), false); p != "" {
			place = append(place, p)
		}
	}
	reduced := ""
	if r.PriceMinor != nil && r.PreviousPriceMinor != nil && *r.PreviousPriceMinor > *r.PriceMinor {
		reduced = "1"
	}
	label := humanise(r.Status)
	raw := map[string]string{
		"price":   priceWords(r.searchRow, searchSpec{}),
		"status":  r.Status,
		"badge":   label,
		"tone":    "neutral",
		"reduced": reduced,
		"market":  r.Market,
		"area":    r.AreaID,
		"town":    plainText(attrText(r.Town), false),
	}
	attrs := make(map[string]string, len(raw))
	for k, v := range raw {
		if v = builderClip(v); v != "" {
			attrs[k] = v
		}
	}
	return sdk.BuilderDataItem{
		Title:       builderClip(plainText(r.Name, false)),
		URL:         builderURL(sitePath(r.Path)),
		Image:       builderURL(r.Photo),
		Excerpt:     builderClip(strings.Join(place, ", ")),
		Category:    builderClip(label),
		PublishedAt: builderClip(r.ListedAt),
		Attrs:       attrs,
	}
}

// builderClip cuts s below the host's 2048-byte limit at a rune boundary; one
// string over the limit would drop the whole result.
func builderClip(s string) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) < maxBuilderString {
		return s
	}
	s = s[:maxBuilderString-1]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// builderURL keeps a URL only when it fits the limit; a cut URL would be wrong.
func builderURL(s string) string {
	if len(s) >= maxBuilderString {
		return ""
	}
	return s
}

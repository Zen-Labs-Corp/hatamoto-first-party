package main

import (
	"strconv"

	"hatamoto.dev/sdk"
)

const keyAggregate = "aggregateRating"

// enrich adds a schema.org AggregateRating to the JSON-LD of a rated entry.
// It fails open: every problem returns the document unchanged and no error,
// because a failing filter would make the host skip the page cache. A value
// another plugin already set is never overwritten, and d.Doc is never mutated.
func enrich(d sdk.JSONLDDoc) (out sdk.JSONLDDoc, err error) {
	defer func() {
		if recover() != nil {
			out, err = d, nil
		}
	}()
	if d.Doc == nil || d.Entity.Status != "published" || !isUUID(d.Entity.ID) {
		return d, nil
	}
	if _, has := d.Doc[keyAggregate]; has {
		return d, nil
	}
	cfg := loadConfig()
	if !cfg.allows(d.Entity.SchemaSlug) {
		return d, nil
	}
	n, avg, ok := summaryFor(d.Entity.ID)
	if !ok || n <= 0 || n < cfg.MinCount {
		return d, nil
	}
	if f, perr := strconv.ParseFloat(avg, 64); perr != nil || f < 1 || f > 5 {
		return d, nil
	}
	doc := make(map[string]any, len(d.Doc)+1)
	for k, v := range d.Doc {
		doc[k] = v
	}
	doc[keyAggregate] = map[string]any{
		"@type":       "AggregateRating",
		"ratingValue": avg,
		"ratingCount": n,
		"bestRating":  5,
		"worstRating": 1,
	}
	d.Doc = doc
	return d, nil
}

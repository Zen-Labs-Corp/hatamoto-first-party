package main

import (
	"math"
	"strconv"
	"strings"
)

// ratingValue is the one rounding of an average (one decimal, within 0..5)
// used by cards, the rating func, the review block and JSON-LD.
func ratingValue(avg float64) float64 {
	return math.Round(math.Min(5, math.Max(0, avg))*10) / 10
}

// ratingText is ratingValue as text with one decimal, "4.3".
func ratingText(avg float64) string {
	return strconv.FormatFloat(ratingValue(avg), 'f', 1, 64)
}

// starsText draws the rounded average as five stars, "★★★★☆".
func starsText(avg float64) string {
	full := int(math.Round(ratingValue(avg)))
	return strings.Repeat("★", full) + strings.Repeat("☆", 5-full)
}

// syncRatingSQL derives the rating columns of one index row from the published
// reviews; it writes only when a number changed.
const syncRatingSQL = `UPDATE lst_entries e SET rating_avg = x.a, rating_count = x.n FROM (SELECT round(avg(stars)::numeric, 2) AS a, count(*)::int AS n FROM lst_reviews WHERE entity_id = $1::text AND status = 'published') x WHERE e.entity_id = $1::text AND (e.rating_avg IS DISTINCT FROM x.a OR e.rating_count <> x.n)`

// syncRating re-derives the rating of an entry; a failure is logged and the
// hourly pass repairs it.
func syncRating(id string) {
	if err := dbExec(syncRatingSQL, id); err != nil {
		logID("listings: rating sync failed", id)
	}
	dropLatestCache()
}

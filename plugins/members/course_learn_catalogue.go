package main

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// sqlCatalogue gives the lesson count, key and open course offer price of each
// published course.
const sqlCatalogue = `SELECT coalesce(jsonb_agg(jsonb_build_object('entity_id', c.entity_id, 'key', c.key, 'lessons', c.lessons, ` +
	`'offer', (SELECT jsonb_build_object('amount', o.amount, 'currency', o.currency) FROM course_offers o ` +
	`WHERE o.kind = 'course' AND o.open AND o.courses[1] = c.id))), '[]'::jsonb) FROM course_map c WHERE c.published`

// coursesResult answers the courses source: the published courses as items
// with title, url, cover, level, length, lessons and price. Price is the price
// text of the open course offer ("EUR 89"), "Free", or blank without an offer. While courses are off, or when the settings
// cannot be read, it answers no items and makes no other host call. A list or
// database error fails this request only.
func coursesResult(q sdk.BuilderDataQuery) sdk.BuilderDataResult {
	empty := sdk.BuilderDataResult{ID: q.ID, Items: []sdk.BuilderDataItem{}}
	cfg, err := loadSettings()
	if err != nil {
		logWarn("courses: catalogue " + hostCode(err))
		return empty
	}
	if on, err := courseOn(cfg); err != nil || !on {
		return empty
	}
	fail := func(err error) sdk.BuilderDataResult {
		logWarn("courses: catalogue " + hostCode(err))
		return sdk.BuilderDataResult{ID: q.ID, Error: "unavailable"}
	}
	courses, _, err := listPublished(courseSchema, courseListLimit, courseListPages)
	if err != nil {
		return fail(err)
	}
	var rows []struct {
		EntityID string `json:"entity_id"`
		Key      string `json:"key"`
		Lessons  int    `json:"lessons"`
		Offer    *offer `json:"offer"`
	}
	if err := dbJSON(sqlCatalogue, &rows); err != nil {
		return fail(err)
	}
	type mapped struct {
		key     string
		lessons int
		price   string
	}
	known := map[string]mapped{}
	for _, r := range rows {
		known[r.EntityID] = mapped{r.Key, r.Lessons, priceText(r.Offer)}
	}
	want, _ := q.Params["course"].(string)
	want = strings.TrimSpace(want)
	order := func(c listedEntity) float64 {
		if n, ok := c.Attributes["order"].(float64); ok {
			return n
		}
		return math.MaxFloat64
	}
	var keep []listedEntity
	for _, c := range courses {
		m, ok := known[c.ID]
		if !ok || pathOrEmpty(c.Path) == "" || (want != "" && want != m.key && want != c.Slug) {
			continue
		}
		keep = append(keep, c)
	}
	sort.SliceStable(keep, func(i, j int) bool {
		a, b := keep[i], keep[j]
		if oa, ob := order(a), order(b); oa != ob {
			return oa < ob
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	limit := q.Limit
	if limit <= 0 || limit > sdk.MaxBuilderDataItems {
		limit = sdk.MaxBuilderDataItems
	}
	if len(keep) > limit {
		keep = keep[:limit]
	}
	text := func(c listedEntity, k string) string {
		s, _ := c.Attributes[k].(string)
		return oneLine(s)
	}
	items := make([]sdk.BuilderDataItem, 0, len(keep))
	for _, c := range keep {
		cover := text(c, "cover")
		if !strings.HasPrefix(cover, "/") && !strings.HasPrefix(cover, "https://") {
			cover = ""
		}
		title := oneLine(c.Name)
		items = append(items, sdk.BuilderDataItem{Title: title, Attrs: map[string]string{
			"title": title, "url": pathOrEmpty(c.Path), "cover": cover, "level": text(c, "level"),
			"length": text(c, "length_text"), "lessons": strconv.Itoa(known[c.ID].lessons), "price": known[c.ID].price,
		}})
	}
	return sdk.BuilderDataResult{ID: q.ID, Items: items}
}

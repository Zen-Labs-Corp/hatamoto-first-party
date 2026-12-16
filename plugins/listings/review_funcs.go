package main

import (
	"encoding/json"
	"encoding/json/jsontext"
	"strconv"
	"time"

	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnFunc("rating", ratingFunc)
	guest.OnFunc("reviews", reviewsFunc)
}

const (
	reviewsMaxItems  = 50       // most reviews of one entry a func call returns
	reviewsMaxBytes  = 56 << 10 // output stays under the 64 KiB host cap
	latestBodyRunes  = 280
	latestDefaultMax = 12
)

// ratingFunc is the template func rating: "<avg>;<count>" for the entry whose
// id is the argument, read from the same index columns as the cards, and ""
// when the entry has no review or is not indexed. It never returns an error.
func ratingFunc(args []jsontext.Value) (out string, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = "", nil
		}
	}()
	if len(args) != 1 {
		return "", nil
	}
	var id string
	if json.Unmarshal(args[0], &id) != nil || !entryIDRe.MatchString(id) {
		return "", nil
	}
	var row struct {
		Avg   *float64 `json:"a"`
		Count int      `json:"n"`
	}
	if dbJSON(`SELECT jsonb_build_object('a', rating_avg, 'n', rating_count) FROM lst_entries WHERE entity_id = $1::text`, &row, id) != nil {
		return "", nil
	}
	if row.Count <= 0 || row.Avg == nil {
		return "", nil
	}
	return ratingText(*row.Avg) + ";" + strconv.Itoa(row.Count), nil
}

// reviewsFunc is the template func reviews: JSON for the review block of an
// entry (`reviews "entry" <id>`) or the newest reviews of the site
// (`reviews "latest" <n>`). Only published reviews are read, and no column
// holding an address. It never returns an error: "" when anything is off.
func reviewsFunc(args []jsontext.Value) (out string, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = "", nil
		}
	}()
	if len(args) != 2 {
		return "", nil
	}
	var kind string
	if json.Unmarshal(args[0], &kind) != nil {
		return "", nil
	}
	switch kind {
	case "entry":
		var id string
		if json.Unmarshal(args[1], &id) != nil || !entryIDRe.MatchString(id) {
			return "", nil
		}
		return reviewsEntry(id), nil
	case "latest":
		var n int
		if json.Unmarshal(args[1], &n) != nil {
			var f float64
			if json.Unmarshal(args[1], &f) != nil {
				return "", nil
			}
			n = int(f)
		}
		return reviewsLatest(min(max(n, 1), latestDefaultMax)), nil
	}
	return "", nil
}

const reviewsEntrySQL = `SELECT jsonb_build_object('name', e.name, 'avg', e.rating_avg, 'count', e.rating_count,
 'total', (SELECT count(*) FROM lst_reviews WHERE entity_id = e.entity_id AND status = 'published'),
 'items', (SELECT COALESCE(jsonb_agg(x ORDER BY x.p DESC, x.id DESC), '[]'::jsonb) FROM (
  SELECT r.id, r.published_at AS p, r.stars, r.public_name AS name, r.visit_month AS month,
   to_char(r.published_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS date, r.body, rp.body AS reply
  FROM lst_reviews r LEFT JOIN lst_review_replies rp ON rp.review_id = r.id
  WHERE r.entity_id = e.entity_id AND r.status = 'published'
  ORDER BY r.published_at DESC, r.id DESC LIMIT 50) x))
 FROM lst_entries e WHERE e.entity_id = $1::text`

type reviewItem struct {
	ID    int64          `json:"id"`
	Stars int            `json:"stars"`
	Text  string         `json:"stars_text"`
	Name  string         `json:"name"`
	Visit string         `json:"visited"`
	Date  string         `json:"date"`
	Body  string         `json:"body"`
	Reply map[string]any `json:"reply"`
}

func starsLabel(n int) string { return strconv.Itoa(n) + " out of 5" }

func reviewsEntry(id string) string {
	var row struct {
		Name  string   `json:"name"`
		Avg   *float64 `json:"avg"`
		Count int      `json:"count"`
		Total int      `json:"total"`
		Items []struct {
			ID    int64   `json:"id"`
			Stars int     `json:"stars"`
			Name  string  `json:"name"`
			Month string  `json:"month"`
			Date  string  `json:"date"`
			Body  string  `json:"body"`
			Reply *string `json:"reply"`
		} `json:"items"`
	}
	if err := dbJSON(reviewsEntrySQL, &row, id); err != nil {
		if !isNotFound(err) && err != errNoRows {
			logLine("listings reviews: read failed")
		}
		return ""
	}
	rating := map[string]any{"avg": "", "count": 0, "stars": ""}
	if row.Avg != nil && row.Count > 0 {
		rating = map[string]any{"avg": ratingText(*row.Avg), "count": row.Count, "stars": starsText(*row.Avg)}
	}
	set := loadSettings() // never fails: defaults on a host error
	doc := map[string]any{
		"entry":  map[string]any{"name": row.Name},
		"rating": rating,
		"items":  []json.RawMessage{},
		"more":   0,
		"form":   map[string]any{"min": set.ReviewMinChars, "max": set.ReviewMaxChars, "months": monthsView(reviewMonths(now()))},
	}
	base, err := json.Marshal(doc)
	if err != nil {
		return ""
	}
	size := len(base)
	items := make([]json.RawMessage, 0, len(row.Items))
	for _, r := range row.Items {
		if len(items) >= reviewsMaxItems {
			break
		}
		it := reviewItem{ID: r.ID, Stars: r.Stars, Text: starsLabel(r.Stars), Name: r.Name, Visit: visitedText(r.Month), Date: r.Date, Body: r.Body}
		if r.Reply != nil {
			it.Reply = map[string]any{"body": *r.Reply}
		}
		raw, err := json.Marshal(it)
		if err != nil || size+len(raw)+1 > reviewsMaxBytes {
			break
		}
		size += len(raw) + 1
		items = append(items, raw)
	}
	doc["items"] = items
	doc["more"] = max(0, row.Total-len(items))
	out, err := json.Marshal(doc)
	if err != nil {
		return ""
	}
	return string(out)
}

// visitedText turns a stored month "2026-10" into "Oct 2026".
func visitedText(m string) string {
	t, err := time.Parse("2006-01", m)
	if err != nil {
		return ""
	}
	return t.Format("Jan 2006")
}

func monthsView(ms []reviewMonth) []map[string]string {
	out := make([]map[string]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, map[string]string{"v": m.V, "l": m.L})
	}
	return out
}

const reviewsLatestSQL = `SELECT COALESCE(jsonb_agg(x ORDER BY x.p DESC, x.id DESC), '[]'::jsonb) FROM (
 SELECT r.id, r.published_at AS p, r.stars, r.public_name AS name, e.name AS entry, e.path AS href, left(r.body, 400) AS body
 FROM lst_reviews r JOIN lst_entries e ON e.entity_id = r.entity_id
 WHERE r.status = 'published' AND e.published AND e.path <> ''
 ORDER BY r.published_at DESC, r.id DESC LIMIT $1::int) x`

func reviewsLatest(n int) string {
	var rows []struct {
		Stars int    `json:"stars"`
		Name  string `json:"name"`
		Entry string `json:"entry"`
		Href  string `json:"href"`
		Body  string `json:"body"`
	}
	if err := dbJSON(reviewsLatestSQL, &rows, n); err != nil {
		logLine("listings reviews: read failed")
		return ""
	}
	items := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		body := []rune(r.Body)
		text := string(body)
		if len(body) > latestBodyRunes {
			text = string(body[:latestBodyRunes]) + "…"
		}
		items = append(items, map[string]any{"stars": r.Stars, "stars_text": starsLabel(r.Stars), "name": r.Name, "entry": r.Entry, "href": r.Href, "body": text})
	}
	out, err := json.Marshal(items)
	if err != nil {
		return ""
	}
	return string(out)
}

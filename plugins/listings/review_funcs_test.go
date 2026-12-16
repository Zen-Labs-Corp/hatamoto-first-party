package main

import (
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func fnArgs(vs ...string) []jsontext.Value {
	out := make([]jsontext.Value, 0, len(vs))
	for _, v := range vs {
		out = append(out, jsontext.Value(v))
	}
	return out
}

func TestRatingFunc(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"a": 4.25, "n": 12}`, nil }
	if got, err := ratingFunc(fnArgs(`"e1"`)); got != "4.3;12" || err != nil {
		t.Fatalf("got %q, %v", got, err)
	}
	c := h.dbCalls()[0]
	if len(c.args) != 1 || c.args[0] != "e1" || !strings.Contains(c.sql, "rating_avg") || strings.Contains(c.sql, "lst_reviews") {
		t.Errorf("call = %+v", c)
	}
	assertGuardWords(t, c.sql)
	for name, cell := range map[string]string{"no reviews": `{"a": null, "n": 0}`, "zero count": `{"a": 4, "n": 0}`} {
		h.answer = func(call) (string, error) { return cell, nil }
		if got, _ := ratingFunc(fnArgs(`"e1"`)); got != "" {
			t.Errorf("%s: got %q", name, got)
		}
	}
}

func TestReviewFuncsBadArgsAndHostErrors(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{}`, nil }
	long := `"` + strings.Repeat("a", 65) + `"`
	bad := map[string][]jsontext.Value{
		"no args":    nil,
		"not string": fnArgs(`5`),
		"bad chars":  fnArgs(`"a b"`),
		"long id":    fnArgs(long),
	}
	for name, args := range bad {
		if got, err := ratingFunc(args); got != "" || err != nil {
			t.Errorf("rating %s: %q, %v", name, got, err)
		}
	}
	for name, args := range map[string][]jsontext.Value{
		"no args":      nil,
		"one arg":      fnArgs(`"entry"`),
		"unknown kind": fnArgs(`"other"`, `"e1"`),
		"kind not str": fnArgs(`5`, `"e1"`),
		"entry bad id": fnArgs(`"entry"`, `"a b"`),
		"entry long":   fnArgs(`"entry"`, long),
		"latest word":  fnArgs(`"latest"`, `"x"`),
	} {
		if got, err := reviewsFunc(args); got != "" || err != nil {
			t.Errorf("reviews %s: %q, %v", name, got, err)
		}
	}
	if n := len(h.dbCalls()); n != 0 {
		t.Errorf("bad arguments reached the database %d times", n)
	}
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
	if got, err := ratingFunc(fnArgs(`"e1"`)); got != "" || err != nil {
		t.Errorf("rating host error: %q, %v", got, err)
	}
	for _, args := range [][]jsontext.Value{fnArgs(`"entry"`, `"e1"`), fnArgs(`"latest"`, `3`)} {
		if got, err := reviewsFunc(args); got != "" || err != nil {
			t.Errorf("reviews host error: %q, %v", got, err)
		}
	}
	for _, l := range h.logs {
		if strings.Contains(l, "e1") {
			t.Errorf("log line holds the id: %q", l)
		}
	}
}

func entryCell(total int, items ...string) string {
	return fmt.Sprintf(`{"name":"Cedar Hall","avg":4.25,"count":%d,"total":%d,"items":[%s]}`, total, total, strings.Join(items, ","))
}

func itemCell(id int, body, reply string) string {
	r := "null"
	if reply != "" {
		r = fmt.Sprintf("%q", reply)
	}
	return fmt.Sprintf(`{"id":%d,"p":"2026-10-0%dT10:00:00Z","stars":4,"name":"Sam","month":"2026-10","date":"2026-10-0%d","body":%q,"reply":%s}`, id, id%9, id%9, body, r)
}

func TestReviewsEntryDocument(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return entryCell(3, itemCell(2, "Lovely place.", "Thank you."), itemCell(1, "Fine.", "")), nil
	}
	got, err := reviewsFunc(fnArgs(`"entry"`, `"e1"`))
	if err != nil || got == "" {
		t.Fatalf("%q, %v", got, err)
	}
	var doc struct {
		Entry  struct{ Name string }
		Rating struct {
			Avg   string
			Count int
			Stars string
		}
		Items []struct {
			ID        int
			StarsText string `json:"stars_text"`
			Visited   string
			Date      string
			Reply     *struct{ Body string }
		}
		More int
		Form struct {
			Min, Max int
			Months   []struct{ V, L string }
		}
	}
	if err := json.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Entry.Name != "Cedar Hall" || doc.Rating.Avg != "4.3" || doc.Rating.Count != 3 || doc.Rating.Stars != "★★★★☆" {
		t.Errorf("entry/rating = %+v %+v", doc.Entry, doc.Rating)
	}
	if len(doc.Items) != 2 || doc.Items[0].ID != 2 || doc.Items[0].StarsText != "4 out of 5" || doc.Items[0].Visited != "Oct 2026" || doc.Items[0].Date != "2026-10-02" {
		t.Errorf("items = %+v", doc.Items)
	}
	if doc.Items[0].Reply == nil || doc.Items[0].Reply.Body != "Thank you." || doc.Items[1].Reply != nil {
		t.Errorf("replies = %+v", doc.Items)
	}
	if doc.More != 1 || doc.Form.Min != 50 || doc.Form.Max != 2000 || len(doc.Form.Months) != reviewFormMonths || doc.Form.Months[0].V != "2027-01" {
		t.Errorf("more/form = %d %+v", doc.More, doc.Form)
	}
	if strings.Contains(got, "@") || strings.Contains(got, `"p"`) {
		t.Errorf("output leaks a column: %s", got)
	}
	c := h.dbCalls()[0]
	assertGuardWords(t, c.sql)
	for _, w := range []string{"'published'", "published_at DESC, r.id DESC", "LIMIT 50"} {
		if !strings.Contains(c.sql, w) {
			t.Errorf("SQL lacks %q", w)
		}
	}
	for _, w := range []string{"email", "claimed", "featured", "hash", "held", "unconfirmed", "removed"} {
		if strings.Contains(c.sql, w) {
			t.Errorf("SQL reads %q", w)
		}
	}
}

func TestReviewsEntryEmptyRating(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"name":"Cedar Hall","avg":null,"count":0,"total":0,"items":[]}`, nil
	}
	got, _ := reviewsFunc(fnArgs(`"entry"`, `"e1"`))
	if !strings.Contains(got, `"count":0`) || !strings.Contains(got, `"items":[]`) || !strings.Contains(got, `"more":0`) {
		t.Errorf("got %s", got)
	}
}

func TestReviewsEntryStaysUnderHostCap(t *testing.T) {
	h := newFakeHost(t)
	body := strings.Repeat("é", 2000)
	items := make([]string, 50)
	for i := range items {
		items[i] = itemCell(i+1, body, "")
	}
	h.answer = func(call) (string, error) { return entryCell(80, items...), nil }
	got, _ := reviewsFunc(fnArgs(`"entry"`, `"e1"`))
	if len(got) == 0 || len(got) > 56<<10 {
		t.Fatalf("output is %d bytes", len(got))
	}
	var doc struct {
		Items []json.RawMessage
		More  int
	}
	if err := json.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Items) == 0 || len(doc.Items) >= 50 || doc.More != 80-len(doc.Items) {
		t.Errorf("items %d, more %d", len(doc.Items), doc.More)
	}
	// Fifty short rows all fit, and the item cap holds when the database returns more.
	for i := range items {
		items[i] = itemCell(i+1, "Short.", "")
	}
	extra := append(items, itemCell(51, "Short.", ""))
	h.answer = func(call) (string, error) { return entryCell(51, extra...), nil }
	got, _ = reviewsFunc(fnArgs(`"entry"`, `"e1"`))
	if err := json.Unmarshal([]byte(got), &doc); err != nil || len(doc.Items) != 50 || doc.More != 1 {
		t.Errorf("short rows: %d items, more %d, %v", len(doc.Items), doc.More, err)
	}
}

func TestReviewsLatest(t *testing.T) {
	h := newFakeHost(t)
	long := strings.Repeat("ü", 300)
	h.answer = func(c call) (string, error) {
		return fmt.Sprintf(`[{"id":2,"p":"x","stars":5,"name":"Sam","entry":"Cedar Hall","href":"/places/cedar-hall","body":%q},{"id":1,"stars":3,"name":"Lee","entry":"Birch House","href":"/places/birch-house","body":"Short."}]`, long), nil
	}
	got, _ := reviewsFunc(fnArgs(`"latest"`, `4`))
	var rows []map[string]any
	if err := json.Unmarshal([]byte(got), &rows); err != nil || len(rows) != 2 {
		t.Fatalf("%v: %s", err, got)
	}
	if b := rows[0]["body"].(string); []rune(b)[280] != '…' || len([]rune(b)) != 281 {
		t.Errorf("body not cut to 280 runes: %d", len([]rune(b)))
	}
	if rows[0]["href"] != "/places/cedar-hall" || rows[0]["stars_text"] != "5 out of 5" || rows[1]["body"] != "Short." {
		t.Errorf("rows = %v", rows)
	}
	if _, ok := rows[0]["p"]; ok || strings.Contains(got, "@") {
		t.Errorf("leaks: %s", got)
	}
	assertGuardWords(t, h.dbCalls()[0].sql)
	for arg, want := range map[string]int{`0`: 1, `-5`: 1, `99`: 12, `6`: 6} {
		h.answer = func(call) (string, error) { return `[]`, nil }
		before := len(h.dbCalls())
		if got, _ := reviewsFunc(fnArgs(`"latest"`, arg)); got != "[]" {
			t.Errorf("latest %s = %q", arg, got)
		}
		if c := h.dbCalls()[before]; fmt.Sprint(c.args[0]) != fmt.Sprint(want) {
			t.Errorf("latest %s: limit %v, want %v", arg, c.args[0], want)
		}
	}
}

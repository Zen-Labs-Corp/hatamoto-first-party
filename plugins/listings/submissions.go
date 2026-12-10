package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const subPageSize = 100

// submission is one form submission as core keeps it. The plugin reads it at
// view and export time and never stores it.
type submission struct {
	ID, Status, CreatedAt string
	Data                  map[string]any
}

// readSubmissions reads one page of a form's submissions, newest first, and the
// form's total.
func readSubmissions(form string, offset int) ([]submission, int, error) {
	var res struct {
		Items []struct {
			ID        json.RawMessage `json:"id"`
			Status    string          `json:"status"`
			Data      map[string]any  `json:"data"`
			CreatedAt string          `json:"created_at"`
		} `json:"items"`
		Total int `json:"total"`
	}
	args := map[string]any{"form_slug": form, "limit": subPageSize, "offset": offset}
	if err := callHost(sdk.FnFormsSubmissions, args, &res); err != nil {
		return nil, 0, err
	}
	out := make([]submission, 0, len(res.Items))
	for _, it := range res.Items {
		out = append(out, submission{
			ID: strings.Trim(string(it.ID), `"`), Status: it.Status, CreatedAt: it.CreatedAt, Data: it.Data,
		})
	}
	return out, res.Total, nil
}

// findSubmissions pages newest first until every id is found, the form is
// read to its end, maxPages pages were read or the deadline passed. complete is
// true when every id was found or the whole form was read.
func findSubmissions(form string, ids []string, maxPages int, deadline time.Time) (found map[string]submission, complete bool, err error) {
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	found = map[string]submission{}
	if len(want) == 0 {
		return found, true, nil
	}
	offset := 0
	for page := 0; page < maxPages && !now().After(deadline); page++ {
		items, total, err := readSubmissions(form, offset)
		if err != nil {
			return found, false, err
		}
		for _, it := range items {
			if want[it.ID] {
				found[it.ID] = it
			}
		}
		offset += subPageSize
		if len(found) == len(want) || len(items) == 0 || offset >= total {
			return found, true, nil
		}
	}
	return found, false, nil
}

// fieldText renders one answer as text: a string as is, a number or bool in
// decimal, a list joined with ", ", anything else "". Control characters are
// stripped and the text is capped at max runes.
func fieldText(data map[string]any, key string, keepLines bool, max int) string {
	return capRunes(plainText(answerText(data[key]), keepLines), max)
}

func answerText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case json.Number:
		return x.String()
	case bool:
		return strconv.FormatBool(x)
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			if t := answerText(e); t != "" {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, ", ")
	}
	return ""
}

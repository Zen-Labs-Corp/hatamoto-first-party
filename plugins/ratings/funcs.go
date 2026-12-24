package main

import (
	"encoding/json"
	"fmt"
)

// Template funcs never fail: a failing func makes the host skip the page
// cache, so every problem is an empty text. Nothing depends on the visitor,
// because the page cache is shared.

// qSummary and qOverview round the average the same way, once, in SQL, so the
// page and the admin table never disagree on a tie such as 4.25.
const qSummary = `SELECT count(*), COALESCE(round(avg(stars)::numeric, 1)::text, '0'), count(*) FILTER (WHERE verified) FROM votes WHERE entity_id = $1::uuid`

// summaryRow reads the vote count, the verified vote count and the rounded
// average of one entity; a missing third cell is 0 verified. ok is false on
// any database problem or malformed answer.
func summaryRow(id string) (n, verified int, avg string, ok bool) {
	rows, err := dbRows(qSummary, id)
	if err != nil || len(rows) == 0 || len(rows[0]) < 2 {
		return 0, 0, "", false
	}
	if len(rows[0]) > 2 {
		verified = cellInt(rows[0][2])
	}
	return cellInt(rows[0][0]), verified, cellString(rows[0][1]), true
}

// summaryFor reads the vote count and the rounded average of one entity.
func summaryFor(id string) (n int, avg string, ok bool) {
	n, _, avg, ok = summaryRow(id)
	return n, avg, ok
}

// funcSummary: "4.3 out of 5 (27 ratings)", or "4.6 out of 5 (31 ratings, 18
// verified buyers)" when some votes came from review links; empty without votes or on error.
func funcSummary(args []json.RawMessage) (string, error) {
	if len(args) != 1 {
		return "", nil
	}
	var id string
	if json.Unmarshal(args[0], &id) != nil || !isUUID(id) {
		return "", nil
	}
	n, verified, avg, ok := summaryRow(id)
	if !ok || n <= 0 {
		return "", nil
	}
	word := "ratings"
	if n == 1 {
		word = "rating"
	}
	if verified <= 0 {
		return fmt.Sprintf("%s out of 5 (%d %s)", avg, n, word), nil
	}
	verified = min(verified, n)
	buyers := "buyers"
	if verified == 1 {
		buyers = "buyer"
	}
	return fmt.Sprintf("%s out of 5 (%d %s, %d verified %s)", avg, n, word, verified, buyers), nil
}

// funcEnabled returns "1" when the schema slug may be rated.
func funcEnabled(args []json.RawMessage) (string, error) {
	if len(args) != 1 {
		return "", nil
	}
	var slug string
	if json.Unmarshal(args[0], &slug) != nil || !loadConfig().allows(slug) {
		return "", nil
	}
	return "1", nil
}

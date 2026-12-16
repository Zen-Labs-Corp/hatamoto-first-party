package main

import (
	"net/url"
	"strconv"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const maxReplyChars = 2000

// replyAction answers POST /c/reply/{review} for a signed-in contributor with a
// valid CSRF field. A manager replies once to a published review of an entry
// they hold; a second post edits the same reply. The reply is never a way to
// change or hide the review.
func replyAction(review string) sessionAction {
	return func(key []byte, b back, c *contributor, form url.Values) sdk.HTTPResponse {
		id, err := strconv.ParseInt(review, 10, 64)
		if err != nil || id < 1 {
			return msgBack(key, b, "not_allowed")
		}
		text := plainText(form.Get("text"), true)
		if n := utf8.RuneCountInString(text); n < 1 || n > maxReplyChars || linkRe.MatchString(text) {
			return msgBack(key, b, "reply_invalid")
		}
		// One statement: the reply is written only when the review is published
		// and the contributor holds an approved claim on its entry.
		n, err := dbExecN(`INSERT INTO lst_review_replies (review_id, contributor_id, body)
 SELECT x.id, $2::bigint, $3 FROM lst_reviews x
 WHERE x.id = $1::bigint AND x.status = 'published'
  AND EXISTS (SELECT 1 FROM lst_claims k WHERE k.entity_id = x.entity_id AND k.contributor_id = $2::bigint AND k.status = 'approved')
 ON CONFLICT (review_id) DO UPDATE SET body = EXCLUDED.body, edited_at = now(), contributor_id = EXCLUDED.contributor_id`, id, c.ID, text)
		switch {
		case err != nil:
			logLine("listings reviews: reply failed")
			return msgBack(key, b, "unavailable")
		case n == 0:
			return msgBack(key, b, "not_allowed")
		}
		return msgBack(key, b, "reply_saved")
	}
}

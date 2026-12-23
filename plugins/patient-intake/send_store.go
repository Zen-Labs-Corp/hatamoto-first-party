package main

import "time"

// $1 form, $2 form version, $3 name, $4 email, $5 email key, $6 normalised
// name, $7 token hash, $8 expiry of draft and link, $9 mail subject, $10 mail
// body. m is the returning person (same email key and same normalised name)
// among people who already have a sent response: a person made by a booking
// link nobody verified is never matched here;
// np a new person when there is none; r the response; l its sent link; q the
// queued mail. One statement, one jsonb cell: the response.
const sqlCreateSentDraft = `WITH m AS (
  SELECT id FROM pti_people WHERE email_key = $5::text
   AND lower(regexp_replace(btrim(name), '\s+', ' ', 'g')) = $6::text
   AND EXISTS (SELECT 1 FROM pti_responses sr WHERE sr.person = pti_people.id AND sr.source = 'sent')
   ORDER BY last_seen_at DESC LIMIT 1),
 np AS (
  INSERT INTO pti_people (name, email, email_key)
  SELECT $3::text, $4::text, $5::text WHERE NOT EXISTS (SELECT 1 FROM m) RETURNING id),
 r AS (
  INSERT INTO pti_responses (person, form, form_version, kind, status, source, draft_until)
  SELECT coalesce((SELECT id FROM m), (SELECT id FROM np)), $1::bigint, $2::int, 'full', 'started', 'sent', $8::timestamptz
  RETURNING id),
 l AS (
  INSERT INTO pti_links (token_hash, response, kind, expires_at)
  SELECT $7::text, r.id, 'sent', $8::timestamptz FROM r RETURNING id),
 q AS (
  INSERT INTO pti_mail_queue (kind, "to", subject, body)
  SELECT 'form_link', $4::text, $9::text, $10::text FROM l RETURNING id)
SELECT jsonb_build_object('response', r.id) FROM r, l, q`

// createSentDraft starts a response for the person the form is sent to and
// queues the mail with the link, in one statement. The token hash is the only
// trace of the token outside the mail body.
func createSentDraft(formID int64, version int, name, email, emailKey, tokHash string, until time.Time, subject, body string) (int64, error) {
	var res struct {
		Response int64 `json:"response"`
	}
	err := dbJSON(sqlCreateSentDraft, &res, formID, version, name, email, emailKey, normName(name), tokHash,
		until.UTC().Format(time.RFC3339), subject, body)
	return res.Response, err
}

package main

import (
	"encoding/json"
	"reflect"
)

// Publish outcomes: when an entry is published, the open suggestion for it may
// now be live, and a staged new entry may be the one a submitter proposed.
// Both fail open and log only the entity id.

const entryIndexedSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM lst_entries WHERE entity_id = $1::text))`

const openSuggestionSQL = `SELECT COALESCE((SELECT jsonb_build_object('id', s.id, 'fields', s.fields, 'email', k.email)
FROM lst_suggestions s JOIN lst_contributors k ON k.id = s.contributor_id
WHERE s.entity_id = $1::text AND s.status IN ('open', 'sent')), 'null'::jsonb)`

const suggestionLiveSQL = `UPDATE lst_suggestions SET status = 'published', decided_at = now(), decided_by = 'publish' WHERE id = $1::bigint AND status IN ('open', 'sent')`

// linkSubmissionSQL links only a submission that was staged recently, before
// the entry was published ($4), and whose phone matches when it has one ($5).
const linkSubmissionSQL = `WITH c AS (SELECT id, contributor_id FROM lst_submissions WHERE status = 'sent' AND name_key = $2::text AND postcode_key = $3::text
  AND sent_at > now() - interval '30 days' AND sent_at < $4::timestamptz AND (phone_key = '' OR phone_key = $5::text)),
one AS (SELECT id, contributor_id FROM c WHERE (SELECT count(*) FROM c) = 1 AND NOT EXISTS (SELECT 1 FROM lst_claims WHERE entity_id = $1::text AND status = 'approved')),
up AS (UPDATE lst_submissions s SET status = 'published', entity_id = $1::text, decided_at = now(), decided_by = 'publish' FROM one WHERE s.id = one.id AND s.status = 'sent' RETURNING s.contributor_id)
SELECT COALESCE((SELECT jsonb_build_object('contributor', up.contributor_id, 'email', k.email) FROM up JOIN lst_contributors k ON k.id = up.contributor_id), 'null'::jsonb)`

const submissionClaimSQL = `INSERT INTO lst_claims (entity_id, contributor_id, method, status) VALUES ($1::text, $2::bigint, 'submission', 'pending')
ON CONFLICT (contributor_id, entity_id) WHERE status IN ('pending', 'waiting', 'approved') DO UPDATE SET updated_at = now()
RETURNING to_jsonb(id)`

// entryIndexed reports whether the entry already has a row. An error is
// reported as false by the caller's choice of default: never act on doubt.
func entryIndexed(id string) (bool, error) {
	var on bool
	if err := dbJSON(entryIndexedSQL, &on, id); err != nil && err != errNoRows {
		return false, err
	}
	return on, nil
}

// noteSuggestionOutcome marks the open suggestion of the entry published when
// every suggested field now holds the suggested value, and mails the manager.
func noteSuggestionOutcome(e entityDTO) {
	var s struct {
		ID     int64                      `json:"id"`
		Fields map[string]json.RawMessage `json:"fields"`
		Email  string                     `json:"email"`
	}
	if err := dbJSON(openSuggestionSQL, &s, e.ID); err != nil {
		logID("listings: suggestion check failed", e.ID)
		return
	}
	if s.ID == 0 || len(s.Fields) == 0 {
		return
	}
	for k, want := range s.Fields {
		have, err := json.Marshal(e.Attributes[k])
		if err != nil || !sameJSON(want, have) {
			return
		}
	}
	n, err := dbExecN(suggestionLiveSQL, s.ID)
	if err != nil {
		logID("listings: suggestion update failed", e.ID)
		return
	}
	if n == 1 && s.Email != "" {
		if err := sendMail(liveMail(s.Email, e.Name)); err != nil {
			logID("listings: suggestion mail failed", e.ID)
		}
	}
}

// sameJSON compares two JSON documents by value.
func sameJSON(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// linkSubmission ties a freshly published entry to the one staged submission
// with the same name and postcode: the submitter becomes its manager. With no
// candidate, several, or an already managed entry nothing is linked. The
// submission must have been staged in the last 30 days and before the entry's
// publish time, and its phone must match when it has one.
func linkSubmission(e entityDTO, s settings) {
	var res struct {
		Contributor int64  `json:"contributor"`
		Email       string `json:"email"`
	}
	nk, pk := nameKey(e.Name), postcodeKey(attrText(e.Attributes[s.attr("postcode_attr")]))
	pub := timestamp(e.PublishedAt)
	if nk == "" || pub == nil {
		return
	}
	if err := dbJSON(linkSubmissionSQL, &res, e.ID, nk, pk, *pub, phoneKey(attrText(e.Attributes[attrPhone]))); err != nil {
		logID("listings: submission link failed", e.ID)
		return
	}
	if res.Contributor == 0 {
		return
	}
	var claim int64
	if err := dbJSON(submissionClaimSQL, &claim, e.ID, res.Contributor); err != nil || claim == 0 {
		logID("listings: submission claim failed", e.ID)
		return
	}
	ok, full, err := approveClaim(claim, s.ClaimMaxManagers, "submission")
	if err != nil {
		logID("listings: submission approve failed", e.ID)
		return
	}
	if full {
		logID("listings: submission entry has max managers", e.ID)
		return
	}
	if !ok {
		return
	}
	if err := sendMail(bizListedMail(res.Email, e.Name)); err != nil {
		logID("listings: submission mail failed", e.ID)
	}
}

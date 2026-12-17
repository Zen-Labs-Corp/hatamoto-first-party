package main

import "errors"

const insertResponseSQL = `INSERT INTO lst_responses (enquiry_id, entity_id, contributor_id, file_field) VALUES ($1, $2, $3, $4)
ON CONFLICT (enquiry_id) DO NOTHING`

// insertResponse stores the response row of a fresh enquiry that routed to a
// submitter: ids and the file field key only, never what the applicant sent.
func insertResponse(enquiryID int64, rt route, fileField string) error {
	return dbExec(insertResponseSQL, enquiryID, rt.EntityID, rt.SubmitterID, fileField)
}

const digestModeSQL = `SELECT to_jsonb(mode) FROM lst_digest_prefs WHERE contributor_id = $1`

// digestMode is how a submitter gets responses: their own preference, else the
// site default. A read error gives the default.
func digestMode(s settings, contributorID int64) string {
	var mode string
	if err := dbJSON(digestModeSQL, &mode, contributorID); err != nil && !errors.Is(err, errNoRows) {
		return s.ResponseDigest
	}
	if mode == "instant" || mode == "daily" {
		return mode
	}
	return s.ResponseDigest
}

// markNotifiedSQL keeps the mail code on the row and stamps notified_at only
// when the mail went out, so the cron retries a response whose mail did not.
const markNotifiedSQL = `UPDATE lst_responses SET notify_mail = $2,
notified_at = CASE WHEN $2::text = 'sent' THEN now() ELSE notified_at END, updated_at = now() WHERE enquiry_id = $1`

func markNotified(enquiryID int64, code string) error {
	return dbExec(markNotifiedSQL, enquiryID, code)
}

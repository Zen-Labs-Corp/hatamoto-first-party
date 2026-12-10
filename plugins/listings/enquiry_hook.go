package main

import (
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnAction(sdk.FormSubmitted, onFormSubmitted) }

// onFormSubmitted stores one ids-only row per enquiry and mails the contact
// person, the owner copy and the enquirer. It fails open: every problem is
// logged with ids or host codes only and the hook returns nil.
func onFormSubmitted(ev sdk.FormSubmittedEvent) error {
	s := loadSettings()
	if strings.TrimSpace(ev.FormSlug) != s.EnquiryForm || ev.SubmissionID == "" || len(ev.SubmissionID) > maxRefID {
		return nil
	}
	rt, entry := routeFor(s, ev.SourcePath)
	kind := kindOf(ev.Fields[fieldKind])
	id, fresh, err := insertEnquiry(ev.SubmissionID, ev.FormSlug, rt, kind)
	if err == nil && !fresh {
		return nil // the same delivery again: no second mail
	}
	if err != nil {
		logID("listings: enquiry write failed", ev.SubmissionID) // still mail: it must reach someone
	}
	st := sendEnquiryMails(s, rt, entry, kind, ev)
	if err == nil {
		if err := saveMailStatus(id, rt.Kind, st); err != nil {
			logID("listings: enquiry update failed", ev.SubmissionID)
		}
	}
	return nil
}

const insertEnquirySQL = `WITH ins AS (INSERT INTO lst_enquiries (submission_id, form_slug, entity_id, contact_id, kind, routed)
VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), $5, $6)
ON CONFLICT (submission_id) DO NOTHING RETURNING id)
SELECT COALESCE((SELECT to_jsonb(id) FROM ins), 'null'::jsonb)`

// insertEnquiry stores the row; fresh is false when the submission was stored
// before.
func insertEnquiry(submissionID, form string, rt route, kind string) (id int64, fresh bool, err error) {
	var got *int64
	if err := dbJSON(insertEnquirySQL, &got, submissionID, form, rt.EntityID, rt.ContactID, kind, rt.Kind); err != nil {
		return 0, false, err
	}
	if got == nil {
		return 0, false, nil
	}
	return *got, true, nil
}

const saveMailStatusSQL = `UPDATE lst_enquiries SET routed = $2, staff_mail = $3, reply_mail = $4, updated_at = now() WHERE id = $1`

func saveMailStatus(id int64, routed string, st mailStatus) error {
	return dbExec(saveMailStatusSQL, id, routed, st.Staff, st.Reply)
}

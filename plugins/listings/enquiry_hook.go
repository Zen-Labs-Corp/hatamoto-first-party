package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnAction(sdk.FormSubmitted, onFormSubmitted) }

// onFormSubmitted stores one ids-only row per enquiry and mails the contact
// person, the owner copy and the enquirer. It fails open: every problem is
// logged with ids or host codes only and the hook returns nil.
func onFormSubmitted(ev sdk.FormSubmittedEvent) error {
	s := loadSettings()
	if !isEnquiryForm(s, ev.FormSlug) || ev.SubmissionID == "" || len(ev.SubmissionID) > maxRefID {
		return nil
	}
	kind := kindFor(s, ev.FormSlug, ev.Fields)
	rt, entry := routeFor(s, ev.SourcePath, kind)
	id, fresh, err := insertEnquiry(ev.SubmissionID, ev.FormSlug, rt, kind)
	if err == nil && !fresh {
		return nil // the same delivery again: no second mail
	}
	if err != nil {
		logID("listings: enquiry write failed", ev.SubmissionID) // still mail: it must reach someone
	}
	// A response that is not stored, or a failed enquiry write, always mails
	// instantly: the daily digest reads the stored rows.
	instant, stored := true, false
	if rt.Kind == "submitter" && err == nil {
		if ierr := insertResponse(id, rt, firstFileField(ev.Fields)); ierr != nil {
			logID("listings: response write failed", ev.SubmissionID)
		} else {
			stored = true
			instant = digestMode(s, rt.SubmitterID) == "instant"
		}
	}
	st := sendEnquiryMails(s, rt, entry, kind, ev, instant)
	if err == nil {
		if err := saveMailStatus(id, rt.Kind, st); err != nil {
			logID("listings: enquiry update failed", ev.SubmissionID)
		}
		if stored && instant {
			if err := markNotified(id, st.Submitter); err != nil {
				logID("listings: response update failed", ev.SubmissionID)
			}
		}
	}
	return nil
}

// firstFileField is the key of the first file answer, "" when there is none.
func firstFileField(fields map[string]any) string {
	if a := fileAnswers(fields, 1); len(a) > 0 {
		return a[0].Field
	}
	return ""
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

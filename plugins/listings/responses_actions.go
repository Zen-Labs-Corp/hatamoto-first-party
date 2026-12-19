package main

import (
	"errors"
	"html"
	"net/url"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

const (
	maxNoteRunes     = 1000
	declineFindPages = 80
	declineDeadline  = 7 * time.Second
)

// ownedResponseSQL reads response $2 when the caller $1 holds an approved
// submission claim on its entry, null for anyone else and for no such row.
const ownedResponseSQL = `SELECT COALESCE((SELECT jsonb_build_object('id', r.enquiry_id, 'entity_id', r.entity_id, 'stage', r.stage, 'file_field', r.file_field,
 'declined', r.declined_at IS NOT NULL, 'submission_id', q.submission_id, 'form_slug', q.form_slug,
 'title', COALESCE((SELECT e.name FROM lst_entries e WHERE e.entity_id = r.entity_id), ''))
 FROM lst_responses r JOIN lst_enquiries q ON q.id = r.enquiry_id
 WHERE r.enquiry_id = $2::bigint AND EXISTS (SELECT 1 FROM lst_claims k WHERE k.entity_id = r.entity_id AND k.contributor_id = $1::bigint AND k.method = 'submission' AND k.status = 'approved')), 'null'::jsonb)`

// ownedResponse is a row of ownedResponseSQL.
type ownedResponse struct {
	ID           int64  `json:"id"`
	EntityID     string `json:"entity_id"`
	Stage        string `json:"stage"`
	FileField    string `json:"file_field"`
	Declined     bool   `json:"declined"`
	SubmissionID string `json:"submission_id"`
	FormSlug     string `json:"form_slug"`
	Title        string `json:"title"`
}

// responseAction is POST /c/responses/{id}/{action}: the submitter of an entry
// works one response (stage, note, decline, link) or sets how they are mailed
// (id "all", action digest). A response of an entry the caller holds no
// submission claim on gets the same "gone" answer as one that does not exist.
func responseAction(id, action string) sessionAction {
	return func(key []byte, b back, c *contributor, form url.Values) sdk.HTTPResponse {
		if id == "all" {
			if action != "digest" {
				return msgBack(key, b, "gone")
			}
			return saveDigestPref(key, b, c, form)
		}
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n <= 0 || (action != "stage" && action != "note" && action != "decline" && action != "link") {
			return msgBack(key, b, "gone")
		}
		var row *ownedResponse
		if err := dbJSON(ownedResponseSQL, &row, c.ID, n); err != nil && !errors.Is(err, errNoRows) {
			return unavailableReply()
		}
		if row == nil {
			return msgBack(key, b, "gone")
		}
		back := func(word string) sdk.HTTPResponse { return responsesBack(key, b, row.EntityID, word) }
		switch action {
		case "stage":
			st := form.Get("stage")
			if !stageIDRe.MatchString(st) {
				return back("no_change")
			}
			if err := dbExec(`UPDATE lst_responses SET stage = $2, updated_at = now() WHERE enquiry_id = $1`, row.ID, st); err != nil {
				return unavailableReply()
			}
			return back("stage_saved")
		case "note":
			note := capRunes(plainText(form.Get("note"), true), maxNoteRunes)
			if err := dbExec(`UPDATE lst_responses SET note = $2, updated_at = now() WHERE enquiry_id = $1`, row.ID, note); err != nil {
				return unavailableReply()
			}
			return back("note_saved")
		case "decline":
			return back(declineResponse(row))
		}
		if row.FileField == "" {
			return back("no_file")
		}
		link, err := mintFileLinkTTL(row.SubmissionID, row.FileField, "", dashFileLinkTTL)
		if err != nil {
			logID("listings response link failed", strconv.FormatInt(row.ID, 10))
			return back("unavailable")
		}
		return seeOther(linkPath(link.URL))
	}
}

// responsesBack redirects to the responses view of the entry with a status word.
func responsesBack(key []byte, b back, entityID, word string) sdk.HTTPResponse {
	return seeOther(backURL(b, signView(key, view{K: "responses", M: word, E: entityID, X: now().Add(viewMsgTTL).Unix()})))
}

// saveDigestPref stores how the contributor wants responses mailed.
func saveDigestPref(key []byte, b back, c *contributor, form url.Values) sdk.HTTPResponse {
	mode := form.Get("mode")
	hour, err := strconv.Atoi(form.Get("hour"))
	if (mode != "instant" && mode != "daily") || err != nil || hour < 0 || hour > 23 {
		return msgBack(key, b, "no_change")
	}
	if err := dbExec(`INSERT INTO lst_digest_prefs (contributor_id, mode, hour) VALUES ($1, $2, $3)
 ON CONFLICT (contributor_id) DO UPDATE SET mode = EXCLUDED.mode, hour = EXCLUDED.hour, updated_at = now()`, c.ID, mode, hour); err != nil {
		return unavailableReply()
	}
	return msgBack(key, b, "digest_saved")
}

// declineResponse mails the decline text once, to the address in the
// submission itself, and moves the response to the declined stage. It returns
// the status word.
func declineResponse(row *ownedResponse) string {
	if row.Declined {
		return "no_change"
	}
	found, _, err := findSubmissions(row.FormSlug, []string{row.SubmissionID}, declineFindPages, now().Add(declineDeadline))
	sub, ok := found[row.SubmissionID]
	if err != nil || !ok {
		return "unavailable"
	}
	to := fieldText(sub.Data, fieldEmail, false, maxEmail)
	if !validEmail(to) {
		return "unavailable"
	}
	title := capRunes(plainText(row.Title, false), maxFieldText)
	if title == "" {
		title = fallbackTitle
	}
	text := loadSettings().DeclineText + "\n\n" + title + "\n"
	mail := outMail{To: to, Subject: "About your message: " + title, Text: text,
		HTML: "<p>" + html.EscapeString(loadSettings().DeclineText) + "</p><p>" + html.EscapeString(title) + "</p>"}
	// Claim the row first so a second click or a race mails nothing more.
	n, err := dbExecN(`UPDATE lst_responses SET stage = 'declined', declined_at = now(), updated_at = now() WHERE enquiry_id = $1 AND declined_at IS NULL`, row.ID)
	if err != nil {
		return "unavailable"
	}
	if n == 0 {
		return "no_change"
	}
	sendErr := sendMail(mail)
	if sendErr != nil {
		logMailStep("decline", sendErr)
	}
	code := mailCode(sendErr)
	// A mail that did not go out releases the claim, so the submitter can try again.
	undo := code != statusSent
	if err := dbExec(`UPDATE lst_responses SET decline_mail = $2,
 stage = CASE WHEN $3::boolean THEN $4 ELSE stage END, declined_at = CASE WHEN $3::boolean THEN NULL ELSE declined_at END WHERE enquiry_id = $1`,
		row.ID, code, undo, row.Stage); err != nil {
		logID("listings decline status failed", strconv.FormatInt(row.ID, 10))
	}
	if undo {
		return "unavailable"
	}
	return "declined_sent"
}

package main

import (
	"encoding/json"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnCron("responses", onResponsesCron) }

const (
	// digestBudget is how long one run may take.
	digestBudget = 8 * time.Second
	// digestMintsPerRun caps the file links one run mints (forms.file_link is
	// limited to 60 a minute); the rest get the dashboard line.
	digestMintsPerRun = 50
	// digestPerMail is how many responses one digest mail holds.
	digestPerMail = 20
	// digestContributors is how many submitters one run mails.
	digestContributors = 20
	// digestSubmissionPages bounds the pages read per form for one digest.
	digestSubmissionPages = 10
)

// holdsClaim is true when the row's contributor still holds the approved
// submission claim on the row's entry: a response whose claim moved is never
// mailed to the old holder.
const holdsClaim = `EXISTS (SELECT 1 FROM lst_claims k WHERE k.entity_id = r.entity_id AND k.contributor_id = r.contributor_id AND k.method = 'submission' AND k.status = 'approved')`

// dueResponsesSQL lists the submitters to mail now, the oldest waiting first.
// $1 is the time of the run, $2 the site time zone and $3 the default mode. A
// daily submitter is due from their hour (08:00 without a stored one) on a day
// they were not mailed; an instant one when the oldest pending response is over
// 15 minutes old, so the hook's own mail had its chance.
const dueResponsesSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', d.id, 'email', d.email, 'mode', d.mode) ORDER BY d.oldest, d.id), '[]'::jsonb)
FROM (SELECT c.id, c.email, COALESCE(p.mode, $3::text) AS mode, q.oldest FROM lst_contributors c
 LEFT JOIN lst_digest_prefs p ON p.contributor_id = c.id
 JOIN LATERAL (SELECT min(r.received_at) AS oldest FROM lst_responses r WHERE r.contributor_id = c.id AND r.notified_at IS NULL AND ` + holdsClaim + `) q ON q.oldest IS NOT NULL
 WHERE (COALESCE(p.mode, $3::text) = 'daily'
   AND ($1::timestamptz AT TIME ZONE $2::text)::time >= make_time(COALESCE(p.hour, 8)::int, 0, 0)
   AND (p.last_sent_at IS NULL OR (p.last_sent_at AT TIME ZONE $2::text)::date < ($1::timestamptz AT TIME ZONE $2::text)::date))
  OR (COALESCE(p.mode, $3::text) = 'instant' AND q.oldest < $1::timestamptz - interval '15 minutes')
 ORDER BY q.oldest, c.id LIMIT 20) d`

// pendingResponsesSQL lists the oldest pending responses of submitter $1, at most $2.
const pendingResponsesSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', q.enquiry_id, 'entity_id', q.entity_id, 'submission_id', q.submission_id, 'form_slug', q.form_slug) ORDER BY q.received_at, q.enquiry_id), '[]'::jsonb)
FROM (SELECT r.enquiry_id, r.entity_id, r.received_at, n.submission_id, n.form_slug FROM lst_responses r JOIN lst_enquiries n ON n.id = r.enquiry_id
 WHERE r.contributor_id = $1::bigint AND r.notified_at IS NULL AND ` + holdsClaim + `
 ORDER BY r.received_at, r.enquiry_id LIMIT $2::int) q`

// markDigestSQL records the mail code on the listed rows and stamps notified_at
// only for a sent mail, and only on rows nobody mailed meanwhile. $1 is a JSON
// list of enquiry ids.
const markDigestSQL = `UPDATE lst_responses SET notify_mail = $2::text,
notified_at = CASE WHEN $2::text IN ('sent', 'none') THEN now() ELSE notified_at END, updated_at = now()
WHERE enquiry_id IN (SELECT value::bigint FROM jsonb_array_elements_text($1::jsonb)) AND notified_at IS NULL`

const digestSentSQL = `INSERT INTO lst_digest_prefs (contributor_id, mode, last_sent_at) VALUES ($1::bigint, 'daily', $2::timestamptz)
ON CONFLICT (contributor_id) DO UPDATE SET last_sent_at = $2::timestamptz, updated_at = now()`

type dueSubmitter struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
	Mode  string `json:"mode"`
}

type pendingResponse struct {
	ID           int64  `json:"id"`
	EntityID     string `json:"entity_id"`
	SubmissionID string `json:"submission_id"`
	FormSlug     string `json:"form_slug"`
}

// onResponsesCron runs every hour: it mails each due submitter one digest of
// their pending responses. It never fails; problems are logged by id and host
// code only.
func onResponsesCron(sdk.CronEvent) error {
	s := loadSettings()
	zone := siteZone()
	deadline := now().Add(digestBudget)
	var due []dueSubmitter
	err := dbJSON(dueResponsesSQL, &due, stamp(now()), zone, s.ResponseDigest)
	if err != nil && zone != "UTC" {
		err = dbJSON(dueResponsesSQL, &due, stamp(now()), "UTC", s.ResponseDigest)
	}
	if err != nil {
		logLine("listings responses due read failed")
		return nil
	}
	mints, mailed := 0, 0
	for _, d := range due {
		if now().After(deadline) {
			break
		}
		if !validEmail(d.Email) {
			continue
		}
		if sendDigest(s, d, deadline, &mints) {
			mailed++
		}
	}
	if len(due) > 0 {
		logLine("listings responses digests: " + strconv.Itoa(mailed) + " of " + strconv.Itoa(len(due)))
	}
	return nil
}

// sendDigest mails one submitter's pending responses and reports whether the
// mail went out. The rows are marked only after the send, and only when still
// unmarked, so a row is mailed once.
func sendDigest(s settings, d dueSubmitter, deadline time.Time, mints *int) bool {
	var rows []pendingResponse
	if err := dbJSON(pendingResponsesSQL, &rows, d.ID, digestPerMail); err != nil || len(rows) == 0 {
		if err != nil {
			logLine("listings responses read failed: " + strconv.FormatInt(d.ID, 10))
		}
		return false
	}
	byForm := map[string][]string{}
	for _, r := range rows {
		byForm[r.FormSlug] = append(byForm[r.FormSlug], r.SubmissionID)
	}
	subs := map[string]map[string]submission{}
	complete := map[string]bool{}
	for form, ids := range byForm {
		found, ok, err := findSubmissions(form, ids, digestSubmissionPages, deadline)
		if err != nil {
			logLine("listings responses submissions read failed")
			ok = false
		}
		subs[form], complete[form] = found, ok
	}
	entries := map[string]*entryRef{}
	var items []digestItem
	var sentIDs, goneIDs []int64
	for _, r := range rows {
		sub, ok := subs[r.FormSlug][r.SubmissionID]
		if !ok {
			if complete[r.FormSlug] {
				goneIDs = append(goneIDs, r.ID) // purged: nothing left to mail
			}
			continue
		}
		e, seen := entries[r.EntityID]
		if !seen {
			e = digestEntry(r.EntityID)
			entries[r.EntityID] = e
		}
		it := digestItem{Entry: e, Fields: sub.Data}
		origin := ""
		if e != nil {
			origin = originOf(e.URL)
		}
		for i, a := range fileAnswers(sub.Data, maxFileAnswers) {
			if i >= maxLinksPerMail || *mints >= digestMintsPerRun {
				it.Failed++
				continue
			}
			*mints++
			l, err := mintFileLink(r.SubmissionID, a.Field, origin)
			if err != nil {
				logMailStep("file link", err)
				it.Failed++
				continue
			}
			it.Links = append(it.Links, responseLinkFor(a, l))
		}
		items = append(items, it)
		sentIDs = append(sentIDs, r.ID)
	}
	markIDs(goneIDs, "none")
	if len(items) == 0 {
		return false
	}
	subject, text, html := digestBody(s, items, dashboardURL())
	err := sendMail(outMail{To: d.Email, Subject: subject, Text: text, HTML: html})
	if err != nil {
		logMailStep("digest", err)
	}
	code := mailCode(err)
	markIDs(sentIDs, code)
	if code == statusSent && d.Mode == "daily" {
		if err := dbExec(digestSentSQL, d.ID, stamp(now())); err != nil {
			logLine("listings responses digest time not saved: " + strconv.FormatInt(d.ID, 10))
		}
	}
	return code == statusSent
}

// digestEntry reads the entry of a response, nil when it cannot be read.
func digestEntry(id string) *entryRef {
	var e entryRef
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &e); err != nil || e.ID == "" {
		return nil
	}
	return &e
}

// markIDs records a mail code on the given enquiry ids.
func markIDs(ids []int64, code string) {
	if len(ids) == 0 {
		return
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return
	}
	if err := dbExec(markDigestSQL, string(raw), code); err != nil {
		logLine("listings responses update failed")
	}
}

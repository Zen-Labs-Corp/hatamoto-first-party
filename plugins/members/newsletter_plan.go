package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"unicode"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnAction(sdk.EntityPublished, handleEntityPublished)
	guest.OnAction(sdk.EntityUpdated, handleEntityUpdated)
	guest.OnAction(sdk.EntityDeleted, handleEntityDeleted)
}

// planReq is what the editor asks for: send the post's issue now, when the post
// is published, or (mode none) take back a planned one.
type planReq struct {
	EntityID string   `json:"entity_id"`
	Mode     string   `json:"mode"` // none, now or on_publish
	Audience audience `json:"audience"`
	Subject  string   `json:"subject"`
}

// issueView is an issue as the panel shows it.
type issueView struct {
	ID       int64    `json:"id"`
	EntityID string   `json:"entity_id"`
	Subject  string   `json:"subject"`
	Audience audience `json:"audience"`
	Mode     string   `json:"mode"`
	State    string   `json:"state"`
	Total    *int     `json:"total,omitempty"`
	Full     *int     `json:"full,omitempty"`
	Teaser   *int     `json:"teaser,omitempty"`
}

const (
	sqlPlanInsert = `WITH i AS (INSERT INTO issues (entity_id, subject, audience, mode, state, post_status_at_plan, provider, planned_by, created_at, started_at) ` +
		`VALUES ($1, $2, $3::jsonb, $4, $5, $6, $7, $8, $9::timestamptz, $10::timestamptz) ` +
		`ON CONFLICT (entity_id) WHERE state <> 'cancelled' DO NOTHING RETURNING id, entity_id, subject, audience, mode, state) ` +
		`SELECT coalesce(jsonb_agg(jsonb_build_object('id', id, 'entity_id', entity_id, 'subject', subject, 'audience', audience, 'mode', mode, 'state', state)), '[]'::jsonb) FROM i`
	sqlIssueStateOfEntity = `SELECT to_jsonb(coalesce((SELECT state FROM issues WHERE entity_id = $1 AND state <> 'cancelled'), ''))`
	sqlIssueStateByID     = `SELECT to_jsonb(coalesce((SELECT state FROM issues WHERE id = $1::bigint), ''))`
	sqlStartPlanned       = `UPDATE issues SET state = 'started', started_at = $2::timestamptz WHERE entity_id = $1 AND state = 'planned'`
	sqlCancelPlanned      = `UPDATE issues SET state = 'cancelled', finished_at = $2::timestamptz WHERE entity_id = $1 AND state = 'planned'`
	sqlCancelPlannedLive  = `UPDATE issues SET state = 'cancelled', finished_at = $2::timestamptz WHERE entity_id = $1 AND state = 'planned' ` +
		`AND post_status_at_plan IN ('scheduled', 'published')`
	// sqlStopIssue ends a started issue and drops its queued rows unsent; the
	// rows already sent stay. An issue nobody may have received (nothing sent,
	// sending or unknown) is cancelled, which frees its post; any other stays in
	// the one-issue-per-post index as stopped.
	sqlStopIssue = `WITH i AS (UPDATE issues SET state = CASE WHEN EXISTS (SELECT 1 FROM sends WHERE issue_id = issues.id ` +
		`AND state IN ('sent', 'sending', 'unknown')) THEN 'stopped' ELSE 'cancelled' END, finished_at = $2::timestamptz ` +
		`WHERE id = $1::bigint AND state IN ('started', 'sending') RETURNING id) ` +
		`UPDATE sends SET state = 'cancelled', reason = 'stopped', lease_until = '-infinity'::timestamptz ` +
		`WHERE issue_id IN (SELECT id FROM i) AND state = 'queued'`
	// sqlStopRecheck runs after sqlStopIssue, on a fresh snapshot: a row a tick
	// marked sending while the stop ran was not seen by its decision, and the
	// issue then goes from cancelled to stopped so its post stays locked.
	sqlStopRecheck = `UPDATE issues SET state = 'stopped' WHERE id = $1::bigint AND state = 'cancelled' AND finished_at = $2::timestamptz ` +
		`AND EXISTS (SELECT 1 FROM sends WHERE issue_id = issues.id AND state IN ('sent', 'sending', 'unknown'))`
	sqlCancelPlannedByID = `UPDATE issues SET state = 'cancelled', finished_at = $2::timestamptz WHERE id = $1::bigint AND state = 'planned'`
)

// planIssue plans the issue of a post. The status is an HTTP status and the
// string the sentence to show; a refusal never echoes a setting value.
func planIssue(r planReq, u *sdk.HTTPUser) (issueView, int, string) {
	if r.EntityID == "" || len(r.EntityID) > 64 {
		return issueView{}, http.StatusBadRequest, "Choose a post."
	}
	switch r.Mode {
	case "none":
		if err := dbExec(sqlCancelPlanned, r.EntityID, timeArg(now())); err != nil {
			logWarn("plan: cancel " + hostCode(err))
			return issueView{}, http.StatusServiceUnavailable, "Try again later."
		}
		return issueView{EntityID: r.EntityID, State: "cancelled", Mode: "none"}, http.StatusOK, ""
	case "now", "on_publish":
	default:
		return issueView{}, http.StatusBadRequest, "Choose when to send."
	}
	if msg := r.Audience.validate(); msg != "" {
		return issueView{}, http.StatusBadRequest, msg
	}
	subject := oneLine(r.Subject)
	if len(subject) > maxSubjectBytes {
		return issueView{}, http.StatusBadRequest, "The subject is too long: 200 bytes at most (a letter outside the Latin alphabet takes up to 4)."
	}
	s, err := loadNL()
	if err != nil {
		logWarn("plan: settings " + hostCode(err))
		return issueView{}, http.StatusServiceUnavailable, "Try again later."
	}
	body, status, msg := sendable(r.EntityID, s)
	if status != 0 {
		return issueView{}, status, msg
	}
	switch {
	case r.Mode == "now" && body.Status != "published":
		return issueView{}, http.StatusUnprocessableEntity, "The post is not published yet: choose to send it when it is published."
	case r.Mode == "on_publish" && body.Status != "scheduled":
		return issueView{}, http.StatusUnprocessableEntity, "The post is already published: use Send now."
	}
	if subject == "" {
		subject = body.Subject
	}
	state, started := "planned", any(nil)
	if r.Mode == "now" {
		state, started = "started", timeArg(now())
	}
	aud, _ := json.Marshal(r.Audience)
	planner := ""
	if u != nil {
		planner = u.ID
	}
	var rows []issueView
	err = dbJSON(sqlPlanInsert, &rows, r.EntityID, subject, string(aud), r.Mode, state, body.Status, s.provider(), planner, timeArg(now()), started)
	if err != nil {
		logWarn("plan: insert " + hostCode(err))
		return issueView{}, http.StatusServiceUnavailable, "Try again later."
	}
	if len(rows) == 0 {
		var existing string
		if err := dbJSON(sqlIssueStateOfEntity, &existing, r.EntityID); err == nil && existing == "planned" {
			return issueView{}, http.StatusConflict, "This post already has a planned issue: take it back first."
		}
		return issueView{}, http.StatusConflict, "Already sent."
	}
	v := rows[0]
	if total, full, teaser, err := countAudience(r.Audience, postAccess{Level: body.Level, Tiers: body.Tiers}); err == nil {
		v.Total, v.Full, v.Teaser = &total, &full, &teaser
	}
	return v, http.StatusOK, ""
}

// sendable reads the post and checks the settings. A non-zero status is the
// refusal.
func sendable(entityID string, s nlSettings) (issueBody, int, string) {
	body, err := buildIssueBody(entityID, s)
	switch {
	case err == nil:
	case errors.Is(err, errNotSendable):
		return issueBody{}, http.StatusUnprocessableEntity, "Only a published or scheduled post can be sent."
	case errors.Is(err, errWithheld):
		return issueBody{}, http.StatusConflict, errWithheld.Error() + "."
	case errors.Is(err, errTooLarge):
		return issueBody{}, http.StatusUnprocessableEntity, "This post is too large to send as an email."
	case errors.Is(err, errNoOrigin):
		if msg := s.blockReason(""); msg != "" {
			return issueBody{}, http.StatusConflict, msg
		}
		return issueBody{}, http.StatusConflict, "The site address is unknown."
	default:
		logWarn("plan: post " + hostCode(err))
		return issueBody{}, http.StatusServiceUnavailable, "Try again later."
	}
	if msg := s.blockReason(body.PostURL); msg != "" {
		return issueBody{}, http.StatusConflict, msg
	}
	return body, 0, ""
}

// handleEntityPublished starts the planned issue of the post. It runs for every
// publish event, so it starts an issue only while it is planned: the second
// event finds none. It sends nothing itself; the send tick does (D12).
func handleEntityPublished(ev sdk.EntityEvent) error {
	courseEntityEvent(ev)
	defer podcastEntityEvent(ev) // last: a slow rebuild must not cost the issue its start
	n, err := dbExecN(sqlStartPlanned, ev.ID, timeArg(now()))
	if err != nil {
		logWarn("publish: start " + hostCode(err))
		return nil
	}
	if n > 0 {
		logWarn("newsletter: a planned issue was started")
	}
	return nil
}

// handleEntityUpdated takes back a planned issue when its post goes back to a draft
// or is archived. An issue that has started finishes.
func handleEntityUpdated(ev sdk.EntityEvent) error {
	courseEntityEvent(ev)
	defer podcastEntityEvent(ev) // last, and still before the early return below
	if ev.Status != "draft" && ev.Status != "archived" {
		return nil
	}
	if err := dbExec(sqlCancelPlannedLive, ev.ID, timeArg(now())); err != nil {
		logWarn("update: cancel " + hostCode(err))
	}
	return nil
}

// handleEntityDeleted takes back a planned issue of a deleted post.
func handleEntityDeleted(ev sdk.EntityEvent) error {
	courseEntityEvent(ev)
	defer podcastEntityDeleted(ev)
	if err := dbExec(sqlCancelPlanned, ev.ID, timeArg(now())); err != nil {
		logWarn("delete: cancel " + hostCode(err))
	}
	return nil
}

// cancelIssue takes back a planned issue. One that is sending or sent cannot be
// taken back.
func cancelIssue(id int64) (int, string) {
	n, err := dbExecN(sqlCancelPlannedByID, id, timeArg(now()))
	if err != nil {
		logWarn("cancel: " + hostCode(err))
		return http.StatusServiceUnavailable, "Try again later."
	}
	if n > 0 {
		return http.StatusOK, ""
	}
	var state string
	if err := dbJSON(sqlIssueStateByID, &state, id); err != nil {
		logWarn("cancel: state " + hostCode(err))
		return http.StatusServiceUnavailable, "Try again later."
	}
	switch state {
	case "cancelled":
		return http.StatusOK, ""
	case "started", "sending":
		return http.StatusConflict, "Already sending."
	case "done":
		return http.StatusConflict, "Already sent."
	}
	return http.StatusNotFound, "No such issue."
}

// stopIssue ends an issue that has started: a paused one whose post is gone
// can be closed this way. Queued mail is dropped without sending, mail already
// sent stays, and a post someone received cannot be planned again.
func stopIssue(id int64) (int, string) {
	at := timeArg(now())
	if _, err := dbExecN(sqlStopIssue, id, at); err != nil {
		logWarn("stop: " + hostCode(err))
		return http.StatusServiceUnavailable, "Try again later."
	}
	if _, err := dbExecN(sqlStopRecheck, id, at); err != nil {
		logWarn("stop: " + hostCode(err))
		return http.StatusServiceUnavailable, "Try again later."
	}
	var state string
	if err := dbJSON(sqlIssueStateByID, &state, id); err != nil {
		logWarn("stop: state " + hostCode(err))
		return http.StatusServiceUnavailable, "Try again later."
	}
	switch state {
	case "stopped", "cancelled":
		return http.StatusOK, ""
	case "planned":
		return http.StatusConflict, "Not sending yet: take it back instead."
	case "done":
		return http.StatusConflict, "Already sent."
	}
	return http.StatusNotFound, "No such issue."
}

// testSendsPerHour is how many test mails one user may send in a UTC hour.
const testSendsPerHour = 10

// testSend mails the post to one typed address through the configured
// provider at once: one message, a [Test] subject, not tracked, not queued.
func testSend(entityID, to, variant string, u *sdk.HTTPUser) (int, string) {
	addr, ok := cleanAddress(to)
	if !ok {
		return http.StatusBadRequest, "Enter one email address."
	}
	if variant != "full" && variant != "teaser" {
		return http.StatusBadRequest, "Choose the full or the free version."
	}
	if u == nil || u.ID == "" {
		return http.StatusForbidden, "Not allowed."
	}
	n, err := counterBump(rateKeyOf(u.ID))
	if err != nil {
		logWarn("test: counter " + hostCode(err))
		return http.StatusServiceUnavailable, "Try again later."
	}
	if n > testSendsPerHour {
		return http.StatusTooManyRequests, "Ten test emails an hour is the limit. Try again later."
	}
	s, err := loadNL()
	if err != nil {
		logWarn("test: settings " + hostCode(err))
		return http.StatusServiceUnavailable, "Try again later."
	}
	body, status, msg := sendable(entityID, s)
	if status != 0 {
		return status, msg
	}
	key, err := nlKey()
	if err != nil {
		logWarn("test: key " + hostCode(err))
		return http.StatusServiceUnavailable, "Try again later."
	}
	code, err := newCode()
	if err != nil {
		return http.StatusServiceUnavailable, "Try again later."
	}
	p, err := providerFn(s)
	if err != nil {
		return http.StatusConflict, "Choose a newsletter provider in Settings."
	}
	pers := newPersonal(key, body.Origin, code, false)
	h, t := body.render(variant, pers, s)
	res := p.send([]outMsg{{
		Code: code, To: addr, Variant: variant, Subject: truncateBytes("[Test] "+body.Subject, maxSubjectBytes),
		HTML: h, Text: t, Headers: listUnsubHeaders(pers.UnsubURL),
	}}, newBudget())
	if len(res) != 1 || res[0].Outcome != outSent {
		return http.StatusBadGateway, "The provider did not take the test email."
	}
	// Best effort: the next visit prefills the field with this address.
	if err := callHost(sdk.FnKVSet, map[string]any{"key": testToKey(u.ID), "value": addr, "ttl_seconds": testToTTL}, nil); err != nil {
		logWarn("test: remember address " + hostCode(err))
	}
	return http.StatusOK, ""
}

// testToTTL is how long the address a user last sent a test to is remembered.
const testToTTL = 180 * 24 * 3600

func testToKey(userID string) string {
	return "nl.testto." + strings.TrimPrefix(rateKeyOf(userID), "nt:")
}

// testAddress prefills the test field: the address this user last sent a test
// to, else, for the owner only, the Reply-to or the Sender email, else "". An
// editor never gets a setting value.
func testAddress(u *sdk.HTTPUser) string {
	if u == nil || u.ID == "" {
		return ""
	}
	var kv struct {
		Found bool   `json:"found"`
		Value string `json:"value"`
	}
	if err := callHost(sdk.FnKVGet, map[string]any{"key": testToKey(u.ID)}, &kv); err == nil && kv.Found {
		if a, ok := cleanAddress(kv.Value); ok {
			return a
		}
	}
	if !allow(u, ownerOnly) {
		return ""
	}
	s, err := loadSettings()
	if err != nil {
		return ""
	}
	for _, v := range []string{s.ReplyTo, s.SenderEmail} {
		if a, ok := cleanAddress(v); ok {
			return a
		}
	}
	return ""
}

// rateKeyOf is the rate counter key of a user; the table keeps keys of 64
// characters at most.
func rateKeyOf(userID string) string {
	if len(userID) <= 40 {
		return "nt:" + userID
	}
	sum := sha256.Sum256([]byte(userID))
	return "nt:" + hex.EncodeToString(sum[:])[:32]
}

// cleanAddress accepts one plain address: no name part, no list, no control
// characters.
func cleanAddress(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 254 || strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
		return "", false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || a.Name != "" || strings.Count(s, "@") != 1 {
		return "", false
	}
	return s, true
}

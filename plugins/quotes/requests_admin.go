package main

import (
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// statuses are the request states of CONTRACT.md section 6, in inbox order.
var statuses = []string{"new", "quoted", "accepted", "done", "lost"}

const (
	inboxPage     = 50
	maxNotesRunes = 4000
	maxAddrRunes  = 300
	maxEmailChars = 254
)

// zoneRe is the shape of an IANA zone name; anything else becomes UTC.
var zoneRe = regexp.MustCompile(`^[A-Za-z]+(/[A-Za-z0-9_+-]+){0,2}$`)

// siteZone is the site time zone for the month counters. site.info is
// callable outside a run only from core 0.32, so any error means UTC.
func siteZone() string {
	var info sdk.SiteInfo
	if callHost(sdk.FnSiteInfo, struct{}{}, &info) != nil || !zoneRe.MatchString(info.TimeZone) {
		return "UTC"
	}
	return info.TimeZone
}

const inboxCountsSQL = `SELECT jsonb_build_object(
  'counts', COALESCE((SELECT jsonb_object_agg(status, n) FROM (SELECT status, count(*) AS n FROM requests GROUP BY status) s), '{}'::jsonb),
  'month', jsonb_build_object(
    'requests', (SELECT count(*) FROM requests WHERE created_at >= m.start),
    'quoted', (SELECT count(DISTINCT request_id) FROM request_events WHERE to_status = 'quoted' AND created_at >= m.start),
    'won', (SELECT count(DISTINCT request_id) FROM request_events WHERE to_status = 'accepted' AND created_at >= m.start)))
FROM (SELECT date_trunc('month', now() AT TIME ZONE $1::text) AT TIME ZONE $1::text AS start) m`

const inboxListSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object(
  'id', x.id, 'name', x.name, 'service', x.service, 'postcode', x.postcode,
  'urgency', x.urgency, 'photo_count', x.photo_count, 'created_at', x.created_at, 'review_sent_at', x.review_sent_at,
  'asked_date', to_char(x.asked_date, 'YYYY-MM-DD'), 'units', x.units, 'resource', x.resource, 'budget', x.budget,
  'clash', x.clash) ORDER BY x.id DESC), '[]'::jsonb)
FROM (SELECT r.id, c.name, r.service, c.postcode, r.urgency, r.photo_count, r.created_at,
    r.asked_date, r.units, r.resource, r.budget,
    CASE WHEN r.asked_date IS NOT NULL AND r.status IN ('new','quoted','accepted') THEN
      (SELECT count(*) FROM requests o WHERE o.asked_date = r.asked_date AND o.status IN ('new','quoted','accepted')) ELSE 0 END AS clash,
    (SELECT rr.sent_at FROM review_requests rr WHERE rr.request_id = r.id) AS review_sent_at
  FROM requests r JOIN customers c ON c.id = r.customer_id
  WHERE r.status = $1::text AND ($2::bigint = 0 OR r.id < $2::bigint)
  ORDER BY r.id DESC LIMIT 51) x`

type inboxItem struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Service    string `json:"service"`
	Postcode   string `json:"postcode"`
	Urgency    string `json:"urgency"`
	PhotoCount int    `json:"photo_count"`
	CreatedAt  string `json:"created_at"`
	// ReviewSentAt is when the review mail was sent, null before.
	ReviewSentAt *string `json:"review_sent_at"`
	// What the enquiry asked for; Clash counts the open requests that ask for
	// the same date (0 when this one is closed or has no date).
	AskedDate    *string `json:"asked_date"`
	Units        *int    `json:"units"`
	Resource     string  `json:"resource"`
	Budget       string  `json:"budget"`
	Clash        int     `json:"clash"`
	ResourceName string  `json:"resource_name,omitempty"`
	ResourceSlug string  `json:"resource_slug,omitempty"`
}

type inboxSummary struct {
	Counts map[string]int64 `json:"counts"`
	Month  struct {
		Requests int64 `json:"requests"`
		Quoted   int64 `json:"quoted"`
		Won      int64 `json:"won"`
	} `json:"month"`
}

func validStatus(s string) bool {
	for _, v := range statuses {
		if v == s {
			return true
		}
	}
	return false
}

// serveInbox is GET /admin/inbox?status=&after= for owner and editor.
func serveInbox(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	status := queryValue(r, "status")
	if status == "" {
		status = "new"
	}
	if !validStatus(status) {
		return failReply(http.StatusBadRequest, "unknown status")
	}
	var after int64
	if v := queryValue(r, "after"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return failReply(http.StatusBadRequest, "bad page")
		}
		after = n
	}
	var sum inboxSummary
	zone := siteZone()
	if err := dbJSON(inboxCountsSQL, &sum, zone); err != nil {
		if zone == "UTC" {
			return unavailable()
		}
		if err := dbJSON(inboxCountsSQL, &sum, "UTC"); err != nil {
			return unavailable()
		}
	}
	var items []inboxItem
	if err := dbJSON(inboxListSQL, &items, status, after); err != nil {
		return unavailable()
	}
	if items == nil {
		items = []inboxItem{}
	}
	if slices.ContainsFunc(items, func(it inboxItem) bool { return it.Resource != "" }) {
		rs := resourcesToMatch()
		for i := range items {
			if m, ok := matchResource(rs, items[i].Resource); ok {
				items[i].ResourceName, items[i].ResourceSlug = m.Name, m.Slug
			}
		}
	}
	var next *int64
	if len(items) > inboxPage {
		items = items[:inboxPage]
		next = &items[inboxPage-1].ID
	}
	counts := map[string]int64{}
	for _, s := range statuses {
		counts[s] = sum.Counts[s]
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "counts": counts, "month": sum.Month, "items": items, "next": next,
	})
}

const requestSQL = `SELECT COALESCE((SELECT jsonb_build_object(
  'id', r.id, 'form_slug', r.form_slug, 'submission_id', r.submission_id, 'service', r.service, 'message', r.message,
  'urgency', r.urgency, 'extras', r.extras, 'photo_count', r.photo_count,
  'consent', r.consent, 'source_path', r.source_path, 'status', r.status,
  'lost_reason', r.lost_reason, 'address', r.address, 'notes', r.notes,
  'review_sent_at', (SELECT rr.sent_at FROM review_requests rr WHERE rr.request_id = r.id),
  'asked_date', to_char(r.asked_date, 'YYYY-MM-DD'),
  'has_date', EXISTS (SELECT 1 FROM dates d WHERE d.request_id = r.id AND d.parent_id IS NULL AND d.state IN ('held','booked')),
  'units', r.units, 'resource', r.resource, 'budget', r.budget,
  'clash', CASE WHEN r.asked_date IS NOT NULL AND r.status IN ('new','quoted','accepted') THEN
    (SELECT count(*) FROM requests o WHERE o.asked_date = r.asked_date AND o.status IN ('new','quoted','accepted')) ELSE 0 END,
  'submitted_at', r.submitted_at, 'created_at', r.created_at, 'updated_at', r.updated_at,
  'customer', jsonb_build_object('id', c.id, 'name', c.name, 'email', c.email, 'phone', c.phone, 'postcode', c.postcode),
  'quote', (SELECT jsonb_build_object('id', q.id, 'ref', q.prefix || q.number) FROM quotes q WHERE q.request_id = r.id),
  'events', COALESCE((SELECT jsonb_agg(jsonb_build_object('from_status', e.from_status, 'to_status', e.to_status,
      'actor', e.actor, 'reason', e.reason, 'created_at', e.created_at) ORDER BY e.id)
    FROM request_events e WHERE e.request_id = r.id), '[]'::jsonb))
  FROM requests r JOIN customers c ON c.id = r.customer_id WHERE r.id = $1::bigint), 'null'::jsonb)`

// sourceTitle is the name of the page a request came from; any host error or
// a path that is not a site path gives "".
func sourceTitle(path string) string {
	if !strings.HasPrefix(path, "/") {
		return ""
	}
	var e struct {
		Name string `json:"name"`
	}
	if callHost(sdk.FnEntitiesGet, map[string]any{"path": path}, &e) != nil {
		return ""
	}
	return e.Name
}

// serveRequest is GET /admin/requests/{id} for owner and editor.
func serveRequest(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	var req map[string]any
	if err := dbJSON(requestSQL, &req, id); err != nil {
		return unavailable()
	}
	if req == nil {
		return notFound()
	}
	path, _ := req["source_path"].(string)
	req["source_title"] = sourceTitle(path)
	cur, _ := req["status"].(string)
	req["moves"] = movesFrom(cur, ownerOnly(r.User))
	if text, _ := req["resource"].(string); text != "" {
		if m, ok := matchResource(resourcesToMatch(), text); ok {
			req["resource_name"], req["resource_slug"] = m.Name, m.Slug
		}
	}
	if s, err := loadSettings(); err == nil {
		req["units_label"] = s.Dates.UnitsLabel
		req["hold_on_send"] = datesOn(s) && s.Dates.HoldOnSend
		req["hold_days"] = s.Dates.HoldDays
	}
	req["ok"] = true
	return jsonReply(http.StatusOK, req)
}

const requestUpdateSQL = `WITH r AS (UPDATE requests SET address = $2::text, updated_at = now() WHERE id = $1::bigint RETURNING customer_id)
UPDATE customers SET
  email = CASE WHEN $3::text <> '' THEN $3::text ELSE email END,
  email_key = CASE WHEN $3::text <> '' THEN lower($3::text) ELSE email_key END
FROM r WHERE customers.id = r.customer_id`

// serveRequestUpdate is POST /admin/requests/{id}: the address of the job and
// the customer's email (a callback has none until the owner adds one).
func serveRequestUpdate(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	var body struct {
		Address string `json:"address"`
		Email   string `json:"email"`
	}
	if msg := decodeBody(r, &body); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	body.Address = strings.TrimSpace(body.Address)
	body.Email = strings.TrimSpace(body.Email)
	if utf8.RuneCountInString(body.Address) > maxAddrRunes {
		return failReply(http.StatusBadRequest, "the address is too long")
	}
	if body.Email != "" && !plausibleEmail(body.Email) {
		return failReply(http.StatusBadRequest, "check the email address")
	}
	n, err := dbExecN(requestUpdateSQL, id, body.Address, body.Email)
	if err != nil {
		return unavailable()
	}
	if n == 0 {
		return notFound()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

// plausibleEmail accepts one "@" with text on both sides, no spaces, and at
// most 254 bytes.
func plausibleEmail(s string) bool {
	at := strings.Index(s, "@")
	return len(s) <= maxEmailChars && at > 0 && at < len(s)-1 &&
		strings.Count(s, "@") == 1 && !strings.ContainsAny(s, " \t\r\n")
}

// serveRequestNotes is POST /admin/requests/{id}/notes.
func serveRequestNotes(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	var body struct {
		Notes string `json:"notes"`
	}
	if msg := decodeBody(r, &body); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	if utf8.RuneCountInString(body.Notes) > maxNotesRunes {
		return failReply(http.StatusBadRequest, "the notes are too long")
	}
	n, err := dbExecN(`UPDATE requests SET notes = $2::text, updated_at = now() WHERE id = $1::bigint`, id, body.Notes)
	if err != nil {
		return unavailable()
	}
	if n == 0 {
		return notFound()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

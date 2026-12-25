package main

import (
	"net/http"
	"regexp"
	"strconv"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

var enquiryIDRe = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)

// enquiryFilter is the query of the enquiries list and the CSV.
type enquiryFilter struct {
	status, entry, kind string
	page                int
}

func validEnquiryStatus(s string) bool {
	switch s {
	case "new", "contacted", "booked", "closed":
		return true
	}
	return false
}

// parseEnquiryFilter reads status, entry, kind and page; unknown keys are ignored.
// msg is empty when the query is fine, else a fixed message for a 400.
func parseEnquiryFilter(r sdk.HTTPRequest) (f enquiryFilter, msg string) {
	f.page = 1
	f.status = queryValue(r, "status")
	if f.status != "" && !validEnquiryStatus(f.status) {
		return f, "status must be new, contacted, booked or closed"
	}
	f.entry = queryValue(r, "entry")
	if utf8.RuneCountInString(f.entry) > maxFilter || !utf8.ValidString(f.entry) {
		return f, "entry is too long"
	}
	f.kind = queryValue(r, "kind")
	if f.kind != "" && !kindRe.MatchString(f.kind) {
		return f, "kind must be a short id"
	}
	if p := queryValue(r, "page"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > maxPage {
			return f, "page must be a number from 1 to " + strconv.Itoa(maxPage)
		}
		f.page = n
	}
	return f, ""
}

// enquiryWhere ($1 status, $2 entry id) is the filter of the list and the CSV.
const enquiryWhere = `($1::text = '' OR e.status = $1::text) AND ($2::text = '' OR e.entity_id = $2::text)`

// enquiryKindWhere adds the kind as $4; the unfiltered queries keep three args.
const enquiryKindWhere = enquiryWhere + ` AND e.kind = $4::text`

// enquiriesListSQL answers one jsonb document. Args: $1 status, $2 entry id,
// $3 offset, and $4 kind when where is enquiryKindWhere.
func enquiriesListSQL(where string) string {
	return enquiriesListHead + where + enquiriesListMid + where + enquiriesListTail
}

var (
	enquiriesSQL     = enquiriesListSQL(enquiryWhere)
	enquiriesKindSQL = enquiriesListSQL(enquiryKindWhere)
)

const enquiriesListHead = `SELECT jsonb_build_object(
 'items', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', x.id, 'submission_id', x.submission_id, 'form_slug', x.form_slug,
    'entity_id', x.entity_id, 'entry_name', x.entry_name, 'kind', x.kind, 'status', x.status, 'confirmed_at', x.confirmed_at,
    'routed', x.routed, 'staff_mail', x.staff_mail, 'reply_mail', x.reply_mail, 'confirm_mail', x.confirm_mail,
    'created_at', x.created_at) ORDER BY x.created_at DESC, x.id DESC)
  FROM (SELECT e.*, li.name AS entry_name FROM lst_enquiries e LEFT JOIN lst_entries li ON li.entity_id = e.entity_id
        WHERE `
const enquiriesListMid = ` ORDER BY e.created_at DESC, e.id DESC LIMIT 50 OFFSET $3::int) x), '[]'::jsonb),
 'total', (SELECT count(*) FROM lst_enquiries e WHERE `
const enquiriesListTail = `),
 'kinds', COALESCE((SELECT jsonb_object_agg(kind, n) FROM (SELECT kind, count(*) AS n FROM lst_enquiries WHERE kind <> '' GROUP BY kind ORDER BY n DESC, kind LIMIT 12) k), '{}'::jsonb),
 'counts', COALESCE((SELECT jsonb_object_agg(status, n) FROM (SELECT status, count(*) AS n FROM lst_enquiries GROUP BY status) c), '{}'::jsonb),
 'entries', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', y.entity_id, 'name', y.name) ORDER BY y.name)
  FROM (SELECT DISTINCT e.entity_id, COALESCE(li.name, e.entity_id) AS name FROM lst_enquiries e
        LEFT JOIN lst_entries li ON li.entity_id = e.entity_id WHERE e.entity_id IS NOT NULL LIMIT 100) y), '[]'::jsonb),
 'mail_unavailable', EXISTS (SELECT 1 FROM lst_enquiries WHERE created_at > now() - interval '7 days'
   AND 'unavailable' IN (staff_mail, reply_mail, confirm_mail)))`

// serveEnquiries is GET /admin/enquiries: one page of the inbox. Name and
// email come from the submissions at view time; the plugin never stores them.
func serveEnquiries(r sdk.HTTPRequest) sdk.HTTPResponse {
	f, msg := parseEnquiryFilter(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var out map[string]any
	sql, args := enquiriesSQL, []any{f.status, f.entry, (f.page - 1) * perPage}
	if f.kind != "" {
		sql, args = enquiriesKindSQL, append(args, f.kind)
	}
	if err := dbJSON(sql, &out, args...); err != nil {
		return unavailable()
	}
	items, _ := out["items"].([]any)
	byForm := map[string][]string{}
	for _, it := range items {
		m, _ := it.(map[string]any)
		form, _ := m["form_slug"].(string)
		id, _ := m["submission_id"].(string)
		byForm[form] = append(byForm[form], id)
	}
	deadline := now().Add(4 * time.Second)
	subs := map[string]map[string]submission{}
	searched := map[string]bool{} // the form's search covered every id it was given
	for form, ids := range byForm {
		found, complete, err := findSubmissions(form, ids, 10, deadline)
		if err != nil {
			logLine("listings submissions read failed")
			found, complete = nil, false
		}
		subs[form], searched[form] = found, complete
	}
	for _, it := range items {
		m, _ := it.(map[string]any)
		form, _ := m["form_slug"].(string)
		id, _ := m["submission_id"].(string)
		sub, ok := subs[form][id]
		m["found"] = ok
		m["unknown"] = !ok && !searched[form] // not found, but the search did not cover it
		m["name"] = fieldText(sub.Data, fieldName, false, 120)
		m["email"] = fieldText(sub.Data, fieldEmail, false, maxEmail)
	}
	s := loadSettings()
	out["page"] = f.page
	out["per_page"] = perPage
	out["visit_label"] = s.VisitLabel
	out["time_zone"] = siteZone()
	out["owner_email_set"] = s.OwnerEmail != ""
	out["role"] = r.User.Role
	return jsonReply(http.StatusOK, out)
}

// serveEnquiryStatus is POST /admin/enquiries/{id}/status. "booked" is set by
// the confirm route only.
func serveEnquiryStatus(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !staff(r.User) {
		return forbidden()
	}
	id := r.PathValues["id"]
	if !enquiryIDRe.MatchString(id) {
		return plain(http.StatusNotFound, "not found")
	}
	var body struct {
		Status string `json:"status"`
	}
	if decodeBody(r, &body) != "" || (body.Status != "new" && body.Status != "contacted" && body.Status != "closed") {
		return failReply(http.StatusBadRequest, "status must be new, contacted or closed")
	}
	n, err := dbExecN(`UPDATE lst_enquiries SET status = $2, updated_at = now() WHERE id = $1::bigint`, id, body.Status)
	switch {
	case err != nil:
		return unavailable()
	case n == 0:
		return plain(http.StatusNotFound, "not found")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	pathAccount      = "/account"
	accountType      = "members_account"
	exportPath       = "/p/members/export/me"
	prefsTextVersion = "prefs-v1"
	maxEntityID      = 64
)

const sqlSavedIDs = `SELECT coalesce(jsonb_agg(entity_id ORDER BY created_at DESC, entity_id), '[]'::jsonb) ` +
	`FROM (SELECT entity_id, created_at FROM saved WHERE member_id = $1::bigint ORDER BY created_at DESC, entity_id LIMIT 50) s`

const sqlSave = `INSERT INTO saved (member_id, entity_id, created_at) VALUES ($1::bigint, $2, $3::timestamptz) ON CONFLICT DO NOTHING`

const sqlUnsave = `DELETE FROM saved WHERE member_id = $1::bigint AND entity_id = $2`

// The list slugs a member keeps are replaced in two statements: lists that are
// not in the posted set go first, so an opt-out is never lost to a later
// failure. Label and tag segments are never touched.
const sqlPrefsRemove = `DELETE FROM member_segments WHERE member_id = $1::bigint AND segment_id IN ` +
	`(SELECT id FROM segments WHERE kind = 'list' AND slug NOT IN (SELECT jsonb_array_elements_text($2::jsonb)))`

const sqlPrefsAdd = `INSERT INTO member_segments (member_id, segment_id, created_at) ` +
	`SELECT $1::bigint, id, $3::timestamptz FROM segments WHERE kind = 'list' AND slug IN (SELECT jsonb_array_elements_text($2::jsonb)) ON CONFLICT DO NOTHING`

// sqlExportMe is the member's own data, one document. It leaves out session
// and token hashes and the CSRF token. The private podcast feed shows when
// the link was made, revoked and last fetched and the fetches per day, never
// the link, its nonce or its hash.
const sqlExportMe = `SELECT jsonb_build_object(` +
	`'member', (SELECT jsonb_build_object('email', email, 'name', name, 'status', status, 'source', source, 'created_at', created_at, ` +
	`'confirmed_at', confirmed_at, 'last_active_at', last_active_at, 'fulfilment', fulfilment, 'delivery_address', delivery_address) FROM members WHERE id = $1::bigint), ` +
	`'plan', (SELECT jsonb_build_object('tier', tier_slug, 'status', plan_status, 'interval', plan_interval, 'collection', collection, ` +
	`'current_period_end', current_period_end, 'cancel_at_period_end', cancel_at_period_end, 'past_due_since', past_due_since, ` +
	`'complimentary_until', comp_until, 'complimentary_tier', comp_tier, 'billing_company', billing_company) FROM members WHERE id = $1::bigint), ` +
	`'consents', (SELECT coalesce(jsonb_agg(jsonb_build_object('kind', kind, 'text_version', text_version, 'page', page, 'how', how, ` +
	`'confirmed', confirmed, 'created_at', created_at, 'confirmed_at', confirmed_at) ORDER BY id), '[]'::jsonb) FROM consents WHERE member_id = $1::bigint), ` +
	`'lists', (SELECT coalesce(jsonb_agg(g.slug ORDER BY g.slug), '[]'::jsonb) FROM segments g JOIN member_segments ms ON ms.segment_id = g.id ` +
	`WHERE ms.member_id = $1::bigint AND g.kind = 'list'), ` +
	`'labels', (SELECT coalesce(jsonb_agg(g.name ORDER BY g.name), '[]'::jsonb) FROM segments g JOIN member_segments ms ON ms.segment_id = g.id ` +
	`WHERE ms.member_id = $1::bigint AND g.kind = 'label'), ` +
	`'saved', (SELECT coalesce(jsonb_agg(jsonb_build_object('entity_id', entity_id, 'created_at', created_at) ORDER BY created_at DESC), '[]'::jsonb) ` +
	`FROM (SELECT entity_id, created_at FROM saved WHERE member_id = $1::bigint ORDER BY created_at DESC LIMIT 1000) sv), ` +
	`'events', (SELECT coalesce(jsonb_agg(jsonb_build_object('kind', kind, 'ref', ref, 'created_at', created_at) ORDER BY id DESC), '[]'::jsonb) ` +
	`FROM (SELECT id, kind, ref, created_at FROM events WHERE member_id = $1::bigint ORDER BY id DESC LIMIT 500) ev), ` +
	`'enrolments', (SELECT coalesce(jsonb_agg(jsonb_build_object('course', x.title, 'source', x.source, 'starts_at', x.starts_at, ` +
	`'ends_at', x.ends_at, 'revoked_at', x.revoked_at) ORDER BY x.id), '[]'::jsonb) FROM (SELECT e.id, c.title, e.source, e.starts_at, e.ends_at, e.revoked_at ` +
	`FROM course_enrolments e JOIN course_map c ON c.id = e.course_id WHERE e.member_id = $1::bigint ORDER BY e.id LIMIT 1000) x), ` +
	`'progress', (SELECT coalesce(jsonb_agg(jsonb_build_object('lesson', x.lesson, 'course', x.title, 'completed_at', x.completed_at) ORDER BY x.id), '[]'::jsonb) ` +
	`FROM (SELECT p.id, p.lesson, c.title, p.completed_at FROM course_progress p JOIN course_map c ON c.id = p.course_id ` +
	`WHERE p.member_id = $1::bigint ORDER BY p.id LIMIT 1000) x), ` +
	`'orders', (SELECT coalesce(jsonb_agg(jsonb_build_object('offer', x.title, 'courses', x.courses, 'amount', x.amount, 'currency', x.currency, ` +
	`'amount_total', x.amount_total, 'refunded_amount', x.refunded_amount, 'status', x.status, 'paid_at', x.paid_at, 'created_at', x.created_at) ORDER BY x.id), '[]'::jsonb) ` +
	`FROM (SELECT o.id, f.title, o.amount, o.currency, o.amount_total, o.refunded_amount, o.status, o.paid_at, o.created_at, ` +
	`coalesce((SELECT jsonb_agg(c.title ORDER BY c.id) FROM course_map c WHERE c.id = ANY(o.courses)), '[]'::jsonb) AS courses ` +
	`FROM course_orders o JOIN course_offers f ON f.id = o.offer_id WHERE (o.member_id = $1::bigint OR o.id IN (SELECT u.id FROM course_orders u JOIN members m ON m.id = $1::bigint ` +
	`WHERE u.member_id IS NULL AND u.email <> '' AND lower(u.email) = lower(m.email) AND m.checkout_ref IS NULL)) ORDER BY o.id LIMIT 1000) x), ` +
	`'certificates', (SELECT coalesce(jsonb_agg(jsonb_build_object('code', x.code, 'name', x.name, 'course', x.title, 'issued_at', x.issued_at, 'revoked_at', x.revoked_at) ORDER BY x.id), '[]'::jsonb) ` +
	`FROM (SELECT k.id, k.code, k.name, k.title, k.issued_at, k.revoked_at FROM course_certificates k WHERE k.member_id = $1::bigint ORDER BY k.id LIMIT 1000) x), ` +
	`'invoices', (SELECT coalesce(jsonb_agg(jsonb_build_object('status', x.status, 'amount', x.amount, 'currency', x.currency, 'due_at', x.due_at, 'paid_at', x.paid_at) ORDER BY x.created_at), '[]'::jsonb) ` +
	`FROM (SELECT i.status, i.amount, i.currency, i.due_at, i.paid_at, i.created_at FROM invoices i WHERE i.member_id = $1::bigint ORDER BY i.created_at LIMIT 1000) x), ` +
	`'renewal_reminders', (SELECT coalesce(jsonb_agg(jsonb_build_object('period_end', x.period_end, 'sent_at', x.sent_at) ORDER BY x.period_end), '[]'::jsonb) ` +
	`FROM (SELECT r.period_end, r.sent_at FROM renewal_reminders r WHERE r.member_id = $1::bigint ORDER BY r.period_end LIMIT 100) x), ` +
	`'deliveries', (SELECT coalesce(jsonb_agg(jsonb_build_object('run', x.name, 'date', x.date, 'method', x.method, 'state', x.state, 'reason', x.reason, ` +
	`'country', x.country, 'done_at', x.done_at) ORDER BY x.date, x.run), '[]'::jsonb) FROM (SELECT i.run, r.name, r.date, i.method, i.state, i.reason, ` +
	`i.address->>'country' AS country, i.done_at FROM delivery_items i JOIN delivery_runs r ON r.id = i.run WHERE i.member = $1::bigint ORDER BY r.date, i.run LIMIT 1000) x), ` +
	`'listing', (SELECT jsonb_build_object('name', name, 'slug', slug, 'state', state, 'approved_at', approved_at, 'changed_at', changed_at, ` +
	`'member_since_year', member_since_year) FROM listings WHERE member_id = $1::bigint), ` +
	`'listing_values', (SELECT coalesce(jsonb_agg(jsonb_build_object('field_key', field_key, 'value', value) ORDER BY id), '[]'::jsonb) FROM listing_values WHERE member_id = $1::bigint), ` +
	`'listing_consents', (SELECT coalesce(jsonb_agg(jsonb_build_object('version', version, 'given_at', given_at, 'withdrawn_at', withdrawn_at) ORDER BY id), '[]'::jsonb) ` +
	`FROM listing_consents WHERE member_id = $1::bigint), ` +
	`'people', (SELECT coalesce(jsonb_agg(jsonb_build_object('id', p.id, 'name', p.name, 'date_of_birth', to_char(p.dob, 'YYYY-MM-DD'), 'is_payer', p.is_payer, ` +
	`'tier', (SELECT t.slug FROM tiers t WHERE t.id = p.tier_id), 'created_at', p.created_at, 'has_emergency_contact', p.emergency_sealed IS NOT NULL, ` +
	`'has_medical_notes', p.medical_sealed IS NOT NULL) ORDER BY p.id), '[]'::jsonb) FROM people p WHERE p.member_id = $1::bigint), ` +
	`'person_answers', (SELECT coalesce(jsonb_agg(CASE WHEN a.sealed IS NULL THEN jsonb_build_object('person_id', a.person_id, 'field_key', a.field_key, 'value', a.value) ` +
	`ELSE jsonb_build_object('person_id', a.person_id, 'field_key', a.field_key, 'sealed', true) END ORDER BY a.id), '[]'::jsonb) FROM person_answers a WHERE a.member_id = $1::bigint), ` +
	`'consents_people', (SELECT coalesce(jsonb_agg(jsonb_build_object('person_id', c.person_id, 'kind', c.kind, 'granted', c.granted, 'version', c.version, 'given_at', c.given_at) ` +
	`ORDER BY c.person_id, c.kind), '[]'::jsonb) FROM consents_people c JOIN people p ON p.id = c.person_id WHERE p.member_id = $1::bigint), ` +
	`'podcast_feed', (SELECT coalesce(jsonb_agg(jsonb_build_object('created_at', t.created_at, 'revoked_at', t.revoked_at, 'last_fetch_at', t.last_fetch_at, ` +
	`'fetch_days', (SELECT coalesce(jsonb_agg(jsonb_build_object('day', d.day, 'fetches', d.n) ORDER BY d.day), '[]'::jsonb) ` +
	`FROM (SELECT day, sum(n) AS n FROM podcast_fetches WHERE token_id = t.id GROUP BY day) d)) ORDER BY t.id), '[]'::jsonb) ` +
	`FROM podcast_tokens t WHERE t.member_id = $1::bigint))`

// savedItem is one saved post as the account page shows it.
type savedItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
	Dek   string `json:"dek"`
}

const maxSavedDek = 200 // runes of the excerpt shown under a saved title

// accountContent is the account section: the plan, email lists, saved posts
// and the forms' CSRF token.
func accountContent(sess *session, q map[string]string) map[string]any {
	if sess == nil || sess.Status != "active" {
		return map[string]any{"state": "signed_out"}
	}
	c := map[string]any{
		"state": "member", "plan": "Free member", "csrf": sess.CSRF, "export": exportPath, "email": sess.Email,
		"lists": []map[string]any{}, "saved": []map[string]any{}, "saved_count": 0,
	}
	accountPlan(c, sess.MemberID)
	if courses := courseAccountList(sess.MemberID); len(courses) > 0 {
		c["courses"] = courses
		c["name"] = courses[0]["member_name"]
	}
	if w := courseWithdrawList(sess.MemberID); len(w) > 0 {
		c["withdrawals"] = w
	}
	if lists, err := listsFor(sess.MemberID); err != nil {
		logWarn("account: lists " + hostCode(err))
	} else if len(lists) > 0 {
		out := make([]map[string]any, len(lists))
		for i, l := range lists {
			out[i] = map[string]any{"slug": l.Slug, "name": l.Name, "description": l.Description, "on": l.On}
		}
		c["lists"] = out
	}
	if s, err := loadSettings(); err == nil && s.DirectoryEnabled {
		c["listing"] = listingContent(directoryViewer(sess, s), s)
	}
	if s, err := loadSettings(); err == nil {
		if people := peopleContent(sess, s, q["join"]); people != nil {
			c["people"] = people
		}
	}
	items, err := savedItems(sess.MemberID)
	if err != nil {
		logWarn("account: saved " + hostCode(err))
	}
	saved := make([]map[string]any, len(items))
	for i, it := range items {
		saved[i] = map[string]any{"id": it.ID, "title": it.Title, "url": it.URL, "dek": it.Dek}
	}
	c["saved"], c["saved_count"] = saved, len(saved)
	return c
}

// savedItems resolves the member's newest saved posts. An entry the host no
// longer has is skipped.
func savedItems(memberID int64) ([]savedItem, error) {
	items := []savedItem{}
	var ids []string
	if err := dbJSON(sqlSavedIDs, &ids, memberID); err != nil {
		return items, err
	}
	for _, id := range ids {
		var e struct {
			Name string `json:"name"`
			Path string `json:"path"`
			// Only the excerpt is read: the entry body never reaches this page.
			Attributes map[string]json.RawMessage `json:"attributes"`
		}
		if err := callHost(sdk.FnEntitiesGet, map[string]string{"id": id}, &e); err != nil {
			if hostCode(err) != sdk.ErrNotFound {
				logWarn("account: entity " + hostCode(err))
			}
			continue
		}
		href := pathOrEmpty(e.Path)
		if href == "" {
			continue
		}
		title := oneLine(e.Name)
		if title == "" {
			title = href
		}
		var excerpt string
		_ = json.Unmarshal(e.Attributes[attrExcerpt], &excerpt)
		items = append(items, savedItem{ID: id, Title: title, URL: href, Dek: dekOf(excerpt)})
	}
	return items, nil
}

// dekOf is the excerpt on one line, cut to maxSavedDek runes with a trailing "…".
func dekOf(excerpt string) string {
	dek := strings.Join(strings.Fields(oneLine(excerpt)), " ")
	if r := []rune(dek); len(r) > maxSavedDek {
		return strings.TrimSpace(string(r[:maxSavedDek])) + "…"
	}
	return dek
}

// validEntityID accepts the shape of an entry id: letters, digits and hyphens.
func validEntityID(s string) bool {
	if s == "" || len(s) > maxEntityID {
		return false
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-':
		default:
			return false
		}
	}
	return true
}

// memberForm reads a posted form and the session behind it. A non-nil
// response ends the request: the refusal, a redirect to sign in (when signIn
// is set and there is no session), or 403 for a missing or wrong CSRF token
// (when needCSRF is set).
func memberForm(r sdk.HTTPRequest, needCSRF, signIn bool) (url.Values, *session, *sdk.HTTPResponse) {
	return memberFormMax(r, needCSRF, signIn, maxFormBody)
}

// memberFormMax is memberForm with its own body cap.
func memberFormMax(r sdk.HTTPRequest, needCSRF, signIn bool, limit int) (url.Values, *session, *sdk.HTTPResponse) {
	form, refused := readFormMax(r, limit)
	if refused != nil {
		return nil, nil, refused
	}
	reply := func(res sdk.HTTPResponse) (url.Values, *session, *sdk.HTTPResponse) { return nil, nil, &res }
	sess, err := sessionStatus(r.Cookies[sessionCookie])
	if err != nil {
		logWarn("account: session " + hostCode(err))
		return reply(plain(http.StatusServiceUnavailable, "try again later"))
	}
	if sess == nil || sess.Status != "active" {
		back := pathOrEmpty(form.Get("return_to"))
		if back == "" {
			back = pathAccount
		}
		if signIn {
			return reply(see("/signin?from=" + url.QueryEscape(back)))
		}
		return reply(plain(http.StatusForbidden, "forbidden"))
	}
	if needCSRF && !ctEq(form.Get("csrf"), sess.CSRF) {
		return reply(plain(http.StatusForbidden, "forbidden"))
	}
	return form, sess, nil
}

const sqlSetName = `UPDATE members SET name = $2::text WHERE id = $1::bigint`

// sqlCertFillName gives the name to certificates issued before the member had
// one. A certificate that has a name keeps it as issued.
const sqlCertFillName = `UPDATE course_certificates SET name = $2::text WHERE member_id = $1::bigint AND name = '' AND $2::text <> ''`

// saveAccountName is POST /prefs with a name field: the name printed on the
// member's certificates. It is a member field, so it works with courses off.
// The plugin is at its route limit, so it shares /prefs, and the lists are not
// touched when the form carries a name.
func saveAccountName(form url.Values, sess *session) sdk.HTTPResponse {
	name := studentName(form.Get("name"))
	if err := dbExec(sqlSetName, sess.MemberID, name); err != nil {
		logWarn("account: name " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if err := dbExec(sqlCertFillName, sess.MemberID, name); err != nil {
		logWarn("account: certificate name " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	return see(pathAccount)
}

// serveSave answers POST /save. It has no CSRF token: the form sits on cached
// post pages, and a forged save only adds a bookmark to the member's own list.
func serveSave(r sdk.HTTPRequest) sdk.HTTPResponse {
	form, sess, res := memberForm(r, false, true)
	if res != nil {
		return *res
	}
	id := form.Get("entity_id")
	if !validEntityID(id) {
		return plain(http.StatusBadRequest, "bad request")
	}
	if err := dbExec(sqlSave, sess.MemberID, id, timeArg(now())); err != nil {
		logWarn("save: insert " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	logEvent(sess.MemberID, "saved", id)
	back := pathOrEmpty(form.Get("return_to"))
	if back == "" {
		back = "/"
	}
	return see(back)
}

// serveUnsave answers POST /unsave.
func serveUnsave(r sdk.HTTPRequest) sdk.HTTPResponse {
	form, sess, res := memberForm(r, true, false)
	if res != nil {
		return *res
	}
	id := form.Get("entity_id")
	if !validEntityID(id) {
		return plain(http.StatusBadRequest, "bad request")
	}
	if err := dbExec(sqlUnsave, sess.MemberID, id); err != nil {
		logWarn("unsave: delete " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	logEvent(sess.MemberID, "unsaved", id)
	return see(pathAccount)
}

// servePrefs answers POST /prefs: the posted lists replace the member's
// lists, and the change is recorded as a confirmed consent.
func servePrefs(r sdk.HTTPRequest) sdk.HTTPResponse {
	form, sess, res := memberFormMax(r, true, false, maxPrefsBody)
	if res != nil {
		return *res
	}
	if form.Get("person") != "" {
		return servePersonForm(form, sess)
	}
	if form.Get("directory") != "" {
		return serveDirectory(form, sess)
	}
	if form.Get("rotate_feed") != "" {
		return rotateFeed(sess)
	}
	if _, has := form["name"]; has {
		return saveAccountName(form, sess)
	}
	slugs := []string{}
	for _, s := range form["list"] {
		if !validEntityID(s) || strings.ToLower(s) != s {
			return plain(http.StatusBadRequest, "bad request")
		}
		slugs = append(slugs, s)
	}
	b, _ := json.Marshal(slugs)
	if err := dbExec(sqlPrefsRemove, sess.MemberID, string(b)); err != nil {
		logWarn("prefs: remove " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if err := dbExec(sqlPrefsAdd, sess.MemberID, string(b), timeArg(now())); err != nil {
		logWarn("prefs: add " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	back := pathOrEmpty(form.Get("return_to"))
	if back != pathWelcome {
		back = pathAccount
	}
	if err := recordConsent(sess.MemberID, "prefs", prefsTextVersion, back, "form", true); err != nil {
		logWarn("prefs: consent " + hostCode(err))
	}
	logEvent(sess.MemberID, "prefs", "")
	if back == pathWelcome {
		if next := pathOrEmpty(form.Get("from")); next != "" {
			return see(next)
		}
	}
	return see(back)
}

// serveExportMe answers GET /export/me with the member's own rows as a
// download. Without a session it sends the visitor to sign in.
func serveExportMe(r sdk.HTTPRequest) sdk.HTTPResponse {
	sess, err := sessionStatus(r.Cookies[sessionCookie])
	if err != nil {
		logWarn("export: session " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if sess == nil {
		return see("/signin?from=" + url.QueryEscape(pathAccount))
	}
	var doc json.RawMessage
	if err := dbJSON(sqlExportMe, &doc, sess.MemberID); err != nil {
		logWarn("export: read " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	doc = openOwnSealed(sess.MemberID, doc)
	logEvent(sess.MemberID, "export", "")
	return sdk.HTTPResponse{Status: http.StatusOK, Body: string(doc), Headers: map[string]string{
		"Content-Type":        "application/json; charset=utf-8",
		"Content-Disposition": `attachment; filename="my-data.json"`,
		"Cache-Control":       "no-store",
	}}
}

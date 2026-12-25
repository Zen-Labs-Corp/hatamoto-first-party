package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// The Directory tab rides on the Members routes: the manifest is at the SDK's
// route limit. GET /admin/members?view=directory lists listings and
// ?view=directory_fields shows the field list (owner); POST /admin/members
// with an "action" key changes one listing.

const maxDirectoryRows = 200

// sqlAdminDirectory lists listings of one view. Arguments: 1 view (waiting, listed, hidden).
// Waiting is a first listing not yet approved or an edit of a listed one nobody has seen.
const sqlAdminDirectory = `SELECT jsonb_build_object(` +
	`'waiting', (SELECT count(*) FROM listings WHERE state = 'pending' OR (state = 'listed' AND changed_at IS NOT NULL)), ` +
	`'rows', coalesce((SELECT jsonb_agg(r.j ORDER BY r.o, r.n) FROM (SELECT lower(l.name) AS n, coalesce(l.changed_at, l.created_at) AS o, jsonb_build_object(` +
	`'member_id', l.member_id, 'name', l.name, 'email', m.email, 'state', l.state, 'changed', (l.state = 'listed' AND l.changed_at IS NOT NULL), ` +
	`'consent_version', (SELECT c.version FROM listing_consents c WHERE c.member_id = l.member_id AND c.withdrawn_at IS NULL ORDER BY c.id DESC LIMIT 1), ` +
	`'since', l.member_since_year, 'slug', coalesce(l.slug, ''), 'updated', coalesce(l.changed_at, l.approved_at, l.created_at)) AS j ` +
	`FROM listings l JOIN members m ON m.id = l.member_id WHERE ` +
	`CASE $1::text WHEN 'waiting' THEN l.state = 'pending' OR (l.state = 'listed' AND l.changed_at IS NOT NULL) ` +
	`WHEN 'hidden' THEN l.state IN ('hidden', 'declined') ELSE l.state = 'listed' END ` +
	`ORDER BY CASE WHEN $1::text = 'waiting' THEN coalesce(l.changed_at, l.created_at) END, lower(l.name), l.member_id LIMIT 200) r), '[]'::jsonb))`

// sqlAdminListing is the listing an action works on, or {}. Arguments: 1 member.
const sqlAdminListing = `SELECT coalesce((SELECT jsonb_build_object('name', l.name, 'state', l.state, 'email', m.email) ` +
	`FROM listings l JOIN members m ON m.id = l.member_id WHERE l.member_id = $1::bigint), '{}'::jsonb)`

// The state changes: each touches one listing in the state the action starts from.
const (
	sqlListingDecline = `UPDATE listings SET state = 'declined' WHERE member_id = $1::bigint AND state = 'pending'`
	sqlListingHide    = `UPDATE listings SET state = 'hidden' WHERE member_id = $1::bigint AND state = 'listed'`
	sqlListingUnhide  = `UPDATE listings SET state = 'listed' WHERE member_id = $1::bigint AND state = 'hidden' ` +
		`AND EXISTS (SELECT 1 FROM listing_consents c WHERE c.member_id = listings.member_id AND c.withdrawn_at IS NULL)`
	sqlListingSeen    = `UPDATE listings SET changed_at = NULL WHERE member_id = $1::bigint AND state = 'listed'`
	sqlListingSince   = `UPDATE listings SET member_since_year = $2::int WHERE member_id = $1::bigint`
	sqlListingSlug    = `UPDATE listings SET slug = $2::text WHERE member_id = $1::bigint`
	sqlSlugTakenOther = `SELECT coalesce((SELECT true FROM listings WHERE slug = $1::text AND member_id <> $2::bigint), false)`
)

var directorySlugRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9]|-[a-z0-9]){0,79}$`)

// directoryActionRequested says whether a POST /admin/members body is a
// directory action: it carries an "action" key.
func directoryActionRequested(r sdk.HTTPRequest) bool {
	var peek struct {
		Action *string `json:"action"`
	}
	return json.Unmarshal([]byte(r.Body), &peek) == nil && peek.Action != nil
}

func serveAdminDirectory(r sdk.HTTPRequest) sdk.HTTPResponse {
	return adminRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		view := first(r.Query["state"])
		switch view {
		case "", "waiting":
			view = "waiting"
		case "listed", "hidden":
		default:
			return badRequest("bad state")
		}
		var out struct {
			Waiting int               `json:"waiting"`
			Rows    []json.RawMessage `json:"rows"`
		}
		if err := dbJSON(sqlAdminDirectory, &out, view); err != nil {
			logWarn("admin: directory " + hostCode(err))
			return unavailable()
		}
		if out.Rows == nil {
			out.Rows = []json.RawMessage{}
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "state": view, "waiting": out.Waiting, "rows": out.Rows})
	})
}

// serveAdminDirectoryFields shows the effective field list, what was wrong
// with the entry and a set to copy into core Settings (the plugin cannot
// write settings).
func serveAdminDirectoryFields(r sdk.HTTPRequest) sdk.HTTPResponse {
	return ownerRoute(r, func(sdk.HTTPRequest) sdk.HTTPResponse {
		s, err := loadSettings()
		if err != nil {
			logWarn("admin: directory fields " + hostCode(err))
			return unavailable()
		}
		d := normaliseFields(s.DirectoryFields)
		fields, problems := d.All, d.Problems
		if fields == nil {
			fields = []directoryField{}
		}
		if problems == nil {
			problems = []string{}
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "fields": fields, "problems": problems, "suggested": suggestedFields})
	})
}

// directoryAction is the body of POST /admin/members with an action.
type directoryAction struct {
	Action   string `json:"action"`
	MemberID int64  `json:"member_id"`
	Year     int    `json:"year"`
	Slug     string `json:"slug"`
}

func serveAdminDirectoryAction(r sdk.HTTPRequest) sdk.HTTPResponse {
	return adminRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		var in directoryAction
		if bad := adminBody(r, &in); bad != nil {
			return *bad
		}
		if in.MemberID < 1 {
			return badRequest("bad member")
		}
		var l struct {
			Name, State, Email string
		}
		if err := dbJSON(sqlAdminListing, &l, in.MemberID); err != nil {
			logWarn("admin: listing " + hostCode(err))
			return unavailable()
		}
		if l.State == "" {
			return failReply(http.StatusNotFound, "not found")
		}
		changed := func(sql string, args ...any) sdk.HTTPResponse {
			n, err := dbExecN(sql, args...)
			if err != nil {
				logWarn("admin: directory " + in.Action + " " + hostCode(err))
				return unavailable()
			}
			if n == 0 {
				return failReply(http.StatusConflict, "state changed")
			}
			return jsonReply(http.StatusOK, map[string]any{"ok": true})
		}
		switch in.Action {
		case "approve":
			return approveByOffice(in.MemberID, l.Name, l.Email, l.State)
		case "decline":
			return changed(sqlListingDecline, in.MemberID)
		case "hide":
			return changed(sqlListingHide, in.MemberID)
		case "unhide":
			return changed(sqlListingUnhide, in.MemberID)
		case "seen":
			return changed(sqlListingSeen, in.MemberID)
		case "since":
			if in.Year < 1800 || in.Year > 2200 {
				return badRequest("bad year")
			}
			return changed(sqlListingSince, in.MemberID, in.Year)
		case "slug":
			slug := strings.TrimSpace(in.Slug)
			if !directorySlugRe.MatchString(slug) {
				return badRequest("bad slug")
			}
			var taken bool
			if err := dbJSON(sqlSlugTakenOther, &taken, slug, in.MemberID); err != nil {
				logWarn("admin: slug " + hostCode(err))
				return unavailable()
			}
			if taken {
				return failReply(http.StatusConflict, "slug taken")
			}
			return changed(sqlListingSlug, in.MemberID, slug)
		}
		return badRequest("bad action")
	})
}

// approveByOffice lists a waiting listing and tells the member. The mail is
// best effort: a failure is logged and the approval stays.
func approveByOffice(memberID int64, name, email, state string) sdk.HTTPResponse {
	if state != "pending" {
		return failReply(http.StatusConflict, "state changed")
	}
	if err := approveListing(memberID, name, now()); err != nil {
		logWarn("admin: approve " + hostCode(err))
		return unavailable()
	}
	var own ownListing
	own, _ = loadOwnListing(memberID)
	if s, err := loadSettings(); err == nil {
		m := courseMail{
			Kind:    "listing_approved",
			Subject: "Your listing is live",
			Lines:   []string{"Your listing in the member directory is approved."},
		}
		if base, err := siteBase(); err == nil && own.Slug != "" {
			m.LinkLead = "See your listing:"
			m.Link = base + "/directory?member=" + url.QueryEscape(own.Slug)
		}
		_ = sendCourseMail(email, m, s)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "slug": own.Slug, "at": now().Format(time.RFC3339)})
}

package main

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// Roles that may use an admin route. The manifest lists the same roles; the
// handlers check again so a manifest slip never opens a route.
var (
	memberRoles = []string{"owner", "editor"}
	ownerOnly   = []string{"owner"} // the Tiers and Stripe routes
)

const (
	maxAdminBody   = 64 << 10
	adminPageSize  = 50
	maxSearch      = 100
	maxLabels      = 20
	maxLabelLen    = 100
	maxMemberName  = 200
	maxMemberNote  = 2000
	compDateLayout = "2006-01-02"
)

// allow reports whether the signed-in admin user holds one of the roles.
func allow(u *sdk.HTTPUser, roles []string) bool {
	return u != nil && slices.Contains(roles, u.Role)
}

const sqlAdminMembers = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', x.id, 'email', x.email, 'name', x.name, 'status', x.status, ` +
	`'source', x.source, 'since', x.created_at, 'labels', x.labels, 'lists_on', x.lists_on, 'lists_total', x.lists_total, ` +
	`'comp_until', x.comp_until, 'comp_tier', coalesce(x.comp_tier, ''), 'tier_slug', coalesce(x.tier_slug, ''), 'tier_name', coalesce(x.tier_name, ''), ` +
	`'plan_status', coalesce(x.plan_status, ''), 'plan_interval', coalesce(x.plan_interval, ''), 'current_period_end', x.current_period_end) ` +
	`ORDER BY x.id DESC), '[]'::jsonb) ` +
	`FROM (SELECT m.id, m.email, m.name, m.status, m.source, m.created_at, m.comp_until, m.comp_tier, m.tier_slug, m.plan_status, m.plan_interval, ` +
	`m.current_period_end, (SELECT t.name FROM tiers t WHERE t.slug = m.tier_slug) AS tier_name, ` +
	`coalesce((SELECT jsonb_agg(g.name ORDER BY g.name) FROM member_segments ms JOIN segments g ON g.id = ms.segment_id ` +
	`WHERE ms.member_id = m.id AND g.kind = 'label'), '[]'::jsonb) AS labels, ` +
	`(SELECT count(*) FROM member_segments ms JOIN segments g ON g.id = ms.segment_id WHERE ms.member_id = m.id AND g.kind = 'list') AS lists_on, ` +
	`(SELECT count(*) FROM segments WHERE kind = 'list') AS lists_total ` +
	`FROM members m WHERE ($1::text = '' OR m.email ILIKE $1::text ESCAPE '\' OR m.name ILIKE $1::text ESCAPE '\') ` +
	`AND ($2::text = '' OR EXISTS (SELECT 1 FROM member_segments ms JOIN segments g ON g.id = ms.segment_id ` +
	`WHERE ms.member_id = m.id AND g.kind = 'label' AND g.name = $2::text)) ` +
	`AND ($3::bigint = 0 OR m.id < $3::bigint) ORDER BY m.id DESC LIMIT 51) x`

const sqlMemberByID = `SELECT coalesce(jsonb_agg(` + memberCols + `), '[]'::jsonb) FROM members WHERE id = $1::bigint`

const sqlInsertAdminMember = `WITH i AS (INSERT INTO members (email, name, note, status, source, added_by, created_at, last_active_at, confirmed_at) ` +
	`VALUES ($1, $2, $3, 'active', '', 'admin', $4::timestamptz, $4::timestamptz, $4::timestamptz) ` +
	`ON CONFLICT (email) DO NOTHING RETURNING id, email, name, status, source, created_at), ` +
	joinDefaultLists + `SELECT coalesce(jsonb_agg(` + memberCols + `), '[]'::jsonb) FROM i`

const sqlUpsertLabels = `INSERT INTO segments (kind, slug, name) SELECT 'label', x->>'slug', x->>'name' FROM jsonb_array_elements($1::jsonb) x ` +
	`ON CONFLICT (kind, slug) DO NOTHING`

const sqlLabelsRemove = `DELETE FROM member_segments WHERE member_id = $1::bigint AND segment_id IN ` +
	`(SELECT id FROM segments WHERE kind = 'label' AND slug NOT IN (SELECT x->>'slug' FROM jsonb_array_elements($2::jsonb) x))`

const sqlLabelsAdd = `INSERT INTO member_segments (member_id, segment_id, created_at) SELECT $1::bigint, id, $3::timestamptz FROM segments ` +
	`WHERE kind = 'label' AND slug IN (SELECT x->>'slug' FROM jsonb_array_elements($2::jsonb) x) ON CONFLICT DO NOTHING`

const sqlSetComp = `UPDATE members SET comp_until = $2::timestamptz, comp_tier = nullif($3::text, '') WHERE id = $1::bigint`

// adminRoute checks the role, then hands the request to the handler.
func adminRoute(r sdk.HTTPRequest, h func(sdk.HTTPRequest) sdk.HTTPResponse) sdk.HTTPResponse {
	if !allow(r.User, memberRoles) {
		return forbidden()
	}
	return h(r)
}

// ownerRoute is adminRoute for the owner-only routes: they carry no roles in
// the manifest, so the host default (the owner) applies there too.
func ownerRoute(r sdk.HTTPRequest, h func(sdk.HTTPRequest) sdk.HTTPResponse) sdk.HTTPResponse {
	if !allow(r.User, ownerOnly) {
		return forbidden()
	}
	return h(r)
}

func badRequest(msg string) sdk.HTTPResponse { return failReply(http.StatusBadRequest, msg) }

// adminBody decodes a JSON body of at most maxAdminBody bytes into v. The
// request must say application/json, which a cross-site form cannot send, and
// the body may hold no key v lacks. A non-nil response is the refusal.
func adminBody(r sdk.HTTPRequest, v any) *sdk.HTTPResponse {
	refuse := func(res sdk.HTTPResponse) *sdk.HTTPResponse { return &res }
	if mt, _, err := mime.ParseMediaType(r.Headers["content-type"]); err != nil || mt != "application/json" {
		return refuse(failReply(http.StatusUnsupportedMediaType, "unsupported media type"))
	}
	if r.BodyB64 != "" || len(r.Body) > maxAdminBody {
		return refuse(badRequest("bad request"))
	}
	dec := json.NewDecoder(strings.NewReader(r.Body))
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil {
		return refuse(badRequest("bad request"))
	}
	if _, err := dec.Token(); err != io.EOF {
		return refuse(badRequest("bad request"))
	}
	return nil
}

func serveAdminMe(r sdk.HTTPRequest) sdk.HTTPResponse {
	return adminRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		tabs := []string{"members", "people", "directory", "deliveries", "emails", "podcast"}
		if allow(r.User, ownerOnly) {
			tabs = []string{"dashboard", "members", "people", "directory", "deliveries", "emails", "podcast", "tiers", "renewals", "import"}
		}
		// sensitive tells the People tab whether to offer the sealed details; the server decides again on every call.
		sensitive := false
		// signIn tells the tabs whether member sign-in is on; a settings error counts as on.
		signIn := true
		if s, err := loadSettings(); err == nil {
			sensitive = mayOpenSensitive(r.User, s)
			signIn = s.signInEnabled()
		}
		// siteAddress tells the page whether the site address is known: without it no sign-in link, receipt or checkout can be made.
		_, baseErr := siteBase()
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "role": r.User.Role, "tabs": tabs, "sensitive": sensitive, "sign_in": signIn, "site_address": baseErr == nil})
	})
}

// likeEscape makes s a literal inside an ILIKE pattern (ESCAPE '\').
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// adminMember is one row of the Members tab.
type adminMember struct {
	ID         int64           `json:"id"`
	Email      string          `json:"email"`
	Name       string          `json:"name"`
	Status     string          `json:"status"`
	Source     string          `json:"source"`
	Since      time.Time       `json:"since"`
	Labels     []string        `json:"labels"`
	ListsOn    int             `json:"lists_on"`
	ListsTotal int             `json:"lists_total"`
	CompUntil  json.RawMessage `json:"comp_until"`

	// The plan, for the label of the Members tab. No amounts: editors see this list.
	CompTier  string          `json:"comp_tier"`
	TierSlug  string          `json:"tier_slug"`
	TierName  string          `json:"tier_name"`
	PlanState string          `json:"plan_status"`
	Interval  string          `json:"plan_interval"`
	PeriodEnd json.RawMessage `json:"current_period_end"`
}

func serveAdminMembers(r sdk.HTTPRequest) sdk.HTTPResponse {
	if first(r.Query["view"]) == "renewals" {
		return ownerRoute(r, serveRenewals)
	}
	switch first(r.Query["view"]) {
	case "deliveries":
		return serveAdminDeliveries(r)
	case "directory":
		return serveAdminDirectory(r)
	case "directory_fields":
		return serveAdminDirectoryFields(r)
	case "people":
		return adminRoute(r, servePeopleList)
	case "trip_sheet":
		return adminRoute(r, serveTripSheet)
	case "podcast":
		return adminRoute(r, servePodcastShow)
	case "podcast_check":
		return adminRoute(r, servePodcastCheck)
	case "podcast_feeds":
		return ownerRoute(r, servePodcastFeeds)
	}
	return adminRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		q := oneLine(first(r.Query["q"]))
		if utf8.RuneCountInString(q) > maxSearch {
			return badRequest("search too long")
		}
		pattern := ""
		if q != "" {
			pattern = "%" + likeEscape(q) + "%"
		}
		var after int64
		if a := first(r.Query["after"]); a != "" {
			n, err := strconv.ParseInt(a, 10, 64)
			if err != nil || n < 1 {
				return badRequest("bad cursor")
			}
			after = n
		}
		var rows []adminMember
		if err := dbJSON(sqlAdminMembers, &rows, pattern, oneLine(first(r.Query["label"])), after); err != nil {
			logWarn("admin: members " + hostCode(err))
			return unavailable()
		}
		var next any
		if len(rows) > adminPageSize {
			rows = rows[:adminPageSize]
			next = rows[len(rows)-1].ID
		}
		if rows == nil {
			rows = []adminMember{}
		}
		for i := range rows {
			if rows[i].Labels == nil {
				rows[i].Labels = []string{}
			}
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "members": rows, "next": next})
	})
}

func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

// labelEntry is a label as the segments table keeps it.
type labelEntry struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// slugify makes a label slug: lower-case ASCII letters and digits, runs of
// anything else become one hyphen. A name with no such character gives "".
func slugify(s string) string {
	var b strings.Builder
	dash := true
	for _, r := range strings.ToLower(s) {
		switch {
		case r < unicode.MaxASCII && (unicode.IsLower(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
			dash = false
		case !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 64 {
		out = strings.Trim(out[:64], "-")
	}
	return out
}

// parseLabels turns names into distinct label entries; ok is false for a name
// that is empty, too long, has no slug, or too many names.
func parseLabels(names []string) ([]labelEntry, bool) {
	out := []labelEntry{}
	seen := map[string]bool{}
	for _, n := range names {
		n = oneLine(n)
		if n == "" || utf8.RuneCountInString(n) > maxLabelLen {
			return nil, false
		}
		slug := slugify(n)
		if slug == "" {
			return nil, false
		}
		if !seen[slug] {
			seen[slug] = true
			out = append(out, labelEntry{Slug: slug, Name: n})
		}
	}
	return out, len(out) <= maxLabels
}

// setLabels replaces the member's labels with the given ones.
func setLabels(memberID int64, labels []labelEntry) error {
	b, _ := json.Marshal(labels)
	if err := dbExec(sqlUpsertLabels, string(b)); err != nil {
		return err
	}
	if err := dbExec(sqlLabelsRemove, memberID, string(b)); err != nil {
		return err
	}
	return dbExec(sqlLabelsAdd, memberID, string(b), timeArg(now()))
}

func serveAdminAddMember(r sdk.HTTPRequest) sdk.HTTPResponse {
	return adminRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		var in struct {
			Email  string   `json:"email"`
			Name   string   `json:"name"`
			Note   string   `json:"note"`
			Labels []string `json:"labels"`
		}
		if bad := adminBody(r, &in); bad != nil {
			return *bad
		}
		email, ok := normEmail(in.Email)
		if !ok {
			return badRequest("bad email")
		}
		name, note := oneLine(in.Name), strings.TrimSpace(in.Note)
		if utf8.RuneCountInString(name) > maxMemberName || utf8.RuneCountInString(note) > maxMemberNote {
			return badRequest("too long")
		}
		labels, ok := parseLabels(in.Labels)
		if !ok {
			return badRequest("bad label")
		}
		var rows []member
		if err := dbJSON(sqlInsertAdminMember, &rows, email, name, note, timeArg(now())); err != nil {
			logWarn("admin: add " + hostCode(err))
			return unavailable()
		}
		if len(rows) == 0 {
			return failReply(http.StatusConflict, "exists")
		}
		id := rows[0].ID
		if err := recordConsent(id, "signup", "admin-added", "", "admin", true); err != nil {
			logWarn("admin: consent " + hostCode(err))
		}
		logEvent(id, "signup", "added")
		if len(labels) > 0 {
			if err := setLabels(id, labels); err != nil {
				logWarn("admin: labels " + hostCode(err))
				return unavailable()
			}
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": id})
	})
}

// memberID reads the {id} of a member route.
func memberID(r sdk.HTTPRequest) (int64, bool) {
	n, err := strconv.ParseInt(r.PathValues["id"], 10, 64)
	return n, err == nil && n > 0
}

func serveAdminLabels(r sdk.HTTPRequest) sdk.HTTPResponse {
	return adminRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		id, ok := memberID(r)
		if !ok {
			return badRequest("bad id")
		}
		var in struct {
			Labels []string `json:"labels"`
		}
		if bad := adminBody(r, &in); bad != nil {
			return *bad
		}
		labels, ok := parseLabels(in.Labels)
		if !ok {
			return badRequest("bad label")
		}
		var rows []member
		if err := dbJSON(sqlMemberByID, &rows, id); err != nil {
			logWarn("admin: member " + hostCode(err))
			return unavailable()
		}
		if len(rows) == 0 {
			return failReply(http.StatusNotFound, "not found")
		}
		if err := setLabels(id, labels); err != nil {
			logWarn("admin: labels " + hostCode(err))
			return unavailable()
		}
		logEvent(id, "labels", "")
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	})
}

// maxCompYears is how far ahead a complimentary period may end.
const maxCompYears = 5

// serveAdminComp sets or clears a complimentary period: a tier, an end date, or
// both. A tier with no date has no end; {"until":""} with no tier clears the
// comp. The tier must exist and not be archived, the date must be ahead, at
// most maxCompYears.
func serveAdminComp(r sdk.HTTPRequest) sdk.HTTPResponse {
	return adminRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		id, ok := memberID(r)
		if !ok {
			return badRequest("bad id")
		}
		var in struct {
			Until string `json:"until"`
			Tier  string `json:"tier"`
		}
		if bad := adminBody(r, &in); bad != nil {
			return *bad
		}
		var until any // nil clears the date
		if in.Until != "" {
			d, err := time.Parse(compDateLayout, in.Until)
			if err != nil {
				return badRequest("bad date")
			}
			end := d.Add(24*time.Hour - time.Second) // the whole day counts
			if at := now(); !end.After(at) || end.After(at.AddDate(maxCompYears, 0, 0)) {
				return badRequest("bad date")
			}
			until = timeArg(end)
		}
		if in.Tier != "" {
			t, err := tierBySlug(in.Tier)
			if err != nil {
				logWarn("admin: comp tier " + hostCode(err))
				return unavailable()
			}
			if !tierSlugRe.MatchString(in.Tier) || t == nil || t.Archived {
				return badRequest("bad tier")
			}
		}
		n, err := dbExecN(sqlSetComp, id, until, in.Tier)
		if err != nil {
			logWarn("admin: comp " + hostCode(err))
			return unavailable()
		}
		if n == 0 {
			return failReply(http.StatusNotFound, "not found")
		}
		logEvent(id, "comp", "")
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	})
}

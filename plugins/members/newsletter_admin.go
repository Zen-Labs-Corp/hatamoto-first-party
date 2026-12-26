package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	adminPostsPerStatus = 50
	adminPostsMax       = 50 // posts listed
	adminEpisodesMax    = 25 // episodes listed, on top of the posts, so a long blog never hides them
	maxSegmentName      = 80
)

const (
	sqlAdminIssues = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', x.id, 'entity_id', x.entity_id, 'title', x.subject, 'audience', x.audience, ` +
		`'mode', x.mode, 'state', x.state, 'finished_at', x.finished_at, 'total', x.total, 'settled', x.settled, 'sent', x.sent, 'opened', x.opened, 'unknown', x.unknown, 'blocked_reason', x.blocked_reason) ORDER BY x.id DESC), '[]'::jsonb) ` +
		`FROM (SELECT i.id, i.entity_id, i.subject, i.audience, i.mode, i.state, i.finished_at, i.blocked_reason, count(s.id) AS total, ` +
		`count(s.id) FILTER (WHERE s.state IN ('sent', 'failed', 'suppressed', 'unknown', 'cancelled')) AS settled, ` +
		`count(s.id) FILTER (WHERE s.state = 'sent') AS sent, count(s.id) FILTER (WHERE s.opened_at IS NOT NULL) AS opened, ` +
		`count(s.id) FILTER (WHERE s.state = 'unknown') AS unknown ` +
		`FROM issues i LEFT JOIN sends s ON s.issue_id = i.id WHERE i.state <> 'cancelled' GROUP BY i.id ORDER BY i.id DESC LIMIT 50) x`
	// sqlAdminGroups lists the lists and labels with their audience size (the
	// base audience rule applies, D28).
	sqlAdminGroups = `SELECT coalesce(jsonb_agg(jsonb_build_object('kind', x.kind, 'slug', x.slug, 'name', x.name, 'count', x.n) ORDER BY x.kind, x.name), '[]'::jsonb) ` +
		`FROM (SELECT g.kind, g.slug, g.name, (SELECT count(*) FROM member_segments gs JOIN members m ON m.id = gs.member_id ` +
		`WHERE gs.segment_id = g.id AND ` + baseAudienceSQL + `) AS n FROM segments g WHERE g.kind IN ('list', 'label') ORDER BY g.kind, g.name LIMIT 200) x`
	sqlAdminSaved = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', x.id, 'name', x.name, 'filter', x.filter) ORDER BY x.name), '[]'::jsonb) ` +
		`FROM (SELECT id, name, filter FROM email_segments ORDER BY name LIMIT 50) x`
	sqlSaveSegment = `INSERT INTO email_segments (name, filter) VALUES ($1, $2::jsonb) ON CONFLICT (name) DO NOTHING`
)

// serveNewsletterAdmin answers the Emails tab routes. Every handler sits behind
// adminRoute, and none returns a setting value: an editor sees only whether the
// provider and the postal address are set.
func serveNewsletterAdmin(r sdk.HTTPRequest) sdk.HTTPResponse {
	switch r.Method + " " + r.Pattern {
	case "GET /admin/emails", "HEAD /admin/emails":
		return adminRoute(r, adminEmails)
	case "POST /admin/emails/plan":
		return adminRoute(r, adminPlan)
	case "POST /admin/emails/test":
		return adminRoute(r, adminTest)
	case "POST /admin/emails/{id}/cancel":
		return adminRoute(r, adminCancel)
	case "POST /admin/emails/{id}/stop":
		return adminRoute(r, adminStop)
	case "GET /admin/segments", "HEAD /admin/segments":
		return adminRoute(r, adminSegments)
	case "POST /admin/segments":
		return adminRoute(r, adminSaveSegment)
	}
	return failReply(http.StatusNotFound, "not found")
}

// postChoice is a post the panel can pick.
type postChoice struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	ScheduledAt string `json:"scheduled_at,omitempty"`
}

// recentPosts lists scheduled, then published posts and episodes of the show
// (not pages, not drafts), newest first within each status and type. Posts and
// episodes each have their own cap. A show that cannot be read lists posts only.
func recentPosts() []postChoice {
	posts := []postChoice{}
	types := []string{"post"}
	if s, err := loadShow(); err == nil && s.ContentType != "" && s.ContentType != "post" {
		types = append(types, s.ContentType)
	}
	listed := map[string]int{}
	capOf := map[string]int{"post": adminPostsMax}
	for _, typ := range types[1:] {
		capOf[typ] = adminEpisodesMax
	}
	for _, status := range []string{"scheduled", "published"} {
		for _, typ := range types {
			var res struct {
				Items []struct {
					ID          string `json:"id"`
					Name        string `json:"name"`
					Status      string `json:"status"`
					ScheduledAt string `json:"scheduled_at"`
					PublishedAt string `json:"published_at"`
				} `json:"items"`
			}
			if err := callHost(sdk.FnEntitiesList, map[string]any{"schema_slug": typ, "status": status, "limit": adminPostsPerStatus}, &res); err != nil {
				logWarn("admin: posts " + hostCode(err))
				continue
			}
			for _, it := range res.Items {
				when := it.ScheduledAt
				if when == "" && status == "scheduled" {
					when = it.PublishedAt
				}
				if it.ID != "" && listed[typ] < capOf[typ] {
					listed[typ]++
					posts = append(posts, postChoice{ID: it.ID, Title: oneLine(it.Name), Status: status, ScheduledAt: when})
				}
			}
		}
	}
	return posts
}

func pct(n, of int) int {
	if of <= 0 {
		return 0
	}
	return n * 100 / of
}

// pausedNote is the reason an issue's own row shows: a pause about its post.
// An account problem shows as the tab's block instead.
func pausedNote(state, reason string) string {
	if (state == "started" || state == "sending") && reason != "" && !accountBlock(reason) {
		return reason
	}
	return ""
}

func adminEmails(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := loadNL()
	if err != nil {
		logWarn("admin: emails settings " + hostCode(err))
		return unavailable()
	}
	var rows []struct {
		ID       int64    `json:"id"`
		EntityID string   `json:"entity_id"`
		Title    string   `json:"title"`
		Audience audience `json:"audience"`
		Mode     string   `json:"mode"`
		State    string   `json:"state"`
		Finished *string  `json:"finished_at"`
		Total    int      `json:"total"`
		Settled  int      `json:"settled"`
		Sent     int      `json:"sent"`
		Opened   int      `json:"opened"`
		Unknown  int      `json:"unknown"`
		Blocked  string   `json:"blocked_reason"`
	}
	if err := dbJSON(sqlAdminIssues, &rows); err != nil {
		logWarn("admin: issues " + hostCode(err))
		return unavailable()
	}
	issues := make([]map[string]any, 0, len(rows))
	for _, x := range rows {
		issues = append(issues, map[string]any{
			"id": x.ID, "entity_id": x.EntityID, "title": x.Title, "audience": x.Audience, "mode": x.Mode, "state": x.State, "finished_at": x.Finished,
			"total": x.Total, "progress_pct": pct(x.Settled, x.Total), "sent": x.Sent, "opens_pct": pct(x.Opened, x.Sent), "unknown": x.Unknown,
			"paused_reason": pausedNote(x.State, x.Blocked),
		})
	}
	block := s.blockReason("")
	if block == "" {
		// A provider account problem found while sending shows like a setting
		// that is missing.
		for _, x := range rows {
			if accountBlock(x.Blocked) && (x.State == "started" || x.State == "sending") {
				block = x.Blocked
				break
			}
		}
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "ready": block == "", "block": block, "provider": s.provider(),
		"postal_set": strings.TrimSpace(s.PostalAddress) != "",
		"posts":      recentPosts(), "issues": issues, "test_to": testAddress(r.User),
	})
}

func adminPlan(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in planReq
	if bad := adminBody(r, &in); bad != nil {
		return *bad
	}
	v, code, msg := planIssue(in, r.User)
	if code != http.StatusOK {
		return failReply(code, msg)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "issue": v})
}

func adminTest(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in struct {
		EntityID string `json:"entity_id"`
		To       string `json:"to"`
		Variant  string `json:"variant"`
	}
	if bad := adminBody(r, &in); bad != nil {
		return *bad
	}
	if in.EntityID == "" || len(in.EntityID) > 64 {
		return badRequest("Choose a post.")
	}
	if code, msg := testSend(in.EntityID, in.To, in.Variant, r.User); code != http.StatusOK {
		return failReply(code, msg)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

func adminCancel(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, err := strconv.ParseInt(r.PathValues["id"], 10, 64)
	if err != nil || id < 1 {
		return badRequest("bad id")
	}
	if code, msg := cancelIssue(id); code != http.StatusOK {
		return failReply(code, msg)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

func adminStop(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, err := strconv.ParseInt(r.PathValues["id"], 10, 64)
	if err != nil || id < 1 {
		return badRequest("bad id")
	}
	if code, msg := stopIssue(id); code != http.StatusOK {
		return failReply(code, msg)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

// segmentView is one choice of the To menu.
type segmentView struct {
	Group    string   `json:"group"` // built-in, list, label or saved
	Name     string   `json:"name"`
	Audience audience `json:"audience"`
	Count    *int     `json:"count,omitempty"`
}

func countOf(a audience) *int {
	total, _, _, err := countAudience(a, postAccess{Level: "public"})
	if err != nil {
		logWarn("admin: count " + hostCode(err))
		return nil
	}
	return &total
}

func adminSegments(r sdk.HTTPRequest) sdk.HTTPResponse {
	segs := []segmentView{}
	for _, b := range []struct {
		name string
		a    audience
	}{{"Everyone", audience{Kind: "everyone"}}, {"Free members", audience{Kind: "free"}}, {"Paid members", audience{Kind: "paid"}}} {
		segs = append(segs, segmentView{Group: "built-in", Name: b.name, Audience: b.a, Count: countOf(b.a)})
	}
	var groups []struct {
		Kind  string `json:"kind"`
		Slug  string `json:"slug"`
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	if err := dbJSON(sqlAdminGroups, &groups); err != nil {
		logWarn("admin: segments " + hostCode(err))
		return unavailable()
	}
	for _, g := range groups {
		n := g.Count
		segs = append(segs, segmentView{Group: g.Kind, Name: g.Name, Audience: audience{Kind: g.Kind, Value: g.Slug}, Count: &n})
	}
	var saved []struct {
		Name   string   `json:"name"`
		Filter audience `json:"filter"`
	}
	if err := dbJSON(sqlAdminSaved, &saved); err != nil {
		logWarn("admin: saved segments " + hostCode(err))
		return unavailable()
	}
	for _, sv := range saved {
		segs = append(segs, segmentView{Group: "saved", Name: sv.Name, Audience: sv.Filter, Count: countOf(sv.Filter)})
	}
	out := map[string]any{"ok": true, "segments": segs}
	// ?kind=&value= sizes an audience the menu cannot list (a tag or a source).
	if k := first(r.Query["kind"]); k != "" {
		a := audience{Kind: k, Value: first(r.Query["value"])}
		if msg := a.validate(); msg != "" {
			return badRequest(msg)
		}
		out["preview"] = map[string]any{"count": countOf(a)}
	}
	return jsonReply(http.StatusOK, out)
}

func adminSaveSegment(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in struct {
		Name   string   `json:"name"`
		Filter audience `json:"filter"`
	}
	if bad := adminBody(r, &in); bad != nil {
		return *bad
	}
	name := oneLine(in.Name)
	if name == "" || utf8.RuneCountInString(name) > maxSegmentName {
		return badRequest("Name the segment in 80 characters or fewer.")
	}
	if msg := in.Filter.validate(); msg != "" {
		return badRequest(msg)
	}
	filter, _ := json.Marshal(in.Filter)
	n, err := dbExecN(sqlSaveSegment, name, string(filter))
	if err != nil {
		logWarn("admin: save segment " + hostCode(err))
		return unavailable()
	}
	if n == 0 {
		return failReply(http.StatusConflict, "A segment with this name exists.")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

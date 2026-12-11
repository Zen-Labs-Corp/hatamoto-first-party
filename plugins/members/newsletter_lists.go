package main

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// Email lists are owner-managed: the Emails tab lists them, and a member picks
// among them on the welcome and account pages. A list's slug is fixed at
// creation (the preference forms and saved audiences name it); renaming
// changes the name and whether new members start on it.

const (
	maxListName        = 100 // segments.name CHECK 1..100
	maxListDescription = 300 // segments.description CHECK <= 300
)

const (
	sqlAdminLists = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', g.id, 'slug', g.slug, 'name', g.name, 'default_on', g.default_on, 'description', g.description, ` +
		`'count', (SELECT count(*) FROM member_segments s WHERE s.segment_id = g.id)) ORDER BY g.name), '[]'::jsonb) FROM segments g WHERE g.kind = 'list'`
	sqlCreateList = `INSERT INTO segments (kind, slug, name, default_on, description) VALUES ('list', $1, $2, $3::boolean, $4) ON CONFLICT (kind, slug) DO NOTHING`
	sqlRenameList = `UPDATE segments SET name = $2, default_on = $3::boolean, description = $4 WHERE id = $1::bigint AND kind = 'list'`
	// The delete carries both refusals, so the last list stays (with no list the
	// audience "everyone" would grow to members who opted out) and so does a list an
	// unsent email goes to. Under READ COMMITTED an EXISTS over another list reads
	// the statement snapshot, so two deletes of the last two lists would both pass.
	// The guard therefore counts the lists through a locking read: it takes every
	// list row FOR UPDATE in id order (no deadlock), and a competing delete waits
	// there, then sees the other list gone and refuses. A plan that inserts an issue
	// for this list at the same moment is not covered: it can then send to a list
	// with no members, which mails nobody.
	sqlDeleteList = `DELETE FROM segments g WHERE g.id = $1::bigint AND g.kind = 'list' ` +
		`AND (SELECT count(*) FROM (SELECT o.id FROM segments o WHERE o.kind = 'list' ORDER BY o.id FOR UPDATE) o) > 1 ` +
		`AND NOT EXISTS (SELECT 1 FROM issues i WHERE i.state IN ('planned', 'started', 'sending') ` +
		`AND i.audience->>'kind' = 'list' AND i.audience->>'value' = g.slug)`
	// sqlListWhy tells why a delete changed nothing: whether the list exists and is the last one.
	sqlListWhy = `SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM segments WHERE id = $1::bigint AND kind = 'list'), ` +
		`'last', NOT EXISTS (SELECT 1 FROM segments WHERE kind = 'list' AND id <> $1::bigint))`
)

func serveLists(r sdk.HTTPRequest) sdk.HTTPResponse {
	switch r.Method + " " + r.Pattern {
	case "GET /admin/lists", "HEAD /admin/lists":
		return ownerRoute(r, adminLists)
	case "POST /admin/lists":
		return ownerRoute(r, adminCreateList)
	case "POST /admin/lists/{id}":
		return ownerRoute(r, adminRenameList)
	case "POST /admin/lists/{id}/delete":
		return ownerRoute(r, adminDeleteList)
	}
	return failReply(http.StatusNotFound, "not found")
}

func adminLists(sdk.HTTPRequest) sdk.HTTPResponse {
	lists := []map[string]any{}
	if err := dbJSON(sqlAdminLists, &lists); err != nil {
		logWarn("admin: lists " + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "lists": lists})
}

// listInput is the body of create and rename.
type listInput struct {
	Name        string `json:"name"`
	DefaultOn   bool   `json:"default_on"`
	Description string `json:"description"`
}

// readList decodes and checks a list body; the name and description come back on one line.
func readList(r sdk.HTTPRequest) (name, description string, defaultOn bool, bad *sdk.HTTPResponse) {
	var in listInput
	if bad := adminBody(r, &in); bad != nil {
		return "", "", false, bad
	}
	name = strings.Join(strings.Fields(oneLine(in.Name)), " ")
	if name == "" || utf8.RuneCountInString(name) > maxListName {
		res := badRequest("Name the list in 100 characters or fewer.")
		return "", "", false, &res
	}
	description = strings.Join(strings.Fields(oneLine(in.Description)), " ")
	if utf8.RuneCountInString(description) > maxListDescription {
		res := badRequest("Keep the description to 300 characters or fewer.")
		return "", "", false, &res
	}
	return name, description, in.DefaultOn, nil
}

func listID(r sdk.HTTPRequest) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValues["id"], 10, 64)
	return id, err == nil && id >= 1
}

func adminCreateList(r sdk.HTTPRequest) sdk.HTTPResponse {
	name, description, defaultOn, bad := readList(r)
	if bad != nil {
		return *bad
	}
	slug := slugify(name)
	if slug == "" {
		return badRequest("Use letters or digits in the list name.")
	}
	n, err := dbExecN(sqlCreateList, slug, name, defaultOn, description)
	if err != nil {
		logWarn("admin: lists " + hostCode(err))
		return unavailable()
	}
	if n == 0 {
		return failReply(http.StatusConflict, "A list with that name exists.")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

func adminRenameList(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := listID(r)
	if !ok {
		return badRequest("bad id")
	}
	name, description, defaultOn, bad := readList(r)
	if bad != nil {
		return *bad
	}
	n, err := dbExecN(sqlRenameList, id, name, defaultOn, description)
	if err != nil {
		logWarn("admin: lists " + hostCode(err))
		return unavailable()
	}
	if n == 0 {
		return failReply(http.StatusNotFound, "No such list.")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

func adminDeleteList(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := listID(r)
	if !ok {
		return badRequest("bad id")
	}
	n, err := dbExecN(sqlDeleteList, id)
	if err != nil {
		logWarn("admin: lists " + hostCode(err))
		return unavailable()
	}
	if n > 0 {
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	}
	var why struct {
		Found bool `json:"found"`
		Last  bool `json:"last"`
	}
	if err := dbJSON(sqlListWhy, &why, id); err != nil {
		logWarn("admin: lists " + hostCode(err))
		return unavailable()
	}
	switch {
	case !why.Found:
		return failReply(http.StatusNotFound, "No such list.")
	case why.Last:
		return failReply(http.StatusConflict, "Keep at least one list.")
	}
	return failReply(http.StatusConflict, "An email that is planned or sending goes to this list.")
}

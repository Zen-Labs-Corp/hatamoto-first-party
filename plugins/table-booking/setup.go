package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// setupKind is one kind of setup row behind /admin/setup/{kind}. Each kind
// file registers its own from init().
type setupKind struct {
	// table is the SQL table of the kind: a constant, never from input.
	table string
	// list is one statement returning one jsonb array cell of at most $1 rows.
	list string
	// limit is the most rows a list shows; one more is read to tell the page
	// that the list is cut ("truncated").
	limit int
	// save validates the request body and returns the statement that inserts
	// (id 0 or absent) or updates the row, with its arguments. The statement
	// returns one jsonb cell {"id": n}, null when an update found no row. A
	// non-empty bad is the human text of a 400 and no SQL runs.
	save func(r sdk.HTTPRequest) (sql string, args []any, bad string)
	// ownerOnly makes save and delete answer 403 to an editor; the list stays
	// open to staff.
	ownerOnly bool
	// errs maps constraint names to an answer, checked before the generic ones.
	errs []errRule
}

// errRule maps a database refusal that names a constraint to a fixed answer.
type errRule struct {
	name   string
	status int
	msg    string
}

var setupKinds = map[string]setupKind{}

func setupKindRoute(name string, k setupKind) { setupKinds[name] = k }

func init() {
	adminRoute("GET /admin/setup/{kind}", serveSetupList)
	adminRoute("POST /admin/setup/{kind}", serveSetupSave)
	adminRoute("POST /admin/setup/{kind}/{id}/delete", serveSetupDelete)
}

func notFound() sdk.HTTPResponse { return failReply(http.StatusNotFound, "not found") }

func kindOf(r sdk.HTTPRequest) (setupKind, bool) {
	k, ok := setupKinds[r.PathValues["kind"]]
	return k, ok
}

// serveSetupList is GET /admin/setup/{kind}.
func serveSetupList(r sdk.HTTPRequest) sdk.HTTPResponse {
	k, ok := kindOf(r)
	if !ok {
		return notFound()
	}
	var rows []json.RawMessage
	if err := dbJSON(k.list, &rows, k.limit+1); err != nil {
		logStep("setup list", err)
		return unavailable()
	}
	truncated := len(rows) > k.limit
	if truncated {
		rows = rows[:k.limit]
	}
	if rows == nil {
		rows = []json.RawMessage{}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "rows": rows, "truncated": truncated})
}

// serveSetupSave is POST /admin/setup/{kind}: a plain row, id 0 inserts.
func serveSetupSave(r sdk.HTTPRequest) sdk.HTTPResponse {
	k, ok := kindOf(r)
	if !ok {
		return notFound()
	}
	if k.ownerOnly && !isOwner(r.User) {
		return forbidden()
	}
	sql, args, bad := k.save(r)
	if bad != "" {
		return failReply(http.StatusBadRequest, bad)
	}
	var out struct {
		ID *int64 `json:"id"`
	}
	if err := dbJSON(sql, &out, args...); err != nil {
		return saveError(k, err)
	}
	if out.ID == nil {
		return notFound()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": *out.ID})
}

// saveError maps a database refusal of a save to a fixed answer. The
// database's text never reaches the body.
func saveError(k setupKind, err error) sdk.HTTPResponse {
	var he *sdk.HostError
	if errors.As(err, &he) && he.Code == sdk.ErrInvalidArgument {
		for _, rule := range k.errs {
			if strings.Contains(he.Message, rule.name) {
				return failReply(rule.status, rule.msg)
			}
		}
		switch msg := he.Message; {
		case strings.Contains(msg, "foreign key"):
			return failReply(http.StatusBadRequest, "unknown reference")
		case strings.Contains(msg, "check constraint"):
			return failReply(http.StatusBadRequest, "check the values")
		}
	}
	logStep("setup save", err)
	return unavailable()
}

// serveSetupDelete is POST /admin/setup/{kind}/{id}/delete: 409 while
// something refers to the row.
func serveSetupDelete(r sdk.HTTPRequest) sdk.HTTPResponse {
	k, ok := kindOf(r)
	id, idOK := pathID(r)
	if !ok || !idOK {
		return notFound()
	}
	if k.ownerOnly && !isOwner(r.User) {
		return forbidden()
	}
	var out struct {
		Deleted bool `json:"deleted"`
	}
	err := dbJSON(`WITH d AS (DELETE FROM `+k.table+` WHERE id = $1 RETURNING 1)
SELECT jsonb_build_object('deleted', EXISTS (SELECT 1 FROM d))`, &out, id)
	var he *sdk.HostError
	switch {
	case errors.As(err, &he) && he.Code == sdk.ErrInvalidArgument && strings.Contains(he.Message, "foreign key"):
		return failReply(http.StatusConflict, "it is in use: remove what uses it first")
	case err != nil:
		logStep("setup delete", err)
		return unavailable()
	case !out.Deleted:
		return notFound()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

// validText reports a string of 1..max runes with no control characters.
func validText(s string, max int) bool {
	n := utf8.RuneCountInString(s)
	if n < 1 || n > max || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

var clockRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// validClock reports a 24-hour HH:MM time.
func validClock(s string) bool { return clockRe.MatchString(s) }

// validDay parses a YYYY-MM-DD date of the years 2000..2100.
func validDay(s string) (time.Time, bool) {
	d, err := time.Parse("2006-01-02", s)
	if err != nil || d.Year() < 2000 || d.Year() > 2100 {
		return time.Time{}, false
	}
	return d, true
}

// validID reports an id a JSON number holds exactly.
func validID(id int64) bool { return id >= 1 && id <= maxID }

// jsonText is v as JSON text, the form an array argument takes (read in SQL
// with $n::jsonb).
func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

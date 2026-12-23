package main

import (
	"net/http"
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

// askText is the refusal a non-reader sees; the page offers "Ask the owner
// for access".
const askText = "You are not on the readers list for forms."

// userIDRe is the shape of a host user id the plugin accepts as a reader.
var userIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// $1 user id. One jsonb boolean.
const sqlIsReader = `SELECT to_jsonb(EXISTS (SELECT 1 FROM pti_readers WHERE user_id = $1))`

// queryValue is the first value of a query key, trimmed, "" when absent.
func queryValue(r sdk.HTTPRequest, key string) string {
	if v := r.Query[key]; len(v) > 0 {
		return strings.TrimSpace(v[0])
	}
	return ""
}

// isReader reports whether u may open answers: the owner always (no host
// call), an editor with a pti_readers row, nobody else.
func isReader(u *sdk.HTTPUser) (bool, error) {
	switch {
	case u == nil:
		return false, nil
	case u.Role == "owner":
		return true, nil
	case u.Role != "editor":
		return false, nil
	}
	var ok bool
	if err := dbJSON(sqlIsReader, &ok, u.ID); err != nil {
		return false, err
	}
	return ok, nil
}

// askReply is the 403 a non-reader gets; ask lets the page offer the request.
func askReply() sdk.HTTPResponse {
	return jsonReply(http.StatusForbidden, map[string]any{"ok": false, "error": askText, "ask": true})
}

// readerGate returns the refusal for u and ok false when u may not open
// answers. A missing user or another role is refused before any host call.
func readerGate(u *sdk.HTTPUser) (sdk.HTTPResponse, bool) {
	if !staffUser(u) {
		return forbidden(), false
	}
	ok, err := isReader(u)
	if err != nil {
		logLine("reader check failed code=" + hostCode(err))
		return unavailable(), false
	}
	if !ok {
		return askReply(), false
	}
	return sdk.HTTPResponse{}, true
}

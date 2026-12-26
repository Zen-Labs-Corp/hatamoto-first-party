package main

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const maxAdminBody = 64 << 10

var idPattern = regexp.MustCompile(`^[1-9][0-9]{0,17}$`)

// adminBody decodes a JSON body of at most maxAdminBody bytes into v. The
// request must say application/json, which a cross-site form cannot send, and
// the body may hold no key v lacks. A non-nil response is the refusal.
func adminBody(r sdk.HTTPRequest, v any) *sdk.HTTPResponse {
	refuse := func(res sdk.HTTPResponse) *sdk.HTTPResponse { return &res }
	if mt, _, err := mime.ParseMediaType(r.Headers["content-type"]); err != nil || mt != "application/json" {
		return refuse(failReply(http.StatusUnsupportedMediaType, "Unsupported media type."))
	}
	if r.BodyB64 != "" || len(r.Body) > maxAdminBody {
		return refuse(badRequest("Bad request."))
	}
	dec := json.NewDecoder(strings.NewReader(r.Body))
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil {
		return refuse(badRequest("Bad request."))
	}
	if _, err := dec.Token(); err != io.EOF {
		return refuse(badRequest("Bad request."))
	}
	return nil
}

// pathID reads the {id} path value.
func pathID(r sdk.HTTPRequest) (int64, bool) { return parseID(r.PathValues["id"]) }

// queryID reads a numeric query parameter.
func queryID(r sdk.HTTPRequest, key string) (int64, bool) { return parseID(first(r.Query[key])) }

func parseID(s string) (int64, bool) {
	if !idPattern.MatchString(s) {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}

func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

func runes(s string) int { return utf8.RuneCountInString(s) }

// cleanText trims s and refuses control characters and more than max runes.
func cleanText(s string, max int) (string, bool) {
	s = strings.TrimSpace(s)
	if runes(s) > max || strings.ContainsFunc(s, unicode.IsControl) {
		return "", false
	}
	return s, true
}

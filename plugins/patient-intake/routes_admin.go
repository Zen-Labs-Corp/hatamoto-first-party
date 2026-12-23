package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// Body caps of the admin routes: 16 KiB by default, 256 KiB where a form
// definition travels.
const (
	maxBodyBytes     = 16 << 10
	maxFormBodyBytes = 256 << 10
)

// serveAdmin answers the admin routes. It returns false for any other
// pattern; later routes add one case each. The manifest limits each route to
// its roles; every handler refuses a request without a user, and owner-only
// handlers check the role again.
func serveAdmin(r sdk.HTTPRequest) (sdk.HTTPResponse, bool) {
	get := r.Method == http.MethodGet || r.Method == http.MethodHead
	switch {
	case get && r.Pattern == "/admin/status":
		return serveStatus(r.User), true
	case get && r.Pattern == "/admin/inbox":
		return serveInbox(r), true
	case get && r.Pattern == "/admin/responses/{id}":
		return serveResponseOpen(r), true
	case get && r.Pattern == "/admin/responses/{id}/print":
		return servePrint(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/responses/{id}/reviewed":
		return serveResponseReviewed(r), true
	case get && r.Pattern == "/admin/people/{id}/export":
		return serveExport(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/people/{id}/erase":
		return serveErase(r), true
	case get && r.Pattern == "/admin/readers":
		return serveReaders(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/readers":
		return serveReaderAdd(r), true
	case r.Method == http.MethodDelete && r.Pattern == "/admin/readers/{user}":
		return serveReaderRemove(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/access-request":
		return serveAccessRequest(r), true
	case get && r.Pattern == "/admin/news-optins":
		return serveNewsOptins(r), true
	case get && r.Pattern == "/admin/forms":
		return serveFormList(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/forms":
		return serveFormCreate(r), true
	case get && r.Pattern == "/admin/forms/{id}":
		return serveFormGet(r), true
	case r.Method == http.MethodPut && r.Pattern == "/admin/forms/{id}":
		return serveFormPut(r), true
	case r.Method == http.MethodDelete && r.Pattern == "/admin/forms/{id}":
		return serveFormDelete(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/forms/{id}/clone":
		return serveFormClone(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/forms/{id}/publish":
		return serveFormPublish(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/forms/{id}/archive":
		return serveFormArchive(r), true
	case get && r.Pattern == "/admin/consent-texts":
		return serveConsentList(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/consent-texts":
		return serveConsentAdd(r), true
	case get && r.Pattern == "/admin/key":
		return serveKeyGet(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/key/rotate":
		return serveKeyRotate(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/key/test":
		return serveKeyTest(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/send":
		return serveSend(r), true
	}
	return sdk.HTTPResponse{}, false
}

// ownerOnly reports whether u is the owner. Routes without a roles key in the
// manifest are owner-only; the handler checks it as well.
func ownerOnly(u *sdk.HTTPUser) bool { return u != nil && u.Role == "owner" }

// staffUser reports whether u is the owner or an editor.
func staffUser(u *sdk.HTTPUser) bool {
	return u != nil && (u.Role == "owner" || u.Role == "editor")
}

// pathID reads {id}; ok is false for anything that is not a positive number.
func pathID(r sdk.HTTPRequest) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValues["id"], 10, 64)
	return id, err == nil && id > 0
}

// decodeBody reads a JSON body of at most max bytes into v and refuses
// unknown keys and trailing data. It returns an error message, empty when the
// body is fine.
func decodeBody(r sdk.HTTPRequest, v any, max int) string {
	if r.BodyB64 != "" || len(r.Body) > max {
		return "bad request"
	}
	dec := json.NewDecoder(strings.NewReader(r.Body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return "bad request"
	}
	if _, err := dec.Token(); err != io.EOF {
		return "bad request"
	}
	return ""
}

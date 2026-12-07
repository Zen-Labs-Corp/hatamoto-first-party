package main

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
)

// maxImportBody caps one import chunk. It stays under core's 1 MiB body limit;
// adminBody's maxAdminBody (64 KiB) is too small for a chunk of rows.
const maxImportBody = 900 << 10

// importRoute answers the owner-only import and insights routes. ok is false
// for any other pattern, which the dispatcher goes on with. The role check
// runs once, here, before any body is read: an editor never reaches a handler.
func importRoute(r sdk.HTTPRequest) (sdk.HTTPResponse, bool) {
	method := r.Method
	if method == http.MethodHead {
		method = http.MethodGet
	}
	h, ok := importHandlers[method+" "+r.Pattern]
	if !ok {
		return sdk.HTTPResponse{}, false
	}
	return ownerRoute(r, h), true
}

// importHandlers maps a route to its handler. Every entry is owner only.
var importHandlers = map[string]func(sdk.HTTPRequest) sdk.HTTPResponse{
	"POST /admin/import/chunk":      serveChunk,
	"POST /admin/import/dry-run":    serveDryRun,
	"GET /admin/import/dry-run.csv": serveDryRunCSV,
	"POST /admin/import/commit":     serveCommit,
	"GET /admin/import/runs":        serveRuns,
	"GET /admin/insights":           notYet,
	"GET /admin/insights/posts":     notYet,
	"GET /admin/insights/sources":   notYet,
}

func notYet(sdk.HTTPRequest) sdk.HTTPResponse { return failReply(http.StatusNotFound, "not yet") }

// decodeImport decodes a JSON body of at most maxImportBody bytes into v, as
// adminBody does for small bodies: the request must say application/json, the
// body may hold no key v lacks and nothing after the value. A non-nil response
// is the refusal.
func decodeImport(r sdk.HTTPRequest, v any) *sdk.HTTPResponse {
	refuse := func(res sdk.HTTPResponse) *sdk.HTTPResponse { return &res }
	if mt, _, err := mime.ParseMediaType(r.Headers["content-type"]); err != nil || mt != "application/json" {
		return refuse(failReply(http.StatusUnsupportedMediaType, "unsupported media type"))
	}
	if r.BodyB64 != "" {
		return refuse(badRequest("bad request"))
	}
	if len(r.Body) > maxImportBody {
		return refuse(failReply(http.StatusRequestEntityTooLarge, "too large"))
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

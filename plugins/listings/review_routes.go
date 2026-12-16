package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

// serveReviews answers the public /r/* routes. ok is false for any other
// route. Only POST routes and a signed second step change a row; the mail
// links themselves only check a token, because mail scanners fetch links.
func serveReviews(r sdk.HTTPRequest) (resp sdk.HTTPResponse, ok bool) {
	post := r.Method == http.MethodPost
	switch {
	case post && r.Pattern == "/r/new":
		return serveReviewNew(r), true
	case r.Method == http.MethodGet && r.Pattern == "/r/confirm/{token}":
		return serveReviewConfirm(r), true
	case r.Method == http.MethodGet && r.Pattern == "/r/manage/{token}":
		return serveReviewManage(r), true
	case post && r.Pattern == "/r/manage/{token}":
		return serveReviewManagePost(r), true
	case post && r.Pattern == "/r/report":
		return serveReport(r), true
	}
	return sdk.HTTPResponse{}, false
}

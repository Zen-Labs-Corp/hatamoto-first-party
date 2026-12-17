package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

// serveContributors answers the public /c/* routes. ok is false for any other
// route. Only POST routes change a row; the one GET (a sign-in link) only
// checks the token, because mail scanners fetch links.
func serveContributors(r sdk.HTTPRequest) (resp sdk.HTTPResponse, ok bool) {
	post := r.Method == http.MethodPost
	switch {
	case post && r.Pattern == "/c/signin":
		return serveSignin(r), true
	case r.Method == http.MethodGet && r.Pattern == "/c/link/{token}":
		return serveLinkCheck(r), true
	case post && r.Pattern == "/c/link":
		return serveLinkConsume(r), true
	case post && r.Pattern == "/c/claim/code":
		return serveClaimCode(r), true
	case post && r.Pattern == "/c/claim":
		return serveClaim(r), true
	case post && r.Pattern == "/c/suggest":
		return serveSessionPost(r, suggestEdit), true
	case post && r.Pattern == "/c/submit":
		return serveSessionPost(r, submitOrPost), true
	case post && r.Pattern == "/c/signout":
		return serveSessionPost(r, signOut), true
	case post && r.Pattern == "/c/signout-all":
		return serveSessionPost(r, signOutAll), true
	case post && r.Pattern == "/c/reply/{review}":
		return serveSessionPost(r, replyAction(r.PathValues["review"])), true
	case post && r.Pattern == "/c/entry/{id}/{action}":
		return serveSessionPost(r, entryAction(r.PathValues["id"], r.PathValues["action"])), true
	case post && r.Pattern == "/c/responses/{id}/{action}":
		return serveSessionPost(r, responseAction(r.PathValues["id"], r.PathValues["action"])), true
	case r.Method == http.MethodGet && r.Pattern == "/c/responses.csv":
		return serveResponsesCSV(r), true
	case post && r.Pattern == "/c/delete-me":
		return serveSessionPost(r, deleteMe), true
	}
	return sdk.HTTPResponse{}, false
}

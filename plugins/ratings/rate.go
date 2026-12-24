package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	maxBody      = 8192
	voterMaxAge  = 31536000 // one year, the most the host allows
	voterCookie  = "voter"
	fetchSiteHdr = "sec-fetch-site"
	refererHdr   = "referer"
)

// tokenCTE consumes the review token (if it matches this product and has not
// expired) in the same statement that stores the vote, so a token counts once.
const tokenCTE = `WITH t AS (DELETE FROM purchase_tokens WHERE token_hash = $4 AND product_id = $1::uuid AND expires_at > now() RETURNING 1)
INSERT INTO votes (entity_id, voter, stars, verified) VALUES ($1::uuid, $2, $3, EXISTS (SELECT 1 FROM t))
`

const (
	// A repeat vote changes nothing, except that a valid token marks it verified.
	sqlVoteKeep   = tokenCTE + `ON CONFLICT (entity_id, voter) DO UPDATE SET verified = true WHERE EXCLUDED.verified AND NOT votes.verified`
	sqlVoteChange = tokenCTE + `ON CONFLICT (entity_id, voter) DO UPDATE SET stars = EXCLUDED.stars, updated = now(), verified = votes.verified OR EXCLUDED.verified`
	sqlPage       = `INSERT INTO pages (entity_id, path) VALUES ($1::uuid, $2)
ON CONFLICT (entity_id) DO NOTHING`
)

// reviewTokenRe is the token of a cart review link: 16 random bytes, hex.
var reviewTokenRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// tokenHashOf is the hex sha-256 of a well-formed review token, "" otherwise.
func tokenHashOf(rt string) string {
	if !reviewTokenRe.MatchString(rt) {
		return ""
	}
	sum := sha256.Sum256([]byte(rt))
	return hex.EncodeToString(sum[:])
}

// tokenFromReferer is the review link token of the page the form was posted
// from: the "rate" parameter of the Referer's query ("" when absent or not a
// well-formed token). A plugin template cannot read the query, and the page
// cache is shared, so the browser's own Referer carries it to the route.
func tokenFromReferer(referer string) string {
	u, err := url.Parse(referer)
	if err != nil {
		return ""
	}
	rt := u.Query().Get("rate")
	if !reviewTokenRe.MatchString(rt) {
		return ""
	}
	return rt
}

func serve(r sdk.HTTPRequest) (sdk.HTTPResponse, error) {
	switch r.Method + " " + r.Pattern {
	case "POST /rate":
		return handleRate(r), nil
	case "GET /overview":
		return handleOverview(), nil
	}
	return reply(404, map[string]string{"error": "not found"}), nil
}

// reply answers JSON; a value that cannot be encoded is an empty object.
func reply(code int, v any) sdk.HTTPResponse {
	b, err := json.Marshal(v)
	if err != nil {
		b = []byte("{}")
	}
	return sdk.HTTPResponse{Status: code, Headers: map[string]string{"Content-Type": "application/json", "Cache-Control": "no-store"}, Body: string(b)}
}

// see answers 303 to a validated same-site path. Nothing else is sent to a
// visitor, so the response never depends on whether the vote counted.
func see(back string, cookies ...sdk.SetCookie) sdk.HTTPResponse {
	return sdk.HTTPResponse{
		Status:     303,
		Headers:    map[string]string{"Location": back, "Cache-Control": "no-store"},
		SetCookies: cookies,
	}
}

// handleRate records one vote. It never returns an error: invalid input, a
// cross-site post and database errors all end in a redirect without a vote
// (only a body over maxBody is refused). Nothing about the visitor is stored:
// the voter key is a random cookie value and the only request headers read are
// sec-fetch-site and the rate parameter of the referer. The one other fact kept is whether a valid review link token
// came with the vote; the token is consumed and only its hash is sent on. The
// response is the same for any token.
func handleRate(r sdk.HTTPRequest) sdk.HTTPResponse {
	if len(r.Body) > maxBody || r.BodyB64 != "" {
		return sdk.HTTPResponse{Status: 413, Headers: map[string]string{"Content-Type": "text/plain", "Cache-Control": "no-store"}, Body: "too large"}
	}
	form, err := url.ParseQuery(r.Body)
	if err != nil {
		return see("/")
	}
	back, ok := cleanPath(form.Get("return_to"))
	if !ok {
		back = "/"
	}
	id := strings.ToLower(form.Get("entity_id"))
	stars := form.Get("stars")
	if r.Headers[fetchSiteHdr] == "cross-site" || !isUUID(id) || len(stars) != 1 || stars[0] < '1' || stars[0] > '5' {
		return see(back)
	}
	cfg := loadConfig()
	if !cfg.allows(form.Get("schema")) {
		return see(back)
	}

	var cookies []sdk.SetCookie
	voter := r.Cookies[voterCookie]
	if !validVoter(voter) {
		if voter, err = newVoter(); err != nil {
			return see(back)
		}
		cookies = []sdk.SetCookie{{Name: voterCookie, Value: voter, MaxAge: voterMaxAge, Path: "/"}}
	}

	query := sqlVoteKeep
	if cfg.AllowChange {
		query = sqlVoteChange
	}
	// A vote that changed nothing (an error or a duplicate) stores no path.
	if n, err := dbExecN(query, id, voter, int(stars[0]-'0'), tokenHashOf(tokenFromReferer(r.Headers[refererHdr]))); err != nil || n == 0 {
		return see(back, cookies...)
	}
	if p, ok := cleanPath(form.Get("path")); ok {
		_ = dbExec(sqlPage, id, p)
	}
	return see(back, cookies...)
}

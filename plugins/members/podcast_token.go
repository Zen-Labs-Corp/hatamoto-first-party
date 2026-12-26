package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"regexp"
	"strconv"
	"strings"
)

// feedToken derives a member's private feed token from the install key and the
// nonce of their token row: 32 bytes as base64url, 43 characters. The kind
// string keeps it apart from every other MAC made with the same key.
func feedToken(key []byte, memberID int64, nonce string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("podcast-feed\x00" + strconv.FormatInt(memberID, 10) + "\x00" + nonce))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// feedFileRe is the only file name the private feed route answers for.
var feedFileRe = regexp.MustCompile(`^[A-Za-z0-9_-]{43}\.xml$`)

// feedTokenOf returns the token of "<token>.xml", or "" when the file name is
// not of that exact shape.
func feedTokenOf(file string) string {
	if !feedFileRe.MatchString(file) {
		return ""
	}
	return strings.TrimSuffix(file, ".xml")
}

// appOf is a short hash of the first User-Agent product token (the part before
// a '/' or a space, lower-cased), so a podcast app can be counted without
// keeping the User-Agent itself.
func appOf(ua string) string {
	product := strings.TrimSpace(ua)
	if i := strings.IndexAny(product, "/ "); i >= 0 {
		product = product[:i]
	}
	return hashToken(strings.ToLower(product))[:12]
}

// privateFeedURL is the address of a member's private feed.
func privateFeedURL(origin, tok string) string {
	return origin + "/p/members/podcast/" + tok + ".xml"
}

// The private feed's token and fetch statements. Never a token, nonce or hash
// goes into a log line or a reply.
const (
	// Whether the show has anything a private feed could carry: one built
	// episode with an access level. A site without a podcast has none.
	sqlPodcastInUse = `SELECT EXISTS (SELECT 1 FROM podcast_items WHERE access_level <> 'unknown')`
	// The member's live token row, or null.
	sqlFeedTokenLive = `SELECT coalesce((SELECT jsonb_build_object('id', id, 'nonce', nonce, 'token_hash', token_hash) ` +
		`FROM podcast_tokens WHERE member_id = $1::bigint AND revoked_at IS NULL), 'null'::jsonb)`
	sqlFeedTokenInsert = `INSERT INTO podcast_tokens (member_id, nonce, token_hash, created_at) ` +
		`VALUES ($1::bigint, $2::text, $3::text, $4::timestamptz) ON CONFLICT DO NOTHING`
	sqlFeedTokenRevokeMember = `UPDATE podcast_tokens SET revoked_at = $2::timestamptz WHERE member_id = $1::bigint AND revoked_at IS NULL`
	sqlFeedTokenRevokeID     = `UPDATE podcast_tokens SET revoked_at = $2::timestamptz WHERE id = $1::bigint AND revoked_at IS NULL`
	// The live row of a presented token's hash, or null.
	sqlFeedTokenLookup = `SELECT coalesce((SELECT jsonb_build_object('id', id, 'member_id', member_id, 'token_hash', token_hash) ` +
		`FROM podcast_tokens WHERE token_hash = $1::text AND revoked_at IS NULL), 'null'::jsonb)`
	// One answered fetch: stamps the token and counts the (day, app) pair.
	sqlFeedFetch = `WITH t AS (UPDATE podcast_tokens SET last_fetch_at = $4::timestamptz WHERE id = $1::bigint) ` +
		`INSERT INTO podcast_fetches (token_id, day, app, n) VALUES ($1::bigint, $2::date, $3::text, 1) ` +
		`ON CONFLICT (token_id, day, app) DO UPDATE SET n = podcast_fetches.n + 1`
	// The owner's list: $1 first day of the window, $2 the app count above which
	// a link looks shared. Live links only, shared ones first, at most 50; the
	// address is masked in Go.
	sqlFeedOwnerList = `WITH apps AS (SELECT f.token_id, count(DISTINCT f.app) AS n FROM podcast_fetches f ` +
		`JOIN podcast_tokens t ON t.id = f.token_id WHERE t.revoked_at IS NULL AND f.day >= $1::date GROUP BY f.token_id), ` +
		`lst AS (SELECT t.id, m.email, coalesce(a.n, 0) AS apps FROM podcast_tokens t JOIN members m ON m.id = t.member_id ` +
		`LEFT JOIN apps a ON a.token_id = t.id WHERE t.revoked_at IS NULL ` +
		`ORDER BY (coalesce(a.n, 0) > $2::int) DESC, coalesce(a.n, 0) DESC, t.id LIMIT 50) ` +
		`SELECT jsonb_build_object('active', (SELECT count(*) FROM podcast_tokens WHERE revoked_at IS NULL), ` +
		`'shared', (SELECT count(*) FROM apps WHERE n > $2::int), ` +
		`'rows', (SELECT coalesce(jsonb_agg(jsonb_build_object('id', l.id, 'email', l.email, 'apps', l.apps) ` +
		`ORDER BY (l.apps > $2::int) DESC, l.apps DESC, l.id), '[]'::jsonb) FROM lst l))`
	// Prune statements, pruneStep shaped: $1 cutoff, $2 batch size.
	sqlFeedPruneFetches = `DELETE FROM podcast_fetches WHERE (token_id, day, app) IN (SELECT token_id, day, app FROM podcast_fetches ` +
		`WHERE day < ($1::timestamptz AT TIME ZONE 'UTC')::date LIMIT $2::int)`
	sqlFeedPruneRevoked = `DELETE FROM podcast_tokens WHERE id IN (SELECT id FROM podcast_tokens WHERE revoked_at < $1::timestamptz LIMIT $2::int)`
)

const (
	// feedSharedApps is the app count above which a link looks shared, counted
	// over feedSharedDays UTC days.
	feedSharedApps = 6
	feedSharedDays = 7
	// feedKeepDays is how long fetch counters and revoked tokens are kept.
	feedKeepDays = 90
)

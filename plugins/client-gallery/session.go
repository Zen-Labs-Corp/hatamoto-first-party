package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"time"
)

// sessionTTL is how long a door session lasts at most.
const sessionTTL = 30 * 24 * time.Hour

// tokenShape is a session token: 32 random bytes in hex.
var tokenShape = regexp.MustCompile(`^[0-9a-f]{64}$`)

// newToken returns 32 random bytes in hex.
func newToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

// tokenHash is the sha256 of a token in hex; only this is stored.
func tokenHash(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

// sessionToken reuses a well-formed cookie value, else makes a new token.
func sessionToken(cookie string) (string, error) {
	if tokenShape.MatchString(cookie) {
		return cookie, nil
	}
	return newToken()
}

// sessionExpiry is 30 days from now, or the end of the closing day (UTC) when that comes first.
func sessionExpiry(closesOn *string) time.Time {
	exp := now().UTC().Add(sessionTTL)
	if closesOn == nil {
		return exp
	}
	d, err := time.Parse("2006-01-02", *closesOn)
	if err != nil {
		return exp
	}
	if end := d.Add(24 * time.Hour); end.Before(exp) {
		return end
	}
	return exp
}

// sqlSessionUpsert stores a door session. $1 token_hash, $2 gallery id, $3
// email (” = no visitor), $4 expires_at. With an email it first upserts the
// visitor row. The session keeps the gallery's password_version, so a
// password change ends it.
const sqlSessionUpsert = `WITH v AS (
  INSERT INTO cg_visitors (gallery_id, email) SELECT $2::bigint, $3::text WHERE $3::text <> ''
  ON CONFLICT (gallery_id, email) DO UPDATE SET last_seen = now() RETURNING id)
INSERT INTO cg_sessions (token_hash, gallery_id, visitor_id, password_version, expires_at)
SELECT $1::text, g.id, (SELECT id FROM v), g.password_version, $4::timestamptz FROM cg_galleries g WHERE g.id = $2::bigint
ON CONFLICT (token_hash, gallery_id) DO UPDATE SET visitor_id = EXCLUDED.visitor_id,
  password_version = EXCLUDED.password_version, expires_at = EXCLUDED.expires_at, preview = false`

// saveSession stores the session of token for gallery id.
func saveSession(token string, id int64, email string, expires time.Time) error {
	return dbExec(sqlSessionUpsert, tokenHash(token), id, email, expires.UTC().Format(time.RFC3339))
}

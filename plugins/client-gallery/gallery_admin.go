package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

// previewTTL is how long an owner preview session lasts.
const previewTTL = 15 * time.Minute

// sqlGalleryList lists the galleries, newest first, at most 500. $1 today
// (UTC, YYYY-MM-DD). status is closed when closed_at is set or closes_on is
// past, setting_up while there is no entry, else open; picks_in counts sends,
// downloads counts ZIP downloads. One row: a JSON array.
const sqlGalleryList = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', q.id, 'title', q.title, 'files', q.files,
  'sets', q.sets, 'status', CASE WHEN q.closed_at IS NOT NULL OR (q.closes_on IS NOT NULL AND q.closes_on < $1::date) THEN 'closed'
                                 WHEN q.entry_id IS NULL THEN 'setting_up' ELSE 'open' END,
  'closes_on', to_char(q.closes_on, 'YYYY-MM-DD'), 'picks_in', q.picks_in, 'downloads', q.downloads)
  ORDER BY q.created_at DESC), '[]'::jsonb)
FROM (SELECT g.id, g.title, g.entry_id, g.closed_at, g.closes_on, g.created_at,
    (SELECT COALESCE(sum(s.file_count), 0) FROM cg_sets s WHERE s.gallery_id = g.id) AS files,
    (SELECT count(*) FROM cg_sets s WHERE s.gallery_id = g.id) AS sets,
    (SELECT count(*) FROM cg_sends d WHERE d.gallery_id = g.id) AS picks_in,
    (SELECT count(*) FROM cg_downloads d WHERE d.gallery_id = g.id AND d.bundle) AS downloads
  FROM cg_galleries g ORDER BY g.created_at DESC LIMIT 500) q`

// sqlGalleryEntryOf reads what delete and preview need. $1 id. One row: the
// code, entry_id and password_version as JSON, or null.
const sqlGalleryEntryOf = `SELECT COALESCE((SELECT jsonb_build_object('code', code, 'entry_id', entry_id,
  'password_version', password_version) FROM cg_galleries WHERE id = $1), 'null'::jsonb)`

// sqlPreviewInsert stores an owner preview session, never tied to a visitor.
// $1 sha256 hex of the token, $2 gallery id, $3 password_version, $4 expires_at.
const sqlPreviewInsert = `INSERT INTO cg_sessions (token_hash, gallery_id, visitor_id, preview, password_version, expires_at)
VALUES ($1, $2, NULL, true, $3, $4::timestamptz)`

// serveGalleryList answers GET /admin/galleries: the role, the defaults for a
// new gallery (from the settings, failing open) and the galleries.
func serveGalleryList(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	var galleries json.RawMessage
	if err := dbJSON(sqlGalleryList, &galleries, today()); err != nil {
		return unavailable()
	}
	s := loadSettings()
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "role": r.User.Role,
		"defaults": map[string]any{
			"access": s.DefaultAccess, "pin_full": s.DefaultPinFull,
			"close_months": s.DefaultCloseMonths, "pick_limit": s.DefaultPickLimit,
		},
		"galleries": galleries,
	})
}

// galleryEntryOf is what sqlGalleryEntryOf returns.
type galleryEntryOf struct {
	Code            string  `json:"code"`
	EntryID         *string `json:"entry_id"`
	PasswordVersion int     `json:"password_version"`
}

// loadEntryOf reads the code and entry of a gallery; nil for an unknown id.
func loadEntryOf(id int64) (*galleryEntryOf, error) {
	var g *galleryEntryOf
	err := dbJSON(sqlGalleryEntryOf, &g, id)
	return g, err
}

// entryUntouchable reports whether core refuses to delete the entry for good:
// it is gone, archived or scheduled, or no longer the plugin's. Retrying cannot
// help, so the gallery must still be deletable; the entry is left to the owner.
func entryUntouchable(err error) bool {
	switch hostCode(err) {
	case string(sdk.ErrNotFound), string(sdk.ErrInvalidArgument), string(sdk.ErrNotOwned):
		return true
	}
	return false
}

// serveGalleryDelete answers POST /admin/galleries/{id}/delete: it deletes the
// entry first (not_found, not_owned and invalid_argument do not block; any
// other failure keeps the gallery so the owner can retry), then the gallery row, which removes every other row by cascade.
func serveGalleryDelete(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	g, err := loadEntryOf(id)
	if err != nil {
		return unavailable()
	}
	if g == nil {
		return notFound()
	}
	if g.EntryID != nil && *g.EntryID != "" {
		if err := deleteEntry(*g.EntryID); err != nil && !entryUntouchable(err) {
			return unavailable()
		}
	}
	n, err := dbExecN(sqlGalleryDelete, id)
	if err != nil {
		return unavailable()
	}
	if n == 0 {
		return notFound()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

// serveGalleryPreview answers GET /admin/galleries/{id}/preview: an owner
// preview session of 15 minutes. The token is 32 random bytes in hex, stored
// as a sha256 hash and returned once. No visitor row is made. ready is true:
// /g/<code>?preview=<token> opens the gallery and sets the session cookie.
func serveGalleryPreview(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	g, err := loadEntryOf(id)
	if err != nil {
		return unavailable()
	}
	if g == nil || g.EntryID == nil {
		return notFound()
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return unavailable()
	}
	token := hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	expires := now().UTC().Add(previewTTL).Format(time.RFC3339)
	if err := dbExec(sqlPreviewInsert, hex.EncodeToString(sum[:]), id, g.PasswordVersion, expires); err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "path": "/g/" + g.Code, "token": token, "expires_at": expires, "ready": true,
	})
}

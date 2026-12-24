package main

import (
	"encoding/json"
	"net/http"
	"strconv"

	"hatamoto.dev/sdk"
)

// sqlGalleryRead reads one gallery for the editor, never a hash. $1 id,
// $2 today (UTC, YYYY-MM-DD). One row: the gallery as JSON, or null.
const sqlGalleryRead = `SELECT COALESCE((SELECT jsonb_build_object(
  'id', g.id, 'code', g.code, 'title', g.title, 'client_name', g.client_name, 'client_email', g.client_email,
  'date', to_char(g.gallery_date, 'YYYY-MM-DD'), 'cover_media_id', COALESCE(g.cover_media_id, ''),
  'access', g.access, 'downloads', g.downloads, 'pick_limit', g.pick_limit,
  'closes_on', to_char(g.closes_on, 'YYYY-MM-DD'), 'message', g.message,
  'has_password', g.password_hash IS NOT NULL, 'has_pin', g.pin_hash IS NOT NULL,
  'status', CASE WHEN g.closed_at IS NOT NULL OR (g.closes_on IS NOT NULL AND g.closes_on < $2::date) THEN 'closed'
                 WHEN g.entry_id IS NULL THEN 'setting_up' ELSE 'open' END,
  'sets', COALESCE((SELECT jsonb_agg(jsonb_build_object('folder', s.folder, 'label', s.label, 'set_key', s.set_key,
            'position', s.position, 'file_count', s.file_count) ORDER BY s.position)
          FROM cg_sets s WHERE s.gallery_id = g.id), '[]'::jsonb))
  FROM cg_galleries g WHERE g.id = $1), 'null'::jsonb)`

// sqlSetsDelete removes the sets of one gallery. $1 gallery id.
const sqlSetsDelete = `DELETE FROM cg_sets WHERE gallery_id = $1`

// sqlPicksPrune deletes the picks of files that left the gallery and takes them
// off the pick_count of their visitors. $1 gallery id.
const sqlPicksPrune = `WITH del AS (DELETE FROM cg_picks p WHERE p.gallery_id = $1::bigint
    AND NOT EXISTS (SELECT 1 FROM cg_files f WHERE f.gallery_id = p.gallery_id AND f.media_id = p.media_id)
    RETURNING p.visitor_id),
  gone AS (SELECT visitor_id, count(*)::int AS n FROM del GROUP BY visitor_id)
UPDATE cg_visitors v SET pick_count = GREATEST(v.pick_count - gone.n, 0) FROM gone WHERE v.id = gone.visitor_id`

// sqlSetsInsert puts sets back. $1 gallery id, $2 sets as JSON text.
const sqlSetsInsert = `INSERT INTO cg_sets (gallery_id, folder, folder_key, set_key, label, position, file_count)
SELECT $1::bigint, s.folder, s.folder_key, s.set_key, s.label, s.position, s.file_count
FROM jsonb_to_recordset($2::jsonb) AS s(folder text, folder_key text, set_key text, label text, position int, file_count int)`

// sqlGalleryUpdate updates the gallery and inserts its new sets in one statement.
// $1 id, $2 title, $3 client_name, $4 client_email, $5 gallery_date (” = none),
// $6 access, $7 new password_hash (null = keep), $8 downloads, $9 new pin_hash
// (null = keep), $10 pick_limit, $11 closes_on (” = never), $12 cover_media_id
// (” = none), $13 message, $14 sets as JSON text. Door link or email clears
// the password hash; a cleared or new password bumps password_version;
// downloads none clears the PIN hash (all and favourites keep it).
const sqlGalleryUpdate = `WITH u AS (
  UPDATE cg_galleries SET title = $2, client_name = $3, client_email = $4, gallery_date = NULLIF($5, '')::date,
    access = $6,
    password_hash = CASE WHEN $6 IN ('link', 'email') THEN NULL WHEN $7::text IS NOT NULL THEN $7::text ELSE password_hash END,
    password_version = password_version + CASE WHEN ($6 IN ('link', 'email') AND password_hash IS NOT NULL) OR $7::text IS NOT NULL THEN 1 ELSE 0 END,
    downloads = $8,
    pin_hash = CASE WHEN $8 = 'none' THEN NULL WHEN $9::text IS NOT NULL THEN $9::text ELSE pin_hash END,
    pick_limit = $10, closes_on = NULLIF($11, '')::date, cover_media_id = NULLIF($12, ''), message = $13, updated_at = now()
  WHERE id = $1 RETURNING id)
INSERT INTO cg_sets (gallery_id, folder, folder_key, set_key, label, position, file_count)
SELECT u.id, s.folder, s.folder_key, s.set_key, s.label, s.position, s.file_count
FROM u, jsonb_to_recordset($14::jsonb) AS s(folder text, folder_key text, set_key text, label text, position int, file_count int)`

// notFound answers 404 for an unknown or malformed gallery id.
func notFound() sdk.HTTPResponse { return failReply(http.StatusNotFound, "not found") }

// pathID reads the id path value: digits only, 1 to 2^53.
func pathID(r sdk.HTTPRequest) (int64, bool) { return digitsID(r.PathValues["id"]) }

// digitsID parses s as an id: digits only, 1 to 2^53.
func digitsID(s string) (int64, bool) {
	if s == "" || len(s) > 16 {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id >= 1 && id <= 1<<53
}

// today is the UTC date as YYYY-MM-DD.
func today() string { return now().UTC().Format("2006-01-02") }

// readGallery loads one gallery as JSON; the result is nil for an unknown id.
func readGallery(id int64) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := dbJSON(sqlGalleryRead, &raw, id, today()); err != nil {
		return nil, err
	}
	if string(raw) == "null" {
		return nil, nil
	}
	return raw, nil
}

// serveGalleryRead answers GET /admin/galleries/{id}: the fields of
// galleryInput without password and pin, has_password, has_pin, code, path,
// status and the sets. Never a hash.
func serveGalleryRead(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	raw, err := readGallery(id)
	if err != nil {
		return unavailable()
	}
	if raw == nil {
		return notFound()
	}
	var g map[string]any
	if json.Unmarshal(raw, &g) != nil {
		return unavailable()
	}
	g["ok"] = true
	g["path"] = "/g/" + g["code"].(string)
	return jsonReply(http.StatusOK, g)
}

// serveGalleryUpdate answers POST /admin/galleries/{id}. It validates like
// create, checks the folders (the gallery's own are not "in use"), then
// replaces the sets in TWO calls: a DELETE of the gallery's sets, then one
// UPDATE plus INSERT statement. A DELETE and an INSERT of the same folder_key
// in one statement see one snapshot and can trip UNIQUE(folder_key). If the
// second call fails the previous sets are put back. A blank password or PIN
// keeps the stored hash. The entry is not touched: nothing in it changes.
func serveGalleryUpdate(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	var in galleryInput
	if decodeBody(r, &in) != "" {
		return badRequest("bad request")
	}
	if msg := in.validate(false); msg != "" {
		return badRequest(msg)
	}
	raw, err := readGallery(id)
	if err != nil {
		return unavailable()
	}
	if raw == nil {
		return notFound()
	}
	var cur struct {
		HasPassword bool     `json:"has_password"`
		HasPIN      bool     `json:"has_pin"`
		Sets        []setRow `json:"sets"`
	}
	if json.Unmarshal(raw, &cur) != nil {
		return unavailable()
	}
	if needsPassword(in.Access) && in.Password == "" && !cur.HasPassword {
		return badRequest("A password is required for this door.")
	}
	if pinMissing(&in, cur.HasPIN) {
		return badRequest(pinRequiredMsg)
	}
	infos, files, items, msg, err := checkSets(in.Sets, id)
	if err != nil {
		return unavailable()
	}
	if msg != "" {
		return unprocessable(msg)
	}
	if in.CoverMediaID != "" && !files[in.CoverMediaID] {
		return unprocessable("The cover file is not in the chosen folders.")
	}
	var passHash any
	if needsPassword(in.Access) {
		if passHash, err = hashOrNil(in.Password); err != nil {
			return unavailable()
		}
	}
	pinHash, err := hashOrNil(in.PIN)
	if err != nil {
		return unavailable()
	}
	for i := range cur.Sets {
		cur.Sets[i].FolderKey = folderKey(cur.Sets[i].Folder)
	}
	previous, _ := json.Marshal(cur.Sets)
	if err := dbExec(sqlSetsDelete, id); err != nil {
		return unavailable()
	}
	n, err := dbExecN(sqlGalleryUpdate, id, in.Title, in.ClientName, in.ClientEmail, in.Date, in.Access, passHash,
		in.Downloads, pinHash, in.PickLimit, in.ClosesOn, in.CoverMediaID, in.Message, setsJSON(infos))
	if err != nil || n == 0 {
		_ = dbExec(sqlSetsInsert, id, string(previous))
		switch {
		case isFolderClash(err):
			return failReply(http.StatusConflict, "This folder is already in another gallery. A folder can be in one gallery only.")
		case err == nil:
			return notFound()
		}
		return unavailable()
	}
	if syncFiles(id, items) != nil || dbExec(sqlPicksPrune, id) != nil {
		return unavailable()
	}
	refreshStaleEntryURL(id)
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": id})
}

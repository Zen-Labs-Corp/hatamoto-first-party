package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"hatamoto.dev/sdk"
)

const (
	bundleTTL    = 86400 // seconds a bundle link lives
	maxBundleIDs = sdk.MaxMediaBundleIDs
)

// Download kinds of the form field what: file, favourites, all, or set:<key>.
const (
	whatFile       = "file"
	whatFavourites = "favourites"
	whatAll        = "all"
	whatSet        = "set"
)

// sizeOf maps the form size to a media size: web is the 1024 px copy, full the original.
func sizeOf(v string) (string, bool) {
	switch v {
	case "web":
		return sdk.MediaSizeLarge, true
	case "full":
		return sdk.MediaSizeOriginal, true
	}
	return "", false
}

// sqlDownloadGallery reads what a download needs. $1 gallery id, $2 visitor
// id. counts is true when the visitor's list counts (sqlCounts), favourites
// is the list size, total the number of files.
const sqlDownloadGallery = `SELECT (SELECT jsonb_build_object('title', g.title, 'downloads', g.downloads, 'pin_hash', g.pin_hash,
  'counts', ` + sqlCounts + `, 'favourites', v.pick_count,
  'total', (SELECT count(*) FROM cg_files f WHERE f.gallery_id = g.id))
FROM cg_galleries g JOIN cg_visitors v ON v.id = $2::bigint AND v.gallery_id = g.id WHERE g.id = $1::bigint)`

// sqlVisit records the day a visitor downloaded, one row per visitor and day. $1 gallery, $2 visitor, $3 today (UTC).
const sqlVisit = `INSERT INTO cg_visits (gallery_id, visitor_id, day) VALUES ($1::bigint, $2::bigint, $3::date) ON CONFLICT DO NOTHING`

// sqlDownloadFile answers the file name of media id $2 in gallery $1, or null
// when it is not a file of the gallery (or, with $4 true, not on visitor $3's list).
const sqlDownloadFile = `SELECT to_jsonb((SELECT f.filename FROM cg_files f
  WHERE f.gallery_id = $1::bigint AND f.media_id = $2::text
  AND (NOT $4::boolean OR EXISTS (SELECT 1 FROM cg_picks p WHERE p.visitor_id = $3::bigint AND p.media_id = f.media_id))))`

// sqlDownloadSingle logs one single file download. $1 gallery, $2 visitor, $3 media id, $4 size.
const sqlDownloadSingle = `INSERT INTO cg_downloads (gallery_id, visitor_id, media_id, bundle, what, size)
VALUES ($1::bigint, $2::bigint, $3::text, false, 'file', $4::text)`

// sqlBundleClaim logs a bundle before it is minted, only while the visitor is
// under the daily limit, in one statement so parallel posts cannot both pass
// a full counter by more than their number. $1 gallery, $2 visitor, $3 what,
// $4 set key (” = none), $5 size, $6 window start (RFC 3339), $7 limit. It
// answers {"id": n} or null when the limit is reached.
const sqlBundleClaim = `WITH c AS (INSERT INTO cg_downloads (gallery_id, visitor_id, bundle, what, set_key, size)
  SELECT $1::bigint, $2::bigint, true, $3::text, NULLIF($4::text, ''), $5::text
  WHERE (SELECT count(*) FROM cg_downloads d WHERE d.visitor_id = $2::bigint AND d.bundle AND d.at > $6::timestamptz) < $7::int
  RETURNING id)
SELECT (SELECT jsonb_build_object('id', c.id) FROM c)`

// sqlBundleWait answers the seconds until the visitor may claim a bundle
// again: the moment the oldest bundle that still counts leaves the 24 hour
// window. $1 visitor, $2 window start, $3 now, $4 limit.
const sqlBundleWait = `SELECT to_jsonb(COALESCE((SELECT GREATEST(0, ceil(extract(epoch FROM (w.at + interval '24 hours' - $3::timestamptz))))::bigint
  FROM (SELECT d.at FROM cg_downloads d WHERE d.visitor_id = $1::bigint AND d.bundle AND d.at > $2::timestamptz ORDER BY d.at
    OFFSET GREATEST((SELECT count(*) FROM cg_downloads d WHERE d.visitor_id = $1::bigint AND d.bundle AND d.at > $2::timestamptz) - $4::int, 0) LIMIT 1) w), 0))`

// sqlBundleIDs answers the media ids of a bundle in set order then file order,
// at most 10001 (one over the limit, so the caller can tell). $1 gallery, $2
// what (all, favourites or set), $3 visitor, $4 set key.
const sqlBundleIDs = `SELECT COALESCE(jsonb_agg(x.media_id ORDER BY x.sp, x.pos), '[]'::jsonb) FROM (
  SELECT f.media_id, s.position AS sp, f.pos FROM cg_files f JOIN cg_sets s ON s.id = f.set_id
  WHERE f.gallery_id = $1::bigint AND CASE $2::text
    WHEN 'all' THEN true
    WHEN 'set' THEN s.set_key = $4::text
    WHEN 'favourites' THEN EXISTS (SELECT 1 FROM cg_picks p WHERE p.visitor_id = $3::bigint AND p.media_id = f.media_id)
    ELSE false END
  ORDER BY s.position, f.pos LIMIT 10001) x`

// sqlBundleBytes stores the size of a minted bundle on its log row. $1 id, $2 bytes.
const sqlBundleBytes = `UPDATE cg_downloads SET bytes = $2::bigint WHERE id = $1::bigint`

// sqlBundleUnclaim removes the log row of a bundle that was not delivered. $1 id.
const sqlBundleUnclaim = `DELETE FROM cg_downloads WHERE id = $1::bigint`

// downloadGallery is the row sqlDownloadGallery answers.
type downloadGallery struct {
	Title      string  `json:"title"`
	Downloads  string  `json:"downloads"`
	PINHash    *string `json:"pin_hash"`
	Counts     bool    `json:"counts"`
	Favourites int     `json:"favourites"`
	Total      int     `json:"total"`
}

// splitWhat parses the form field what into a kind and, for a set, its key.
func splitWhat(v string) (kind, key string, ok bool) {
	if key, found := strings.CutPrefix(v, whatSet+":"); found {
		return whatSet, key, setKeyShape.MatchString(key)
	}
	switch v {
	case whatFile, whatFavourites, whatAll:
		return v, "", true
	}
	return "", "", false
}

// modeAllows reports whether the gallery's download mode lets this visitor ask
// for this kind. A list that does not count (a guest on a client-list gallery)
// gets nothing in favourites mode.
func modeAllows(mode string, counts bool, kind string) bool {
	switch mode {
	case "all":
		return true
	case "favourites":
		return counts && (kind == whatFile || kind == whatFavourites)
	}
	return false
}

// linkPath keeps the path of a minted link, which must be /-/pm/<token>
// without query or fragment: a redirect here is always a same-site path.
func linkPath(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || !strings.HasPrefix(u.Path, "/-/pm/") || len(u.Path) == len("/-/pm/") || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	return u.Path, true
}

// warnLog writes a warning with a host error code, never the error text.
func warnLog(msg string, err error) {
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "client-gallery " + msg + ": " + hostCode(err)}, nil)
}

// serveDownload answers POST /download/{code}: it checks the visitor, the
// download mode and, for full size, the PIN, then redirects to a minted
// same-site link. Every refusal is a redirect to the gallery with a view
// naming it; the route never renders a page and never puts a token in a query.
func serveDownload(r sdk.HTTPRequest) sdk.HTTPResponse {
	code := r.PathValues["code"]
	if !codeShape.MatchString(code) {
		return plain(http.StatusNotFound, "not found")
	}
	form, status := parseForm(r)
	if status != 0 {
		return plain(status, "bad request")
	}
	set := form.Get("set")
	shown := form.Get("photo")
	back := func(view string) sdk.HTTPResponse {
		q := url.Values{}
		if view != "" {
			q.Set("view", view)
		}
		if setKeyShape.MatchString(set) {
			q.Set("set", set)
		}
		if validFileID(shown) {
			q.Set("photo", shown)
		}
		return see303("/g/"+code, q)
	}
	p, refusal := resolvePicker(r, code)
	switch refusal {
	case refuseMissing, refuseClosed, refuseDoor:
		return see303("/g/"+code, nil)
	case refusePreview:
		return back("download-preview")
	case refuseUnavailable:
		return back("download-error")
	}
	_ = dbExec(sqlVisit, p.Gallery, p.Visitor, today()) // fail open: the activity view is not worth a refused download
	reply := func(view string) sdk.HTTPResponse { return p.reply(back(view)) }

	size, ok := sizeOf(form.Get("size"))
	kind, key, okWhat := splitWhat(form.Get("what"))
	if !ok || !okWhat {
		return reply("download-off")
	}
	var g *downloadGallery
	if err := dbJSON(sqlDownloadGallery, &g, p.Gallery, p.Visitor); err != nil {
		return reply("download-error")
	}
	if g == nil || !modeAllows(g.Downloads, g.Counts, kind) {
		return reply("download-off")
	}
	if size == sdk.MediaSizeOriginal && g.PINHash != nil {
		pin := form.Get("pin")
		if !validPIN(pin) {
			return reply("download-wrong")
		}
		scope := visitorScope(r.AddrKey)
		allowed, err := reserveAttempt(p.Gallery, "pin", scope)
		if err != nil {
			return reply("download-error")
		}
		if !allowed {
			return reply("download-wait")
		}
		if !checkSecret(*g.PINHash, pin) {
			return reply("download-wrong")
		}
		_ = refundAttempt(p.Gallery, "pin", scope)
	}
	if kind == whatFile {
		return serveSingle(p, g, form.Get("file"), size, reply)
	}
	if kind == whatSet {
		set = key // the page returns to the set it was asked for
	}
	return serveBundle(p, g, bundleAsk{kind: kind, key: key, size: size, web: form.Get("size") == "web"}, reply)
}

// bundleAsk is one bundle request after the checks.
type bundleAsk struct {
	kind, key, size string
	web             bool
}

// sizeWord is the size as the parts view names it.
func (a bundleAsk) sizeWord() string {
	if a.web {
		return "web"
	}
	return "full"
}

// cleanFilename drops the characters media.sign and media.bundle refuse (path separators, quotes, control
// characters) and trims the rest.
func cleanFilename(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == '"' || unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}

// bundleName is the ZIP name: the title, what it holds and the size, without
// the characters media.bundle refuses, at most 180 runes (the host adds .zip
// and a part number).
func bundleName(title string, a bundleAsk) string {
	what := map[string]string{whatAll: "All", whatFavourites: "Favourites", whatSet: a.key}[a.kind]
	size := "Full size"
	if a.web {
		size = "Web"
	}
	title = cleanFilename(title)
	if title == "" {
		title = "Gallery"
	}
	return capRunes(title+" - "+what+" - "+size, 180)
}

// serveBundle claims a place under the daily limit, mints the ZIP and sends
// the visitor to its link, or to the parts view when it spans several parts.
// The claim comes first and is removed again on any failure after it.
func serveBundle(p picker, g *downloadGallery, a bundleAsk, reply func(view string) sdk.HTTPResponse) sdk.HTTPResponse {
	switch {
	case a.kind == whatAll && (g.Total == 0 || g.Total > maxBundleIDs): // a large gallery offers its sets instead
		return reply("download-off")
	case a.kind == whatFavourites && (g.Favourites == 0 || g.Favourites > maxBundleIDs):
		return reply("download-off")
	}
	limit := loadSettings().DownloadsPerDay
	at := now().UTC()
	cut := at.Add(-24 * time.Hour).Format(time.RFC3339)
	var claim *struct {
		ID int64 `json:"id"`
	}
	if err := dbJSON(sqlBundleClaim, &claim, p.Gallery, p.Visitor, a.kind, a.key, a.size, cut, limit); err != nil {
		return reply("download-error")
	}
	if claim == nil {
		var secs int64
		if err := dbJSON(sqlBundleWait, &secs, p.Visitor, cut, at.Format(time.RFC3339), limit); err != nil {
			return reply("download-error")
		}
		return reply("download-limit-" + strconv.FormatInt(max(1, (secs+3599)/3600), 10))
	}
	fail := func(view string) sdk.HTTPResponse {
		if err := dbExec(sqlBundleUnclaim, claim.ID); err != nil {
			warnLog("download claim not removed", err)
		}
		return reply(view)
	}
	var ids []string
	if err := dbJSON(sqlBundleIDs, &ids, p.Gallery, a.kind, p.Visitor, a.key); err != nil {
		return fail("download-error")
	}
	if len(ids) == 0 || len(ids) > maxBundleIDs {
		return fail("download-off")
	}
	var b sdk.MediaBundle
	args := sdk.MediaBundleArgs{IDs: ids, Size: a.size, Name: bundleName(g.Title, a), TTLSeconds: bundleTTL}
	if err := callHost(sdk.FnMediaBundle, args, &b); err != nil {
		warnLog("download bundle failed", err)
		return fail("download-error")
	}
	if len(b.Parts) == 0 {
		return fail("download-error")
	}
	var total int64
	for _, part := range b.Parts {
		total += part.Bytes
	}
	if err := dbExec(sqlBundleBytes, claim.ID, total); err != nil {
		warnLog("download size not stored", err)
	}
	if len(b.Parts) > 1 {
		return reply("download-parts-" + a.sizeWord() + "-" + a.kind)
	}
	path, ok := linkPath(b.Parts[0].URL)
	if !ok {
		return fail("download-error")
	}
	return p.reply(see303(path, nil))
}

// serveSingle logs and mints a one-file download of media id, as a download
// with the stored file name.
func serveSingle(p picker, g *downloadGallery, id, size string, reply func(view string) sdk.HTTPResponse) sdk.HTTPResponse {
	if !validFileID(id) {
		return reply("download-off")
	}
	var name *string
	if err := dbJSON(sqlDownloadFile, &name, p.Gallery, id, p.Visitor, g.Downloads == "favourites"); err != nil {
		return reply("download-error")
	}
	if name == nil {
		return reply("download-off")
	}
	if err := dbExec(sqlDownloadSingle, p.Gallery, p.Visitor, id, size); err != nil {
		warnLog("download log failed", err)
		return reply("download-error")
	}
	filename := capRunes(cleanFilename(*name), sdk.MaxMediaLinkFilename)
	if filename == "" {
		filename = "File"
	}
	var links []sdk.MediaLink
	args := sdk.MediaSignArgs{IDs: []string{id}, Size: size, TTLSeconds: linkTTL, Download: true, Filename: filename}
	if err := callHost(sdk.FnMediaSign, args, &links); err != nil {
		warnLog("download link failed", err)
		return reply("download-error")
	}
	if len(links) != 1 {
		return reply("download-error")
	}
	path, ok := linkPath(links[0].URL)
	if !ok {
		return reply("download-error")
	}
	return p.reply(see303(path, nil))
}

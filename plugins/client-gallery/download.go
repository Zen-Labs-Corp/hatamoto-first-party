package main

import (
	"net/http"
	"net/url"
	"strings"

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
const sqlDownloadGallery = `SELECT (SELECT jsonb_build_object('downloads', g.downloads, 'pin_hash', g.pin_hash,
  'counts', ` + sqlCounts + `, 'favourites', v.pick_count,
  'total', (SELECT count(*) FROM cg_files f WHERE f.gallery_id = g.id))
FROM cg_galleries g JOIN cg_visitors v ON v.id = $2::bigint AND v.gallery_id = g.id WHERE g.id = $1::bigint)`

// sqlDownloadFile answers the file name of media id $2 in gallery $1, or null
// when it is not a file of the gallery (or, with $4 true, not on visitor $3's list).
const sqlDownloadFile = `SELECT to_jsonb((SELECT f.filename FROM cg_files f
  WHERE f.gallery_id = $1::bigint AND f.media_id = $2::text
  AND (NOT $4::boolean OR EXISTS (SELECT 1 FROM cg_picks p WHERE p.visitor_id = $3::bigint AND p.media_id = f.media_id))))`

// sqlDownloadSingle logs one single file download. $1 gallery, $2 visitor, $3 media id, $4 size.
const sqlDownloadSingle = `INSERT INTO cg_downloads (gallery_id, visitor_id, media_id, bundle, what, size)
VALUES ($1::bigint, $2::bigint, $3::text, false, 'file', $4::text)`

// downloadGallery is the row sqlDownloadGallery answers.
type downloadGallery struct {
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
	reply := func(view string) sdk.HTTPResponse { return p.reply(back(view)) }

	size, ok := sizeOf(form.Get("size"))
	kind, _, okWhat := splitWhat(form.Get("what"))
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
	if kind != whatFile {
		return reply("download-error")
	}
	return serveSingle(p, g, form.Get("file"), size, reply)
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
	var links []sdk.MediaLink
	args := sdk.MediaSignArgs{IDs: []string{id}, Size: size, TTLSeconds: linkTTL, Download: true,
		Filename: capRunes(*name, sdk.MaxMediaLinkFilename)}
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

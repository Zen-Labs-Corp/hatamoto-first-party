package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	downloadAction = "/p/client-gallery/download/"

	textDLFileHint = "If it stops, start it again: it carries on."
	textDLHint     = "One ZIP. If it stops, start it again: it carries on."
	textDLBusy     = "If the download does not start, the site is busy. Try again in a minute."
	textDLOff      = "This download is not open for you."
	textDLError    = "The download could not be prepared. Try again in a minute."
	textDLPreview  = "This is a preview. Downloads work for visitors."
	textDLWrong    = "That PIN did not match. Try again."
	textDLWait     = "Too many tries. Wait 15 minutes and try again."
)

// sqlPartsIDs answers the media ids of a bundle (same order as sqlBundleIDs)
// when the visitor logged that bundle in the last 24 hours, else null. $1
// gallery, $2 visitor, $3 what, $4 set key (” = none), $5 media size, $6 window
// start (RFC 3339).
const sqlPartsIDs = `SELECT CASE WHEN EXISTS (SELECT 1 FROM cg_downloads d WHERE d.gallery_id = $1::bigint AND d.visitor_id = $2::bigint
    AND d.bundle AND d.what = $3::text AND COALESCE(d.set_key, '') = $4::text AND d.size = $5::text AND d.at > $6::timestamptz)
  THEN (SELECT COALESCE(jsonb_agg(x.media_id ORDER BY x.sp, x.pos), '[]'::jsonb) FROM (
    SELECT f.media_id, s.position AS sp, f.pos FROM cg_files f JOIN cg_sets s ON s.id = f.set_id
    WHERE f.gallery_id = $1::bigint AND CASE $3::text
      WHEN 'all' THEN true
      WHEN 'set' THEN s.set_key = $4::text
      WHEN 'favourites' THEN EXISTS (SELECT 1 FROM cg_picks p WHERE p.visitor_id = $2::bigint AND p.media_id = f.media_id)
      ELSE false END
    ORDER BY s.position, f.pos LIMIT 10001) x) END`

// canDownload reports whether the visitor may be offered a download: a mode
// other than none, no preview, and for favourites mode a list that counts.
func canDownload(g *pageGallery) bool {
	if g.Preview || g.PreviewLeft != nil {
		return false
	}
	switch g.Downloads {
	case "all":
		return true
	case "favourites":
		return g.Me == nil || g.Me.Counts
	}
	return false
}

// downloadContent builds the download view: the grid section with a download prop.
func downloadContent(g *pageGallery, code string, query map[string]string) map[string]any {
	cur := 0
	for i, s := range g.Sets {
		if s.Key == query["set"] {
			cur = i
		}
	}
	back := pageHref(code, "", nil)
	if query["set"] != "" && len(g.Sets) > 0 && g.Sets[cur].Key == query["set"] {
		back = pageHref(code, query["set"], nil)
	}
	dl := map[string]any{"action": downloadAction + code, "back": back}
	c := map[string]any{"title": g.Title, "download": dl}
	preview := g.Preview || g.PreviewLeft != nil
	if !canDownload(g) {
		dl["error"] = textDLOff
		if preview {
			dl["error"] = textDLPreview
		}
		return c
	}
	view := query["view"]
	if suffix, ok := strings.CutPrefix(view, "download-parts-"); ok {
		partsContent(dl, g, query, suffix)
		return c
	}
	dl["hint"], dl["busy"] = textDLHint, textDLBusy
	dl["sizes"] = []map[string]any{{"value": "web", "label": "Web size", "checked": true}, {"value": "full", "label": "Full size"}}
	dl["pin"] = g.HasPIN
	if msg := downloadError(view); msg != "" {
		dl["error"] = msg
	}
	if file := downloadFile(g, query, cur); file != nil {
		dl["file"] = file
		dl["hint"] = textDLFileHint
		return c
	}
	dl["modes"] = downloadModes(g)
	return c
}

// downloadError is the message a download-<suffix> view carries, else "".
func downloadError(view string) string {
	suffix, ok := strings.CutPrefix(view, "download-")
	if !ok {
		return ""
	}
	switch suffix {
	case "wrong":
		return textDLWrong
	case "wait":
		return textDLWait
	case "off":
		return textDLOff
	case "error":
		return textDLError
	case "preview":
		return textDLPreview
	}
	if h, ok := strings.CutPrefix(suffix, "limit-"); ok {
		if n, err := strconv.Atoi(h); err == nil && n >= 1 && n <= 24 {
			return fmt.Sprintf("You reached today's ZIP downloads. Try again in about %d hours.", n)
		}
	}
	return ""
}

// downloadFile is the single-file form prop when the file query key is a file of the
// current set that the mode lets the visitor download, else nil.
func downloadFile(g *pageGallery, query map[string]string, cur int) map[string]any {
	id := query["photo"]
	if id == "" || len(id) > maxFileIDLen || len(g.Sets) == 0 {
		return nil
	}
	set := g.Sets[cur]
	var f *fileAt
	if err := dbJSON(sqlFileAt, &f, set.ID, id, pickStateOf(g).Visitor); err != nil || f == nil {
		return nil
	}
	if g.Downloads != "all" && !f.Picked {
		return nil
	}
	return map[string]any{"id": id, "set": set.Key, "name": f.Name}
}

// downloadModes lists what the visitor can ask for. Above the bundle limit
// "All" is one choice per set.
func downloadModes(g *pageGallery) []map[string]any {
	n := 0
	if g.Me != nil {
		n = g.Me.Count
	}
	fav := map[string]any{"value": whatFavourites, "label": fmt.Sprintf("Favourites (%d)", n), "disabled": n == 0 || n > maxBundleIDs}
	if g.Downloads != "all" {
		fav["checked"] = n > 0
		return []map[string]any{fav}
	}
	var modes []map[string]any
	if g.Count <= maxBundleIDs {
		modes = append(modes, fav, map[string]any{"value": whatAll, "label": fmt.Sprintf("All %d", g.Count), "checked": true})
		return modes
	}
	modes = append(modes, fav)
	for i, s := range g.Sets {
		modes = append(modes, map[string]any{"value": whatSet + ":" + s.Key, "label": fmt.Sprintf("%s (%d)", s.Label, s.Files), "checked": i == 0})
	}
	return modes
}

// partsContent mints the parts of a bundle the visitor logged in the last 24
// hours and lists them as links. Anything else shows the error line.
func partsContent(dl map[string]any, g *pageGallery, query map[string]string, suffix string) {
	sizeWord, what, _ := strings.Cut(suffix, "-")
	size, okSize := sizeOf(sizeWord)
	if what == whatSet {
		what += ":" + query["set"]
	}
	kind, key, okWhat := splitWhat(what)
	if !okSize || !okWhat || kind == whatFile || !modeAllows(g.Downloads, g.Me == nil || g.Me.Counts, kind) {
		dl["error"] = textDLOff
		return
	}
	dl["error"] = textDLError
	if g.Me == nil {
		return
	}
	var ids []string
	since := now().UTC().Add(-24 * time.Hour).Format(time.RFC3339)
	if err := dbJSON(sqlPartsIDs, &ids, g.ID, g.Me.Visitor, kind, key, size, since); err != nil || len(ids) == 0 || len(ids) > maxBundleIDs {
		return
	}
	var b sdk.MediaBundle
	ask := bundleAsk{kind: kind, key: key, size: size, web: sizeWord == "web"}
	args := sdk.MediaBundleArgs{IDs: ids, Size: size, Name: bundleName(g.Title, ask), TTLSeconds: bundleTTL}
	if err := callHost(sdk.FnMediaBundle, args, &b); err != nil || len(b.Parts) == 0 {
		return
	}
	parts := make([]map[string]any, len(b.Parts))
	for i, part := range b.Parts {
		path, ok := linkPath(part.URL)
		if !ok {
			return
		}
		parts[i] = map[string]any{"href": path, "label": fmt.Sprintf("Part %d of %d", i+1, len(b.Parts)), "size": byteText(part.Bytes)}
	}
	delete(dl, "error")
	dl["parts"] = parts
	dl["hint"], dl["busy"] = textDLHint, textDLBusy
}

// byteText is a size for people: 2.1 GB, 340 MB, 12 KB.
func byteText(n int64) string {
	const k = 1000.0
	switch f := float64(n); {
	case f >= k*k*k:
		return fmt.Sprintf("%.1f GB", f/(k*k*k))
	case f >= k*k:
		return fmt.Sprintf("%.0f MB", f/(k*k))
	}
	return fmt.Sprintf("%.0f KB", float64(n)/k)
}

package main

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	sectionDoor  = "client_gallery_door"
	sectionGrid  = "client_gallery_grid"
	sectionFile  = "client_gallery_photo"
	sectionFind  = "client_gallery_find"
	doorAction   = "/p/client-gallery/door/"
	findAction   = "/p/client-gallery/find"
	pickAction   = "/p/client-gallery/pick/"
	noteAction   = "/p/client-gallery/note/"
	tilesPerPage = 120
	linkTTL      = 3600 // seconds a signed file link lives

	textWrong    = "That did not match. Try again."
	textWait     = "Too many tries. Wait 15 minutes and try again."
	textNoFiles  = "These files cannot be shown right now."
	dateLayout   = "2 January 2006"
	maxFileIDLen = 100
)

// sqlPageGallery reads everything a gallery page needs in one query. $1 code,
// $2 today (UTC), $3 sha256 of the session cookie (” = none), $4 sha256 of the
// preview token (” = none). It answers a null cell for an unknown code. session is
// true for a live session with the gallery's current password version;
// preview is true when that session is an owner preview; me is the session's
// visitor (id, list size, whether the list counts, see sqlCounts), null before
// its first pick; sent is the latest send of the gallery; preview_left is the
// seconds left of a live owner preview row, else null.
const sqlPageGallery = `SELECT (SELECT jsonb_build_object('id', g.id, 'title', g.title,
  'date', to_char(g.gallery_date, 'YYYY-MM-DD'), 'access', g.access,
  'closes_on', to_char(g.closes_on, 'YYYY-MM-DD'),
  'closed', g.closed_at IS NOT NULL OR (g.closes_on IS NOT NULL AND g.closes_on < $2::date),
  'cover', g.cover_media_id, 'message', g.message, 'pick_limit', g.pick_limit,
  'picks_open', g.picks_open, 'downloads', g.downloads, 'has_pin', g.pin_hash IS NOT NULL, 'client_list', g.access IN ('email','both') AND g.client_email <> '',
  'count', (SELECT count(*) FROM cg_files f WHERE f.gallery_id = g.id),
  'sets', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', s.id, 'key', s.set_key, 'label', s.label,
    'files', (SELECT count(*) FROM cg_files c WHERE c.set_id = s.id)) ORDER BY s.position)
    FROM cg_sets s WHERE s.gallery_id = g.id), '[]'::jsonb),
  'session', EXISTS (SELECT 1 FROM cg_sessions x WHERE x.gallery_id = g.id AND x.token_hash = $3::text
    AND x.expires_at > now() AND x.password_version = g.password_version),
  'preview', EXISTS (SELECT 1 FROM cg_sessions x WHERE x.gallery_id = g.id AND x.token_hash = $3::text
    AND x.preview AND x.expires_at > now() AND x.password_version = g.password_version),
  'me', (SELECT jsonb_build_object('visitor', v.id, 'count', v.pick_count, 'counts', ` + sqlCounts + `)
    FROM cg_sessions x JOIN cg_visitors v ON v.id = x.visitor_id
    WHERE x.gallery_id = g.id AND x.token_hash = $3::text AND NOT x.preview
    AND x.expires_at > now() AND x.password_version = g.password_version),
  'sent', (SELECT jsonb_build_object('at', to_char(s.sent_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
    'count', s.pick_count, 'visitor', s.visitor_id)
    FROM cg_sends s WHERE s.gallery_id = g.id ORDER BY s.sent_at DESC, s.id DESC LIMIT 1),
  'preview_left', (SELECT floor(extract(epoch FROM x.expires_at - now()))::int FROM cg_sessions x
    WHERE x.gallery_id = g.id AND x.token_hash = $4::text AND x.preview
    AND x.expires_at > now() AND x.password_version = g.password_version))
FROM cg_galleries g WHERE g.code = $1)`

// sqlFileAt reads one file of a set with its neighbours. $1 set id, $2 media
// id, $3 the visitor (0 = none) whose pick and note it also answers. It answers a null cell when the set holds no such file.
const sqlFileAt = `SELECT (SELECT jsonb_build_object('pos', f.pos, 'name', f.filename,
  'picked', EXISTS (SELECT 1 FROM cg_picks p WHERE p.visitor_id = $3::bigint AND p.media_id = f.media_id),
  'note', COALESCE((SELECT n.body FROM cg_notes n WHERE n.visitor_id = $3::bigint AND n.media_id = f.media_id), ''),
  'prev', (SELECT a.media_id FROM cg_files a WHERE a.set_id = f.set_id AND a.pos = f.pos - 1),
  'next', (SELECT b.media_id FROM cg_files b WHERE b.set_id = f.set_id AND b.pos = f.pos + 1),
  'total', (SELECT count(*) FROM cg_files t WHERE t.set_id = f.set_id))
FROM cg_files f WHERE f.set_id = $1::bigint AND f.media_id = $2::text)`

// sqlTilePage reads one tile page of a set. $1 set id, $2 first position, $3
// the visitor (0 = none) whose picks it flags.
const sqlTilePage = `SELECT jsonb_build_object('total', (SELECT count(*) FROM cg_files t WHERE t.set_id = $1::bigint),
  'files', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', r.media_id, 'name', r.filename,
      'picked', EXISTS (SELECT 1 FROM cg_picks p WHERE p.visitor_id = $3::bigint AND p.media_id = r.media_id)) ORDER BY r.pos)
    FROM (SELECT media_id, filename, pos FROM cg_files WHERE set_id = $1::bigint AND pos >= $2::int ORDER BY pos LIMIT 120) r), '[]'::jsonb))`

// pageGallery is the row sqlPageGallery answers.
type pageGallery struct {
	ID          int64     `json:"id"`
	Title       string    `json:"title"`
	Date        *string   `json:"date"`
	Access      string    `json:"access"`
	ClosesOn    *string   `json:"closes_on"`
	Closed      bool      `json:"closed"`
	Cover       *string   `json:"cover"`
	Message     string    `json:"message"`
	Count       int       `json:"count"`
	Sets        []pageSet `json:"sets"`
	Session     bool      `json:"session"`
	PreviewLeft *int      `json:"preview_left"`
	PickLimit   int       `json:"pick_limit"`
	PicksOpen   bool      `json:"picks_open"`
	Downloads   string    `json:"downloads"`
	HasPIN      bool      `json:"has_pin"`
	ClientList  bool      `json:"client_list"`
	Preview     bool      `json:"preview"`
	Me          *struct {
		Visitor int64 `json:"visitor"`
		Count   int   `json:"count"`
		Counts  bool  `json:"counts"`
	} `json:"me"`
	Sent *struct {
		At      string `json:"at"`
		Count   int    `json:"count"`
		Visitor int64  `json:"visitor"`
	} `json:"sent"`
}

type pageSet struct {
	ID    int64  `json:"id"`
	Key   string `json:"key"`
	Label string `json:"label"`
	Files int    `json:"files"`
}

// galleryPage answers /g/<code>: the closed notice, the door, a single file or
// a tile page. It never shows a file without a session, a preview or link mode.
func galleryPage(p sdk.PageContext) sdk.PageContext {
	code := pageCode(p)
	if code == "" {
		return p
	}
	var g *pageGallery
	cookie, previewTok := p.Cookies["s"], p.Query["preview"]
	if err := dbJSON(sqlPageGallery, &g, code, today(), hashIfToken(cookie), hashIfToken(previewTok)); err != nil {
		return failPage(p)
	}
	if g == nil {
		return p
	}
	var out sdk.PageContext
	view := p.Query["view"]
	switch {
	case strings.HasPrefix(view, viewUnsubPrefix) && tokenShape.MatchString(view[len(viewUnsubPrefix):]):
		out = appendBlock(p, sectionDoor, map[string]any{"title": g.Title, "notice": textUnsubAsk, "unsubscribe_action": unsubAction + view[len(viewUnsubPrefix):]})
	case view == viewUnsubscribed:
		out = appendBlock(p, sectionDoor, map[string]any{"title": g.Title, "notice": textUnsubDone})
	case g.Closed:
		out = appendBlock(p, sectionGrid, map[string]any{"title": g.Title, "closed": true})
	case g.Access != "link" && !g.Session && g.PreviewLeft == nil:
		out = appendBlock(p, sectionDoor, doorContent(g, code, p.Query["view"]))
	default:
		typ, content := insideContent(g, code, p.Query)
		out = appendBlock(p, typ, content)
	}
	if !g.Closed && g.PreviewLeft != nil && *g.PreviewLeft > 0 && tokenShape.MatchString(previewTok) {
		out.SetCookies = append(out.SetCookies, sdk.SetCookie{Name: "s", Value: previewTok, MaxAge: *g.PreviewLeft})
	}
	return out
}

// pageCode is the gallery code of the page: the entry slug, else the last path segment.
func pageCode(p sdk.PageContext) string {
	code := ""
	if p.Entity != nil {
		code = p.Entity.Slug
	}
	if code == "" {
		code = p.Path[strings.LastIndex(p.Path, "/")+1:]
	}
	if !codeShape.MatchString(code) {
		return ""
	}
	return code
}

// hashIfToken is the hash of a well-formed token, else "" (which matches no row).
func hashIfToken(tok string) string {
	if !tokenShape.MatchString(tok) {
		return ""
	}
	return tokenHash(tok)
}

// longDate formats a YYYY-MM-DD date for the door; "" when absent or malformed.
func longDate(d *string) string {
	if d == nil {
		return ""
	}
	t, err := time.Parse("2006-01-02", *d)
	if err != nil {
		return ""
	}
	return t.Format(dateLayout)
}

// doorContent is the door block: title, date, count, the form for the access mode and the message of view.
func doorContent(g *pageGallery, code, view string) map[string]any {
	c := map[string]any{
		"title": g.Title, "date": longDate(g.Date), "count": g.Count, "closes": longDate(g.ClosesOn),
		"mode": g.Access, "password": g.Access == "password" || g.Access == "both",
		"email": g.Access == "email" || g.Access == "both", "action": doorAction + code,
	}
	switch view {
	case "wrong":
		c["error"] = textWrong
	case "wait":
		c["wait"] = textWait
	}
	return c
}

// pageHref builds a gallery link: the set key when given and the extra query.
func pageHref(code, set string, extra url.Values) string {
	q := url.Values{}
	if set != "" {
		q.Set("set", set)
	}
	for k, v := range extra {
		q[k] = v
	}
	href := "/g/" + code
	if len(q) > 0 {
		href += "?" + q.Encode()
	}
	return href
}

// pickState is what the page knows about the visitor's list.
type pickState struct {
	Visitor      int64 // 0 before the first pick
	Count, Limit int   // Limit is 0 when the list is not counted against a limit
	CanPick      bool
	Preview      bool
}

// pickStateOf derives the list state of the visitor behind g. Preview
// sessions never pick; a closed gallery never reaches the content builders.
func pickStateOf(g *pageGallery) pickState {
	s := pickState{Preview: g.Preview || g.PreviewLeft != nil}
	counts := true
	if g.Me != nil {
		s.Visitor, s.Count, counts = g.Me.Visitor, g.Me.Count, g.Me.Counts
	}
	if counts {
		s.Limit = g.PickLimit
	}
	s.CanPick = !g.Closed && g.PicksOpen && !s.Preview && (g.Session || g.Access == "link")
	return s
}

// full reports whether one more pick would pass the limit.
func (s pickState) full(picked bool) bool { return !picked && s.Limit > 0 && s.Count >= s.Limit }

// addPickProps adds the list props shared by the grid and the file page.
func (s pickState) addPickProps(c map[string]any, code string) {
	c["can_pick"] = s.CanPick
	c["count"] = s.Count
	if s.Limit > 0 {
		c["limit"] = s.Limit
		c["full"] = s.full(false)
	}
	if !s.Preview {
		c["pick_action"] = pickAction + code
		c["favourites_href"] = pageHref(code, "", url.Values{"view": {"favourites"}})
		c["send_href"] = pageHref(code, "", url.Values{"view": {"send"}})
	}
}

// insideContent builds the single file page or the tile page for a visitor who is in.
func insideContent(g *pageGallery, code string, query map[string]string) (string, map[string]any) {
	if view := query["view"]; view == "favourites" || view == "send" {
		return sectionPicks, picksContent(g, code, view)
	}
	if v := query["view"]; v == "download" || strings.HasPrefix(v, "download-") {
		return sectionGrid, downloadContent(g, code, query)
	}
	cur := 0
	for i, s := range g.Sets {
		if s.Key == query["set"] {
			cur = i
		}
	}
	c := map[string]any{"title": g.Title}
	if g.Message != "" {
		c["message"] = g.Message
	}
	if len(g.Sets) > 1 {
		tabs := make([]map[string]any, len(g.Sets))
		for i, s := range g.Sets {
			tabs[i] = map[string]any{"key": s.Key, "label": s.Label, "href": pageHref(code, s.Key, nil), "current": i == cur}
		}
		c["sets"] = tabs
	}
	if len(g.Sets) == 0 {
		return sectionGrid, c
	}
	set := g.Sets[cur]
	ps := pickStateOf(g)
	ps.addPickProps(c, code)
	c["set_key"] = set.Key
	if canDownload(g) {
		c["download_href"] = pageHref(code, set.Key, url.Values{"view": {"download"}})
	}
	if id := query["photo"]; id != "" && len(id) <= maxFileIDLen {
		typ, fc, err := filePage(g, code, set, id)
		if err == nil && fc != nil {
			return typ, fc
		}
		if err != nil {
			c["error"] = textNoFiles
			return sectionGrid, c
		}
	}
	if err := fillTiles(c, g, code, set, query); err != nil {
		delete(c, "tiles")
		delete(c, "cover")
		delete(c, "more_href")
		c["error"] = textNoFiles
	}
	return sectionGrid, c
}

// fileAt is the row sqlFileAt answers.
type fileAt struct {
	Pos    int     `json:"pos"`
	Name   string  `json:"name"`
	Prev   *string `json:"prev"`
	Next   *string `json:"next"`
	Total  int     `json:"total"`
	Picked bool    `json:"picked"`
	Note   string  `json:"note"`
}

// filePage builds the single file section: one media.sign call for the large
// size. The content is nil when the set holds no such file.
func filePage(g *pageGallery, code string, set pageSet, id string) (string, map[string]any, error) {
	var f *fileAt
	ps := pickStateOf(g)
	if err := dbJSON(sqlFileAt, &f, set.ID, id, ps.Visitor); err != nil {
		return "", nil, err
	}
	if f == nil {
		return "", nil, nil
	}
	links, err := signLinks([]string{id}, sdk.MediaSizeLarge)
	if err != nil {
		return "", nil, err
	}
	back := url.Values(nil)
	if n := f.Pos/tilesPerPage + 1; n > 1 {
		back = url.Values{"view": {strconv.Itoa(n)}}
	}
	c := map[string]any{
		"title": g.Title, "set_label": set.Label, "index": f.Pos + 1, "total": f.Total, "name": f.Name,
		"src": links[id], "back_href": pageHref(code, set.Key, back), "id": id, "set_key": set.Key,
	}
	ps.addPickProps(c, code)
	if canDownload(g) && (g.Downloads == "all" || f.Picked) {
		c["download_href"] = pageHref(code, set.Key, url.Values{"view": {"download"}, "photo": {id}})
	}
	c["picked"] = f.Picked
	c["full"] = ps.full(f.Picked)
	if !ps.Preview {
		c["note"] = f.Note
		c["note_action"] = noteAction + code
	}
	if f.Prev != nil {
		c["prev_href"] = pageHref(code, set.Key, url.Values{"photo": {*f.Prev}})
	}
	if f.Next != nil {
		c["next_href"] = pageHref(code, set.Key, url.Values{"photo": {*f.Next}})
	}
	return sectionFile, c, nil
}

// tilePage is the row sqlTilePage answers.
type tilePage struct {
	Total int `json:"total"`
	Files []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Picked bool   `json:"picked"`
	} `json:"files"`
}

// fillTiles adds one tile page (one media.sign call, thumbnail size) and, on
// the first screen, the cover (a second call, large size) to c.
func fillTiles(c map[string]any, g *pageGallery, code string, set pageSet, query map[string]string) error {
	n := 1
	if v, err := strconv.Atoi(query["view"]); err == nil && v >= 2 && v <= 100000 {
		n = v
	}
	offset := (n - 1) * tilesPerPage
	var page tilePage
	if err := dbJSON(sqlTilePage, &page, set.ID, offset, pickStateOf(g).Visitor); err != nil {
		return err
	}
	explicitSet := ""
	if query["set"] == set.Key {
		explicitSet = set.Key
	}
	if len(page.Files) > 0 {
		ids := make([]string, len(page.Files))
		for i, f := range page.Files {
			ids[i] = f.ID
		}
		links, err := signLinks(ids, sdk.MediaSizeThumbnail)
		if err != nil {
			return err
		}
		ps := pickStateOf(g)
		tiles := make([]map[string]any, len(page.Files))
		for i, f := range page.Files {
			tiles[i] = map[string]any{"id": f.ID, "anchor": fileAnchor(f.ID), "thumb": links[f.ID], "name": f.Name, "picked": f.Picked,
				"full": ps.full(f.Picked), "href": pageHref(code, set.Key, url.Values{"photo": {f.ID}})}
		}
		c["tiles"] = tiles
	}
	if n > 1 {
		c["page"] = n
	}
	if offset+tilesPerPage < page.Total {
		c["more_href"] = pageHref(code, explicitSet, url.Values{"view": {strconv.Itoa(n + 1)}})
	}
	if query["set"] == "" && n == 1 && g.Cover != nil && *g.Cover != "" {
		links, err := signLinks([]string{*g.Cover}, sdk.MediaSizeLarge)
		if err != nil {
			return err
		}
		c["cover"] = links[*g.Cover]
	}
	return nil
}

// signLinks mints expiring links for ids at one size. Every id must come back
// with a URL, else the whole call is an error (no half page).
func signLinks(ids []string, size string) (map[string]string, error) {
	var res []sdk.MediaLink
	if err := callHost(sdk.FnMediaSign, sdk.MediaSignArgs{IDs: ids, Size: size, TTLSeconds: linkTTL}, &res); err != nil {
		return nil, err
	}
	links := make(map[string]string, len(res))
	for _, l := range res {
		links[l.ID] = l.URL
	}
	for _, id := range ids {
		if links[id] == "" {
			return nil, errors.New("media.sign returned no link")
		}
	}
	return links, nil
}

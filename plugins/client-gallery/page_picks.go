package main

import (
	"errors"
	"fmt"
	"net/url"
	"time"

	"hatamoto.dev/sdk"
)

const (
	sectionPicks = "client_gallery_picks"
	sendAction   = "/p/client-gallery/send/"

	textGuestList = "Only the client's list can be sent. Your favourites stay here for you."
	textEmptyList = "Pick at least one file first."
	textPreview   = "This is a preview. Nothing is saved."
	textSentOther = "These picks were sent from another device. Changes now need the gallery owner to reopen them."
)

// sqlPickedTiles reads the files a visitor picked, by set position and file
// position, first 120. $1 gallery id, $2 visitor id.
const sqlPickedTiles = `SELECT jsonb_build_object('files', COALESCE((SELECT jsonb_agg(jsonb_build_object(
    'id', r.media_id, 'name', r.filename, 'set', r.set_key) ORDER BY r.position, r.pos)
  FROM (SELECT f.media_id, f.filename, f.pos, s.set_key, s.position
    FROM cg_picks p JOIN cg_files f ON f.gallery_id = p.gallery_id AND f.media_id = p.media_id
    JOIN cg_sets s ON s.id = f.set_id
    WHERE p.gallery_id = $1::bigint AND p.visitor_id = $2::bigint
    ORDER BY s.position, f.pos LIMIT 120) r), '[]'::jsonb))`

// pickedTiles is the row sqlPickedTiles answers.
type pickedTiles struct {
	Files []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Set  string `json:"set"`
	} `json:"files"`
}

// sentAtText formats the RFC 3339 time of a send for the page; "" when malformed.
func sentAtText(at string) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return ""
	}
	return t.UTC().Format(dateLayout + ", 15:04 UTC")
}

// picksStatus is the line under the counter: what happened to the list or what is left.
func picksStatus(g *pageGallery, s pickState) string {
	counts := g.Me == nil || g.Me.Counts
	switch {
	case s.Preview:
		return textPreview
	case !g.PicksOpen && g.Sent != nil && g.Me != nil && g.Sent.Visitor == g.Me.Visitor:
		return fmt.Sprintf("Sent. Your %d picks are in. You can still look, but changes now need the gallery owner to reopen them.", g.Sent.Count)
	case !g.PicksOpen:
		return textSentOther
	case !counts:
		return textGuestList
	case s.Count == 0:
		return textEmptyList
	case s.Limit > 0:
		return fmt.Sprintf("%d files chosen, %d left in your package.", s.Count, max(s.Limit-s.Count, 0))
	}
	return fmt.Sprintf("%d files chosen.", s.Count)
}

// picksContent builds the favourites or send view: the counter, the status, the
// send form and, for favourites, the picked files as tiles (one db call, one
// media.sign call). A failure leaves the view without tiles and shows the notice.
func picksContent(g *pageGallery, code, view string) map[string]any {
	s := pickStateOf(g)
	counts := g.Me == nil || g.Me.Counts
	c := map[string]any{
		"view": view, "title": g.Title, "count": s.Count, "back_href": pageHref(code, "", nil),
		"can_pick": s.CanPick, "pick_action": pickAction + code, "action": sendAction + code,
		"favourites_href": pageHref(code, "", url.Values{"view": {"favourites"}}),
		"send_href":       pageHref(code, "", url.Values{"view": {"send"}}),
		"can_send":        s.CanPick && counts && s.Count > 0, "message": picksStatus(g, s),
		"sent": !g.PicksOpen && g.Sent != nil,
	}
	if s.Limit > 0 {
		c["limit"] = s.Limit
		c["left"] = max(s.Limit-s.Count, 0)
	}
	if g.Sent != nil {
		c["sent_at"] = sentAtText(g.Sent.At)
	}
	if view != "favourites" || s.Visitor == 0 {
		return c
	}
	var list pickedTiles
	if err := dbJSON(sqlPickedTiles, &list, g.ID, s.Visitor); err != nil {
		c["error"] = textNoFiles
		return c
	}
	if len(list.Files) == 0 {
		return c
	}
	ids := make([]string, len(list.Files))
	for i, f := range list.Files {
		ids[i] = f.ID
	}
	links, err := signPicked(ids, sdk.MediaSizeThumbnail)
	if err != nil {
		c["error"] = textNoFiles
		return c
	}
	tiles := make([]map[string]any, 0, len(list.Files))
	for _, f := range list.Files {
		if links[f.ID] == "" {
			continue
		}
		tiles = append(tiles, map[string]any{"id": f.ID, "anchor": fileAnchor(f.ID), "thumb": links[f.ID], "name": f.Name,
			"set": f.Set, "picked": true, "near": "", "href": pageHref(code, f.Set, url.Values{"photo": {f.ID}})})
	}
	// near is the tile that takes the focus when this one leaves the list.
	for i := range tiles {
		switch {
		case i+1 < len(tiles):
			tiles[i]["near"] = tiles[i+1]["id"]
		case i > 0:
			tiles[i]["near"] = tiles[i-1]["id"]
		}
	}
	if len(tiles) > 0 {
		c["tiles"] = tiles
	}
	return c
}

// signPicked signs ids at size; when the batch fails it signs each id alone and
// skips the ids the host refuses (moved or deleted files). Any other failure is
// an error, so an outage makes no per-id calls.
func signPicked(ids []string, size string) (map[string]string, error) {
	links, err := signLinks(ids, size)
	if err == nil || !skippable(err) {
		return links, err
	}
	links = make(map[string]string, len(ids))
	for _, id := range ids {
		one, err := signLinks([]string{id}, size)
		if err != nil {
			if skippable(err) {
				continue
			}
			return nil, err
		}
		links[id] = one[id]
	}
	return links, nil
}

// skippable reports a per-file refusal by the host.
func skippable(err error) bool {
	var he *sdk.HostError
	return errors.As(err, &he) && (he.Code == sdk.ErrInvalidArgument || he.Code == sdk.ErrNotFound)
}

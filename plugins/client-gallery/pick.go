package main

import (
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"hatamoto.dev/sdk"
)

// sqlOpenGallery is the CTE every list write starts with: the gallery row,
// locked FOR SHARE, only while its picks are open and it is not closed. A send
// takes the same row FOR UPDATE, so a write either finishes before the send or
// finds the picks shut. It needs $1 gallery id and $4 today (UTC).
const sqlOpenGallery = `g AS (SELECT id, pick_limit, access, client_email FROM cg_galleries
  WHERE id = $1::bigint AND picks_open AND closed_at IS NULL AND (closes_on IS NULL OR closes_on >= $4::date) FOR SHARE)`

// sqlFileInGallery is true when media id $3 is a file of gallery g.
const sqlFileInGallery = `EXISTS (SELECT 1 FROM cg_files f WHERE f.gallery_id = g.id AND f.media_id = $3::text)`

// sqlPick adds a file to a visitor's list. $1 gallery id, $2 visitor id, $3
// media id, $4 today. The limit is not counted here: the visitor row holds the
// list size and its cap, and the cg_visitors_pick_cap CHECK aborts the whole
// statement, insert included, when the size would pass the cap. Concurrent
// picks of one list queue on that row and the CHECK sees the newest size.
// A repeated pick inserts nothing and moves no counter. cap is the gallery
// limit for the list that counts, else 0 (no limit).
const sqlPick = `WITH ` + sqlOpenGallery + `,
  v AS (SELECT v.id, CASE WHEN ` + sqlCounts + ` THEN g.pick_limit ELSE 0 END AS cap
    FROM cg_visitors v, g WHERE v.id = $2::bigint AND v.gallery_id = g.id),
  ins AS (INSERT INTO cg_picks (gallery_id, visitor_id, media_id)
    SELECT g.id, v.id, $3::text FROM g, v WHERE ` + sqlFileInGallery + `
    ON CONFLICT DO NOTHING RETURNING visitor_id),
  bump AS (UPDATE cg_visitors x SET pick_count = x.pick_count + 1, pick_cap = v.cap
    FROM ins, v WHERE x.id = ins.visitor_id RETURNING x.pick_count)
SELECT jsonb_build_object('open', EXISTS (SELECT 1 FROM g), 'changed', EXISTS (SELECT 1 FROM bump),
  'count', COALESCE((SELECT pick_count FROM bump), (SELECT pick_count FROM cg_visitors WHERE id = $2::bigint)))`

// sqlUnpick removes a file from a visitor's list. Same parameters as sqlPick.
// It only ever touches the given visitor's row, and a repeated removal moves
// no counter.
const sqlUnpick = `WITH ` + sqlOpenGallery + `,
  del AS (DELETE FROM cg_picks WHERE gallery_id = $1::bigint AND visitor_id = $2::bigint AND media_id = $3::text
    AND EXISTS (SELECT 1 FROM g) RETURNING visitor_id),
  shrunk AS (UPDATE cg_visitors x SET pick_count = x.pick_count - 1
    FROM del WHERE x.id = del.visitor_id RETURNING x.pick_count)
SELECT jsonb_build_object('open', EXISTS (SELECT 1 FROM g), 'changed', EXISTS (SELECT 1 FROM shrunk),
  'count', COALESCE((SELECT pick_count FROM shrunk), (SELECT pick_count FROM cg_visitors WHERE id = $2::bigint)))`

// sqlPickCount reads a list's size. $1 visitor id.
const sqlPickCount = `SELECT to_jsonb(pick_count) FROM cg_visitors WHERE id = $1::bigint`

// pickResult is what a pick or removal did. Shut means the gallery takes no
// list changes (closed, or sent and not reopened); Full that the limit refused
// the pick. Count is the list size after the call.
type pickResult struct {
	Changed, Full, Shut bool
	Count               int
}

// isFull reports whether err is the pick-limit CHECK: the host maps every
// Postgres error to invalid_argument "database: <message>" (no SQLSTATE).
func isFull(err error) bool {
	var he *sdk.HostError
	return errors.As(err, &he) && he.Code == sdk.ErrInvalidArgument && strings.Contains(he.Message, "cg_visitors_pick_cap")
}

// pickFile adds file id to the list of p (on) or removes it.
func pickFile(p picker, id string, on bool) (pickResult, error) {
	q := sqlUnpick
	if on {
		q = sqlPick
	}
	var row struct {
		Open    bool `json:"open"`
		Changed bool `json:"changed"`
		Count   int  `json:"count"`
	}
	err := dbJSON(q, &row, p.Gallery, p.Visitor, id, today())
	if on && isFull(err) {
		res := pickResult{Full: true}
		_ = dbJSON(sqlPickCount, &res.Count, p.Visitor)
		return res, nil
	}
	if err != nil {
		return pickResult{}, err
	}
	return pickResult{Changed: row.Changed, Shut: !row.Open, Count: row.Count}, nil
}

// setKeyShape is a set key as the plugin stores it.
var setKeyShape = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// validFileID reports whether id can be a media id: not empty, bounded, no control characters.
func validFileID(id string) bool {
	if id == "" || len(id) > maxFileIDLen {
		return false
	}
	return !strings.ContainsFunc(id, unicode.IsControl)
}

// anchorShape is what a file anchor may hold without escaping.
var anchorShape = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

// fileAnchor is the HTML id of a file's tile and the fragment a post returns to:
// "f-"+id for a plain id (media ids are UUIDs), else "h-"+hex of the id.
func fileAnchor(id string) string {
	if anchorShape.MatchString(id) {
		return "f-" + id
	}
	return "h-" + hex.EncodeToString([]byte(id))
}

// backTo is the page a list post returns to, built only from checked values:
// the file page (at=file), the tile page (at=grid, with its page number from
// 2, at the pressed tile), the favourites view (at the tile named by near, when
// valid), else the gallery's first page. A set key that does not match the
// stored shape is dropped.
func backTo(code string, form url.Values, id string) sdk.HTTPResponse {
	set := form.Get("set")
	if !setKeyShape.MatchString(set) {
		set = ""
	}
	home := "/g/" + code
	switch form.Get("at") {
	case "file":
		if validFileID(id) {
			return see303(home, withSet(set, url.Values{"photo": {id}}))
		}
	case "grid":
		extra := url.Values{}
		if n, err := strconv.Atoi(form.Get("page")); err == nil && n >= 2 && n <= 100000 {
			extra.Set("view", strconv.Itoa(n))
		}
		frag := ""
		if validFileID(id) {
			frag = fileAnchor(id)
		}
		return see303At(home, withSet(set, extra), frag)
	case "favourites":
		frag := ""
		if near := form.Get("near"); validFileID(near) {
			frag = fileAnchor(near)
		}
		return see303At(home, url.Values{"view": {"favourites"}}, frag)
	}
	return see303(home, nil)
}

// withSet adds the set key, when there is one, to q.
func withSet(set string, q url.Values) url.Values {
	if set != "" {
		q.Set("set", set)
	}
	return q
}

// servePick answers POST /pick/{code}: it adds or removes one file in the
// visitor's list and always redirects back. A refusal (full, closed, sent) is
// not reported in the address: the page shows it from the stored state.
func servePick(r sdk.HTTPRequest) sdk.HTTPResponse {
	code := r.PathValues["code"]
	if !codeShape.MatchString(code) {
		return plain(http.StatusNotFound, "not found")
	}
	form, status := parseForm(r)
	if status != 0 {
		return plain(status, "bad request")
	}
	id := form.Get("file")
	on := form.Get("on")
	if !validFileID(id) || (on != "0" && on != "1") {
		return see303("/g/"+code, nil)
	}
	p, refusal := resolvePicker(r, code)
	if refusal == refuseMissing {
		return plain(http.StatusNotFound, "not found")
	}
	if refusal != "" {
		return backTo(code, form, id)
	}
	_, _ = pickFile(p, id, on == "1")
	return p.reply(backTo(code, form, id))
}

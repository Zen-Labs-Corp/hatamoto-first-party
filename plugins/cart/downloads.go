package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// download is one file of a paid digital line, as orderDoc reads it.
type download struct {
	Pos     int       `json:"pos"`
	MediaID string    `json:"media_id"`
	Used    int       `json:"used"`
	Started bool      `json:"started"`
	MaxUses int       `json:"max_uses"`
	Until   time.Time `json:"until"`
}

// dlToken is the token in a download link: derived from the order token, the
// line and the file, so it is never stored (only its hash is). The minting SQL
// computes the same value.
func dlToken(orderToken string, pos int, mediaID string) string {
	sum := sha256.Sum256([]byte(dlTokenPrefix + orderToken + ":" + strconv.Itoa(pos) + ":" + mediaID))
	return hex.EncodeToString(sum[:16])
}

// dlHash is the token_hash of a download token.
func dlHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// consentText is the sentence that records the digital content consent.
func consentText(at time.Time) string {
	return "On " + receiptTime(at) + " you asked for the download to start now and agreed that you lose your right to withdraw once it starts."
}

// dayText is a day as the buyer reads it: "10 January", with the year when it
// is not the current one.
func dayText(t time.Time) string {
	t = t.UTC()
	if t.Year() != now().UTC().Year() {
		return t.Format("2 January 2006")
	}
	return t.Format("2 January")
}

// digitalLine reports whether the line at pos has download rows, that is a
// paid digital line.
func (o *orderView) digitalLine(pos int) bool {
	for _, d := range o.Downloads {
		if d.Pos == pos {
			return true
		}
	}
	return false
}

// downloadStarted reports whether any file of the line at pos was ever served,
// which an owner reset of the uses does not undo.
func (o *orderView) downloadStarted(pos int) bool {
	for _, d := range o.Downloads {
		if d.Pos == pos && d.Started {
			return true
		}
	}
	return false
}

// mediaItem is the part of a core media item (media.get, media.list) the plugin reads.
type mediaItem struct {
	ID        string          `json:"id"`
	Filename  string          `json:"filename"`
	MimeType  string          `json:"mime_type"`
	FileSize  int64           `json:"file_size"`
	PublicURL string          `json:"public_url"`
	Access    json.RawMessage `json:"access"`
}

// private reports an item with no public address that is not gated either (a
// gated item has no public_url but carries an access rule).
func (m mediaItem) private() bool {
	return m.PublicURL == "" && (len(m.Access) == 0 || string(m.Access) == "null")
}

const (
	// sqlDownloadFind reads a download by the hash of its token: the file and whether a click may be served now. $1
	// token hash, $2 now. A spent file is still served while its last counted
	// click is inside the link window, so a reload of the page that was just
	// opened works.
	sqlDownloadFind = `SELECT COALESCE((SELECT jsonb_build_object('media_id', d.media_id,
  'ok', o.anonymised_at IS NULL AND o.status NOT IN ('refunded', 'cancelled') AND d.until > $2::timestamptz
    AND (d.used < d.max_uses OR d.counted_at > $2::timestamptz - interval '600 seconds'))
  FROM downloads d JOIN orders o ON o.id = d.order_id WHERE d.token_hash = $1), 'null'::jsonb)`

	// sqlDownloadCount counts one click, after its link was signed. A use
	// counts only when the last counted click is older than the link window
	// (600 seconds); inside the window the click is served without a count. The
	// row is locked first, so ten clicks at once count once, and the CHECK
	// used <= max_uses is the backstop. It answers null when the row may not
	// be served any more. $1 token hash, $2 now.
	sqlDownloadCount = `WITH cur AS (
  SELECT d.id, d.used FROM downloads d JOIN orders o ON o.id = d.order_id
  WHERE d.token_hash = $1 AND o.anonymised_at IS NULL AND o.status NOT IN ('refunded', 'cancelled') FOR UPDATE OF d
), u AS (
  UPDATE downloads d SET
    used = d.used + CASE WHEN d.counted_at IS NULL OR d.counted_at <= $2::timestamptz - interval '600 seconds' THEN 1 ELSE 0 END,
    counted_at = CASE WHEN d.counted_at IS NULL OR d.counted_at <= $2::timestamptz - interval '600 seconds' THEN $2::timestamptz ELSE d.counted_at END,
    started_at = COALESCE(d.started_at, $2::timestamptz)
  FROM cur WHERE d.id = cur.id AND d.until > $2::timestamptz
    AND (d.used < d.max_uses OR d.counted_at > $2::timestamptz - interval '600 seconds')
  RETURNING jsonb_build_object('counted', d.used > cur.used, 'used', d.used, 'max', d.max_uses) AS r
)
SELECT COALESCE((SELECT r FROM u), 'null'::jsonb)`
)

// downloadFound is what sqlDownloadFind answers.
type downloadFound struct {
	MediaID string `json:"media_id"`
	OK      bool   `json:"ok"`
}

// downloadCounted is what sqlDownloadCount answers.
type downloadCounted struct {
	Counted bool `json:"counted"`
	Used    int  `json:"used"`
	Max     int  `json:"max"`
}

// downloadRoute answers GET /dl/{id}: the file's signed link behind a counted
// click. The token is the secret of the link and is never logged. A malformed
// or unknown token is a plain 404; a file that is spent, expired or revoked,
// answers a plain page, and so does a failed signing. The answer never carries
// the order token: a download link is shared far more often than an order page,
// and the order token opens the order and its withdrawal form.
// The signing comes first and the count after it, so a failed signing never
// burns a use.
func downloadRoute(r sdk.HTTPRequest) (resp sdk.HTTPResponse) {
	defer func() {
		if recover() != nil {
			resp = plain(500, "Something went wrong")
		}
	}()
	tok := r.PathValues["id"]
	if tok == "" {
		tok = strings.TrimPrefix(r.Path, dlPathPrefix)
	}
	if !tokenRe.MatchString(tok) {
		return plain(404, "Not found")
	}
	hash := dlHash(tok)
	var found *downloadFound
	if err := dbJSON(sqlDownloadFind, &found, hash, stamp(now())); err != nil {
		warnCode("download", err)
		return plain(503, "Try again in a moment")
	}
	if found == nil {
		return plain(404, "Not found")
	}
	if !found.OK {
		return dlGone()
	}
	var links []sdk.MediaLink
	args := sdk.MediaSignArgs{IDs: []string{found.MediaID}, Size: sdk.MediaSizeOriginal, TTLSeconds: dlLinkTTL, Download: true, Filename: downloadName(found.MediaID)}
	if err := callHost(sdk.FnMediaSign, args, &links); err != nil || len(links) != 1 {
		warnCode("media_sign", err)
		return plain(503, dlTryLater)
	}
	loc, ok := mediaPath(links[0].URL)
	if !ok {
		warnCode("media_link", nil)
		return plain(503, dlTryLater)
	}
	var counted *downloadCounted
	if err := dbJSON(sqlDownloadCount, &counted, hash, stamp(now())); err != nil {
		warnCode("download", err)
		return plain(503, dlTryLater)
	}
	if counted == nil {
		return dlGone()
	}
	return see303(loc)
}

const (
	dlTryLater = "The download is not available right now. Try again in a moment, or open your order page from your email."
	dlSpent    = "This download is used up or has expired. Open your order page from your email."
)

// dlGone answers a link that may not be served any more.
func dlGone() sdk.HTTPResponse { return plain(410, dlSpent) }

// downloadName is the file name the buyer's browser saves the file as: the
// library's name for it when that is a plain one, else none (core then names
// the file itself).
func downloadName(mediaID string) string {
	var it mediaItem
	if err := callHost(sdk.FnMediaGet, map[string]any{"id": mediaID}, &it); err != nil {
		return ""
	}
	n := utf8.RuneCountInString(it.Filename)
	if n < 1 || n > 200 || strings.ContainsFunc(it.Filename, func(r rune) bool {
		return r == '/' || r == '\\' || r == '"' || unicode.IsControl(r)
	}) {
		return ""
	}
	return it.Filename
}

// mediaPath is the same-site path (and query) of a signed link, which core may
// return absolute. Only an address under /-/pm/ is accepted.
func mediaPath(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || !strings.HasPrefix(u.EscapedPath(), "/-/pm/") {
		return "", false
	}
	p := u.EscapedPath()
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	return p, true
}

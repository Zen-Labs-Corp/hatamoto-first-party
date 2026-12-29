package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// The feed is stored as fragments (podcast_items, one <item> each) and as the
// assembled document (podcast_feed, in parts of at most feedPartMax bytes
// under a generation number). A new build is written under generation+1 and
// becomes current when podcast_show.feed_gen is flipped, so a reader never
// sees half of a rebuild. The access level is always an argument: only the
// public level ever enters the document.
const (
	sqlPodcastShow = `SELECT to_jsonb(s) FROM podcast_show s WHERE s.id = 1`

	sqlPodcastItemUpsert = `INSERT INTO podcast_items (entity_id, version, fmt, guid, access_level, access_tiers, ` +
		`published_at, title, xml, esc_len, problems, seen_at, built_at) ` +
		`VALUES ($1::text, $2::bigint, $3::int, $4::text, $5::text, $6::jsonb, $7::timestamptz, $8::text, $9::text, ` +
		`$10::int, $11::jsonb, $12::timestamptz, $13::timestamptz) ` +
		`ON CONFLICT (entity_id) DO UPDATE SET version = excluded.version, fmt = excluded.fmt, guid = excluded.guid, ` +
		`access_level = excluded.access_level, access_tiers = excluded.access_tiers, published_at = excluded.published_at, ` +
		`title = excluded.title, xml = excluded.xml, esc_len = excluded.esc_len, problems = excluded.problems, seen_at = excluded.seen_at, ` +
		`built_at = excluded.built_at`
	sqlPodcastItemDelete = `DELETE FROM podcast_items WHERE entity_id = $1::text`

	// The JSON-escaped size of every fragment of one access level, newest
	// first, and one page of the fragments in the same order. Core measures
	// its 1 MiB result cap on the HTML-escaped JSON, so pages are cut on
	// these sizes, not on rows.
	sqlPodcastItemSizes = `SELECT coalesce(jsonb_agg(s.esc_len ORDER BY s.published_at DESC NULLS LAST, s.entity_id), '[]'::jsonb) FROM (` +
		`SELECT esc_len, published_at, entity_id FROM podcast_items WHERE access_level = $1::text ` +
		`ORDER BY published_at DESC NULLS LAST, entity_id LIMIT 5000) s`
	sqlPodcastItemsPage = `SELECT coalesce(jsonb_agg(p.xml ORDER BY p.published_at DESC NULLS LAST, p.entity_id), '[]'::jsonb) FROM (` +
		`SELECT xml, published_at, entity_id FROM podcast_items WHERE access_level = $1::text ` +
		`ORDER BY published_at DESC NULLS LAST, entity_id LIMIT $3::int OFFSET $2::int) p`

	// The private variants take the readable levels as a jsonb array ($1), so
	// the SQL text never names a level, and the member's tiers ($2); the page
	// takes the offset and length after them.
	sqlPodcastPrivateSizes = `SELECT coalesce(jsonb_agg(s.esc_len ORDER BY s.published_at DESC NULLS LAST, s.entity_id), '[]'::jsonb) FROM (` +
		`SELECT esc_len, published_at, entity_id FROM podcast_items WHERE ` + sqlPodcastPrivateWhere +
		` ORDER BY published_at DESC NULLS LAST, entity_id LIMIT 5000) s`
	sqlPodcastPrivatePage = `SELECT coalesce(jsonb_agg(p.xml ORDER BY p.published_at DESC NULLS LAST, p.entity_id), '[]'::jsonb) FROM (` +
		`SELECT xml, published_at, entity_id FROM podcast_items WHERE ` + sqlPodcastPrivateWhere +
		` ORDER BY published_at DESC NULLS LAST, entity_id LIMIT $4::int OFFSET $3::int) p`
	// What a private feed's content rests on, without reading any XML: how many
	// episodes the member's levels and tiers reach, their newest build and size.
	sqlPodcastPrivateStamp = `SELECT jsonb_build_object('n', count(*), 'built', max(built_at), 'size', coalesce(sum(esc_len), 0)) ` +
		`FROM podcast_items WHERE ` + sqlPodcastPrivateWhere
	sqlPodcastPrivateWhere = `(access_level IN (SELECT jsonb_array_elements_text($1::jsonb)) OR (access_level = 'tiers' AND EXISTS (` +
		`SELECT 1 FROM jsonb_array_elements_text(access_tiers) t(v) WHERE t.v IN (SELECT jsonb_array_elements_text($2::jsonb)))))`

	sqlPodcastSetGUID        = `UPDATE podcast_show SET podcast_guid = $1::text WHERE id = 1 AND podcast_guid = ''`
	sqlPodcastFeedInsertPart = `INSERT INTO podcast_feed (gen, part, body, etag, built_at) ` +
		`VALUES ($1::bigint, $2::int, $3::text, $4::text, $5::timestamptz)`
	// A build claims its number first, so two builds never share a generation.
	sqlPodcastClaimBuild = `WITH u AS (UPDATE podcast_show SET build_seq = build_seq + 1 WHERE id = 1 RETURNING build_seq) ` +
		`SELECT to_jsonb(u.build_seq) FROM u`
	// Only forward: a build that lost to a newer one flips nothing.
	sqlPodcastFlipGen = `UPDATE podcast_show SET feed_gen = $1::bigint WHERE id = 1 AND feed_gen < $1::bigint`
	// Never above the current generation: builds still writing keep their parts.
	sqlPodcastFeedDropOld = `DELETE FROM podcast_feed WHERE gen < (SELECT feed_gen FROM podcast_show WHERE id = 1)`

	// The current generation: [] when none is built yet or its parts are mixed.
	sqlPodcastFeedHead = `SELECT coalesce(jsonb_agg(jsonb_build_object('etag', h.etag, 'parts', h.parts)), '[]'::jsonb) FROM (` +
		`SELECT min(f.etag) AS etag, count(*) AS parts FROM podcast_feed f ` +
		`JOIN podcast_show s ON s.id = 1 AND f.gen = s.feed_gen GROUP BY f.gen HAVING count(DISTINCT f.etag) = 1) h`
	// One part of the current generation: [] when it was just replaced.
	sqlPodcastFeedPart = `SELECT coalesce(jsonb_agg(jsonb_build_object('body', f.body, 'etag', f.etag)), '[]'::jsonb) ` +
		`FROM podcast_feed f JOIN podcast_show s ON s.id = 1 AND f.gen = s.feed_gen WHERE f.part = $1::int`

	podcastPublic = "public"

	// Sizes are JSON-escaped sizes (see escLen), what core measures. The
	// route answer is a JSON document of at most 4 MiB, the feed is its body.
	feedMaxBytes = 3_900_000
	feedPartMax  = 512 << 10 // escaped; core's result cap is 1 MiB
	pageMax      = 512 << 10 // escaped bytes of fragments per page read
)

// escLen is the size of s as a JSON string after core's HTML-escaping
// marshal: quotes included, <, > and & cost 6 bytes.
func escLen(s string) int {
	n := 2
	for _, r := range s {
		n += runeEsc(r)
	}
	return n
}

func runeEsc(r rune) int {
	switch {
	case r == '"' || r == '\\' || r == '\n' || r == '\r' || r == '\t':
		return 2
	case r < 0x20 || r == '<' || r == '>' || r == '&' || r == 0x2028 || r == 0x2029:
		return 6
	case r == utf8.RuneError:
		return 6
	}
	return utf8.RuneLen(r)
}

// podcastShow is the single podcast_show row.
type podcastShow struct {
	ContentType        string  `json:"content_type"`
	Title              string  `json:"title"`
	Description        string  `json:"description"`
	Author             string  `json:"author"`
	OwnerName          string  `json:"owner_name"`
	OwnerEmail         string  `json:"owner_email"`
	Category           string  `json:"category"`
	Subcategory        string  `json:"subcategory"`
	Language           string  `json:"language"`
	Explicit           bool    `json:"explicit"`
	ShowType           string  `json:"show_type"`
	ArtworkURL         string  `json:"artwork_url"`
	FundingURL         string  `json:"funding_url"`
	FundingLabel       string  `json:"funding_label"`
	Locked             bool    `json:"locked"`
	NewFeedURL         string  `json:"new_feed_url"`
	AuthorField        string  `json:"author_field"`
	PodcastGUID        string  `json:"podcast_guid"`
	FeedGen            int64   `json:"feed_gen"`
	BuildSeq           int64   `json:"build_seq"`
	ReconcileCursor    string  `json:"reconcile_cursor"`
	ReconcileStartedAt *string `json:"reconcile_started_at"`
}

func loadShow() (podcastShow, error) {
	var s podcastShow
	err := dbJSON(sqlPodcastShow, &s)
	return s, err
}

// saveItem stores one built fragment; seen is the time the entry was read.
func saveItem(b builtItem, seen time.Time) error {
	tiers, problems := b.Tiers, b.Problems
	if tiers == nil {
		tiers = []string{}
	}
	if problems == nil {
		problems = []string{}
	}
	tiersJSON, _ := json.Marshal(tiers)
	problemsJSON, _ := json.Marshal(problems)
	var published any
	if !b.Published.IsZero() {
		published = timeArg(b.Published)
	}
	return dbExec(sqlPodcastItemUpsert, b.EntityID, b.Version, podcastFmt, truncRunes(b.GUID, 255), b.Level,
		string(tiersJSON), published, truncRunes(oneLine(b.Title), 512), b.XML, escLen(b.XML), string(problemsJSON), timeArg(seen), timeArg(now()))
}

// channelOf builds the channel head. origin is the site origin, "" when
// unknown (then the feed has no absolute link, self link or artwork).
func channelOf(s podcastShow, origin string) feedChannel {
	var info sdk.SiteInfo
	if err := callHost(sdk.FnSiteInfo, struct{}{}, &info); err != nil {
		logWarn("podcast: site info " + hostCode(err))
	}
	c := feedChannel{
		Title:       cmp.Or(s.Title, info.Title),
		Description: cmp.Or(s.Description, s.Title, info.Tagline, info.Title),
		Language:    cmp.Or(s.Language, info.Language),
		Author:      s.Author, OwnerName: s.OwnerName, OwnerEmail: s.OwnerEmail,
		Category: s.Category, Subcategory: s.Subcategory, Explicit: s.Explicit,
		ShowType: s.ShowType, FundingLabel: s.FundingLabel, Locked: s.Locked, GUID: s.PodcastGUID,
		Image:      siteURL(origin, s.ArtworkURL),
		FundingURL: siteURL(origin, s.FundingURL),
		NewFeedURL: siteURL(origin, s.NewFeedURL),
		Link:       origin,
	}
	if origin != "" {
		c.FeedURL = podcastFeedURL(origin)
	}
	return c
}

func podcastFeedURL(origin string) string { return origin + "/p/members/podcast.xml" }

// assembleFeed builds the document from the public fragments: the head, the
// items newest first (oldest first for a serial show) while the body stays
// under feedMaxBytes, the tail. left counts the items the cap left out.
func assembleFeed() (body, etag string, left int, err error) {
	show, err := loadShow()
	if err != nil {
		return "", "", 0, err
	}
	origin, _ := siteBase()
	var b strings.Builder
	writeHead(&b, channelOf(show, origin))
	kept, left, err := fitItems(escLen(b.String()+feedTail)-2, sqlPodcastItemSizes, sqlPodcastItemsPage, podcastPublic)
	if err != nil {
		return "", "", 0, err
	}
	if show.ShowType == "serial" {
		slices.Reverse(kept)
	}
	for _, x := range kept {
		b.WriteString(x)
	}
	b.WriteString(feedTail)
	body = stripPrivateAudio(b.String()) // the public feed never names a private file
	sum := sha256.Sum256([]byte(body))
	return body, `"` + hex.EncodeToString(sum[:])[:16] + `"`, left, nil
}

// fitItems reads the item sizes with sizesSQL and then the fragments with
// pageSQL (args, then the offset and the page length): the newest items that
// keep the document under feedMaxBytes, base being the escaped size of its head
// and tail without the surrounding quotes. The
// first item that does not fit ends the list; left counts those not kept.
func fitItems(base int, sizesSQL, pageSQL string, args ...any) (kept []string, left int, err error) {
	size := base
	var sizes []int
	if err := dbJSON(sizesSQL, &sizes, args...); err != nil {
		return nil, 0, err
	}
	fit := 0
	for _, n := range sizes {
		if size+n-2 > feedMaxBytes {
			break
		}
		size += n - 2
		fit++
	}
	left = len(sizes) - fit
	for offset := 0; offset < fit; {
		n, total := 0, 0
		for offset+n < fit && (n == 0 || total+sizes[offset+n]+1 <= pageMax) {
			total += sizes[offset+n] + 1
			n++
		}
		var page []string
		if err := dbJSON(pageSQL, &page, append(slices.Clone(args), offset, n)...); err != nil {
			return nil, 0, err
		}
		if len(page) == 0 {
			break
		}
		kept = append(kept, page...)
		offset += len(page)
	}
	return kept, left, nil
}

// splitParts cuts s into pieces of at most max JSON-escaped bytes on UTF-8
// boundaries.
func splitParts(s string, max int) []string {
	var parts []string
	start, size := 0, 0
	for i, r := range s {
		w := runeEsc(r)
		if size+w > max {
			parts = append(parts, s[start:i])
			start, size = i, 0
		}
		size += w
	}
	return append(parts, s[start:])
}

var errPodcastRace = errors.New("feed generation changed")

// storeFeed writes body under a freshly claimed build number, makes it
// current unless a newer build already is, and drops the older generations.
func storeFeed(body, etag string) error {
	var gen int64
	if err := dbJSON(sqlPodcastClaimBuild, &gen); err != nil {
		return err
	}
	stamp := timeArg(now())
	for i, p := range splitParts(body, feedPartMax) {
		if err := dbExec(sqlPodcastFeedInsertPart, gen, i, p, etag, stamp); err != nil {
			return err
		}
	}
	n, err := dbExecN(sqlPodcastFlipGen, gen)
	if err != nil {
		return err
	}
	if err := dbExec(sqlPodcastFeedDropOld); err != nil {
		return err
	}
	if n == 0 {
		return errPodcastRace
	}
	return nil
}

// rebuildFeed reassembles the document and stores it when it changed. It
// also sets podcast_guid, once, when the feed address is known.
func rebuildFeed() error {
	show, err := loadShow()
	if err != nil {
		return err
	}
	if show.PodcastGUID == "" {
		if origin, err := siteBase(); err == nil {
			if err := dbExec(sqlPodcastSetGUID, podcastGUIDFor(podcastFeedURL(origin))); err != nil {
				return err
			}
		}
	}
	body, etag, left, err := assembleFeed()
	if err != nil {
		return err
	}
	if left > 0 {
		logWarn("podcast: feed size cap left items out")
	}
	var head []struct {
		ETag string `json:"etag"`
	}
	if err := dbJSON(sqlPodcastFeedHead, &head); err != nil {
		return err
	}
	if len(head) == 1 && head[0].ETag == etag {
		return nil
	}
	return storeFeed(body, etag)
}

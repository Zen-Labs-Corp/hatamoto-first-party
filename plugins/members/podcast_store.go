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
		`published_at, title, xml, problems, seen_at, built_at) ` +
		`VALUES ($1::text, $2::bigint, $3::int, $4::text, $5::text, $6::jsonb, $7::timestamptz, $8::text, $9::text, ` +
		`$10::jsonb, $11::timestamptz, $12::timestamptz) ` +
		`ON CONFLICT (entity_id) DO UPDATE SET version = excluded.version, fmt = excluded.fmt, guid = excluded.guid, ` +
		`access_level = excluded.access_level, access_tiers = excluded.access_tiers, published_at = excluded.published_at, ` +
		`title = excluded.title, xml = excluded.xml, problems = excluded.problems, seen_at = excluded.seen_at, ` +
		`built_at = excluded.built_at`
	sqlPodcastItemDelete = `DELETE FROM podcast_items WHERE entity_id = $1::text`

	// One page of fragments of one access level, newest first.
	sqlPodcastItemsPage = `SELECT coalesce(jsonb_agg(p.xml), '[]'::jsonb) FROM (` +
		`SELECT xml FROM podcast_items WHERE access_level = $1::text ` +
		`ORDER BY published_at DESC NULLS LAST, entity_id LIMIT 50 OFFSET $2::int) p`

	sqlPodcastSetGUID        = `UPDATE podcast_show SET podcast_guid = $1::text WHERE id = 1 AND podcast_guid = ''`
	sqlPodcastFeedInsertPart = `INSERT INTO podcast_feed (gen, part, body, etag, built_at) ` +
		`VALUES ($1::bigint, $2::int, $3::text, $4::text, $5::timestamptz)`
	sqlPodcastFlipGen      = `UPDATE podcast_show SET feed_gen = $1::bigint WHERE id = 1 AND feed_gen = $2::bigint`
	sqlPodcastFeedDropOld  = `DELETE FROM podcast_feed WHERE gen < $1::bigint`
	sqlPodcastFeedDropNext = `DELETE FROM podcast_feed WHERE gen > $1::bigint`

	// The current generation: [] when none is built yet.
	sqlPodcastFeedHead = `SELECT coalesce(jsonb_agg(jsonb_build_object('etag', h.etag, 'parts', h.parts)), '[]'::jsonb) FROM (` +
		`SELECT min(f.etag) AS etag, count(*) AS parts FROM podcast_feed f ` +
		`JOIN podcast_show s ON s.id = 1 AND f.gen = s.feed_gen GROUP BY f.gen) h`
	// One part of the current generation: [] when it was just replaced.
	sqlPodcastFeedPart = `SELECT coalesce(jsonb_agg(jsonb_build_object('body', f.body, 'etag', f.etag)), '[]'::jsonb) ` +
		`FROM podcast_feed f JOIN podcast_show s ON s.id = 1 AND f.gen = s.feed_gen WHERE f.part = $1::int`

	podcastPublic = "public"
	podcastPage   = 50

	feedMaxBytes = 3_900_000
	feedPartMax  = 512 << 10
)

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
	PodcastGUID        string  `json:"podcast_guid"`
	FeedGen            int64   `json:"feed_gen"`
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
		string(tiersJSON), published, truncRunes(oneLine(b.Title), 512), b.XML, string(problemsJSON), timeArg(seen), timeArg(now()))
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
	size := b.Len() + len(feedTail)
	var kept []string
	for offset := 0; ; offset += podcastPage {
		var page []string
		if err := dbJSON(sqlPodcastItemsPage, &page, podcastPublic, offset); err != nil {
			return "", "", 0, err
		}
		for _, x := range page {
			if left == 0 && size+len(x) <= feedMaxBytes {
				kept = append(kept, x)
				size += len(x)
			} else {
				left++
			}
		}
		if len(page) < podcastPage {
			break
		}
	}
	if show.ShowType == "serial" {
		slices.Reverse(kept)
	}
	for _, x := range kept {
		b.WriteString(x)
	}
	b.WriteString(feedTail)
	body = b.String()
	sum := sha256.Sum256([]byte(body))
	return body, `"` + hex.EncodeToString(sum[:])[:16] + `"`, left, nil
}

// splitParts cuts s into pieces of at most max bytes on UTF-8 boundaries.
func splitParts(s string, max int) []string {
	var parts []string
	for len(s) > max {
		cut := max
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		parts = append(parts, s[:cut])
		s = s[cut:]
	}
	return append(parts, s)
}

var errPodcastRace = errors.New("feed generation changed")

// storeFeed writes body as the next generation, makes it current and drops
// the older ones.
func storeFeed(body, etag string) error {
	show, err := loadShow()
	if err != nil {
		return err
	}
	// A build that died before the flip leaves parts above the current one.
	if err := dbExec(sqlPodcastFeedDropNext, show.FeedGen); err != nil {
		return err
	}
	gen := show.FeedGen + 1
	stamp := timeArg(now())
	for i, p := range splitParts(body, feedPartMax) {
		if err := dbExec(sqlPodcastFeedInsertPart, gen, i, p, etag, stamp); err != nil {
			return err
		}
	}
	n, err := dbExecN(sqlPodcastFlipGen, gen, show.FeedGen)
	if err != nil {
		return err
	}
	if n == 0 {
		return errPodcastRace
	}
	return dbExec(sqlPodcastFeedDropOld, gen)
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

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

const (
	// feedPartBytes is the size of one stored part of the feed. JSON escaping
	// at most six-folds it, which keeps a call under the host's 1 MiB request
	// and 2 MiB result limits.
	feedPartBytes = 128 << 10
	// feedMaxAge is how long a stored feed counts as fresh, as the
	// Cache-Control max-age the feed has always promised.
	feedMaxAge = 60 * time.Minute
	// feedClaimTTL is how long a running build keeps its claim: a build that
	// died is taken over after this.
	feedClaimTTL = 30 * time.Second
	// feedTail closes the feed after its last item.
	feedTail = "</channel>\n</rss>\n"
)

// feedCopy is the stored feed as feed_state describes it: Build 0 means none,
// Head is the XML up to the first item (empty when there is no site address),
// Key the settings it was built under, Fresh whether it is not stale and not
// older than feedMaxAge, Gen the stale-mark counter.
type feedCopy struct {
	Build int64  `json:"build"`
	Head  string `json:"head"`
	Parts int    `json:"parts"`
	Key   string `json:"key"`
	Fresh bool   `json:"fresh"`
	Gen   int64  `json:"gen"`
}

// sqlFeedState reads the stored feed without its parts; $1 is now minus
// feedMaxAge.
const sqlFeedState = `SELECT jsonb_build_object('build', build, 'head', head, 'parts', parts, 'key', settings_key, 'gen', gen,
  'fresh', NOT stale AND built_at > $1::timestamptz) FROM feed_state WHERE id = 1`

// sqlFeedClaim takes the right to build ($1 is now, $2 now minus feedClaimTTL).
// It answers {claimed, build, gen}: the id of the build to write and the
// generation it begins at, or {claimed: false} when another build holds the claim.
const sqlFeedClaim = `WITH c AS (UPDATE feed_state SET claimed_at = $1::timestamptz
  WHERE id = 1 AND (claimed_at IS NULL OR claimed_at < $2::timestamptz) RETURNING build, gen)
SELECT COALESCE((SELECT jsonb_build_object('claimed', true, 'build', build + 1, 'gen', gen) FROM c), '{"claimed":false}'::jsonb)`

// sqlFeedPartsClear deletes the parts of older builds and the leftovers of
// build $1: the live stored feed stays.
const sqlFeedPartsClear = `DELETE FROM feed_parts WHERE build < (SELECT build FROM feed_state WHERE id = 1) OR build = $1`

// sqlFeedPartWrite stores part $2 of build $1.
const sqlFeedPartWrite = `INSERT INTO feed_parts (build, n, body) VALUES ($1, $2, $3)`

// sqlFeedFlip makes build $1 the live stored feed and ends the claim: $2 head,
// $3 parts, $4 settings key, $5 built at, $6 the generation the build began
// at. A stale mark since then leaves the feed stale.
const sqlFeedFlip = `UPDATE feed_state SET build = $1, head = $2, parts = $3, settings_key = $4,
  built_at = $5::timestamptz, stale = gen <> $6::bigint, claimed_at = NULL WHERE id = 1`

// sqlFeedRelease ends the claim of a build that failed.
const sqlFeedRelease = `UPDATE feed_state SET claimed_at = NULL WHERE id = 1`

// sqlFeedPartRead reads part $2 of build $1, null when there is none.
const sqlFeedPartRead = `SELECT COALESCE((SELECT to_jsonb(body) FROM feed_parts WHERE build = $1 AND n = $2), 'null'::jsonb)`

// readFeedCopy reads the state of the stored feed.
func readFeedCopy() (feedCopy, error) {
	var c feedCopy
	err := dbJSON(sqlFeedState, &c, stamp(now().Add(-feedMaxAge)))
	return c, err
}

// claimFeed tries to become the one builder. On success build is the id to
// write and gen the stale-mark generation the build begins at.
func claimFeed() (claimed bool, build, gen int64, err error) {
	var res struct {
		Claimed bool  `json:"claimed"`
		Build   int64 `json:"build"`
		Gen     int64 `json:"gen"`
	}
	t := now()
	if err = dbJSON(sqlFeedClaim, &res, stamp(t), stamp(t.Add(-feedClaimTTL))); err != nil {
		return false, 0, 0, err
	}
	return res.Claimed, res.Build, res.Gen, nil
}

// clearFeedParts deletes the parts of older builds and of build.
func clearFeedParts(build int64) error {
	return dbExec(sqlFeedPartsClear, build)
}

// writeFeedPart stores part n of build.
func writeFeedPart(build int64, n int, body string) error {
	return dbExec(sqlFeedPartWrite, build, n, body)
}

// flipFeed makes build the live stored feed; gen is what claimFeed returned.
func flipFeed(build int64, head string, parts int, key string, gen int64) error {
	return dbExec(sqlFeedFlip, build, head, parts, key, stamp(now()), gen)
}

// releaseFeed ends the claim after a failed build. A failure is logged only:
// the claim then runs out on its own.
func releaseFeed() {
	if err := dbExec(sqlFeedRelease); err != nil {
		logStep("feed release", err)
	}
}

// readFeedBody joins the head, the parts in order and the tail. A part that
// is missing (a build replaced it) is an error, never a short feed.
func readFeedBody(c feedCopy) (string, error) {
	var b strings.Builder
	b.Grow(len(c.Head) + c.Parts*feedPartBytes + len(feedTail))
	b.WriteString(c.Head)
	for n := 0; n < c.Parts; n++ {
		var part *string
		if err := dbJSON(sqlFeedPartRead, &part, c.Build, n); err != nil {
			return "", err
		}
		if part == nil {
			return "", errors.New("feed part missing")
		}
		b.WriteString(*part)
	}
	b.WriteString(feedTail)
	return b.String(), nil
}

// feedSettingsKey names the settings the feed body depends on: the shop name
// (the title), the currency and the new-product stock. A stored feed built
// under another key is not served.
func feedSettingsKey(f flow) string {
	sum := sha256.Sum256([]byte(f.ShopName + "\x00" + f.Currency + "\x00" + f.NewStock))
	return hex.EncodeToString(sum[:])
}

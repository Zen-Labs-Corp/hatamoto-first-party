package main

import (
	"errors"
	"net/url"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnCron("podcast", onPodcastCron) }

const (
	sqlPodcastItemStates = `SELECT coalesce(jsonb_agg(jsonb_build_object('entity_id', entity_id, 'version', version, ` +
		`'fmt', fmt, 'built_at', built_at)), '[]'::jsonb) FROM podcast_items ` +
		`WHERE entity_id = ANY(SELECT jsonb_array_elements_text($1::jsonb))`
	sqlPodcastItemsSeen    = `UPDATE podcast_items SET seen_at = $2::timestamptz WHERE entity_id = ANY(SELECT jsonb_array_elements_text($1::jsonb))`
	sqlPodcastItemsDrop    = `DELETE FROM podcast_items WHERE entity_id = ANY(SELECT jsonb_array_elements_text($1::jsonb))`
	sqlPodcastItemsUnseen  = `DELETE FROM podcast_items WHERE seen_at < $1::timestamptz`
	sqlPodcastWalkStart    = `UPDATE podcast_show SET reconcile_started_at = $1::timestamptz, reconcile_cursor = '' WHERE id = 1`
	sqlPodcastWalkCursor   = `UPDATE podcast_show SET reconcile_cursor = $1::text WHERE id = 1`
	sqlPodcastWalkFinished = `UPDATE podcast_show SET reconcile_started_at = NULL, reconcile_cursor = '' WHERE id = 1`

	podcastListLimit = 20
	podcastItemTTL   = 24 * time.Hour
	podcastCronSpan  = 7 * time.Second

	podcastHeadKey    = "pf:head" // rate_counters key; one row per window
	podcastHeadWindow = 10 * time.Second
	podcastHeadSpan   = 2 * time.Second // part of the 10 s http_handle budget
)

// entryOrigin is the origin of an entry's absolute url, else base (the site
// origin, "" when unknown).
func entryOrigin(e podcastEntry, base string) string {
	if u, err := url.Parse(e.URL); err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
		return u.Scheme + "://" + u.Host
	}
	return base
}

// podcastEntityEvent keeps the feed in step with a published or updated
// entry. It never returns an error, and it fails closed: the stored item is
// deleted before anything that can fail, so an entry that turned gated, or an
// event that dies half way, leaves nothing public behind once the feed is
// next built.
func podcastEntityEvent(ev sdk.EntityEvent) {
	show, err := loadShow()
	if err != nil {
		logWarn("podcast: show " + hostCode(err))
		return
	}
	if ev.SchemaSlug != show.ContentType {
		podcastDrop(ev.ID)
		return
	}
	n, err := dbExecN(sqlPodcastItemDelete, ev.ID)
	if err != nil {
		logWarn("podcast: delete " + hostCode(err))
		n = 1
	}
	// rebuild makes the deletion reach the stored feed when there was an item.
	rebuild := func() {
		if err := rebuildFeed(); err != nil {
			logWarn("podcast: rebuild " + hostCode(err))
		}
	}
	dropped := func() {
		if n > 0 {
			rebuild()
		}
	}
	var e podcastEntry
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": ev.ID}, &e); err != nil {
		var he *sdk.HostError
		if !errors.As(err, &he) || he.Code != sdk.ErrNotFound {
			logWarn("podcast: entry " + hostCode(err))
		}
		dropped()
		return
	}
	if e.Status != "published" {
		dropped()
		return
	}
	base, _ := siteBase()
	origin := entryOrigin(e, base)
	if origin == "" {
		dropped() // no address: never an item with relative links
		return
	}
	if err := saveItem(buildItem(e, origin, &mediaLookup{}, show.AuthorField), now()); err != nil {
		logWarn("podcast: save " + hostCode(err))
		dropped()
		return
	}
	rebuild()
}

// podcastEntityDeleted drops the item of a deleted entry.
func podcastEntityDeleted(ev sdk.EntityEvent) { podcastDrop(ev.ID) }

// podcastDrop deletes the item of an entry and reassembles the feed when
// there was one.
func podcastDrop(id string) {
	n, err := dbExecN(sqlPodcastItemDelete, id)
	if err != nil {
		logWarn("podcast: delete " + hostCode(err))
		return
	}
	if n == 0 {
		return
	}
	if err := rebuildFeed(); err != nil {
		logWarn("podcast: rebuild " + hostCode(err))
	}
}

// feedPruneSpan is the part of the hook's 10 s budget the private feed
// clean-up may take before the reconcile gets its own.
const feedPruneSpan = time.Second

// prunePodcastFeeds drops the fetch counters of days and the revoked tokens
// older than feedKeepDays, in batches, each step for half of the span; the
// next hour continues where a step ran out.
func prunePodcastFeeds(span time.Duration) {
	t := now()
	fetchCutoff := t.UTC().Truncate(24*time.Hour).AddDate(0, 0, -feedKeepDays)
	pruneStep("podcast fetches", sqlFeedPruneFetches, fetchCutoff, t.Add(span/2))
	pruneStep("podcast tokens", sqlFeedPruneRevoked, t.AddDate(0, 0, -feedKeepDays), now().Add(span/2))
}

// onPodcastCron is the hourly private feed clean-up and feed reconcile. It
// fails open and never returns an error.
func onPodcastCron(sdk.CronEvent) error {
	prunePodcastFeeds(feedPruneSpan)
	if err := reconcile(podcastCronSpan); err != nil {
		logWarn("podcast: reconcile " + hostCode(err))
	}
	return nil
}

// podcastHeadSync brings the feed items up to date with the newest published
// entries of the show's type, for entries that reached the site without an
// entity event (command line, seeds). At most one request per window does the
// work. An unfinished hourly walk is continued instead. It never writes the
// walk cursor of its own. It deletes the items of the newest drafts (entries
// taken offline without an event); the full walk drops the rest. It
// never returns an error: the caller serves the stored feed whatever happens.
func podcastHeadSync(span time.Duration) {
	var n int
	if err := dbJSON(sqlCounterBump, &n, podcastHeadKey, timeArg(now().UTC().Truncate(podcastHeadWindow))); err != nil {
		logWarn("podcast: head " + hostCode(err))
		return
	}
	if n != 1 {
		return
	}
	show, err := loadShow()
	if err != nil {
		logWarn("podcast: head show " + hostCode(err))
		return
	}
	if podcastDraftSweep(show) {
		if err := rebuildFeed(); err != nil {
			logWarn("podcast: head rebuild " + hostCode(err))
		}
	}
	if show.ReconcileCursor != "" {
		if err := reconcile(span); err != nil {
			logWarn("podcast: head reconcile " + hostCode(err))
		}
		return
	}
	deadline := now().Add(span)
	base, _ := siteBase()
	media := &mediaLookup{}
	changed := false
	cursor := ""
	for {
		args := map[string]any{"schema_slug": show.ContentType, "status": "published", "limit": podcastListLimit}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var res struct {
			Items      []podcastEntry `json:"items"`
			NextCursor *string        `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
			logWarn("podcast: head list " + hostCode(err))
			break
		}
		saved, err := syncPage(res.Items, base, media, 0, show.AuthorField)
		if err != nil {
			logWarn("podcast: head sync " + hostCode(err))
			break
		}
		changed = changed || saved
		if !saved || res.NextCursor == nil || *res.NextCursor == "" || !now().Before(deadline) {
			break
		}
		cursor = *res.NextCursor
	}
	if changed {
		if err := rebuildFeed(); err != nil {
			logWarn("podcast: head rebuild " + hostCode(err))
		}
	}
}

// podcastDraftSweep drops the stored items of the newest drafts of the show's type:
// an entry taken offline without an entity event (command line) leaves the feeds at
// the next window. One list page; the hourly walk catches the rest. Reports whether
// it dropped any.
func podcastDraftSweep(show podcastShow) bool {
	var res struct {
		Items []podcastEntry `json:"items"`
	}
	args := map[string]any{"schema_slug": show.ContentType, "status": "draft", "limit": podcastListLimit}
	if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
		logWarn("podcast: head drafts " + hostCode(err))
		return false
	}
	if len(res.Items) == 0 {
		return false
	}
	ids := make([]string, len(res.Items))
	for i, e := range res.Items {
		ids[i] = e.ID
	}
	n, err := dbExecN(sqlPodcastItemsDrop, jsonArg(ids))
	if err != nil {
		logWarn("podcast: head drop " + hostCode(err))
		return false
	}
	return n > 0
}

type podcastItemState struct {
	EntityID string `json:"entity_id"`
	Version  int64  `json:"version"`
	Fmt      int    `json:"fmt"`
	BuiltAt  string `json:"built_at"`
}

// reconcile walks the published entries of the show's type, page by page,
// until the budget is spent; the cursor is kept so the next run resumes. A
// walk that reaches the end drops the items it did not see (deleted, retyped
// or unpublished entries) and reassembles the feed.
func reconcile(budget time.Duration) error {
	show, err := loadShow()
	if err != nil {
		return err
	}
	deadline := now().Add(budget)
	started := now()
	cursor := show.ReconcileCursor
	if t, err := time.Parse(time.RFC3339Nano, deref(show.ReconcileStartedAt)); err == nil && cursor != "" {
		started = t
	} else {
		cursor = ""
		if err := dbExec(sqlPodcastWalkStart, timeArg(started)); err != nil {
			return err
		}
	}
	base, _ := siteBase()
	media := &mediaLookup{}
	changed := false
	for {
		args := map[string]any{"schema_slug": show.ContentType, "status": "published", "limit": podcastListLimit}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var res struct {
			Items      []podcastEntry `json:"items"`
			NextCursor *string        `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
			saveCursor(cursor)
			return err
		}
		saved, err := syncPage(res.Items, base, media, podcastItemTTL, show.AuthorField)
		if err != nil {
			saveCursor(cursor)
			return err
		}
		changed = changed || saved
		if res.NextCursor == nil || *res.NextCursor == "" {
			break
		}
		cursor = *res.NextCursor
		// After every page: a run the host kills still leaves the walk further on.
		saveCursor(cursor)
		if !now().Before(deadline) {
			if changed {
				return rebuildFeed()
			}
			return nil
		}
	}
	if err := dbExec(sqlPodcastItemsUnseen, timeArg(started)); err != nil {
		return err
	}
	if err := dbExec(sqlPodcastWalkFinished); err != nil {
		return err
	}
	return rebuildFeed()
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func saveCursor(cursor string) {
	if cursor == "" || len(cursor) > 1024 {
		return
	}
	if err := dbExec(sqlPodcastWalkCursor, cursor); err != nil {
		logWarn("podcast: cursor " + hostCode(err))
	}
}

// syncPage rebuilds the items of one page whose stored version, format or age
// is out of date and marks the others seen. A maxAge of 0 ignores the age. It
// reports whether it saved any.
func syncPage(items []podcastEntry, base string, media *mediaLookup, maxAge time.Duration, authorField string) (saved bool, err error) {
	if len(items) == 0 {
		return false, nil
	}
	ids := make([]string, len(items))
	for i, e := range items {
		ids[i] = e.ID
	}
	var states []podcastItemState
	if err := dbJSON(sqlPodcastItemStates, &states, jsonArg(ids)); err != nil {
		return false, err
	}
	have := map[string]podcastItemState{}
	for _, s := range states {
		have[s.EntityID] = s
	}
	stamp := now()
	var fresh []string
	for _, e := range items {
		if s, ok := have[e.ID]; ok && s.Version == e.Version && s.Fmt == podcastFmt {
			if maxAge == 0 {
				fresh = append(fresh, e.ID)
				continue
			}
			if t, err := time.Parse(time.RFC3339Nano, s.BuiltAt); err == nil && stamp.Sub(t) < maxAge {
				fresh = append(fresh, e.ID)
				continue
			}
		}
		origin := entryOrigin(e, base)
		if origin == "" {
			continue // the walk drops an old item that stays unseen
		}
		if err := saveItem(buildItem(e, origin, media, authorField), stamp); err != nil {
			return saved, err
		}
		saved = true
	}
	if len(fresh) > 0 {
		if err := dbExec(sqlPodcastItemsSeen, jsonArg(fresh), timeArg(stamp)); err != nil {
			return saved, err
		}
	}
	return saved, nil
}

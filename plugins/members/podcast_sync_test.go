package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// fakePodcastSync adds the reconcile statements to the model of fakePodcastDB.
func fakePodcastSync(h *fakeHost) *podcastModel {
	m := fakePodcastDB(h)
	// The newsletter side of the entity handlers: no planned issue.
	for _, q := range []string{sqlStartPlanned, sqlCancelPlannedLive, sqlCancelPlanned, sqlFeedPruneFetches, sqlFeedPruneRevoked} {
		h.db[q] = func([]any) (string, int64, error) { return "", 0, nil }
	}
	return m
}

var syncStart = time.Date(2027, 4, 1, 12, 0, 0, 0, time.UTC)

func TestPodcastEventPublishSavesAndRebuilds(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	useClock(t, syncStart)
	if err := handleEntityPublished(sdk.EntityEvent{ID: "e3", SchemaSlug: "episode", Status: "published"}); err != nil {
		t.Fatal(err)
	}
	if m.items["e3"] == nil || m.items["e3"].Level != "public" {
		t.Fatalf("items %v", m.items)
	}
	if !strings.Contains(m.body(), "Plain Ep") || m.show.FeedGen != 1 {
		t.Fatalf("feed not rebuilt: gen %d", m.show.FeedGen)
	}
	// A gated entry is stored, never reaches the feed, and leaves the feed unchanged.
	if err := handleEntityUpdated(sdk.EntityEvent{ID: "e4", SchemaSlug: "episode", Status: "published"}); err != nil {
		t.Fatal(err)
	}
	if m.items["e4"] == nil || m.items["e4"].Level != "paid" || strings.Contains(m.body(), "Gated Paid") || m.show.FeedGen != 1 {
		t.Fatalf("gated item: %+v gen %d", m.items["e4"], m.show.FeedGen)
	}
}

func TestPodcastEventUnpublishedAndDeletedDrop(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	useClock(t, syncStart)
	storeFixtureItems(t, h)
	if err := rebuildFeed(); err != nil {
		t.Fatal(err)
	}
	h.entities[2]["status"] = "draft" // e3
	if err := handleEntityUpdated(sdk.EntityEvent{ID: "e3", SchemaSlug: "episode", Status: "draft"}); err != nil {
		t.Fatal(err)
	}
	if m.items["e3"] != nil || strings.Contains(m.body(), "Plain Ep") {
		t.Fatalf("unpublished entry stays")
	}
	h.calls = nil
	if err := handleEntityDeleted(sdk.EntityEvent{ID: "e1", SchemaSlug: "episode"}); err != nil {
		t.Fatal(err)
	}
	if m.items["e1"] != nil || strings.Contains(m.body(), "Imported Ep") {
		t.Fatalf("deleted entry stays")
	}
	for _, c := range h.callsOf(sdk.FnEntitiesGet) {
		if c.raw["id"] != nil { // siteBase reads /signin while rebuilding
			t.Fatalf("a delete read the entry: %v", c.raw)
		}
	}
}

func TestPodcastEventOtherTypeOnlyDeletes(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	useClock(t, syncStart)
	h.calls = nil
	if err := handleEntityPublished(sdk.EntityEvent{ID: "p1", SchemaSlug: "post", Status: "published"}); err != nil {
		t.Fatal(err)
	}
	if len(h.callsOf(sdk.FnEntitiesGet)) != 0 || len(m.feed) != 0 {
		t.Fatalf("other type did work: %d gets, %d parts", len(h.callsOf(sdk.FnEntitiesGet)), len(m.feed))
	}
	// An entry that left the type is dropped and the feed reassembled.
	storeFixtureItems(t, h)
	if err := rebuildFeed(); err != nil {
		t.Fatal(err)
	}
	if err := handleEntityUpdated(sdk.EntityEvent{ID: "e2", SchemaSlug: "post", Status: "published"}); err != nil {
		t.Fatal(err)
	}
	if m.items["e2"] != nil || strings.Contains(m.body(), "Publisher Ep") {
		t.Fatalf("retyped entry stays in the feed")
	}
}

func TestPodcastReconcileDropsUnseen(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	clock := useClock(t, syncStart)
	m.items["old"] = &podcastItemRow{ID: "old", Level: "public", XML: "<item><title>Retyped Ep</title></item>", Seen: syncStart.Add(-time.Hour), Built: syncStart}
	*clock = syncStart.Add(time.Minute)
	if err := reconcile(time.Hour); err != nil {
		t.Fatal(err)
	}
	if m.items["old"] != nil || len(m.items) != 5 {
		t.Fatalf("%d items after the walk, old %v", len(m.items), m.items["old"])
	}
	if m.show.ReconcileCursor != "" || m.show.ReconcileStartedAt != nil {
		t.Fatalf("walk state kept: %+v", m.show)
	}
	body := m.body()
	if strings.Contains(body, "Retyped Ep") || strings.Count(body, "<item>") != 3 {
		t.Fatalf("feed: %d items", strings.Count(body, "<item>"))
	}
	// A second walk finds every item current and builds none again.
	h.calls = nil
	*clock = clock.Add(time.Minute)
	if err := reconcile(time.Hour); err != nil {
		t.Fatal(err)
	}
	for _, c := range h.callsOf(sdk.FnDBExec) {
		if c.sql == sqlPodcastItemUpsert {
			t.Fatal("an unchanged item was rebuilt")
		}
	}
	// An older fragment is rebuilt after 24 hours.
	*clock = clock.Add(25 * time.Hour)
	h.calls = nil
	if err := reconcile(time.Hour); err != nil {
		t.Fatal(err)
	}
	if n := len(h.callsOf(sdk.FnDBExec)); n == 0 {
		t.Fatal("nothing rebuilt after the fragment aged")
	}
}

func TestPodcastReconcileBudgetKeepsCursor(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	clock := useClock(t, syncStart)
	for i := range 45 {
		id := "x" + strings.Repeat("a", i)
		e := episodeEntry(id[:1]+"0", "Extra", map[string]any{"audio": "/media/x.mp3", "audio_bytes": 1.0, "audio_type": "audio/mpeg"})
		e["id"], e["slug"] = id, id
		h.entities = append(h.entities, e)
	}
	inner := callHost
	var cursors []any
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesList {
			*clock = clock.Add(5 * time.Second)
			cursors = append(cursors, args.(map[string]any)["cursor"])
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	if err := reconcile(7 * time.Second); err != nil {
		t.Fatal(err)
	}
	if m.show.ReconcileCursor != "40" || m.show.ReconcileStartedAt == nil {
		t.Fatalf("cursor %q started %v", m.show.ReconcileCursor, m.show.ReconcileStartedAt)
	}
	if len(m.items) != 40 {
		t.Fatalf("%d items after two pages", len(m.items))
	}
	if err := reconcile(7 * time.Second); err != nil {
		t.Fatal(err)
	}
	if m.show.ReconcileCursor != "" || len(m.items) != 50 {
		t.Fatalf("cursor %q, %d items after the resume", m.show.ReconcileCursor, len(m.items))
	}
	// Run one: no cursor, then "20"; run two resumes from "40".
	if len(cursors) != 3 || cursors[0] != nil || cursors[1] != "20" || cursors[2] != "40" {
		t.Fatalf("list cursors %v", cursors)
	}
}

func TestPodcastFailOpen(t *testing.T) {
	h := podcastFixture(t)
	fakePodcastSync(h)
	useClock(t, syncStart)
	h.hostErr[sdk.FnEntitiesGet] = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "boom user@example.org"}
	if err := handleEntityPublished(sdk.EntityEvent{ID: "e3", SchemaSlug: "episode"}); err != nil {
		t.Fatal(err)
	}
	delete(h.hostErr, sdk.FnEntitiesGet)
	h.hostErr[sdk.FnEntitiesList] = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "boom user@example.org"}
	if err := onPodcastCron(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	delete(h.hostErr, sdk.FnEntitiesList)
	h.db[sqlPodcastShow] = func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrUnavailable, Message: "boom user@example.org"}
	}
	if err := handleEntityDeleted(sdk.EntityEvent{ID: "e3", SchemaSlug: "episode"}); err != nil {
		t.Fatal(err)
	}
	if err := onPodcastCron(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(h.logs) < 3 {
		t.Fatalf("logs %v", h.logs)
	}
	assertNoSecrets(t, h.logs, "boom")
}

// The newsletter work of a hook runs before the podcast rebuild, so a slow
// rebuild that exhausts the hook's budget cannot cost a planned issue.
func TestPodcastWorkRunsAfterNewsletterWork(t *testing.T) {
	h := podcastFixture(t)
	fakePodcastSync(h)
	useClock(t, syncStart)
	h.db[sqlStartPlanned] = func([]any) (string, int64, error) { return "", 0, nil }
	h.db[sqlCancelPlannedLive] = func([]any) (string, int64, error) { return "", 0, nil }
	h.db[sqlCancelPlanned] = func([]any) (string, int64, error) { return "", 0, nil }
	run := map[string]func(){
		"published": func() {
			_ = handleEntityPublished(sdk.EntityEvent{ID: "e3", SchemaSlug: "episode", Status: "published"})
		},
		"updated": func() { _ = handleEntityUpdated(sdk.EntityEvent{ID: "e3", SchemaSlug: "episode", Status: "draft"}) },
		"deleted": func() { _ = handleEntityDeleted(sdk.EntityEvent{ID: "e3", SchemaSlug: "episode"}) },
	}
	newsletter := map[string]string{"published": sqlStartPlanned, "updated": sqlCancelPlannedLive, "deleted": sqlCancelPlanned}
	for name, fn := range run {
		h.calls = nil
		fn()
		news, pod := -1, -1
		for i, c := range h.calls {
			if c.sql == newsletter[name] {
				news = i
			}
			if pod < 0 && (c.fn == sdk.FnEntitiesGet || c.sql == sqlPodcastItemDelete) {
				pod = i
			}
		}
		if news < 0 || pod < 0 || news > pod {
			t.Errorf("%s: newsletter call at %d, podcast work at %d", name, news, pod)
		}
	}
}

// An episode that turns paid must leave the public feed even when the hook
// cannot read the entry back.
func TestPodcastGatedChangeLeavesFeedWhenHookFails(t *testing.T) {
	for name, setup := range map[string]func(h *fakeHost, m *podcastModel){
		"entry read fails": func(h *fakeHost, _ *podcastModel) {
			h.hostErr[sdk.FnEntitiesGet] = &sdk.HostError{Code: sdk.ErrUnavailable}
		},
		"save fails": func(h *fakeHost, _ *podcastModel) {
			h.db[sqlPodcastItemUpsert] = func([]any) (string, int64, error) {
				return "", 0, &sdk.HostError{Code: sdk.ErrUnavailable}
			}
			h.entities[2]["attributes"].(map[string]any)["access"] = "paid"
		},
	} {
		h := podcastFixture(t)
		m := fakePodcastSync(h)
		useClock(t, syncStart)
		storeFixtureItems(t, h)
		if err := rebuildFeed(); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(m.body(), "Plain Ep") {
			t.Fatal("setup: episode not public")
		}
		setup(h, m)
		_ = handleEntityUpdated(sdk.EntityEvent{ID: "e3", SchemaSlug: "episode", Status: "published"})
		if strings.Contains(m.body(), "Plain Ep") || m.items["e3"] != nil && m.items["e3"].Level == "public" {
			t.Errorf("%s: the gated episode is still in the feed", name)
		}
	}
}

// The host may kill a cron run before it ends; the walk must still have
// moved on by every page that was done.
func TestPodcastReconcileSavesCursorAfterEveryPage(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	useClock(t, syncStart)
	for i := range 45 {
		id := "x" + strings.Repeat("a", i)
		e := episodeEntry(id[:1]+"0", "Extra", map[string]any{"audio": "/media/x.mp3", "audio_bytes": 1.0, "audio_type": "audio/mpeg"})
		e["id"], e["slug"] = id, id
		h.entities = append(h.entities, e)
	}
	inner := callHost
	lists := 0
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesList {
			if lists++; lists == 3 {
				panic("killed by the host")
			}
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	func() {
		defer func() { _ = recover() }()
		_ = reconcile(time.Hour)
	}()
	if m.show.ReconcileCursor != "40" {
		t.Fatalf("cursor %q after two pages", m.show.ReconcileCursor)
	}
}

func TestPodcastCronPrunesFeedRowsAt90Days(t *testing.T) { // ISC-10
	h := podcastFixture(t)
	fakePodcastSync(h)
	clock := useClock(t, time.Date(2027, 3, 1, 13, 30, 0, 0, time.UTC))
	var fetchArgs, tokenArgs [][]any
	batches := []int64{pruneBatch, pruneBatch, 7}
	h.db[sqlFeedPruneFetches] = func(a []any) (string, int64, error) {
		fetchArgs = append(fetchArgs, a)
		n := batches[0]
		batches = batches[1:]
		return "", n, nil
	}
	h.db[sqlFeedPruneRevoked] = func(a []any) (string, int64, error) {
		tokenArgs = append(tokenArgs, a)
		*clock = clock.Add(time.Millisecond)
		return "", 3, nil
	}
	if err := onPodcastCron(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(fetchArgs) != 3 || len(tokenArgs) != 1 {
		t.Fatalf("%d fetch batches, %d token batches", len(fetchArgs), len(tokenArgs))
	}
	// 90 days before 2027-03-01 is 2026-12-01; the fetch cutoff is that UTC midnight.
	if got := argStr(fetchArgs[0], 0); got != "2026-12-01T00:00:00Z" || argInt(fetchArgs[0], 1) != pruneBatch {
		t.Errorf("fetch args %v", fetchArgs[0])
	}
	if got := argStr(tokenArgs[0], 0); got != "2026-12-01T13:30:00Z" {
		t.Errorf("token cutoff %q", got)
	}
}

func TestPodcastCronPruneErrorStillReconciles(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	useClock(t, syncStart)
	h.db[sqlFeedPruneFetches] = func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "boom user@example.org"}
	}
	if err := onPodcastCron(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	var logged bool
	for _, l := range h.logs {
		logged = logged || strings.HasPrefix(l, "prune: podcast fetches ")
	}
	if !logged {
		t.Errorf("logs %v", h.logs)
	}
	if len(m.items) == 0 {
		t.Error("the reconcile did not run")
	}
	assertNoSecrets(t, h.logs, "boom")
}

// countLists counts the entities.list calls and fails them when fail is set.
func countLists(t *testing.T, fail bool) *int {
	t.Helper()
	inner := callHost
	n := new(int)
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesList {
			*n++
			if fail {
				return &sdk.HostError{Code: sdk.ErrInternal, Message: "list down"}
			}
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	return n
}

func TestPodcastHeadSyncAddsEntryWithoutEvent(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	useClock(t, syncStart)
	podcastHeadSync(time.Hour)
	body := m.body()
	for _, want := range []string{"Imported Ep", "Publisher Ep", "Plain Ep", "<guid isPermaLink=\"false\">a&amp;b&lt;c</guid>"} {
		if !strings.Contains(body, want) {
			t.Fatalf("feed lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Gated") || strings.Count(body, "<item>") != 3 {
		t.Fatalf("gated entry in the public feed (%d items)", strings.Count(body, "<item>"))
	}
	if m.items["e4"] == nil || m.items["e4"].Level != "paid" || m.items["e5"] == nil || m.items["e5"].Level != "members" {
		t.Fatalf("gated items not stored: %v %v", m.items["e4"], m.items["e5"])
	}
}

func TestPodcastHeadSyncThrottled(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	clock := useClock(t, syncStart)
	lists := countLists(t, false)
	podcastHeadSync(time.Hour)
	first := *lists
	gen := m.show.FeedGen
	if first == 0 || gen == 0 {
		t.Fatalf("first call: %d lists, gen %d", first, gen)
	}
	podcastHeadSync(time.Hour)
	*clock = clock.Add(5 * time.Second)
	podcastHeadSync(time.Hour)
	if *lists != first {
		t.Fatalf("throttled calls listed entries: %d", *lists-first)
	}
	// Next window: one walk, nothing changed, so nothing is written.
	*clock = clock.Add(10 * time.Second)
	h.calls = nil
	podcastHeadSync(time.Hour)
	if *lists != first+2 { // the draft sweep and the published page
		t.Fatalf("lists %d, want %d", *lists, first+2)
	}
	for _, c := range h.callsOf(sdk.FnDBExec) {
		if c.sql == sqlPodcastItemUpsert {
			t.Fatal("an unchanged item was rebuilt")
		}
	}
	if m.show.FeedGen != gen {
		t.Fatalf("feed rebuilt: gen %d -> %d", gen, m.show.FeedGen)
	}
}

func TestPodcastHeadSyncContinuesWalk(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	useClock(t, syncStart)
	s := syncStart.Format(time.RFC3339Nano)
	m.show.ReconcileStartedAt, m.show.ReconcileCursor = &s, "3"
	podcastHeadSync(time.Hour)
	if m.show.ReconcileCursor != "" || m.show.ReconcileStartedAt != nil {
		t.Fatalf("walk not continued: %+v", m.show)
	}
	if m.items["e4"] == nil || m.items["e5"] == nil || m.items["e1"] != nil {
		t.Fatalf("items %v", m.items)
	}
}

func TestPodcastHeadSyncFailOpen(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	useClock(t, syncStart)
	storeFixtureItems(t, h)
	m.items["old"] = &podcastItemRow{ID: "old", Level: "public", XML: "<item/>", Seen: syncStart.Add(-time.Hour), Built: syncStart}
	n := len(m.items)
	bump := h.db[sqlCounterBump]
	h.db[sqlCounterBump] = func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "down"}
	}
	lists := countLists(t, true)
	podcastHeadSync(time.Hour)
	if *lists != 0 {
		t.Fatal("listed entries after a failed counter")
	}
	h.db[sqlCounterBump] = bump
	podcastHeadSync(time.Hour)
	if *lists != 2 || len(m.items) != n { // draft sweep, then the page
		t.Fatalf("lists %d, items %d -> %d", *lists, n, len(m.items))
	}
}

// withoutAddress removes the /signin entry (the site address) and turns every
// entry URL into a bare path.
func withoutAddress(h *fakeHost) {
	var kept []map[string]any
	for _, e := range h.entities {
		if e["path"] == "/signin" {
			continue
		}
		e["url"] = e["path"]
		kept = append(kept, e)
	}
	h.entities = kept
}

func TestPodcastNoAddressBuildsNoItem(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	useClock(t, syncStart)
	withoutAddress(h)
	if err := handleEntityPublished(sdk.EntityEvent{ID: "e3", SchemaSlug: "episode", Status: "published"}); err != nil {
		t.Fatal(err)
	}
	if len(m.items) != 0 {
		t.Fatalf("event saved %v", m.items)
	}
	podcastHeadSync(time.Hour)
	if len(m.items) != 0 {
		t.Fatalf("head sync saved %v", m.items)
	}
}

// countDraftLists counts the entities.list calls that ask for drafts.
func countDraftLists(t *testing.T) *int {
	t.Helper()
	inner := callHost
	n := new(int)
	callHost = func(fn string, args, out any) error {
		if m, ok := args.(map[string]any); ok && fn == sdk.FnEntitiesList && m["status"] == "draft" {
			*n++
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	return n
}

func TestPodcastHeadSyncDropsDraftsWithoutEvent(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	clock := useClock(t, syncStart)
	storeFixtureItems(t, h)
	if err := rebuildFeed(); err != nil {
		t.Fatal(err)
	}
	before := servePodcastFeed(feedRequest(nil))
	if !strings.Contains(before.Body, "Plain Ep") {
		t.Fatal("setup: entry missing")
	}
	h.entities[2]["status"] = "draft" // e3, taken offline by the command line
	*clock = clock.Add(2 * podcastHeadWindow)
	drafts := countDraftLists(t)
	res := servePodcastFeed(feedRequest(nil))
	if strings.Contains(res.Body, "Plain Ep") || res.Headers["ETag"] == before.Headers["ETag"] || m.items["e3"] != nil {
		t.Fatalf("draft stays: etag %q item %v", res.Headers["ETag"], m.items["e3"])
	}
	if *drafts != 1 {
		t.Fatalf("%d draft lists", *drafts)
	}
	servePodcastFeed(feedRequest(nil))
	if *drafts != 1 {
		t.Fatalf("the same window listed drafts again (%d)", *drafts)
	}
}

func TestPodcastHeadSyncDraftWithoutItemKeepsFeed(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	clock := useClock(t, syncStart)
	storeFixtureItems(t, h)
	if err := rebuildFeed(); err != nil {
		t.Fatal(err)
	}
	servePodcastFeed(feedRequest(nil))
	h.entities[2]["status"] = "draft"
	delete(m.items, "e3") // never stored
	gen := m.show.FeedGen
	*clock = clock.Add(2 * podcastHeadWindow)
	servePodcastFeed(feedRequest(nil))
	if m.show.FeedGen != gen {
		t.Fatalf("feed rebuilt: gen %d -> %d", gen, m.show.FeedGen)
	}
}

func TestPodcastSyncPageRebuildsStaleRowsWithAuthor(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	useClock(t, syncStart)
	e := fixtureEntry(t, h, "e1")
	e.Attributes["speaker"] = "Jo"
	origin := podcastOrigin
	if err := saveItem(buildItem(e, origin, &mediaLookup{}, ""), syncStart); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(m.items["e1"].XML, "<itunes:author>") {
		t.Fatal("stored fragment already has an author")
	}
	// Current rows are left alone ...
	if saved, err := syncPage([]podcastEntry{e}, origin, &mediaLookup{}, 0, "speaker"); err != nil || saved {
		t.Fatalf("current row rebuilt: saved %v err %v", saved, err)
	}
	// ... a stale one is rebuilt with the author.
	m.items["e1"].Fmt = 0
	if saved, err := syncPage([]podcastEntry{e}, origin, &mediaLookup{}, 0, "speaker"); err != nil || !saved {
		t.Fatalf("stale row: saved %v err %v", saved, err)
	}
	if !strings.Contains(m.items["e1"].XML, "<itunes:author>Jo</itunes:author>") || m.items["e1"].Fmt != podcastFmt {
		t.Fatalf("fragment %s fmt %d", m.items["e1"].XML, m.items["e1"].Fmt)
	}
}

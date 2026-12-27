package main

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"
)

// podcastModel is the in-memory model behind the podcast SQL.
type podcastModel struct {
	show  podcastShow
	items map[string]*podcastItemRow
	feed  map[[2]int64]podcastPartRow // (gen, part)
}

type podcastItemRow struct {
	ID, Level, XML, Title string
	Tiers                 string
	GUID, Problems        string
	Version               int64
	Fmt                   int64
	Published             string
	Seen, Built           time.Time
}

type podcastPartRow struct{ Body, ETag string }

// fakePodcastDB registers handlers for every podcast statement of the store.
func fakePodcastDB(h *fakeHost) *podcastModel {
	m := &podcastModel{
		show:  podcastShow{ContentType: "episode", ShowType: "episodic", FundingURL: "/subscribe", FundingLabel: "Support the show", Locked: true},
		items: map[string]*podcastItemRow{},
		feed:  map[[2]int64]podcastPartRow{},
	}
	h.dbCap = true
	m.show.Title = "Example Show"
	m.show.Description = "A show"
	m.show.Language = "en"
	m.show.Category = "Arts"
	m.show.ArtworkURL = "/media/art.jpg"
	if h.db[sqlCounterBump] == nil {
		counters := map[[2]string]int{}
		h.db[sqlCounterBump] = func(a []any) (string, int64, error) {
			k := [2]string{argStr(a, 0), argStr(a, 1)}
			counters[k]++
			return fmt.Sprint(counters[k]), 0, nil
		}
	}
	h.db[sqlPodcastShow] = func([]any) (string, int64, error) { return mustJSON(m.show), 0, nil }
	h.db[sqlPodcastItemUpsert] = func(a []any) (string, int64, error) {
		m.items[argStr(a, 0)] = &podcastItemRow{
			ID: argStr(a, 0), Version: argInt(a, 1), Fmt: argInt(a, 2), Level: argStr(a, 4), Tiers: argStr(a, 5),
			GUID: argStr(a, 3), Problems: argStr(a, 10), Published: argStr(a, 6), Title: argStr(a, 7), XML: argStr(a, 8), Seen: argTime(a, 11), Built: argTime(a, 12),
		}
		return "", 1, nil
	}
	h.db[sqlPodcastItemDelete] = func(a []any) (string, int64, error) {
		_, ok := m.items[argStr(a, 0)]
		delete(m.items, argStr(a, 0))
		if ok {
			return "", 1, nil
		}
		return "", 0, nil
	}
	sorted := func(level string) []*podcastItemRow {
		var rows []*podcastItemRow
		for _, r := range m.items {
			if r.Level == level {
				rows = append(rows, r)
			}
		}
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].Published != rows[j].Published {
				return rows[i].Published > rows[j].Published
			}
			return rows[i].ID < rows[j].ID
		})
		return rows
	}
	h.db[sqlPodcastItemSizes] = func(a []any) (string, int64, error) {
		out := []int{}
		for _, r := range sorted(argStr(a, 0)) {
			out = append(out, escLen(r.XML))
		}
		return mustJSON(out), 0, nil
	}
	h.db[sqlPodcastItemsPage] = func(a []any) (string, int64, error) {
		rows := sorted(argStr(a, 0))
		off, n := int(argInt(a, 1)), int(argInt(a, 2))
		out := []string{}
		for i := off; i < len(rows) && i < off+n; i++ {
			out = append(out, rows[i].XML)
		}
		return mustJSON(out), 0, nil
	}
	h.db[sqlPodcastSetGUID] = func(a []any) (string, int64, error) {
		if m.show.PodcastGUID != "" {
			return "", 0, nil
		}
		m.show.PodcastGUID = argStr(a, 0)
		return "", 1, nil
	}
	h.db[sqlPodcastFeedInsertPart] = func(a []any) (string, int64, error) {
		k := [2]int64{argInt(a, 0), argInt(a, 1)}
		if _, dup := m.feed[k]; dup {
			h.t.Errorf("part %v inserted twice", k)
		}
		if len(argStr(a, 2)) > feedPartMax {
			h.t.Errorf("part of %d bytes", len(argStr(a, 2)))
		}
		m.feed[k] = podcastPartRow{Body: argStr(a, 2), ETag: argStr(a, 3)}
		return "", 1, nil
	}
	h.db[sqlPodcastClaimBuild] = func([]any) (string, int64, error) {
		m.show.BuildSeq++
		return fmt.Sprint(m.show.BuildSeq), 0, nil
	}
	h.db[sqlPodcastFlipGen] = func(a []any) (string, int64, error) {
		if m.show.FeedGen >= argInt(a, 0) {
			return "", 0, nil
		}
		m.show.FeedGen = argInt(a, 0)
		return "", 1, nil
	}
	h.db[sqlPodcastFeedDropOld] = func([]any) (string, int64, error) {
		var n int64
		for k := range m.feed {
			if k[0] < m.show.FeedGen {
				delete(m.feed, k)
				n++
			}
		}
		return "", n, nil
	}
	h.db[sqlPodcastFeedHead] = func([]any) (string, int64, error) {
		parts, etag, mixed := 0, "", false
		for k, p := range m.feed {
			if k[0] == m.show.FeedGen {
				mixed = mixed || (parts > 0 && p.ETag != etag)
				parts++
				etag = p.ETag
			}
		}
		if parts == 0 || mixed {
			return "[]", 0, nil
		}
		return mustJSON([]map[string]any{{"etag": etag, "parts": parts}}), 0, nil
	}
	h.db[sqlPodcastFeedPart] = func(a []any) (string, int64, error) {
		p, ok := m.feed[[2]int64{m.show.FeedGen, argInt(a, 0)}]
		if !ok {
			return "[]", 0, nil
		}
		return mustJSON([]map[string]any{{"body": p.Body, "etag": p.ETag}}), 0, nil
	}
	fakePodcastSyncSQL(h, m)
	return m
}

// body joins the parts of the current generation.
func (m *podcastModel) body() string {
	var b strings.Builder
	for i := int64(0); ; i++ {
		p, ok := m.feed[[2]int64{m.show.FeedGen, i}]
		if !ok {
			return b.String()
		}
		b.WriteString(p.Body)
	}
}

// storeFixtureItems builds and saves every fixture episode.
func storeFixtureItems(t *testing.T, h *fakeHost) {
	t.Helper()
	m := &mediaLookup{}
	for _, id := range []string{"e1", "e2", "e3", "e4", "e5"} {
		if err := saveItem(buildItem(fixtureEntry(t, h, id), podcastOrigin, m, ""), now()); err != nil {
			t.Fatal(err)
		}
	}
}

type rssDoc struct {
	Channel struct {
		Title       string `xml:"title"`
		Description string `xml:"description"`
		Language    string `xml:"language"`
		Image       struct {
			Href string `xml:"href,attr"`
		} `xml:"image"`
		Category struct {
			Text string `xml:"text,attr"`
		} `xml:"category"`
		Explicit string `xml:"explicit"`
		Items    []struct {
			Title     string `xml:"title"`
			GUID      string `xml:"guid"`
			Enclosure struct {
				URL    string `xml:"url,attr"`
				Length string `xml:"length,attr"`
				Type   string `xml:"type,attr"`
			} `xml:"enclosure"`
		} `xml:"item"`
	} `xml:"channel"`
}

func TestRebuildFeedPublicItemsOnly(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastDB(h)
	storeFixtureItems(t, h)
	if err := rebuildFeed(); err != nil {
		t.Fatal(err)
	}
	body := m.body()
	for _, gated := range []string{"Gated Paid Ep", "Gated Members Ep", "paid notes", "members notes"} {
		if strings.Contains(body, gated) {
			t.Errorf("gated text %q in the feed", gated)
		}
	}
	var doc rssDoc
	if err := xml.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	ch := doc.Channel
	if ch.Title != "Example Show" || ch.Description != "A show" || ch.Language != "en" ||
		ch.Image.Href != podcastOrigin+"/media/art.jpg" || ch.Category.Text != "Arts" || ch.Explicit != "false" {
		t.Fatalf("channel %+v", ch)
	}
	if len(ch.Items) != 3 {
		t.Fatalf("%d items, want 3", len(ch.Items))
	}
	for _, it := range ch.Items {
		if it.Title == "" || it.GUID == "" || it.Enclosure.URL == "" || it.Enclosure.Length == "" || it.Enclosure.Type == "" {
			t.Errorf("incomplete item %+v", it)
		}
	}
	// Newest first: e3, e2, e1.
	if ch.Items[0].Title != "Plain Ep" || ch.Items[2].GUID != "a&b<c" {
		t.Fatalf("order: %+v", ch.Items)
	}
	if m.show.PodcastGUID == "" || !strings.Contains(body, "<podcast:guid>"+m.show.PodcastGUID+"</podcast:guid>") {
		t.Fatalf("podcast guid %q", m.show.PodcastGUID)
	}
	for _, c := range h.dbCalls() {
		if c.sql == sqlPodcastItemsPage && c.args[0] != "public" {
			t.Fatalf("page read with level %v", c.args[0])
		}
	}
}

func TestRebuildFeedSerialOldestFirstAndUnchanged(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastDB(h)
	m.show.ShowType = "serial"
	storeFixtureItems(t, h)
	if err := rebuildFeed(); err != nil {
		t.Fatal(err)
	}
	var doc rssDoc
	if err := xml.Unmarshal([]byte(m.body()), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Channel.Items[0].Title != "Imported Ep" {
		t.Fatalf("serial order: %+v", doc.Channel.Items)
	}
	gen := m.show.FeedGen
	if err := rebuildFeed(); err != nil {
		t.Fatal(err)
	}
	if m.show.FeedGen != gen {
		t.Fatalf("unchanged feed got generation %d, was %d", m.show.FeedGen, gen)
	}
}

func TestStoreFeedGenerations(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastDB(h)
	big := strings.Repeat("é", feedPartMax) // 2 bytes each: 1 MiB, 3 parts
	for i := 1; i <= 2; i++ {
		if err := storeFeed(big+string(rune('a'+i)), `"x`+string(rune('0'+i))+`"`); err != nil {
			t.Fatal(err)
		}
	}
	if m.show.FeedGen != 2 {
		t.Fatalf("gen %d", m.show.FeedGen)
	}
	for k := range m.feed {
		if k[0] != 2 {
			t.Fatalf("old generation kept: %v", k)
		}
	}
	got := m.body()
	if got != big+"c" || !utf8Valid(m.feed) {
		t.Fatalf("body of %d bytes differs or a part cuts a character", len(got))
	}
	// A dead earlier attempt above the current generation is cleaned.
	m.feed[[2]int64{3, 0}] = podcastPartRow{Body: "stale"}
	m.show.BuildSeq = 3
	if err := storeFeed("fresh", `"y"`); err != nil {
		t.Fatal(err)
	}
	if m.body() != "fresh" || m.show.FeedGen != 4 {
		t.Fatalf("body %q gen %d", m.body(), m.show.FeedGen)
	}
}

func utf8Valid(feed map[[2]int64]podcastPartRow) bool {
	for _, p := range feed {
		if strings.ToValidUTF8(p.Body, "") != p.Body {
			return false
		}
	}
	return true
}

func TestFeedSize300Episodes(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastDB(h)
	notes := "<p>" + strings.Repeat("word ", 1000) + "</p>"
	for i := range 300 {
		e := episodeEntry("ep"+string(rune('a'+i%26))+strings.Repeat("x", i/26), "Episode", map[string]any{
			"audio": "/media/x.mp3", "audio_bytes": 1000.0, "audio_type": "audio/mpeg", "content": notes,
		})
		raw, _ := json.Marshal(e)
		var pe podcastEntry
		_ = json.Unmarshal(raw, &pe)
		if err := saveItem(buildItem(pe, podcastOrigin, &mediaLookup{}, ""), now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := rebuildFeed(); err != nil {
		t.Fatal(err)
	}
	body := m.body()
	if len(body) >= 4<<20 || len(body) > feedMaxBytes {
		t.Fatalf("body of %d bytes", len(body))
	}
	if n := strings.Count(body, "<item>"); n != 300 {
		t.Fatalf("%d items, want 300", n)
	}
	if parts := len(m.feed); parts < 2 {
		t.Fatalf("%d parts for %d bytes", parts, len(body))
	}
}

func TestAssembleFeedCapLeavesOldestOut(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastDB(h)
	frag := "<item>" + strings.Repeat("x", 1_000_000) + "</item>"
	for i, day := range []string{"01", "02", "03", "04", "05"} {
		m.items["i"+day] = &podcastItemRow{ID: "i" + day, Level: "public", XML: frag, Published: "2026-03-" + day + "T00:00:00Z"}
		_ = i
	}
	body, etag, left, err := assembleFeed()
	if err != nil {
		t.Fatal(err)
	}
	if left != 2 || len(body) > feedMaxBytes || !strings.HasPrefix(etag, `"`) || len(etag) != 18 {
		t.Fatalf("left %d, body %d bytes, etag %q", left, len(body), etag)
	}
}

// cjkEpisode saves an episode whose notes are n CJK characters of linked
// markup: the escaped JSON of its fragment is several times its raw size.
func cjkEpisode(t *testing.T, i, n int) {
	t.Helper()
	notes := "<p>" + strings.Repeat("<a href=\"https://example.com/?a=1&b=2\">日本語の説明</a>", n/6) + "</p>"
	e := episodeEntry(fmt.Sprintf("cjk%03d", i), "エピソード", map[string]any{
		"audio": "/media/x.mp3", "audio_bytes": 1000.0, "audio_type": "audio/mpeg", "content": notes,
	})
	e["published_at"] = fmt.Sprintf("2026-01-01T00:%02d:00Z", i)
	raw, _ := json.Marshal(e)
	var pe podcastEntry
	_ = json.Unmarshal(raw, &pe)
	if err := saveItem(buildItem(pe, podcastOrigin, &mediaLookup{}, ""), now()); err != nil {
		t.Fatal(err)
	}
}

// Core measures db.query results on HTML-escaped JSON and returns no rows
// over 1 MiB; the route answer is JSON too, capped at 4 MiB.
func TestFeedWithinCoreCapsOnEscapedJSON(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastDB(h)
	for i := range 60 {
		cjkEpisode(t, i, 12000)
	}
	if err := rebuildFeed(); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	for _, it := range m.items {
		if len(it.XML) > itemMax {
			t.Fatalf("fragment of %d bytes", len(it.XML))
		}
	}
	if n := strings.Count(m.body(), "<item>"); n != 60 {
		t.Fatalf("%d items, want 60", n)
	}
	res := servePodcastFeed(feedRequest(nil))
	if res.Status != 200 {
		t.Fatalf("status %d", res.Status)
	}
	raw, _ := json.Marshal(res)
	if len(raw) > 4<<20 {
		t.Fatalf("route answer of %d bytes", len(raw))
	}
}

func TestFeedCapCountsEscapedBytes(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastDB(h)
	// 40 KB each of "<": 240 KB escaped per fragment, 16 of them go over the cap.
	frag := "<item>" + strings.Repeat("<", 40_000) + "</item>"
	for i := range 20 {
		m.items[fmt.Sprint("i", i)] = &podcastItemRow{ID: fmt.Sprint("i", i), Level: "public", XML: frag, Published: fmt.Sprintf("2026-03-%02dT00:00:00Z", i+1)}
	}
	if err := rebuildFeed(); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	res := servePodcastFeed(feedRequest(nil))
	raw, _ := json.Marshal(res)
	if res.Status != 200 || len(raw) > 4<<20 || strings.Count(res.Body, "<item>") >= 20 {
		t.Fatalf("status %d, answer %d bytes, %d items", res.Status, len(raw), strings.Count(res.Body, "<item>"))
	}
}

// A build that is still writing when a newer one flips must neither delete
// the newer generation nor mix its parts into it.
func TestStoreFeedConcurrentBuilds(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastDB(h)
	insert := h.db[sqlPodcastFeedInsertPart]
	nested := false
	h.db[sqlPodcastFeedInsertPart] = func(a []any) (string, int64, error) {
		if !nested && argInt(a, 1) == 0 { // first part of the first build
			nested = true
			if err := storeFeed(strings.Repeat("b", feedPartMax*2+5), `"b"`); err != nil {
				t.Errorf("second build: %v", err)
			}
		}
		return insert(a)
	}
	err := storeFeed(strings.Repeat("a", feedPartMax*3), `"a"`)
	if !errors.Is(err, errPodcastRace) {
		t.Fatalf("slower build: %v", err)
	}
	if m.show.FeedGen != 2 || m.body() != strings.Repeat("b", feedPartMax*2+5) {
		t.Fatalf("gen %d, body of %d bytes", m.show.FeedGen, len(m.body()))
	}
	for k := range m.feed {
		if k[0] != 2 {
			t.Fatalf("stray part %v", k)
		}
	}
}

// A generation that holds parts of two builds is no generation: it gets
// rebuilt instead of being treated as up to date.
func TestMixedGenerationIsRebuilt(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastDB(h)
	storeFixtureItems(t, h)
	m.show.FeedGen, m.show.BuildSeq = 1, 1
	m.feed[[2]int64{1, 0}] = podcastPartRow{Body: "x", ETag: `"one"`}
	m.feed[[2]int64{1, 1}] = podcastPartRow{Body: "y", ETag: `"two"`}
	if head, err := currentFeedHead(); err != nil || head != nil {
		t.Fatalf("head %v %v", head, err)
	}
	if err := rebuildFeed(); err != nil {
		t.Fatal(err)
	}
	if m.show.FeedGen != 2 || !strings.Contains(m.body(), "Plain Ep") {
		t.Fatalf("gen %d", m.show.FeedGen)
	}
}

// fakePodcastSyncSQL adds the statements of the head sync and the walk.
func fakePodcastSyncSQL(h *fakeHost, m *podcastModel) {
	idsOf := func(a []any) []string {
		var ids []string
		_ = json.Unmarshal([]byte(argStr(a, 0)), &ids)
		return ids
	}
	h.db[sqlPodcastItemStates] = func(a []any) (string, int64, error) {
		out := []map[string]any{}
		for _, id := range idsOf(a) {
			if r, ok := m.items[id]; ok {
				out = append(out, map[string]any{"entity_id": id, "version": r.Version, "fmt": r.Fmt, "built_at": r.Built.Format(time.RFC3339Nano)})
			}
		}
		return mustJSON(out), 0, nil
	}
	h.db[sqlPodcastItemsSeen] = func(a []any) (string, int64, error) {
		for _, id := range idsOf(a) {
			m.items[id].Seen = argTime(a, 1)
		}
		return "", 0, nil
	}
	h.db[sqlPodcastItemsDrop] = func(a []any) (string, int64, error) {
		var n int64
		for _, id := range idsOf(a) {
			if _, ok := m.items[id]; ok {
				delete(m.items, id)
				n++
			}
		}
		return "", n, nil
	}
	h.db[sqlPodcastItemsUnseen] = func(a []any) (string, int64, error) {
		var n int64
		for id, r := range m.items {
			if r.Seen.Before(argTime(a, 0)) {
				delete(m.items, id)
				n++
			}
		}
		return "", n, nil
	}
	h.db[sqlPodcastWalkStart] = func(a []any) (string, int64, error) {
		s := argStr(a, 0)
		m.show.ReconcileStartedAt, m.show.ReconcileCursor = &s, ""
		return "", 1, nil
	}
	h.db[sqlPodcastWalkCursor] = func(a []any) (string, int64, error) {
		m.show.ReconcileCursor = argStr(a, 0)
		return "", 1, nil
	}
	h.db[sqlPodcastWalkFinished] = func([]any) (string, int64, error) {
		m.show.ReconcileStartedAt, m.show.ReconcileCursor = nil, ""
		return "", 1, nil
	}
}

package main

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"
)

// fakePrivateDB answers the private feed statements from the store model with
// the filter the SQL applies: a level in $1, or the tiers level with a tier in $2.
func fakePrivateDB(h *fakeHost, m *podcastModel) {
	pick := func(a []any) []*podcastItemRow {
		var levels, tiers []string
		_ = json.Unmarshal([]byte(argStr(a, 0)), &levels)
		_ = json.Unmarshal([]byte(argStr(a, 1)), &tiers)
		var rows []*podcastItemRow
		for _, r := range m.items {
			ok := false
			for _, l := range levels {
				ok = ok || r.Level == l
			}
			if r.Level == "tiers" {
				var have []string
				_ = json.Unmarshal([]byte(r.Tiers), &have)
				for _, x := range have {
					for _, y := range tiers {
						ok = ok || x == y
					}
				}
			}
			if ok {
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
	h.db[sqlPodcastPrivateStamp] = func(a []any) (string, int64, error) {
		rows := pick(a)
		size := 0
		for _, r := range rows {
			size += escLen(r.XML)
		}
		return mustJSON(map[string]any{"n": len(rows), "built": "t", "size": size}), 0, nil
	}
	h.db[sqlPodcastPrivateSizes] = func(a []any) (string, int64, error) {
		out := []int{}
		for _, r := range pick(a) {
			out = append(out, escLen(r.XML))
		}
		return mustJSON(out), 0, nil
	}
	h.db[sqlPodcastPrivatePage] = func(a []any) (string, int64, error) {
		rows := pick(a)
		off, n := int(argInt(a, 2)), int(argInt(a, 3))
		out := []string{}
		for i := off; i < len(rows) && i < off+n; i++ {
			out = append(out, rows[i].XML)
		}
		return mustJSON(out), 0, nil
	}
}

// privateFixture is the show's five episodes plus a gold and a silver one.
func privateFixture(t *testing.T) (*fakeHost, *podcastModel) {
	t.Helper()
	h := podcastFixture(t)
	return h, seedPrivate(t, h)
}

// seedPrivate puts the private fixture's episodes into the store of h.
func seedPrivate(t *testing.T, h *fakeHost) *podcastModel {
	t.Helper()
	m := fakePodcastDB(h)
	fakePrivateDB(h, m)
	audio := func(id string) map[string]any {
		return map[string]any{"audio": "/media/" + id + ".mp3", "audio_bytes": 10.0, "audio_type": "audio/mpeg"}
	}
	gold, silver := audio("e6"), audio("e7")
	gold["access"] = map[string]any{"level": "tiers", "tiers": []any{"gold"}}
	silver["access"] = map[string]any{"level": "tiers", "tiers": []any{"silver"}}
	h.entities = append(h.entities, episodeEntry("e6", "Gold Ep", gold), episodeEntry("e7", "Silver Ep", silver))
	m2 := &mediaLookup{}
	for _, id := range []string{"e1", "e2", "e3", "e4", "e5", "e6", "e7"} {
		if err := saveItem(buildItem(fixtureEntry(t, h, id), podcastOrigin, m2, ""), now()); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func TestAssemblePrivateHoldsPaidAndTierEpisodes(t *testing.T) {
	_, m := privateFixture(t)
	url := privateFeedURL(podcastOrigin, strings.Repeat("A", 43))
	body, err := assemblePrivate(m.show, podcastOrigin, url, []string{"gold"})
	etag, _ := privateETag(m.show, podcastOrigin, url, []string{"gold"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Imported Ep", "Publisher Ep", "Plain Ep", "Gated Paid Ep", "Gated Members Ep", "Gold Ep"} {
		if !strings.Contains(body, want) {
			t.Errorf("private feed lacks %q", want)
		}
	}
	if strings.Contains(body, "Silver Ep") {
		t.Error("private feed holds another tier's episode")
	}
	if !strings.Contains(body, "<itunes:block>yes</itunes:block>") {
		t.Error("private feed is not blocked from directories")
	}
	if strings.Contains(body, "itunes:new-feed-url") {
		t.Error("private feed redirects apps")
	}
	if !strings.Contains(body, url) || etag == "" {
		t.Error("private feed lacks its own address or etag")
	}
	none, err := assemblePrivate(m.show, podcastOrigin, url, nil)
	if err != nil || strings.Contains(none, "Gold Ep") || !strings.Contains(none, "Gated Paid Ep") {
		t.Errorf("no tiers: err %v", err)
	}
}

func TestPublicFeedHasNoBlock(t *testing.T) {
	_, m := builtFeed(t)
	if strings.Contains(m.body(), "itunes:block") {
		t.Error("public feed carries itunes:block")
	}
}

func TestLapsedFeed(t *testing.T) {
	_, m := privateFixture(t)
	body, etag := lapsedFeed(m.show, podcastOrigin, privateFeedURL(podcastOrigin, strings.Repeat("A", 43)))
	if n := strings.Count(body, "<item>"); n != 1 {
		t.Fatalf("%d items, want 1", n)
	}
	if strings.Contains(body, "<enclosure") || !strings.Contains(body, "Your support has ended") ||
		!strings.Contains(body, "<link>"+podcastOrigin+"/subscribe</link>") || etag == "" {
		t.Errorf("lapsed feed: %s", body)
	}
}

func TestPrivateSQLHasNoPublic(t *testing.T) {
	for _, s := range []string{sqlPodcastPrivateSizes, sqlPodcastPrivatePage} {
		if strings.Contains(strings.ToLower(s), "public") {
			t.Error("private SQL names a level")
		}
	}
}

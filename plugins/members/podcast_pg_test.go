package main

import (
	"strings"
	"testing"
	"time"
)

// Real-Postgres run of every podcast statement. It skips when
// MEMBERS_TEST_DATABASE_URL is unset (newsletter_pg_test.go).

func TestPodcastStoreSQLPG(t *testing.T) {
	_ = openPG(t)
	clock := time.Date(2027, 4, 1, 12, 0, 0, 0, time.UTC)
	useClock(t, clock)

	show, err := loadShow()
	if err != nil {
		t.Fatal(err)
	}
	if show.ContentType != "episode" || show.FeedGen != 0 || !show.Locked || show.FundingURL != "/subscribe" {
		t.Fatalf("show defaults: %+v", show)
	}

	items := []builtItem{
		{EntityID: "a", GUID: "g-a", Level: "public", Title: "Old", XML: "<item>old</item>", Published: clock.Add(-48 * time.Hour), Version: 1},
		{EntityID: "b", GUID: "g-b", Level: "public", Title: "New", XML: "<item>new</item>", Published: clock.Add(-24 * time.Hour), Version: 1, Problems: []string{"no_size"}},
		{EntityID: "c", GUID: "g-c", Level: "paid", Title: "Gated", XML: "<item>gated</item>", Published: clock, Version: 1, Tiers: []string{"gold"}},
	}
	for _, it := range items {
		if err := saveItem(it, clock); err != nil {
			t.Fatal(err)
		}
	}
	items[0].Version = 2
	if err := saveItem(items[0], clock); err != nil { // the upsert path
		t.Fatal(err)
	}
	var page []string
	if err := dbJSON(sqlPodcastItemsPage, &page, podcastPublic, 0); err != nil {
		t.Fatal(err)
	}
	if strings.Join(page, "") != "<item>new</item><item>old</item>" {
		t.Fatalf("page %v", page)
	}
	if err := rebuildFeed(); err != nil {
		t.Fatal(err)
	}
	if err := rebuildFeed(); err != nil { // unchanged: no new generation
		t.Fatal(err)
	}
	show, _ = loadShow()
	if show.FeedGen != 1 || len(show.PodcastGUID) != 36 {
		t.Fatalf("gen %d guid %q", show.FeedGen, show.PodcastGUID)
	}
	var head []struct {
		ETag  string `json:"etag"`
		Parts int    `json:"parts"`
	}
	if err := dbJSON(sqlPodcastFeedHead, &head); err != nil || len(head) != 1 || head[0].Parts != 1 {
		t.Fatalf("head %v %v", head, err)
	}
	var part []struct {
		Body string `json:"body"`
		ETag string `json:"etag"`
	}
	if err := dbJSON(sqlPodcastFeedPart, &part, 0); err != nil || len(part) != 1 || part[0].ETag != head[0].ETag {
		t.Fatalf("part %v %v", part, err)
	}
	if strings.Contains(part[0].Body, "gated") || !strings.Contains(part[0].Body, "<item>new</item>") {
		t.Fatalf("body %.200q", part[0].Body)
	}
	if err := dbJSON(sqlPodcastFeedPart, &part, 5); err != nil || len(part) != 0 {
		t.Fatalf("missing part %v %v", part, err)
	}
	if n, err := dbExecN(sqlPodcastItemDelete, "a"); err != nil || n != 1 {
		t.Fatalf("delete %d %v", n, err)
	}
	if err := rebuildFeed(); err != nil {
		t.Fatal(err)
	}
	if show, _ = loadShow(); show.FeedGen != 2 {
		t.Fatalf("gen %d after a change", show.FeedGen)
	}
}

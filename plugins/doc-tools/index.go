package main

import (
	"fmt"
	"strconv"
)

const (
	shardSize = 50
	textCap   = 2000
	indexTTL  = 300
	metaKey   = "idx:meta"
)

// indexEntry is one searchable doc. The body is kept as plain text only.
type indexEntry struct {
	ID      string `json:"id"`
	Title   string `json:"t"`
	Section string `json:"s"`
	Group   string `json:"g"`
	Path    string `json:"p"`
	Desc    string `json:"d"`
	Text    string `json:"x"`
}

type indexMeta struct {
	Slug   string `json:"slug"`
	Shards int    `json:"shards"`
	Built  string `json:"built"`
}

func shardKey(n int) string { return "idx:" + strconv.Itoa(n) }

// loadIndex returns the search index for slug: the kv shards while they are
// complete and current, else a fresh build that is stored for the next call.
// A kv failure never fails the call; the fresh index is used from memory.
func loadIndex(slug string) ([]indexEntry, error) {
	if entries, ok := readShards(slug); ok {
		return entries, nil
	}
	entries, err := buildIndex(slug)
	if err != nil {
		return nil, err
	}
	storeIndex(slug, entries)
	return entries, nil
}

func readShards(slug string) ([]indexEntry, bool) {
	var meta indexMeta
	if ok, err := kvGet(metaKey, &meta); err != nil || !ok || meta.Slug != slug || meta.Shards < 0 {
		return nil, false
	}
	var entries []indexEntry
	for n := range meta.Shards {
		var shard []indexEntry
		if ok, err := kvGet(shardKey(n), &shard); err != nil || !ok {
			return nil, false
		}
		entries = append(entries, shard...)
	}
	return entries, true
}

// buildIndex lists the published docs and keeps what search needs of each.
func buildIndex(slug string) ([]indexEntry, error) {
	docs, err := listPublished(slug)
	if err != nil {
		return nil, fmt.Errorf("list docs: %w", err)
	}
	byID := make(map[string]entity, len(docs))
	for _, d := range docs {
		byID[d.ID] = d
	}
	entries := make([]indexEntry, 0, len(docs))
	for _, d := range docs {
		section, group := sectionAndGroup(d, byID)
		desc := d.attr("description")
		entries = append(entries, indexEntry{
			ID: d.ID, Title: d.Name, Section: section, Group: group, Path: d.Path, Desc: desc,
			Text: plainText(desc+" "+d.attr("content"), textCap),
		})
	}
	return entries, nil
}

// storeIndex writes the shards, then the meta key last, so a reader never
// sees a meta without its shards. Errors are logged and ignored.
func storeIndex(slug string, entries []indexEntry) {
	shards := 0
	for i := 0; i < len(entries); i += shardSize {
		end := min(i+shardSize, len(entries))
		if err := kvSetTTL(shardKey(shards), entries[i:end], indexTTL); err != nil {
			logf("warn", "index shard not stored: %v", err)
			return
		}
		shards++
	}
	meta := indexMeta{Slug: slug, Shards: shards, Built: now().UTC().Format("2006-01-02T15:04:05Z")}
	if err := kvSetTTL(metaKey, meta, indexTTL); err != nil {
		logf("warn", "index meta not stored: %v", err)
	}
}

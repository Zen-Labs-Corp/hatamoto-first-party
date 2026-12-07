package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	shardBytes = 200 << 10 // kv refuses values over 256 KiB; leave room
	textCap    = 2000
	descCap    = 300
	indexTTL   = 300
	metaKey    = "idx:meta"
)

// indexEntry is one searchable doc. The body is kept as plain text only.
type indexEntry struct {
	ID      string `json:"id"`
	Title   string `json:"t"`
	Section string `json:"s"`
	Group   string `json:"g"`
	Path    string `json:"p"`
	Text    string `json:"x"` // starts with the description
	DescLen int    `json:"n"` // runes of Text that are the description
}

// indexDoc is what the build keeps of a listed doc: no attributes, no HTML.
type indexDoc struct {
	ID, ParentID, Slug, Name, NavTitle, Path string
	Text                                     string
	DescLen                                  int
}

func toIndexDoc(e entity) indexDoc {
	desc := capRunes(collapse(e.attr("description")), descCap)
	dl := utf8.RuneCountInString(desc)
	body := plainText(e.attr("content"), max(textCap-dl-1, 0))
	return indexDoc{
		ID: e.ID, ParentID: e.ParentID, Slug: e.Slug, Name: e.Name, NavTitle: e.attr("nav_title"), Path: e.Path,
		Text: strings.TrimSpace(desc + " " + body), DescLen: dl,
	}
}

func capRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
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
	docs, err := listPublished(slug, toIndexDoc)
	if err != nil {
		return nil, fmt.Errorf("list docs: %w", err)
	}
	byID := make(map[string]indexDoc, len(docs))
	for _, d := range docs {
		byID[d.ID] = d
	}
	entries := make([]indexEntry, 0, len(docs))
	for _, d := range docs {
		section, group := sectionAndGroup(d, byID)
		entries = append(entries, indexEntry{
			ID: d.ID, Title: d.Name, Section: section, Group: group, Path: d.Path, Text: d.Text, DescLen: d.DescLen,
		})
	}
	return entries, nil
}

// storeIndex writes the shards, then the meta key last, so a reader never
// sees a meta without its shards. A shard is filled by encoded size, the way
// the guest wire encodes it, and closed before it nears the kv value cap.
// Errors are logged and ignored.
func storeIndex(slug string, entries []indexEntry) {
	shards := 0
	flush := func(shard []indexEntry) bool {
		if err := kvSetTTL(shardKey(shards), shard, indexTTL); err != nil {
			logf("warn", "index shard not stored: %v", err)
			return false
		}
		shards++
		return true
	}
	var shard []indexEntry
	size := 0
	for _, e := range entries {
		n := encodedLen(e) + 1
		if len(shard) > 0 && size+n > shardBytes {
			if !flush(shard) {
				return
			}
			shard, size = nil, 0
		}
		shard = append(shard, e)
		size += n
	}
	if len(shard) > 0 && !flush(shard) {
		return
	}
	meta := indexMeta{Slug: slug, Shards: shards, Built: now().UTC().Format("2006-01-02T15:04:05Z")}
	if err := kvSetTTL(metaKey, meta, indexTTL); err != nil {
		logf("warn", "index meta not stored: %v", err)
	}
}

// encodedLen is the size of v on the guest wire (HTML characters escaped).
func encodedLen(v any) int {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(v)
	return buf.Len()
}

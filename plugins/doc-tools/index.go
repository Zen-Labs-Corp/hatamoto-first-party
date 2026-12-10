package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"runtime"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	shardBytes = 200 << 10 // kv refuses values over 256 KiB; leave room
	textCap    = 2000
	descCap    = 300
	indexTTL   = 300
	metaKey    = "idx:meta"
)

// cacheMaxBytes is the most the retained index may weigh. The guest has 16 MiB
// of linear memory (memory_pages 256) and Go's GC lets the heap grow to about
// twice what is live before it collects, and runs out of memory instead of
// collecting when memory.grow fails. So the live index must stay near a
// quarter of linear memory, leaving room for the binary, the shard being
// decoded and the next index during a reload. A var so tests can shrink it.
var cacheMaxBytes = 4 << 20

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
	Ver    string `json:"ver,omitempty"` // unique per build; the cache key
}

// searchEntry is an index entry with its lower-cased title and text, made once per load.
type searchEntry struct {
	indexEntry
	title, text string // lower-cased; the same string as the original when lowering changes nothing
	descEnd     int    // byte offset in text where the description ends
	prepared    bool   // false: title, text and descEnd are not set; rank lowers per entry
}

type indexCache struct {
	slug, ver string
	entries   []searchEntry
}

// cachedIndex lives as long as the wasm instance; every request checks it against idx:meta.
var cachedIndex *indexCache

// refusedSlug and refusedVer name the last index too big to keep: the warning
// is logged once per version and the size is not estimated again for it.
var refusedSlug, refusedVer string

// estimateRuns counts estimateBytes calls, for tests.
var estimateRuns int

func resetIndexCache() { cachedIndex, refusedSlug, refusedVer = nil, "", "" }

func shardKey(n int) string { return "idx:" + strconv.Itoa(n) }

// loadIndex returns the search index for slug, ready to rank. The parsed index
// stays in memory while idx:meta still carries its version; otherwise it comes
// from the kv shards while they are complete and current, else from a fresh
// build that is stored for the next call. A kv failure never fails the call;
// the fresh index is used from memory.
func loadIndex(slug string) ([]searchEntry, error) {
	var meta indexMeta
	ok, err := kvGet(metaKey, &meta)
	metaOK := err == nil && ok && meta.Slug == slug && meta.Shards >= 0
	if c := cachedIndex; metaOK && meta.Ver != "" && c != nil && c.slug == slug && c.ver == meta.Ver {
		return c.entries, nil
	}
	if cachedIndex != nil {
		// Drop the old index and collect it before the new one is built; Go
		// would otherwise hold both until the next cycle. Reload path only.
		cachedIndex = nil
		runtime.GC()
	}
	if metaOK {
		if entries, ok := readShards(meta); ok {
			return keep(slug, meta.Ver, entries), nil
		}
	}
	entries, err := buildIndex(slug)
	if err != nil {
		return nil, err
	}
	ver := storeIndex(slug, entries)
	return keep(slug, ver, entries), nil
}

func readShards(meta indexMeta) ([]indexEntry, bool) {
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

// prepare lower-cases title and text once and finds where the description ends.
func prepare(es []indexEntry) []searchEntry {
	out := make([]searchEntry, len(es))
	for i, e := range es {
		out[i] = lowerEntry(e)
	}
	return out
}

func lowerEntry(e indexEntry) searchEntry {
	text, title := lower(e.Text), lower(e.Title)
	if text == e.Text {
		text = e.Text
	}
	if title == e.Title {
		title = e.Title
	}
	return searchEntry{indexEntry: e, title: title, text: text, descEnd: descEnd(text, e.DescLen), prepared: true}
}

// descEnd is the byte offset after the first n runes of s (len(s) if it has fewer).
func descEnd(s string, n int) int {
	if n <= 0 {
		return 0
	}
	runes := 0
	for i := range s {
		if runes == n {
			return i
		}
		runes++
	}
	return len(s)
}

// keep returns es ready to rank. With a version and a fit in the memory
// budget it lowers the entries once and retains them for the next request.
// The size is estimated before any lowered copy is made, so an index over
// budget is ranked the way it was before the cache: each entry lowered while
// it is scored and then dropped.
func keep(slug, ver string, es []indexEntry) []searchEntry {
	if ver == "" {
		return unprepared(es)
	}
	if refusedSlug == slug && refusedVer == ver {
		return unprepared(es)
	}
	if estimateBytes(es, cacheMaxBytes) > cacheMaxBytes {
		refusedSlug, refusedVer = slug, ver
		logf("warn", "search index too large to keep in memory: over %d bytes", cacheMaxBytes)
		return unprepared(es)
	}
	out := prepare(es)
	cachedIndex = &indexCache{slug: slug, ver: ver, entries: out}
	return out
}

func unprepared(es []indexEntry) []searchEntry {
	out := make([]searchEntry, len(es))
	for i, e := range es {
		out[i].indexEntry = e
	}
	return out
}

// estimateBytes is the memory the prepared index will hold: the entries as
// decoded plus the lower-cased title and text that prepare keeps (see
// loweredBytes), without making any copy. It stops once the total passes
// limit, so an index over budget is not measured in full.
func estimateBytes(es []indexEntry, limit int) int {
	estimateRuns++
	n := 0
	for _, e := range es {
		n += 160 + len(e.ID) + len(e.Title) + len(e.Section) + len(e.Group) + len(e.Path) + len(e.Text) + loweredBytes(e.Title) + loweredBytes(e.Text)
		if n > limit {
			break
		}
	}
	return n
}

// loweredBytes is the size of lower(s) when prepare keeps it as a separate
// string, and 0 when lower(s) equals s and the original is reused. Lowering
// can change the length (U+023A grows from 2 to 3 bytes), and an invalid byte
// becomes U+FFFD, as in strings.Map.
func loweredBytes(s string) int {
	n, same := 0, true
	for _, r := range s {
		l := unicode.ToLower(r)
		same = same && l == r
		n += utf8.RuneLen(l)
	}
	if same && n == len(s) {
		return 0
	}
	return n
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
// Errors are logged and ignored. It returns the version written to the meta
// key, or "" when any write failed.
func storeIndex(slug string, entries []indexEntry) string {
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
				return ""
			}
			shard, size = nil, 0
		}
		shard = append(shard, e)
		size += n
	}
	if len(shard) > 0 && !flush(shard) {
		return ""
	}
	ver := strconv.FormatInt(now().UnixNano(), 36) + "-" + strconv.FormatUint(rand.Uint64(), 36)
	meta := indexMeta{Slug: slug, Shards: shards, Built: now().UTC().Format("2006-01-02T15:04:05Z"), Ver: ver}
	if err := kvSetTTL(metaKey, meta, indexTTL); err != nil {
		logf("warn", "index meta not stored: %v", err)
		return ""
	}
	return ver
}

// encodedLen is the size of v on the guest wire (HTML characters escaped).
func encodedLen(v any) int {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(v)
	return buf.Len()
}

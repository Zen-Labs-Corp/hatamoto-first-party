package main

import (
	"encoding/json"
	"time"

	"hatamoto.dev/sdk"
)

// The Collections screen: list, create, edit and delete collections.

// maxCollectionBodyBytes is the body cap of POST /admin/collections: 500
// product ids of up to 64 characters do not fit the shared cap.
const maxCollectionBodyBytes = 40 << 10

const builtinChangeNotice = "The built-in collection cannot be changed."

// sqlCollectionInsert adds a collection unless there are 100 already or the
// slug is taken: {id} is null in both cases and {full} tells them apart.
const sqlCollectionInsert = `WITH n AS (SELECT count(*) AS c FROM collections),
ins AS (INSERT INTO collections (slug, title, description, kind, match, rules, entry_ids, sort, published, created_at, updated_at)
  SELECT $1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8, $9::boolean, $10::timestamptz, $10::timestamptz
  WHERE (SELECT c FROM n) < 100
  ON CONFLICT (slug) DO NOTHING RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM ins), 'full', (SELECT c FROM n) >= 100)`

// sqlCollectionUpdate saves collection $1 when its updated_at is still $12
// and no other collection has the slug; a renamed collection drops the cache
// row of its old slug and the row of the slug it keeps goes stale, so the old
// members are not served as fresh when the refresh after the save fails. The answer tells which of the checks failed.
const sqlCollectionUpdate = `WITH cur AS (SELECT id, slug FROM collections WHERE id = $1),
dup AS (SELECT 1 FROM collections o WHERE o.slug = $2 AND o.id <> $1),
up AS (UPDATE collections SET slug = $2, title = $3, description = $4, kind = $5, match = $6, rules = $7::jsonb,
    entry_ids = $8::jsonb, sort = $9, published = $10::boolean, updated_at = $11::timestamptz
  WHERE id = $1 AND updated_at = $12::timestamptz AND NOT EXISTS (SELECT 1 FROM dup) RETURNING id),
gone AS (DELETE FROM collection_members WHERE slug IN (SELECT slug FROM cur) AND slug <> $2
  AND EXISTS (SELECT 1 FROM up)),
mark AS (UPDATE collection_members SET stale = true, gen = gen + 1 WHERE slug = $2 AND EXISTS (SELECT 1 FROM up))
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM up), 'dup', EXISTS (SELECT 1 FROM dup))`

// sqlCollectionDelete removes the collection with slug $1 and its cache row.
const sqlCollectionDelete = `WITH d AS (DELETE FROM collections WHERE slug = $1 RETURNING slug),
m AS (DELETE FROM collection_members WHERE slug IN (SELECT slug FROM d))
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM d))`

// collectionItem is one line of GET /admin/collections: the collection and
// the size of its cache, null when it has none yet.
type collectionItem struct {
	collection
	Count   *int `json:"count"`
	Builtin bool `json:"builtin"`
}

// serveCollections answers GET /admin/collections with every collection,
// drafts included, the built-in one first.
func serveCollections(sdk.HTTPRequest) sdk.HTTPResponse {
	cs, err := readCollections(false)
	if err != nil {
		logStep("collections list", err)
		return unavailable()
	}
	counts, err := memberCounts()
	if err != nil {
		logStep("collection counts", err)
		counts = map[string]int{}
	}
	out := make([]collectionItem, len(cs))
	for i, c := range cs {
		out[i] = collectionItem{collection: normalizeCollection(c), Builtin: c.Slug == slugAll}
		if n, ok := counts[c.Slug]; ok && !hasStockRule(c) {
			out[i].Count = &n
		}
	}
	return jsonReply(200, map[string]any{"ok": true, "collections": out,
		"limits": map[string]int{"rules": maxCollectionRules, "entries": maxCollectionEntries, "collections": maxCollections}})
}

// collectionsPost is the body of POST /admin/collections. Op save creates a
// collection (id 0) or saves one (was is its updated_at); op delete removes
// the collection with Slug.
type collectionsPost struct {
	Op         string     `json:"op"`
	Was        string     `json:"was"`
	Collection collection `json:"collection"`
	Slug       string     `json:"slug"`
}

// normalizeCollection gives a collection non-null lists.
func normalizeCollection(c collection) collection {
	if c.Rules == nil {
		c.Rules = []collectionRule{}
	}
	if c.EntryIDs == nil {
		c.EntryIDs = []string{}
	}
	return c
}

// serveCollectionsPost answers POST /admin/collections.
func serveCollectionsPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in collectionsPost
	if decodeBodyMax(r, &in, maxCollectionBodyBytes) != "" || (in.Op != "save" && in.Op != "delete") {
		return failReply(400, "bad request")
	}
	if !ownerOnly(r.User) {
		return forbidden()
	}
	if in.Op == "delete" {
		return deleteCollection(in.Slug)
	}
	return saveCollection(in)
}

func deleteCollection(slug string) sdk.HTTPResponse {
	if slug == slugAll {
		return failReply(409, builtinChangeNotice)
	}
	if !collectionSlugRe.MatchString(slug) {
		return failReply(400, "bad request")
	}
	var res struct {
		Done bool `json:"done"`
	}
	if err := dbJSON(sqlCollectionDelete, &res, slug); err != nil {
		logStep("collection delete", err)
		return unavailable()
	}
	if !res.Done {
		return jsonReply(409, failBody("changed"))
	}
	return jsonReply(200, map[string]any{"ok": true})
}

func saveCollection(in collectionsPost) sdk.HTTPResponse {
	c := normalizeCollection(in.Collection)
	if c.Slug == slugAll {
		return failReply(409, builtinChangeNotice)
	}
	if msg := validateCollection(c); msg != "" {
		return failReply(400, msg)
	}
	if c.ID < 0 || c.ID > maxPathID || (c.ID > 0 && in.Was == "") {
		return failReply(400, "bad request")
	}
	if c.ID > 0 {
		if _, err := time.Parse(time.RFC3339Nano, in.Was); err != nil {
			return failReply(400, "bad request")
		}
	}
	rules, err1 := json.Marshal(c.Rules)
	ids, err2 := json.Marshal(c.EntryIDs)
	if err1 != nil || err2 != nil {
		return unavailable()
	}
	at := now().UTC().Format("2006-01-02T15:04:05.000000Z")
	if c.ID == 0 {
		var res struct {
			ID   *int64 `json:"id"`
			Full bool   `json:"full"`
		}
		if err := dbJSON(sqlCollectionInsert, &res, c.Slug, c.Title, c.Description, c.Kind, c.Match,
			string(rules), string(ids), c.Sort, c.Published, at); err != nil {
			logStep("collection save", err)
			return unavailable()
		}
		switch {
		case res.Full:
			return failReply(400, "A shop takes up to 100 collections.")
		case res.ID == nil:
			return failReply(409, "Another collection already has that slug.")
		}
		c.ID = *res.ID
	} else {
		var res struct {
			Done bool `json:"done"`
			Dup  bool `json:"dup"`
		}
		if err := dbJSON(sqlCollectionUpdate, &res, c.ID, c.Slug, c.Title, c.Description, c.Kind, c.Match,
			string(rules), string(ids), c.Sort, c.Published, at, in.Was); err != nil {
			logStep("collection save", err)
			return unavailable()
		}
		switch {
		case res.Dup:
			return failReply(409, "Another collection already has that slug.")
		case !res.Done:
			return jsonReply(409, failBody("changed"))
		}
	}
	c.UpdatedAt = at
	body := map[string]any{"ok": true, "id": c.ID, "updated_at": at, "count": nil}
	// The cache is best effort: the collection is saved either way.
	if s, err := readSettings(); err != nil {
		logStep("collection cache", err)
	} else if all, err := refreshMembers([]collection{c}, s.Currency, now(), nil); all != nil {
		if err != nil {
			logStep("collection cache", err)
		}
		if !hasStockRule(c) {
			body["count"] = len(all[c.Slug])
		}
	} else if err != nil {
		logStep("collection cache", err)
	}
	return jsonReply(200, body)
}

package main

import (
	"encoding/json"
	"time"
)

// Collections live in `collections`; `collection_members` caches the member
// summaries per slug. A host error never writes the cache.

const membersMaxAge = 60 * time.Minute

const collectionColumns = `jsonb_build_object('id', c.id, 'slug', c.slug, 'title', c.title, 'description', c.description,
  'kind', c.kind, 'match', c.match, 'rules', c.rules, 'entry_ids', c.entry_ids, 'sort', c.sort,
  'published', c.published, 'updated_at', c.updated_at)`

// sqlCollectionBySlug reads the saved collection $1 as a list of at most one.
const sqlCollectionBySlug = `SELECT COALESCE(jsonb_agg(` + collectionColumns + `), '[]'::jsonb) FROM collections c WHERE c.slug = $1`

// sqlCollectionsPublished and sqlCollectionsAll read the saved collections in creation order.
const sqlCollectionsPublished = `SELECT COALESCE(jsonb_agg(` + collectionColumns + ` ORDER BY c.id), '[]'::jsonb) FROM collections c WHERE c.published`
const sqlCollectionsAll = `SELECT COALESCE(jsonb_agg(` + collectionColumns + ` ORDER BY c.id), '[]'::jsonb) FROM collections c`

// sqlMembersRead reads the cache row of slug $1: null without a row, else the
// items and whether the row is fresh (not stale, computed after $2).
const sqlMembersRead = `SELECT COALESCE((SELECT jsonb_build_object('items', m.items, 'fresh', NOT m.stale AND m.computed_at > $2::timestamptz)
  FROM collection_members m WHERE m.slug = $1), 'null'::jsonb)`

const sqlMembersUpsert = `INSERT INTO collection_members (slug, items, stale, computed_at) VALUES ($1, $2::jsonb, false, $3::timestamptz)
  ON CONFLICT (slug) DO UPDATE SET items = EXCLUDED.items, stale = false, computed_at = EXCLUDED.computed_at`

const sqlMembersStaleAll = `UPDATE collection_members SET stale = true WHERE NOT stale`

// sqlMembersStaleList lists the slugs of the rows that are stale or computed before $1.
const sqlMembersStaleList = `SELECT COALESCE(jsonb_agg(slug ORDER BY computed_at), '[]'::jsonb) FROM collection_members WHERE stale OR computed_at <= $1::timestamptz`

// sqlMemberCounts reads the number of cached members per slug, one object.
const sqlMemberCounts = `SELECT COALESCE(jsonb_object_agg(slug, jsonb_array_length(items)), '{}'::jsonb) FROM collection_members`

// memberCounts reads the cached sizes of the collections; a collection
// without a cache row is absent.
func memberCounts() (map[string]int, error) {
	counts := map[string]int{}
	err := dbJSON(sqlMemberCounts, &counts)
	return counts, err
}

// sqlMembersContaining reads, for every published collection whose cache holds
// the product id in $1 (a JSON array with one object, {"id": ...}), the
// {id, at} of all its cached members. The built-in "all" has no row here. A
// collection that is match any with an in_stock rule caches every product, the
// ones that did not match a static rule with m false: those are not members.
const sqlMembersContaining = `SELECT COALESCE(jsonb_agg(s.members), '[]'::jsonb) FROM (
  SELECT (SELECT COALESCE(jsonb_agg(jsonb_build_object('id', i->'id', 'at', i->'at')), '[]'::jsonb) FROM jsonb_array_elements(f.items) i) AS members
  FROM collection_members m JOIN collections c ON c.slug = m.slug
  CROSS JOIN LATERAL (SELECT COALESCE(jsonb_agg(i), '[]'::jsonb) AS items FROM jsonb_array_elements(m.items) i
    WHERE c.match <> 'any' OR NOT c.rules @> '[{"field":"in_stock"}]' OR i->>'m' = 'true') f
  WHERE c.published AND f.items @> $1::jsonb) s`

// sharedCollectionMembers returns the members of each published collection
// that holds the product id, as cached (stale rows are used as they are).
func sharedCollectionMembers(id string) ([][]memberSummary, error) {
	arg, err := json.Marshal([]map[string]string{{"id": id}})
	if err != nil {
		return nil, err
	}
	var out [][]memberSummary
	err = dbJSON(sqlMembersContaining, &out, string(arg))
	return out, err
}

// collectionBySlug reads a saved collection; "all" is the built-in one and
// costs no statement. The bool is false for a slug without a collection.
func collectionBySlug(slug string) (collection, bool, error) {
	if slug == slugAll {
		return builtinAll(), true, nil
	}
	if !collectionSlugRe.MatchString(slug) {
		return collection{}, false, nil
	}
	var rows []collection
	if err := dbJSON(sqlCollectionBySlug, &rows, slug); err != nil {
		return collection{}, false, err
	}
	if len(rows) == 0 {
		return collection{}, false, nil
	}
	return rows[0], true, nil
}

// readCollections reads the saved collections, the published ones only when
// publishedOnly, behind the built-in "all".
func readCollections(publishedOnly bool) ([]collection, error) {
	sql := sqlCollectionsAll
	if publishedOnly {
		sql = sqlCollectionsPublished
	}
	var rows []collection
	if err := dbJSON(sql, &rows); err != nil {
		return nil, err
	}
	return append([]collection{builtinAll()}, rows...), nil
}

// readMembers reads the cache of slug. ok is false without a row; fresh is
// false for a stale row or one older than membersMaxAge.
func readMembers(slug string) (items []memberSummary, fresh, ok bool, err error) {
	var row *struct {
		Items []memberSummary `json:"items"`
		Fresh bool            `json:"fresh"`
	}
	if err := dbJSON(sqlMembersRead, &row, slug, stamp(now().Add(-membersMaxAge))); err != nil {
		return nil, false, false, err
	}
	if row == nil {
		return nil, false, false, nil
	}
	return row.Items, row.Fresh, true, nil
}

// computeMembers evaluates the collections in one walk of the catalogue. A
// manual collection keeps its entry order and drops what is not published.
func computeMembers(cs []collection, cur string, at time.Time) (map[string][]memberSummary, error) {
	out := make(map[string][]memberSummary, len(cs))
	picked := make([]map[string]memberSummary, len(cs))
	for i, c := range cs {
		out[c.Slug] = []memberSummary{}
		if c.Kind == kindManual {
			picked[i] = map[string]memberSummary{}
		}
	}
	err := listProducts(listQuery{}, cur, func(p product) bool {
		var s memberSummary
		var summarized bool
		for i, c := range cs {
			if c.Kind == kindManual {
				if !containsID(c.EntryIDs, p.ID) {
					continue
				}
				if !summarized {
					s, summarized = summarize(p), true
				}
				picked[i][p.ID] = s
				continue
			}
			in, m := matchStatic(c, p, at)
			if !in {
				continue
			}
			if !summarized {
				s, summarized = summarize(p), true
			}
			member := s
			member.M = m
			out[c.Slug] = append(out[c.Slug], member)
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	for i, c := range cs {
		if c.Kind != kindManual {
			continue
		}
		for _, id := range c.EntryIDs {
			if s, ok := picked[i][id]; ok {
				out[c.Slug] = append(out[c.Slug], s)
			}
		}
	}
	return out, nil
}

func containsID(ids []string, id string) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// refreshCollections recomputes and stores the cache of cs with one walk.
// Nothing is written when the walk fails.
func refreshCollections(cs []collection, cur string, at time.Time) error {
	_, err := refreshMembers(cs, cur, at)
	return err
}

func refreshMembers(cs []collection, cur string, at time.Time) (map[string][]memberSummary, error) {
	if len(cs) == 0 {
		return nil, nil
	}
	all, err := computeMembers(cs, cur, at)
	if err != nil {
		return nil, err
	}
	for _, c := range cs {
		raw, err := json.Marshal(all[c.Slug])
		if err != nil {
			return all, err
		}
		if err := dbExec(sqlMembersUpsert, c.Slug, string(raw), stamp(at)); err != nil {
			return all, err
		}
	}
	return all, nil
}

// markCollectionsStale marks every cache row stale: one statement, no walk.
func markCollectionsStale() error { return dbExec(sqlMembersStaleAll) }

// membersFor returns the cached members of c. With computeIfStale a stale or
// missing row is recomputed; without it a stale row is served as is and only a
// missing row is computed. When the walk fails a stale row is still served.
func membersFor(c collection, cur string, computeIfStale bool) ([]memberSummary, error) {
	items, fresh, ok, err := readMembers(c.Slug)
	if err != nil {
		return nil, err
	}
	if ok && (fresh || !computeIfStale) {
		return items, nil
	}
	all, err := refreshMembers([]collection{c}, cur, now())
	if all != nil {
		// The walk succeeded; a failed cache write only loses the cache.
		if err != nil {
			logStep("collection cache", err)
		}
		return all[c.Slug], nil
	}
	if ok {
		return items, nil
	}
	return nil, err
}

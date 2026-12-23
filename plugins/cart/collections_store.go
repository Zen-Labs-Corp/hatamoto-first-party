package main

import (
	"encoding/json"
	"errors"
	"time"
)

// Collections live in `collections`; `collection_members` caches the member
// summaries per slug. A host error never writes the cache.

const membersMaxAge = 60 * time.Minute

// viewWalkBudget is how long a public view may walk the catalogue: well under
// the 2000 ms of render.page, whose breaker /cart and /checkout share.
const viewWalkBudget = 1200 * time.Millisecond

// errCollectionPending is the answer for a collection with no cache yet while
// another request (or the maintain cron) is building it, or a walk gave up.
var errCollectionPending = errors.New("collection members are not cached yet")

// errWalkBudget ends a walk that ran past its time budget; nothing is written.
var errWalkBudget = errors.New("collection walk over budget")

// pendingAt is the computed_at of a placeholder row: the claim of the walk
// that builds the first cache of a collection.
const pendingAt = "1970-01-01T00:00:00Z"

const collectionColumns = `jsonb_build_object('id', c.id, 'slug', c.slug, 'title', c.title, 'description', c.description,
  'kind', c.kind, 'match', c.match, 'rules', c.rules, 'entry_ids', c.entry_ids, 'sort', c.sort,
  'published', c.published, 'updated_at', c.updated_at)`

// sqlCollectionBySlug reads the saved collection $1 as a list of at most one.
const sqlCollectionBySlug = `SELECT COALESCE(jsonb_agg(` + collectionColumns + `), '[]'::jsonb) FROM collections c WHERE c.slug = $1`

// sqlCollectionsPublished and sqlCollectionsAll read the saved collections in creation order.
const sqlCollectionsPublished = `SELECT COALESCE(jsonb_agg(` + collectionColumns + ` ORDER BY c.id), '[]'::jsonb) FROM collections c WHERE c.published`
const sqlCollectionsAll = `SELECT COALESCE(jsonb_agg(` + collectionColumns + ` ORDER BY c.id), '[]'::jsonb) FROM collections c`

// sqlMembersRead reads the cache row of slug $1: null without a row, else the
// items and whether the row is fresh (not stale, computed after $2). A
// placeholder (see sqlMembersClaim) is no row.
const sqlMembersRead = `SELECT COALESCE((SELECT jsonb_build_object('items', m.items, 'ver', m.xmin::text, 'fresh', NOT m.stale AND m.computed_at > $2::timestamptz)
  FROM collection_members m WHERE m.slug = $1 AND m.computed_at > '` + pendingAt + `'::timestamptz), 'null'::jsonb)`

// sqlMembersVersion reads the row version of the cache row of slug $1: null
// without a row (a placeholder is no row), else the xmin text. Any UPDATE of
// the row changes it, so an equal version means the same items.
const sqlMembersVersion = `SELECT COALESCE((SELECT to_jsonb(m.xmin::text) FROM collection_members m WHERE m.slug = $1 AND m.computed_at > '` + pendingAt + `'::timestamptz), 'null'::jsonb)`

// sqlMembersClaim takes the right to build the first cache of slug $1: it
// inserts a stale, empty placeholder row, and only one caller can. {claimed}
// is false when a row exists, a placeholder of a walk that is running (or died;
// the maintain cron then rebuilds it) included.
const sqlMembersClaim = `WITH i AS (INSERT INTO collection_members (slug, items, stale, computed_at)
  VALUES ($1, '[]'::jsonb, true, '` + pendingAt + `'::timestamptz) ON CONFLICT (slug) DO NOTHING RETURNING slug)
SELECT jsonb_build_object('claimed', EXISTS (SELECT 1 FROM i))`

// sqlMembersBegin readies the walk of the slugs in $1 (a JSON array): it adds
// a placeholder row for each without one, so a stale mark during the walk has
// a row to land on, and reads the generation of every row, {slug: gen}.
const sqlMembersBegin = `WITH i AS (INSERT INTO collection_members (slug, items, stale, computed_at)
  SELECT s, '[]'::jsonb, true, '` + pendingAt + `'::timestamptz FROM jsonb_array_elements_text($1::jsonb) s ON CONFLICT (slug) DO NOTHING)
SELECT COALESCE(jsonb_object_agg(slug, gen), '{}'::jsonb) FROM collection_members WHERE slug IN (SELECT jsonb_array_elements_text($1::jsonb))`

// sqlMembersUpsert writes the walk of slug $1 that began at generation $4. A
// stale mark that landed since (the generation moved on) leaves the row stale.
// It only updates: sqlMembersBegin made the row, and a collection deleted or
// renamed while the walk ran has lost it, so no orphan row comes back.
const sqlMembersUpsert = `UPDATE collection_members SET items = $2::jsonb, computed_at = $3::timestamptz, stale = gen <> $4::bigint WHERE slug = $1`

// sqlMembersStaleAll marks every row stale, rows that are stale already
// included: their generation moves on so a walk in flight cannot clear it. It
// marks the stored feed in the same statement.
const sqlMembersStaleAll = `WITH f AS (UPDATE feed_state SET stale = true, gen = gen + 1 WHERE id = 1 RETURNING 1)
UPDATE collection_members SET stale = true, gen = gen + 1`

// sqlMembersFreshList lists the slugs of the rows that are not stale and were computed after $1.
const sqlMembersFreshList = `SELECT COALESCE(jsonb_agg(slug), '[]'::jsonb) FROM collection_members WHERE NOT stale AND computed_at > $1::timestamptz`

// sqlMemberCounts reads the number of cached members per slug, one object.
const sqlMemberCounts = `SELECT COALESCE(jsonb_object_agg(slug, jsonb_array_length(items)), '{}'::jsonb) FROM collection_members WHERE computed_at > '` + pendingAt + `'::timestamptz`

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

// readMembers reads the members of slug; ok is false without a row. The
// decoded list is kept per instance and checked against the row version on
// each call, so an unchanged row costs one small statement. If a read fails
// while a copy is held, the copy is served and the failure logged. The
// returned slice is shared and READ-ONLY: clone it before sorting or filtering.
func readMembers(slug string) (items []memberSummary, ok bool, err error) {
	cached, have := cachedVersion(slug)
	var ver *string
	if err := dbJSON(sqlMembersVersion, &ver, slug); err != nil {
		return staleCopy(cached, have, err)
	}
	if ver == nil {
		return nil, false, nil
	}
	if have && cached.ver == *ver {
		return cached.items, true, nil
	}
	row, err := readMembersRow(slug)
	if err != nil {
		return staleCopy(cached, have, err)
	}
	if row == nil {
		return nil, false, nil
	}
	storeMembers(slug, row.Ver, row.Items)
	return row.Items, true, nil
}

// staleCopy answers a failed read with the held copy, if any.
func staleCopy(e membersEntry, have bool, err error) ([]memberSummary, bool, error) {
	if !have {
		return nil, false, err
	}
	logStep("collection cache stale copy", err)
	return e.items, true, nil
}

// membersRow is the answer of sqlMembersRead.
type membersRow struct {
	Items []memberSummary `json:"items"`
	Ver   string          `json:"ver"`
	Fresh bool            `json:"fresh"`
}

// readMembersRow reads the row of slug with its items: nil without a row.
func readMembersRow(slug string) (*membersRow, error) {
	var row *membersRow
	if err := dbJSON(sqlMembersRead, &row, slug, stamp(now().Add(-membersMaxAge))); err != nil {
		return nil, err
	}
	return row, nil
}

// computeMembers evaluates the collections in one walk of the catalogue. A
// manual collection keeps its entry order and drops what is not published.
// A non-nil over is asked for every product; when it says true the walk ends
// with errWalkBudget.
func computeMembers(cs []collection, cur string, at time.Time, over func() bool) (map[string][]memberSummary, error) {
	out := make(map[string][]memberSummary, len(cs))
	picked := make([]map[string]memberSummary, len(cs))
	for i, c := range cs {
		out[c.Slug] = []memberSummary{}
		if c.Kind == kindManual {
			picked[i] = map[string]memberSummary{}
		}
	}
	var stopped bool
	err := listProducts(listQuery{}, cur, func(p product) bool {
		if over != nil && over() {
			stopped = true
			return false
		}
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
	if stopped {
		return nil, errWalkBudget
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
func refreshCollections(cs []collection, cur string, at time.Time, over func() bool) error {
	_, err := refreshMembers(cs, cur, at, over)
	return err
}

func refreshMembers(cs []collection, cur string, at time.Time, over func() bool) (map[string][]memberSummary, error) {
	if len(cs) == 0 {
		return nil, nil
	}
	slugs := make([]string, len(cs))
	for i, c := range cs {
		slugs[i] = c.Slug
	}
	arg, err := json.Marshal(slugs)
	if err != nil {
		return nil, err
	}
	var gens map[string]int64
	if err := dbJSON(sqlMembersBegin, &gens, string(arg)); err != nil {
		return nil, err
	}
	all, err := computeMembers(cs, cur, at, over)
	if err != nil {
		return nil, err
	}
	for _, c := range cs {
		raw, err := json.Marshal(all[c.Slug])
		if err != nil {
			return all, err
		}
		if err := dbExec(sqlMembersUpsert, c.Slug, string(raw), stamp(at), gens[c.Slug]); err != nil {
			return all, err
		}
	}
	return all, nil
}

// markCollectionsStale marks every cache row stale: one statement, no walk.
func markCollectionsStale() error { return dbExec(sqlMembersStaleAll) }

// membersFor returns the cached members of c. A row is served as it is, stale
// or not: the maintain cron refreshes it, a view never does. Only a collection
// with no row is computed, by the one caller that wins the claim and within
// viewWalkBudget; the others, and a walk that gives up, get
// errCollectionPending and leave the placeholder to the cron.
func membersFor(c collection, cur string) ([]memberSummary, error) {
	items, ok, err := readMembers(c.Slug)
	if err != nil || ok {
		return items, err
	}
	return claimAndWalk(c, cur)
}

// cachedMembers returns the cached members of c and never walks the
// catalogue: a collection with no usable row gets errCollectionPending, and
// the maintain cron builds the row.
func cachedMembers(c collection) ([]memberSummary, error) {
	items, ok, err := readMembers(c.Slug)
	if err == nil && !ok {
		err = errCollectionPending
	}
	return items, err
}

func claimAndWalk(c collection, cur string) ([]memberSummary, error) {
	var res struct {
		Claimed bool `json:"claimed"`
	}
	if err := dbJSON(sqlMembersClaim, &res, c.Slug); err != nil {
		return nil, err
	}
	if !res.Claimed {
		return nil, errCollectionPending
	}
	deadline := now().Add(viewWalkBudget)
	all, err := refreshMembers([]collection{c}, cur, now(), func() bool { return !now().Before(deadline) })
	if all == nil {
		return nil, err
	}
	// The walk succeeded; a failed cache write only loses the cache.
	if err != nil {
		logStep("collection cache", err)
	}
	return all[c.Slug], nil
}

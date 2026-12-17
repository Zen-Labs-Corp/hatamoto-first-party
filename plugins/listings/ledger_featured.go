package main

import "time"

// Featured effects of a spent credit. The ledger never writes an entry: it
// queues lst_pending updates that carry only the two rule fields, exactly as
// the expiry does, and the publish run applies them under the owner's
// standing rule. The names are the manifest's static rule fields, not the
// featured_attr setting (as validThroughAttr in pending.go).
const (
	featuredRuleAttr = "featured"
	untilRuleAttr    = "featured_until"
)

// ledgerApplySQL queues one featured update per live entry whose spend has
// not been applied yet and marks the spend. $1 is the clock. An entity with
// several waiting spends takes one per tick, so they stack: each runs
// featured_days from the later of today and the end of the one before. A spend
// whose entry is not indexed yet, or has another change open, waits for the
// next tick. A spend that was given back never features. At most 20 spends a tick.
const ledgerApplySQL = `WITH s AS (
  SELECT c.id, coalesce(nullif(c.entity_id, ''), x.entity_id) AS entity_id, c.featured_days, n.schema_slug
  FROM lst_credits c
  LEFT JOIN lst_entry_expiry x ON c.entity_id = '' AND x.pending_id = c.pending_id
  JOIN lst_entries n ON n.entity_id = coalesce(nullif(c.entity_id, ''), x.entity_id) AND n.published
  WHERE c.applied_at IS NULL AND c.featured_days > 0 AND c.delta < 0
    AND NOT EXISTS (SELECT 1 FROM lst_credits r WHERE r.grant_id = c.id AND r.reason = 'returned')
    AND NOT EXISTS (SELECT 1 FROM lst_pending p WHERE p.entity_id = coalesce(nullif(c.entity_id, ''), x.entity_id)
      AND p.state IN ('waiting_review', 'queued', 'ready', 'staged'))
  ORDER BY c.created_at, c.id LIMIT 20),
 e AS (SELECT DISTINCT ON (s.entity_id) s.id, s.entity_id, s.schema_slug,
    greatest(($1::timestamptz AT TIME ZONE 'UTC')::date,
      coalesce((SELECT max(o.featured_until) FROM lst_credits o WHERE o.entity_id = s.entity_id AND o.applied_at IS NOT NULL), '-infinity'::date)) + s.featured_days AS until
  FROM s ORDER BY s.entity_id, s.id),
 q AS (INSERT INTO lst_pending (contributor_id, kind, action, entity_id, schema_slug, name, attrs, state)
   SELECT NULL, 'update', 'feature', e.entity_id, e.schema_slug, '-',
     jsonb_build_object('` + featuredRuleAttr + `', true, '` + untilRuleAttr + `', to_char(e.until, 'YYYY-MM-DD')), 'queued'
   FROM e ON CONFLICT DO NOTHING RETURNING entity_id)
UPDATE lst_credits c SET applied_at = $1::timestamptz, featured_until = e.until, entity_id = e.entity_id, updated_at = $1::timestamptz
FROM e JOIN q ON q.entity_id = e.entity_id WHERE c.id = e.id`

// ledgerUnfeatureSQL queues {featured: false} for each entity whose last
// applied featured_until has passed and marks its applied spends as ended.
// $1 is the clock. An entity with another change open waits for the next
// tick. At most 20 entities a tick.
const ledgerUnfeatureSQL = `WITH t AS (
  SELECT o.entity_id FROM lst_credits o WHERE o.applied_at IS NOT NULL AND o.entity_id <> ''
  GROUP BY o.entity_id
  HAVING max(o.featured_until) < ($1::timestamptz AT TIME ZONE 'UTC')::date AND bool_or(o.unfeatured_at IS NULL)),
 u AS (SELECT t.entity_id, n.schema_slug FROM t JOIN lst_entries n ON n.entity_id = t.entity_id
   WHERE NOT EXISTS (SELECT 1 FROM lst_pending p WHERE p.entity_id = t.entity_id AND p.state IN ('waiting_review', 'queued', 'ready', 'staged'))
   ORDER BY t.entity_id LIMIT 20),
 q AS (INSERT INTO lst_pending (contributor_id, kind, action, entity_id, schema_slug, name, attrs, state)
   SELECT NULL, 'update', 'unfeature', u.entity_id, u.schema_slug, '-', jsonb_build_object('` + featuredRuleAttr + `', false), 'queued'
   FROM u ON CONFLICT DO NOTHING RETURNING entity_id)
UPDATE lst_credits c SET unfeatured_at = $1::timestamptz, updated_at = $1::timestamptz
FROM q WHERE c.entity_id = q.entity_id AND c.applied_at IS NOT NULL AND c.unfeatured_at IS NULL`

// ledgerFeatured queues the featured updates that are due and the ones that
// end the featuring; the first error is returned after both ran.
func ledgerFeatured(at time.Time) error {
	apply := dbExec(ledgerApplySQL, stamp(at))
	if err := dbExec(ledgerUnfeatureSQL, stamp(at)); err != nil && apply == nil {
		return err
	}
	return apply
}

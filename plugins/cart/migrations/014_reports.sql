-- +goose Up
-- Reports and product import. refunds.created_at is filled for old rows by the backfill below;
-- new rows take the database time. import_items holds a checked product import until its entry exists:
-- staged while it waits, queued once its batch was offered to a run for a slug that names no entry,
-- applied after the owner published the changeset, dropped when the slug already named an entry.
ALTER TABLE refunds ADD COLUMN created_at timestamptz;
UPDATE refunds r SET created_at = COALESCE(
  (SELECT max(e.at) FROM order_events e WHERE e.order_id = r.order_id AND e.kind IN ('refund', 'status')),
  (SELECT o.updated_at FROM orders o WHERE o.id = r.order_id));
ALTER TABLE refunds ALTER COLUMN created_at SET DEFAULT now();
CREATE INDEX refunds_created ON refunds (created_at);
CREATE INDEX orders_paid ON orders (paid_at) WHERE paid_at IS NOT NULL;
CREATE TABLE import_items (
  slug text PRIMARY KEY CHECK (slug ~ '^[a-z0-9][a-z0-9-]{0,99}$'),
  import_id text NOT NULL CHECK (import_id ~ '^[0-9a-f]{32}$'),
  source text NOT NULL CHECK (source IN ('shopify', 'woocommerce')),
  batch integer NOT NULL DEFAULT 0 CHECK (batch >= 0),
  position integer NOT NULL,
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
  entry jsonb NOT NULL,
  options jsonb NOT NULL DEFAULT '[]',
  variants jsonb NOT NULL DEFAULT '[]',
  state text NOT NULL CHECK (state IN ('staged', 'queued', 'applied', 'dropped')),
  product_id text CHECK (product_id ~ '^[A-Za-z0-9-]{1,64}$'),
  created_at timestamptz NOT NULL,
  queued_at timestamptz,
  applied_at timestamptz
);
CREATE INDEX import_items_staged ON import_items (batch, position) WHERE state = 'staged';

-- +goose Up
-- Orders v2: parcels, a timeline, refund rows and tags. Every table is owned by the plugin schema.
CREATE TABLE fulfilments (
  id bigserial PRIMARY KEY,
  order_id bigint NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
  lines jsonb NOT NULL DEFAULT '[]',
  tracking_url text NOT NULL DEFAULT '',
  shipped_at timestamptz NOT NULL,
  actor text NOT NULL DEFAULT ''
);
CREATE INDEX fulfilments_order ON fulfilments (order_id);

CREATE TABLE order_events (
  order_id bigint NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
  at timestamptz NOT NULL,
  actor text NOT NULL DEFAULT '',
  kind text NOT NULL CHECK (kind IN ('note', 'status', 'payment', 'refund', 'mail')),
  text text NOT NULL DEFAULT '' CHECK (length(text) <= 1000)
);
CREATE INDEX order_events_order ON order_events (order_id, at);

-- stripe_refund_id is NULL for refunds made before this table existed.
CREATE TABLE refunds (
  id bigserial PRIMARY KEY,
  order_id bigint NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
  amount bigint NOT NULL CHECK (amount > 0),
  stripe_refund_id text UNIQUE,
  source text NOT NULL CHECK (source IN ('admin', 'dashboard')),
  lines jsonb NOT NULL DEFAULT '[]',
  restocked integer NOT NULL DEFAULT 0
);
CREATE INDEX refunds_order ON refunds (order_id);

ALTER TABLE orders ADD COLUMN tags jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(tags) = 'array' AND jsonb_array_length(tags) <= 10);

-- partly_shipped joins the statuses.
ALTER TABLE orders DROP CONSTRAINT orders_status_check;
ALTER TABLE orders ADD CONSTRAINT orders_status_check CHECK (status IN ('pending','expired','paid','paid_short','partly_shipped','shipped','ready','collected','refunded','cancelled'));

CREATE INDEX orders_email_lower ON orders (lower(email) text_pattern_ops);
CREATE INDEX orders_created ON orders (created_at);
CREATE INDEX orders_intent ON orders (payment_intent) WHERE payment_intent IS NOT NULL AND payment_intent <> '';

INSERT INTO refunds (order_id, amount, source) SELECT id, refunded_amount, 'admin' FROM orders WHERE refunded_amount > 0;

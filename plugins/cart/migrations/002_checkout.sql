-- +goose Up
-- The country the visitor chose on /checkout, '' until chosen.
ALTER TABLE carts ADD COLUMN country text NOT NULL DEFAULT '' CHECK (country ~ '^([A-Z]{2})?$');

-- A delivery zone: countries it serves, up to 5 rates and optional regions.
-- rates items: key, name, amount, free_over, days_min, days_max.
-- regions items: kind (subdivision or postcode), code, mode (include or exclude).
CREATE TABLE zones (
  id bigserial PRIMARY KEY,
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
  countries jsonb NOT NULL DEFAULT '[]',
  rates jsonb NOT NULL DEFAULT '[]',
  regions jsonb NOT NULL DEFAULT '[]',
  position integer NOT NULL DEFAULT 0,
  active boolean NOT NULL DEFAULT true,
  updated_at timestamptz NOT NULL
);

-- Collection points, at most 3 (position 1 to 3).
CREATE TABLE pickup_locations (
  id bigserial PRIMARY KEY,
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
  address text NOT NULL DEFAULT '',
  hours text NOT NULL DEFAULT '',
  instructions text NOT NULL DEFAULT '',
  ready_text text NOT NULL DEFAULT '',
  position integer NOT NULL UNIQUE CHECK (position BETWEEN 1 AND 3),
  active boolean NOT NULL DEFAULT true,
  updated_at timestamptz NOT NULL
);

-- The order number is taken when the order is paid, so expired checkouts leave no gaps.
CREATE SEQUENCE order_no START 1001;

-- An order is also its stock hold: hold_state and hold_until.
-- token is the random link secret of /order, 32 lowercase hex.
CREATE TABLE orders (
  id bigserial PRIMARY KEY,
  number bigint UNIQUE,
  token text NOT NULL UNIQUE CHECK (token ~ '^[0-9a-f]{32}$'),
  cart_id text NOT NULL DEFAULT '',
  status text NOT NULL CHECK (status IN ('pending','expired','paid','paid_short','shipped','ready','collected','refunded','cancelled')),
  hold_state text NOT NULL CHECK (hold_state IN ('held','released','sold','none')),
  hold_until timestamptz NOT NULL,
  method text NOT NULL CHECK (method IN ('delivery','collection')),
  zone_id bigint,
  rate_key text NOT NULL DEFAULT '',
  rate_name text NOT NULL DEFAULT '',
  pickup_id bigint,
  pickup jsonb NOT NULL DEFAULT '{}',
  country text NOT NULL DEFAULT '',
  region text NOT NULL DEFAULT '',
  address_check boolean NOT NULL DEFAULT false,
  currency text NOT NULL,
  items_total bigint NOT NULL,
  shipping_total bigint NOT NULL,
  total bigint NOT NULL,
  tax_included bigint NOT NULL DEFAULT 0,
  paid_amount bigint,
  refunded_amount bigint NOT NULL DEFAULT 0,
  session_attempt integer NOT NULL DEFAULT 0,
  stripe_session_id text,
  stripe_session_url text,
  payment_intent text,
  email text,
  name text,
  phone text,
  ship_name text,
  ship_line1 text,
  ship_line2 text,
  ship_city text,
  ship_state text,
  ship_postal_code text,
  ship_country text,
  note text NOT NULL DEFAULT '',
  confirms jsonb NOT NULL DEFAULT '[]',
  terms_at timestamptz,
  tracking_url text,
  created_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL,
  paid_at timestamptz,
  shipped_at timestamptz,
  ready_at timestamptz,
  collected_at timestamptz,
  cancelled_at timestamptz,
  anonymised_at timestamptz
);
CREATE INDEX orders_hold ON orders (hold_until) WHERE hold_state = 'held';
CREATE INDEX orders_cart ON orders (cart_id) WHERE status = 'pending';
CREATE UNIQUE INDEX orders_session ON orders (stripe_session_id);

-- Lines are copied from the cart at checkout, so later price changes never touch an order.
CREATE TABLE order_lines (
  order_id bigint NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
  pos integer NOT NULL,
  product_id text NOT NULL,
  variant_key text NOT NULL DEFAULT '',
  name text NOT NULL,
  variant_label text NOT NULL DEFAULT '',
  sku text NOT NULL DEFAULT '',
  unit_amount bigint NOT NULL CHECK (unit_amount >= 0),
  qty integer NOT NULL CHECK (qty BETWEEN 1 AND 9999),
  tax_code text NOT NULL DEFAULT '',
  weight_g integer NOT NULL DEFAULT 0,
  tracked boolean NOT NULL,
  no_withdrawal boolean NOT NULL DEFAULT false,
  PRIMARY KEY (order_id, pos)
);

-- Created here, left empty until the withdrawal part.
CREATE TABLE withdrawals (
  id bigserial PRIMARY KEY,
  order_id bigint NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
  requested_at timestamptz NOT NULL,
  status text NOT NULL DEFAULT 'received',
  lines jsonb NOT NULL DEFAULT '[]',
  reason text NOT NULL DEFAULT '',
  handled_at timestamptz
);

-- Stripe event ids already handled, so a replay changes nothing.
CREATE TABLE stripe_events (
  id text PRIMARY KEY,
  type text NOT NULL,
  order_id bigint,
  outcome text NOT NULL,
  received_at timestamptz NOT NULL
);

-- Emails to send, dedupe (kind and order) makes queueing idempotent.
CREATE TABLE mail_queue (
  id bigserial PRIMARY KEY,
  kind text NOT NULL,
  order_id bigint NOT NULL,
  dedupe text NOT NULL UNIQUE,
  attempts integer NOT NULL DEFAULT 0,
  next_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL
);
CREATE INDEX mail_queue_next ON mail_queue (next_at);

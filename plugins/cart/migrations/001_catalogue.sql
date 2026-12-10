-- +goose Up
-- A cart is keyed by the random id in the cart cookie; it holds no personal data.
CREATE TABLE carts (
  id text PRIMARY KEY CHECK (id ~ '^[0-9a-f]{32}$'),
  created_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL,
  note text NOT NULL DEFAULT '' CHECK (char_length(note) <= 500)
);
CREATE INDEX carts_updated_at ON carts (updated_at);

-- product_id is the product entry id (no FK); variant_key '' = no variants.
-- price_seen is the unit price in minor units at the last add or update.
CREATE TABLE cart_lines (
  cart_id text NOT NULL REFERENCES carts (id) ON DELETE CASCADE,
  product_id text NOT NULL,
  variant_key text NOT NULL DEFAULT '' CHECK (variant_key ~ '^([a-z0-9][a-z0-9-]{0,39})?$'),
  qty integer NOT NULL CHECK (qty BETWEEN 1 AND 99),
  price_seen bigint NOT NULL CHECK (price_seen >= 0),
  added_at timestamptz NOT NULL,
  PRIMARY KEY (cart_id, product_id, variant_key)
);

-- Read here, written by the checkout part and the admin page.
CREATE TABLE stock (
  product_id text NOT NULL,
  variant_key text NOT NULL DEFAULT '' CHECK (variant_key ~ '^([a-z0-9][a-z0-9-]{0,39})?$'),
  on_hand integer NOT NULL DEFAULT 0,
  reserved integer NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL,
  PRIMARY KEY (product_id, variant_key),
  CHECK (reserved >= 0 AND reserved <= on_hand)
);

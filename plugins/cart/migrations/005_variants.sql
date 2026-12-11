-- +goose Up
-- Product options and variants edited in the Products tab. The entry's variants list is the fallback.

-- Up to three options per product, each with a list of values.
CREATE TABLE product_options (
  product_id text NOT NULL CHECK (product_id ~ '^[A-Za-z0-9-]{1,64}$'),
  position smallint NOT NULL CHECK (position BETWEEN 1 AND 3),
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
  values jsonb NOT NULL DEFAULT '[]',
  PRIMARY KEY (product_id, position)
);

-- One row per sellable combination. The key is the variant_key of stock and cart_lines, empty for a product without options.
-- A NULL price, weight or compare-at price inherits from the product entry or means none.
CREATE TABLE variants (
  product_id text NOT NULL CHECK (product_id ~ '^[A-Za-z0-9-]{1,64}$'),
  key text NOT NULL CHECK (key ~ '^([a-z0-9][a-z0-9-]{0,39})?$'),
  option1 text NOT NULL DEFAULT '' CHECK (char_length(option1) <= 40),
  option2 text NOT NULL DEFAULT '' CHECK (char_length(option2) <= 40),
  option3 text NOT NULL DEFAULT '' CHECK (char_length(option3) <= 40),
  price bigint CHECK (price >= 0),
  compare_at bigint CHECK (compare_at >= 0),
  cost bigint CHECK (cost >= 0),
  sku text NOT NULL DEFAULT '' CHECK (char_length(sku) <= 64),
  barcode text NOT NULL DEFAULT '' CHECK (char_length(barcode) <= 14),
  weight_g integer CHECK (weight_g BETWEEN 0 AND 100000000),
  image_id text NOT NULL DEFAULT '' CHECK (char_length(image_id) <= 64),
  tax_class text NOT NULL DEFAULT '' CHECK (tax_class IN ('', 'standard', 'reduced', 'zero')),
  oversell text NOT NULL DEFAULT 'deny' CHECK (oversell IN ('deny', 'continue')),
  oversell_text text NOT NULL DEFAULT '' CHECK (char_length(oversell_text) <= 80),
  kind text NOT NULL DEFAULT 'physical' CHECK (kind IN ('physical', 'digital', 'gift_card')),
  pwyw_min bigint CHECK (pwyw_min >= 0),
  pwyw_suggested bigint CHECK (pwyw_suggested >= 0),
  files jsonb NOT NULL DEFAULT '[]',
  position integer NOT NULL DEFAULT 0,
  archived_at timestamptz,
  PRIMARY KEY (product_id, key)
);

-- Two live variants of a product never share the same option values.
CREATE UNIQUE INDEX variants_live_options ON variants (product_id, option1, option2, option3) WHERE archived_at IS NULL;

-- One row per change of stock.on_hand, newest first per variant.
CREATE TABLE stock_moves (
  id bigserial PRIMARY KEY,
  product_id text NOT NULL,
  variant_key text NOT NULL DEFAULT '',
  delta integer NOT NULL,
  reason text NOT NULL CHECK (reason IN ('sale', 'restock', 'count', 'import')),
  ref text NOT NULL DEFAULT '' CHECK (char_length(ref) <= 40),
  actor text NOT NULL CHECK (char_length(actor) BETWEEN 1 AND 64),
  at timestamptz NOT NULL
);

CREATE INDEX stock_moves_variant ON stock_moves (product_id, variant_key, at DESC);

-- True when a continue line was taken without held units.
ALTER TABLE order_lines ADD COLUMN backordered boolean NOT NULL DEFAULT false;

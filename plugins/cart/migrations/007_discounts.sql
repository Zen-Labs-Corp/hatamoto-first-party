-- +goose Up
-- Discount codes and automatic offers, their uses, and the order columns that record them.

CREATE TABLE discounts (
  id bigserial PRIMARY KEY,
  code text NULL CHECK (code IS NULL OR code ~ '^[A-Za-z0-9_-]{3,32}$'), -- NULL is an automatic offer
  title text NOT NULL DEFAULT '' CHECK (char_length(title) <= 80),
  type text NOT NULL CHECK (type IN ('percent', 'fixed', 'free_shipping')),
  value bigint NOT NULL DEFAULT 0 CHECK (value >= 0), -- basis points for percent, minor units for fixed
  scope text NOT NULL DEFAULT 'order' CHECK (scope IN ('order', 'products', 'collections')),
  scope_ids jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(scope_ids) = 'array' AND jsonb_array_length(scope_ids) <= 100),
  min_spend bigint NOT NULL DEFAULT 0 CHECK (min_spend >= 0),
  min_qty int NOT NULL DEFAULT 0 CHECK (min_qty >= 0),
  starts_at timestamptz NULL,
  ends_at timestamptz NULL,
  max_uses int NOT NULL DEFAULT 0 CHECK (max_uses >= 0), -- 0 is no limit
  uses int NOT NULL DEFAULT 0, -- held and paid uses: the race guard of the hold statement
  once_per_email boolean NOT NULL DEFAULT false,
  active boolean NOT NULL DEFAULT true,
  access_level text NOT NULL DEFAULT '', -- member offers (cart-accounts), empty until then
  access_tiers jsonb NOT NULL DEFAULT '[]', -- member offers (cart-accounts), empty until then
  created_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL
);

CREATE UNIQUE INDEX discounts_code ON discounts (lower(code)) WHERE code IS NOT NULL;

-- One row while an order holds or has bought a discount; a released hold deletes it.
CREATE TABLE discount_uses (
  order_id bigint PRIMARY KEY REFERENCES orders (id) ON DELETE CASCADE, -- one discount per order
  discount_id bigint NOT NULL REFERENCES discounts (id),
  email_hash text NULL CHECK (email_hash IS NULL OR email_hash ~ '^[0-9a-f]{64}$')
);

-- NULL hashes are distinct: only a once-per-email discount stores one.
CREATE UNIQUE INDEX discount_uses_once ON discount_uses (discount_id, email_hash);
CREATE INDEX discount_uses_discount ON discount_uses (discount_id);

ALTER TABLE carts ADD COLUMN discount_code text NOT NULL DEFAULT '' CHECK (char_length(discount_code) <= 64);

-- orders.discount_id has no foreign key: an unused discount may be deleted, the id stays as history.
ALTER TABLE orders
  ADD COLUMN discount_id bigint NULL,
  ADD COLUMN discount_code text NOT NULL DEFAULT '',
  ADD COLUMN discount_total bigint NOT NULL DEFAULT 0 CHECK (discount_total >= 0),
  ADD COLUMN checkout_email text NOT NULL DEFAULT '' CHECK (char_length(checkout_email) <= 254),
  ADD COLUMN coupon_state text NOT NULL DEFAULT '' CHECK (coupon_state IN ('', 'open', 'done'));

ALTER TABLE order_lines ADD COLUMN discount bigint NOT NULL DEFAULT 0 CHECK (discount >= 0);

CREATE INDEX orders_coupon_open ON orders (id) WHERE coupon_state = 'open';

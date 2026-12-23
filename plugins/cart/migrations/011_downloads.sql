-- +goose Up
-- Downloads of digital order lines, the digital content consent, digital-only orders and pay what you want amounts.
-- token_hash is the hex sha-256 of the token in the download link; the token itself is never stored.
CREATE TABLE downloads (
  id bigserial PRIMARY KEY,
  order_id bigint NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
  pos integer NOT NULL,
  media_id text NOT NULL CHECK (media_id ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'),
  token_hash text NOT NULL UNIQUE CHECK (token_hash ~ '^[0-9a-f]{64}$'),
  used integer NOT NULL DEFAULT 0,
  counted_at timestamptz,
  -- Set by the first served click and never cleared, not even by an owner reset: the right of withdrawal ended with it.
  started_at timestamptz,
  max_uses integer NOT NULL CHECK (max_uses BETWEEN 1 AND 1000),
  until timestamptz NOT NULL,
  CHECK (used >= 0 AND used <= max_uses),
  UNIQUE (order_id, pos, media_id)
);

ALTER TABLE orders ADD COLUMN digital_consent_at timestamptz;

ALTER TABLE orders DROP CONSTRAINT orders_method_check;
ALTER TABLE orders ADD CONSTRAINT orders_method_check CHECK (method IN ('delivery', 'collection', 'digital'));

-- NULL is a fixed price line; else the buyer's amount in minor units.
ALTER TABLE cart_lines ADD COLUMN pwyw bigint CHECK (pwyw >= 0);

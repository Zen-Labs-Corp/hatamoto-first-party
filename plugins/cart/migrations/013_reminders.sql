-- +goose Up
-- Checkout reminders and back in stock alerts. token_hash is the hex sha-256 of a token minted at send
-- time; the token itself is never stored. A reminder is one row per cart: deleted when its order is
-- paid or its cart is pruned, else 12 months after sending or unsubscribing.
ALTER TABLE orders ADD COLUMN remind_consent_at timestamptz;
CREATE INDEX orders_remind ON orders (hold_until) WHERE status = 'expired' AND remind_consent_at IS NOT NULL;

CREATE TABLE reminders (
  id bigserial PRIMARY KEY,
  cart_id text NOT NULL UNIQUE REFERENCES carts (id) ON DELETE CASCADE,
  email text NOT NULL CHECK (char_length(email) <= 254),
  token_hash text UNIQUE CHECK (token_hash ~ '^[0-9a-f]{64}$'),
  consent_at timestamptz NOT NULL,
  sent_at timestamptz,
  unsubscribed_at timestamptz
);
CREATE INDEX reminders_unsent ON reminders (consent_at) WHERE sent_at IS NULL;
CREATE INDEX reminders_sent ON reminders (sent_at) WHERE sent_at IS NOT NULL;

-- variant_key '' is a product without variants, never NULL. consent_at stays NULL until the
-- double opt-in is confirmed; confirm_sent_at is NULL while the confirm mail is pending;
-- sent_at is only the back in stock mail.
CREATE TABLE stock_alerts (
  id bigserial PRIMARY KEY,
  product_id text NOT NULL,
  variant_key text NOT NULL DEFAULT '' CHECK (variant_key ~ '^([a-z0-9][a-z0-9-]{0,39})?$'),
  email text NOT NULL CHECK (char_length(email) <= 254),
  email_hash text NOT NULL CHECK (email_hash ~ '^[0-9a-f]{64}$'),
  token_hash text UNIQUE CHECK (token_hash ~ '^[0-9a-f]{64}$'),
  consent_at timestamptz,
  confirm_sent_at timestamptz,
  sent_at timestamptz,
  unsubscribed_at timestamptz,
  created_at timestamptz NOT NULL,
  UNIQUE (email_hash, product_id, variant_key)
);
CREATE INDEX stock_alerts_pending ON stock_alerts (created_at) WHERE confirm_sent_at IS NULL;
CREATE INDEX stock_alerts_due ON stock_alerts (product_id, variant_key) WHERE consent_at IS NOT NULL AND sent_at IS NULL AND unsubscribed_at IS NULL;

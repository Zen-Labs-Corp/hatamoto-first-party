-- +goose Up
-- Events outbox, review requests and the two checkout consents. event_queue holds no personal data:
-- a row is (event name, order, reference row, key); the payload is built from the stored order when
-- the event is emitted. review_tokens keeps only the hex sha-256 of a token minted at send time.
ALTER TABLE orders ADD COLUMN review_consent_at timestamptz, ADD COLUMN news_consent_at timestamptz;

CREATE TABLE event_queue (
  id bigserial PRIMARY KEY,
  name text NOT NULL CHECK (name IN ('cart.purchase', 'cart.shipped', 'cart.refunded', 'cart.review_requested')),
  order_id bigint NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
  ref_id bigint NOT NULL,
  key text NOT NULL UNIQUE CHECK (char_length(key) <= 120),
  created_at timestamptz NOT NULL,
  emitted_at timestamptz
);
CREATE INDEX event_queue_pending ON event_queue (id) WHERE emitted_at IS NULL;
CREATE INDEX event_queue_emitted ON event_queue (emitted_at) WHERE emitted_at IS NOT NULL;

CREATE TABLE review_requests (
  order_id bigint PRIMARY KEY REFERENCES orders (id) ON DELETE CASCADE,
  due_at timestamptz NOT NULL,
  sent_at timestamptz,
  token_hash text UNIQUE CHECK (token_hash ~ '^[0-9a-f]{64}$'),
  unsubscribed_at timestamptz,
  created_at timestamptz NOT NULL
);
CREATE INDEX review_requests_due ON review_requests (due_at) WHERE sent_at IS NULL;

CREATE TABLE review_tokens (
  order_id bigint NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
  product_id text NOT NULL,
  token_hash text NOT NULL UNIQUE CHECK (token_hash ~ '^[0-9a-f]{64}$'),
  expires_at timestamptz NOT NULL,
  used_at timestamptz,
  PRIMARY KEY (order_id, product_id)
);

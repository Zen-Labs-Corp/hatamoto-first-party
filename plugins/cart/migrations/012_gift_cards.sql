-- +goose Up
-- Gift cards: the cards, their ledger, the lookup guard counters and the card part of an order.
-- code_hash is the hex sha-256 of the 16 normalised code characters; the code itself is never stored.
-- It is NULL until the code is handed out (sent by mail or shown once to the issuing owner).
CREATE TABLE gift_cards (
  id bigserial PRIMARY KEY,
  code_hash text UNIQUE CHECK (code_hash ~ '^[0-9a-f]{64}$'),
  last4 text NOT NULL DEFAULT '' CHECK (last4 ~ '^([0-9A-HJKMNP-TV-Z]{4})?$'),
  initial bigint NOT NULL CHECK (initial > 0),
  balance bigint NOT NULL DEFAULT 0,
  currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  order_id bigint REFERENCES orders (id),
  pos integer,
  actor text NOT NULL DEFAULT '',
  recipient_email text NOT NULL DEFAULT '' CHECK (char_length(recipient_email) <= 254),
  message text NOT NULL DEFAULT '' CHECK (char_length(message) <= 500),
  send_at timestamptz NOT NULL,
  sent_at timestamptz,
  expires_at timestamptz,
  disabled_at timestamptz,
  created_at timestamptz NOT NULL,
  CHECK (balance >= 0 AND balance <= initial),
  CHECK ((order_id IS NULL) = (pos IS NULL)),
  CHECK (order_id IS NOT NULL OR actor <> '')
);
CREATE INDEX gift_cards_order ON gift_cards (order_id);

CREATE TABLE gift_card_moves (
  id bigserial PRIMARY KEY,
  card_id bigint NOT NULL REFERENCES gift_cards (id) ON DELETE CASCADE,
  order_id bigint,
  delta bigint NOT NULL CHECK (delta <> 0),
  reason text NOT NULL CHECK (reason IN ('sale', 'issue', 'spend', 'release', 'refund')),
  at timestamptz NOT NULL
);
CREATE INDEX gift_card_moves_card ON gift_card_moves (card_id);
CREATE INDEX gift_card_moves_order ON gift_card_moves (order_id);

-- Failed code lookups per scope and UTC hour, as mail_limits; a scope is never an address.
CREATE TABLE gift_card_fails (
  scope text NOT NULL CHECK (char_length(scope) <= 64),
  hour timestamptz NOT NULL,
  n integer NOT NULL DEFAULT 0,
  PRIMARY KEY (scope, hour)
);

ALTER TABLE orders ADD COLUMN giftcard_total bigint NOT NULL DEFAULT 0 CHECK (giftcard_total >= 0);
ALTER TABLE orders ADD COLUMN giftcard_id bigint REFERENCES gift_cards (id);
ALTER TABLE carts ADD COLUMN giftcard_id bigint REFERENCES gift_cards (id) ON DELETE SET NULL;
ALTER TABLE cart_lines ADD COLUMN gc_email text NOT NULL DEFAULT '' CHECK (char_length(gc_email) <= 254);
ALTER TABLE cart_lines ADD COLUMN gc_message text NOT NULL DEFAULT '' CHECK (char_length(gc_message) <= 500);
ALTER TABLE cart_lines ADD COLUMN gc_send_on date;

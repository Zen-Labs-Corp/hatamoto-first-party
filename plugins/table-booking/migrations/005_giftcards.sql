-- +goose Up
-- Gift cards: one row per card, one ledger line per change of its value.
-- The code and the page token are never stored in plain text: code_hash and
-- token_hash are keyed hashes, secret_sealed holds the pair sealed by the
-- host for the mail and the card page, code_tail is the last four characters
-- for the staff list.
CREATE TABLE tb_gift_cards (
  id bigserial PRIMARY KEY,
  kind text NOT NULL CONSTRAINT tb_gift_cards_kind_chk CHECK (kind IN ('money', 'experience')),
  state text NOT NULL DEFAULT 'pending' CONSTRAINT tb_gift_cards_state_chk CHECK (state IN ('pending', 'active', 'void')),
  source text NOT NULL DEFAULT 'online' CONSTRAINT tb_gift_cards_source_chk CHECK (source IN ('online', 'desk')),
  currency text NOT NULL CONSTRAINT tb_gift_cards_currency_chk CHECK (currency ~ '^[A-Z]{3}$'),
  amount_cents bigint NOT NULL CONSTRAINT tb_gift_cards_amount_chk CHECK (amount_cents BETWEEN 1 AND 99999999),
  balance_cents bigint NOT NULL DEFAULT 0 CONSTRAINT tb_gift_cards_balance_chk CHECK (balance_cents >= 0),
  uses_left smallint NOT NULL DEFAULT 0 CONSTRAINT tb_gift_cards_uses_chk CHECK (uses_left BETWEEN 0 AND 1),
  experience_code text NULL CONSTRAINT tb_gift_cards_experience_chk CHECK (experience_code ~ '^[a-z0-9][a-z0-9-]{0,39}$'),
  experience_name text NOT NULL DEFAULT '' CONSTRAINT tb_gift_cards_experience_name_chk CHECK (length(experience_name) <= 60),
  party smallint NOT NULL DEFAULT 0 CONSTRAINT tb_gift_cards_party_chk CHECK (party BETWEEN 0 AND 50),
  prefix text NOT NULL CONSTRAINT tb_gift_cards_prefix_chk CHECK (prefix ~ '^[A-Z0-9]{1,8}$'),
  code_tail text NOT NULL CONSTRAINT tb_gift_cards_tail_chk CHECK (code_tail ~ '^[0-9A-Z]{4}$'),
  code_hash text NOT NULL CONSTRAINT tb_gift_cards_code_key UNIQUE,
  token_hash text NOT NULL CONSTRAINT tb_gift_cards_token_key UNIQUE,
  secret_sealed text NULL,
  buyer_name text NULL CONSTRAINT tb_gift_cards_buyer_name_chk CHECK (length(buyer_name) <= 200),
  buyer_email text NULL CONSTRAINT tb_gift_cards_buyer_email_chk CHECK (length(buyer_email) <= 200),
  recipient_name text NULL CONSTRAINT tb_gift_cards_recipient_name_chk CHECK (length(recipient_name) <= 200),
  recipient_email text NULL CONSTRAINT tb_gift_cards_recipient_email_chk CHECK (length(recipient_email) <= 200),
  message text NULL CONSTRAINT tb_gift_cards_message_chk CHECK (octet_length(message) <= 1200),
  send_at timestamptz NOT NULL,
  sent_at timestamptz NULL,
  receipt_sent_at timestamptz NULL,
  mail_attempts smallint NOT NULL DEFAULT 0,
  valid_until timestamptz NULL,
  closed_at timestamptz NULL,
  stripe_session_id text NULL CONSTRAINT tb_gift_cards_session_key UNIQUE CONSTRAINT tb_gift_cards_session_chk CHECK (stripe_session_id ~ '^cs_[A-Za-z0-9_]{1,250}$'),
  stripe_intent_id text NULL CONSTRAINT tb_gift_cards_intent_chk CHECK (stripe_intent_id ~ '^pi_[A-Za-z0-9_]{1,250}$'),
  checkout_url text NULL CONSTRAINT tb_gift_cards_checkout_chk CHECK (length(checkout_url) <= 2000 AND checkout_url LIKE 'https://checkout.stripe.com/%'),
  paid_at timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT tb_gift_cards_shape_chk CHECK ((kind = 'money' AND experience_code IS NULL) OR (kind = 'experience' AND experience_code IS NOT NULL AND party >= 1))
);
CREATE INDEX tb_gift_cards_send_idx ON tb_gift_cards (send_at) WHERE sent_at IS NULL AND state = 'active';
CREATE INDEX tb_gift_cards_state_idx ON tb_gift_cards (state, created_at);

CREATE TABLE tb_gift_ledger (
  id bigserial PRIMARY KEY,
  card_id bigint NOT NULL CONSTRAINT tb_gift_ledger_card_fk REFERENCES tb_gift_cards (id) ON DELETE CASCADE,
  kind text NOT NULL CONSTRAINT tb_gift_ledger_kind_chk CHECK (kind IN ('issue', 'redeem', 'use', 'adjust', 'void', 'restore')),
  amount_cents bigint NOT NULL,
  uses_delta smallint NOT NULL DEFAULT 0,
  balance_after bigint NOT NULL,
  booking_id bigint NULL,
  by_role text NOT NULL CONSTRAINT tb_gift_ledger_role_chk CHECK (by_role IN ('guest', 'owner', 'editor', 'system')),
  by_user text NOT NULL DEFAULT '' CONSTRAINT tb_gift_ledger_user_chk CHECK (length(by_user) <= 80),
  reason text NOT NULL DEFAULT '' CONSTRAINT tb_gift_ledger_reason_chk CHECK (length(reason) <= 200),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tb_gift_ledger_card_idx ON tb_gift_ledger (card_id, id);
-- One debit and one restore per booking, whatever retries do.
CREATE UNIQUE INDEX tb_gift_ledger_booking_once ON tb_gift_ledger (booking_id, kind) WHERE booking_id IS NOT NULL AND kind IN ('redeem', 'use', 'restore');

-- What a gift card paid of a booking deposit. No foreign key: cards are purged
-- by retention on their own clock, the booking keeps its snapshot.
ALTER TABLE tb_bookings ADD COLUMN gift_card_id bigint NULL;
ALTER TABLE tb_bookings ADD COLUMN gift_cents bigint NOT NULL DEFAULT 0 CONSTRAINT tb_bookings_gift_chk CHECK (gift_cents >= 0);

-- +goose Down
ALTER TABLE tb_bookings DROP COLUMN gift_cents;
ALTER TABLE tb_bookings DROP COLUMN gift_card_id;
DROP TABLE tb_gift_ledger;
DROP TABLE tb_gift_cards;

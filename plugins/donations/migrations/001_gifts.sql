-- +goose Up
-- Donors, gifts and handled Stripe events. Only Stripe ids (cs_, pi_, evt_)
-- are kept: no card data and no keys.

-- One row per donor address. The address is lower-cased in email_lc, which is
-- how a repeat donor is found. Both are cleared when a gift is anonymised.
CREATE TABLE donors (
  id bigserial PRIMARY KEY,
  email text CHECK (email IS NULL OR length(email) <= 254),
  email_lc text UNIQUE,
  marketing_consent boolean NOT NULL DEFAULT false,
  consent_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_gift_at timestamptz
);

-- One row per gift. A gift starts pending when the Checkout session is created
-- and becomes paid, failed, expired or refunded. The designation keeps a label
-- snapshot so the receipt reads the same if the fund or entry is renamed.
CREATE TABLE gifts (
  id bigserial PRIMARY KEY,
  donor_id bigint REFERENCES donors (id) ON DELETE SET NULL,
  first_name text NOT NULL DEFAULT '' CHECK (length(first_name) <= 100),
  last_name text NOT NULL DEFAULT '' CHECK (length(last_name) <= 100),
  tribute_name text NOT NULL DEFAULT '' CHECK (length(tribute_name) <= 120),
  amount_minor bigint NOT NULL CHECK (amount_minor > 0),
  currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  marketing_consent boolean NOT NULL DEFAULT false,
  frequency text NOT NULL DEFAULT 'one_off' CHECK (frequency IN ('one_off', 'monthly', 'yearly', 'weekly')),
  designation_kind text NOT NULL CHECK (designation_kind IN ('fund', 'entry')),
  designation_ref text NOT NULL CHECK (length(designation_ref) <= 300),
  designation_label text NOT NULL CHECK (length(designation_label) <= 120),
  status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'paid', 'failed', 'expired', 'refunded')),
  refunded_minor bigint NOT NULL DEFAULT 0,
  stripe_session_id text UNIQUE CHECK (stripe_session_id IS NULL OR stripe_session_id ~ '^cs_[A-Za-z0-9_]{1,250}$'),
  checkout_url text NOT NULL DEFAULT '' CHECK (length(checkout_url) <= 2000),
  payment_intent text CHECK (payment_intent IS NULL OR payment_intent ~ '^pi_[A-Za-z0-9_]{1,250}$'),
  receipt_sent_at timestamptz,
  receipt_tries int NOT NULL DEFAULT 0,
  notified_at timestamptz,
  anonymised boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now(),
  paid_at timestamptz
);
CREATE INDEX gifts_created_idx ON gifts (created_at);
CREATE INDEX gifts_status_idx ON gifts (status, created_at);
CREATE INDEX gifts_pi_idx ON gifts (payment_intent);

-- Stripe webhook events already claimed. The row is inserted as pending before
-- any effect and finished after it, so a repeated delivery changes nothing.
CREATE TABLE stripe_events (
  event_id text PRIMARY KEY CHECK (event_id ~ '^evt_[A-Za-z0-9_]{1,250}$'),
  type text NOT NULL CHECK (length(type) <= 80),
  outcome text NOT NULL DEFAULT 'pending' CHECK (length(outcome) <= 40),
  gift_id bigint,
  received_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX stripe_events_received_idx ON stripe_events (received_at);

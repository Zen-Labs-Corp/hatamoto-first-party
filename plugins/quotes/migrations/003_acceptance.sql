-- +goose Up
-- One acceptance per sent version. A draft holds the customer's ticks before
-- accepting; pending is accepted with a deposit due; accepted is paid or due nothing.
CREATE TABLE acceptances (
  id bigserial PRIMARY KEY,
  quote_id bigint NOT NULL,
  version integer NOT NULL CHECK (version >= 1),
  state text NOT NULL DEFAULT 'draft' CHECK (state IN ('draft','pending','accepted')),
  ticked jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(ticked) = 'array' AND jsonb_array_length(ticked) <= 50),
  typed_name text NOT NULL DEFAULT '' CHECK (char_length(typed_name) <= 200),
  terms_ticked boolean NOT NULL DEFAULT false,
  early_start boolean NOT NULL DEFAULT false,
  early_start_text text NOT NULL DEFAULT '' CHECK (char_length(early_start_text) <= 500),
  notice_text text NOT NULL DEFAULT '' CHECK (char_length(notice_text) <= 1000),
  version_hash text NOT NULL DEFAULT '' CHECK (version_hash = '' OR char_length(version_hash) = 64),
  total_minor bigint NOT NULL DEFAULT 0,
  deposit_minor bigint NOT NULL DEFAULT 0 CHECK (deposit_minor >= 0),
  currency text NOT NULL DEFAULT '' CHECK (char_length(currency) <= 3),
  accepted_at timestamptz,
  paid_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT acceptances_version_key UNIQUE (quote_id, version),
  CONSTRAINT acceptances_version_fk FOREIGN KEY (quote_id, version) REFERENCES quote_versions (quote_id, version) ON DELETE CASCADE,
  CONSTRAINT acceptances_answered CHECK (state = 'draft' OR (accepted_at IS NOT NULL AND char_length(typed_name) >= 1 AND char_length(version_hash) = 64))
);
-- One row per Stripe Checkout session; only Stripe ids, no card or customer data.
CREATE TABLE payments (
  id bigserial PRIMARY KEY,
  acceptance_id bigint NOT NULL REFERENCES acceptances (id) ON DELETE CASCADE,
  attempt integer NOT NULL CHECK (attempt >= 0),
  session_id text NOT NULL CHECK (session_id ~ '^cs_[A-Za-z0-9_]{1,250}$'),
  checkout_url text NOT NULL DEFAULT '' CHECK (char_length(checkout_url) <= 2000),
  payment_intent text CHECK (payment_intent IS NULL OR payment_intent ~ '^pi_[A-Za-z0-9_]{1,250}$'),
  amount_minor bigint NOT NULL CHECK (amount_minor > 0),
  currency text NOT NULL CHECK (char_length(currency) = 3),
  status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','paid','expired')),
  expires_at timestamptz NOT NULL,
  paid_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT payments_session_key UNIQUE (session_id),
  CONSTRAINT payments_attempt_key UNIQUE (acceptance_id, attempt)
);
CREATE INDEX payments_status_idx ON payments (status, expires_at);
-- Stripe events already handled, so a repeated delivery changes nothing.
CREATE TABLE webhook_events (
  event_id text PRIMARY KEY CHECK (event_id ~ '^evt_[A-Za-z0-9]{1,250}$'),
  type text NOT NULL CHECK (char_length(type) <= 64),
  session_id text NOT NULL DEFAULT '' CHECK (char_length(session_id) <= 255),
  outcome text NOT NULL DEFAULT '' CHECK (char_length(outcome) <= 40),
  received_at timestamptz NOT NULL DEFAULT now()
);
-- Mails the cron sent (claimed before sending), so a rerun never sends twice.
CREATE TABLE followups (
  id bigserial PRIMARY KEY,
  quote_id bigint NOT NULL REFERENCES quotes (id) ON DELETE CASCADE,
  version integer NOT NULL CHECK (version >= 1),
  kind text NOT NULL CHECK (kind IN ('followup','expired')),
  day integer NOT NULL DEFAULT 0 CHECK (day BETWEEN 0 AND 365),
  sent_at timestamptz NOT NULL,
  CONSTRAINT followups_once UNIQUE (quote_id, version, kind, day)
);

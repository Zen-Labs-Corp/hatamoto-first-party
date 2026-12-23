-- +goose Up
-- Quote numbers come from a sequence: a number is never handed out twice, so
-- a number is never reused. The shown reference is prefix || number.
CREATE SEQUENCE quote_numbers START WITH 1001;

-- One quote per request. token_hash is the SHA-256 hex of the link token or
-- empty, the raw token is never stored.
CREATE TABLE quotes (
  id bigserial PRIMARY KEY,
  request_id bigint NOT NULL UNIQUE REFERENCES requests (id) ON DELETE CASCADE,
  number bigint NOT NULL UNIQUE DEFAULT nextval('quote_numbers'),
  prefix text NOT NULL DEFAULT 'Q-' CHECK (char_length(prefix) <= 16),
  token_hash text NOT NULL DEFAULT '' CHECK (token_hash = '' OR char_length(token_hash) = 64),
  token_at timestamptz,
  mailed_at timestamptz,
  mailed_version integer,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX quotes_token_hash_idx ON quotes (token_hash) WHERE token_hash <> '';

-- A version is a draft while sent_at is null and frozen once sent: frozen
-- rows are never written again (every write is guarded by sent_at IS NULL).
-- deposit_rule is empty on a draft that follows the settings. The amounts,
-- terms and hash are set when the version is sent.
CREATE TABLE quote_versions (
  id bigserial PRIMARY KEY,
  quote_id bigint NOT NULL REFERENCES quotes (id) ON DELETE CASCADE,
  version integer NOT NULL CHECK (version >= 1),
  rev integer NOT NULL DEFAULT 1 CHECK (rev >= 1),
  sent_at timestamptz,
  sent_by text NOT NULL DEFAULT '' CHECK (char_length(sent_by) <= 64),
  valid_until date,
  deposit_rule text NOT NULL DEFAULT '' CHECK (deposit_rule IN ('','none','fixed','percent')),
  deposit_percent integer CHECK (deposit_percent BETWEEN 0 AND 100),
  deposit_fixed_minor bigint CHECK (deposit_fixed_minor BETWEEN 0 AND 1000000000000),
  currency text NOT NULL DEFAULT '' CHECK (char_length(currency) <= 3),
  tax_rate_bp integer NOT NULL DEFAULT 0 CHECK (tax_rate_bp BETWEEN 0 AND 10000),
  prices_include_tax boolean NOT NULL DEFAULT false,
  terms text NOT NULL DEFAULT '' CHECK (char_length(terms) <= 4000),
  notice text NOT NULL DEFAULT '' CHECK (char_length(notice) <= 1000),
  subtotal_minor bigint NOT NULL DEFAULT 0,
  tax_minor bigint NOT NULL DEFAULT 0,
  total_minor bigint NOT NULL DEFAULT 0,
  deposit_minor bigint NOT NULL DEFAULT 0,
  hash text NOT NULL DEFAULT '' CHECK (hash = '' OR char_length(hash) = 64),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT quote_versions_version_key UNIQUE (quote_id, version),
  CONSTRAINT quote_versions_sent_hash CHECK (sent_at IS NULL OR char_length(hash) = 64)
);
CREATE UNIQUE INDEX quote_versions_draft_idx ON quote_versions (quote_id) WHERE sent_at IS NULL;

-- qty_h is the quantity in hundredths. No unique on (version_id, position):
-- the draft save deletes and re-inserts the lines in one statement, so reads
-- order by position, id.
CREATE TABLE quote_lines (
  id bigserial PRIMARY KEY,
  version_id bigint NOT NULL REFERENCES quote_versions (id) ON DELETE CASCADE,
  position integer NOT NULL CHECK (position BETWEEN 0 AND 49),
  description text NOT NULL CHECK (char_length(description) BETWEEN 1 AND 200),
  qty_h bigint NOT NULL CHECK (qty_h BETWEEN 1 AND 10000000),
  unit text NOT NULL DEFAULT '' CHECK (char_length(unit) <= 20),
  unit_price_minor bigint NOT NULL CHECK (unit_price_minor BETWEEN -10000000000 AND 10000000000),
  optional boolean NOT NULL DEFAULT false,
  ticked boolean NOT NULL DEFAULT false,
  CONSTRAINT quote_lines_ticked_optional CHECK (optional OR NOT ticked)
);
CREATE INDEX quote_lines_version_idx ON quote_lines (version_id, position);

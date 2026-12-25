-- +goose Up
-- Dated resources: a cache of the resource entries, one row per resource and
-- day (the unique index is the per-date guard), the waiting queue, seasonal
-- prices, special dates and the hashed calendar feed tokens.
CREATE TABLE resources_cache (
  slug text PRIMARY KEY CHECK (char_length(slug) BETWEEN 1 AND 200),
  entry_id text NOT NULL,
  name text NOT NULL,
  url text NOT NULL DEFAULT '',
  capacity integer NOT NULL DEFAULT 0 CHECK (capacity >= 0),
  exclusive boolean NOT NULL DEFAULT false,
  covers jsonb NOT NULL DEFAULT '[]'::jsonb,
  refreshed_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE dates (
  id bigserial PRIMARY KEY,
  resource text NOT NULL,
  date date NOT NULL,
  state text NOT NULL CHECK (state IN ('held','booked','closed','covered')),
  request_id bigint REFERENCES requests (id) ON DELETE SET NULL,
  quote_id bigint REFERENCES quotes (id) ON DELETE SET NULL,
  hold_version integer,
  expires_at timestamptz,
  parent_id bigint REFERENCES dates (id) ON DELETE CASCADE,
  reminded_at timestamptz,
  warned_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK ((state = 'covered') = (parent_id IS NOT NULL)),
  CHECK (state <> 'held' OR expires_at IS NOT NULL)
);
CREATE UNIQUE INDEX dates_resource_date ON dates (resource, date);
CREATE INDEX dates_date ON dates (date);
CREATE INDEX dates_expiry ON dates (expires_at) WHERE state = 'held';
CREATE TABLE date_queue (
  id bigserial PRIMARY KEY,
  resource text NOT NULL,
  date date NOT NULL,
  request_id bigint NOT NULL REFERENCES requests (id) ON DELETE CASCADE,
  position integer NOT NULL CHECK (position >= 1),
  notified_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (resource, date, request_id)
);
CREATE TABLE seasons (
  id bigserial PRIMARY KEY,
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
  year integer NOT NULL CHECK (year BETWEEN 2000 AND 2200),
  "from" date NOT NULL,
  "to" date NOT NULL,
  CHECK ("to" >= "from")
);
CREATE TABLE date_prices (
  resource text NOT NULL,
  season_id bigint NOT NULL REFERENCES seasons (id) ON DELETE CASCADE,
  day_group text NOT NULL,
  amount_minor bigint NOT NULL CHECK (amount_minor >= 0),
  PRIMARY KEY (resource, season_id, day_group)
);
CREATE TABLE special_dates (
  id bigserial PRIMARY KEY,
  date date NOT NULL,
  resource text,
  day_group text,
  amount_minor bigint CHECK (amount_minor >= 0),
  closed boolean NOT NULL DEFAULT false,
  label text NOT NULL DEFAULT '' CHECK (char_length(label) <= 80),
  CHECK ((day_group IS NOT NULL)::int + (amount_minor IS NOT NULL)::int + closed::int = 1)
);
CREATE UNIQUE INDEX special_dates_key ON special_dates (date, (coalesce(resource, '')));
CREATE TABLE cal_tokens (
  id bigserial PRIMARY KEY,
  resource text,
  token_hash text NOT NULL UNIQUE CHECK (token_hash ~ '^[0-9a-f]{64}$'),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX cal_tokens_scope ON cal_tokens ((coalesce(resource, '')));
ALTER TABLE payments
  ADD COLUMN date_id bigint REFERENCES dates (id) ON DELETE SET NULL,
  ADD COLUMN lost_date_at timestamptz,
  ADD COLUMN refunded_at timestamptz,
  ADD COLUMN refund_id text CHECK (refund_id ~ '^re_[A-Za-z0-9]+$');
ALTER TABLE quotes
  ADD COLUMN date_resource text,
  ADD COLUMN date_on date;

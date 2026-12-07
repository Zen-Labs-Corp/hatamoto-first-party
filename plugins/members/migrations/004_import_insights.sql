-- +goose Up
-- One row per UTC day: the numbers the dashboard compares against.
CREATE TABLE snapshots (
  day date PRIMARY KEY,
  members integer NOT NULL DEFAULT 0 CHECK (members >= 0),
  paid integer NOT NULL DEFAULT 0 CHECK (paid >= 0),
  free integer NOT NULL DEFAULT 0 CHECK (free >= 0),
  comp integer NOT NULL DEFAULT 0 CHECK (comp >= 0),
  mrr_minor bigint NOT NULL DEFAULT 0 CHECK (mrr_minor >= 0),
  currency text NOT NULL DEFAULT '' CHECK (currency ~ '^([A-Z]{3})?$'),
  mrr_estimated boolean NOT NULL DEFAULT false,
  churned integer NOT NULL DEFAULT 0 CHECK (churned >= 0),
  new_paid integer NOT NULL DEFAULT 0 CHECK (new_paid >= 0),
  updated_at timestamptz NOT NULL
);

-- One row per uploaded member file. The file itself is never stored.
CREATE TABLE import_runs (
  id text PRIMARY KEY CHECK (id ~ '^[0-9a-f]{32}$'),
  file_name text NOT NULL CHECK (length(file_name) BETWEEN 1 AND 200),
  preset text NOT NULL CHECK (preset IN ('platform-s','platform-g','generic')),
  mapping jsonb NOT NULL DEFAULT '{}'::jsonb,
  header_hash text NOT NULL CHECK (length(header_hash) = 64),
  chunks integer NOT NULL CHECK (chunks BETWEEN 1 AND 1000),
  state text NOT NULL DEFAULT 'staging' CHECK (state IN ('staging','checking','checked','importing','done')),
  rows_staged integer NOT NULL DEFAULT 0,
  counts jsonb NOT NULL DEFAULT '{}'::jsonb,
  commit_chunk integer NOT NULL DEFAULT -1,
  commit_line integer NOT NULL DEFAULT -1,
  created_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL
);
CREATE INDEX import_runs_created_idx ON import_runs (created_at);

-- Staged rows of a run: mapped fields only, deleted when the run ends.
CREATE TABLE import_rows (
  run_id text NOT NULL REFERENCES import_runs(id) ON DELETE CASCADE,
  chunk integer NOT NULL CHECK (chunk >= 0),
  line integer NOT NULL CHECK (line >= 0),
  addr_hash text NOT NULL CHECK (addr_hash ~ '^[0-9a-f]{64}$'),
  email text NOT NULL CHECK (length(email) <= 254),
  name text NOT NULL DEFAULT '' CHECK (length(name) <= 200),
  note text NOT NULL DEFAULT '' CHECK (length(note) <= 2000),
  kind text NOT NULL CHECK (kind IN ('free','paid','comp')),
  suppress text NOT NULL DEFAULT '' CHECK (suppress IN ('','unsubscribe','bounce')),
  tier_hint text NOT NULL DEFAULT '' CHECK (length(tier_hint) <= 200),
  stripe_customer text NOT NULL DEFAULT '' CHECK (length(stripe_customer) <= 255),
  comp_until timestamptz,
  labels jsonb NOT NULL DEFAULT '[]'::jsonb,
  outcome text NOT NULL DEFAULT '' CHECK (outcome IN ('','invalid','duplicate','existing','existing_paid','existing_paid_found','free','comp','unsubscribed','paid_found','paid_missing','paid_unchecked')),
  check_reason text NOT NULL DEFAULT '' CHECK (length(check_reason) <= 200),
  tier_slug text,
  price_id text,
  sub_id text,
  customer_id text,
  plan_status text,
  plan_interval text CHECK (plan_interval IS NULL OR plan_interval IN ('month','year')),
  period_end timestamptz,
  cancel_at_end boolean NOT NULL DEFAULT false,
  checked_at timestamptz,
  member_id bigint,
  is_new boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL,
  PRIMARY KEY (run_id, chunk, line)
);
CREATE INDEX import_rows_hash_idx ON import_rows (run_id, addr_hash);
CREATE INDEX import_rows_outcome_idx ON import_rows (run_id, outcome);
CREATE INDEX import_rows_created_idx ON import_rows (created_at);
CREATE INDEX import_rows_email_idx ON import_rows (email);

-- Dashboard and erasure lookups on members.
CREATE INDEX members_created_idx ON members (created_at);
CREATE INDEX members_plan_idx ON members (tier_slug, plan_status);
CREATE INDEX members_plan_event_idx ON members (plan_event_at);

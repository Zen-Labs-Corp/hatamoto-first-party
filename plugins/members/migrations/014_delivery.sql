-- +goose Up
ALTER TABLE tiers ADD COLUMN quarterly_amount bigint CHECK (quarterly_amount IS NULL OR quarterly_amount > 0);
ALTER TABLE tiers ADD COLUMN quarterly_price_id text;
ALTER TABLE tiers ADD COLUMN quarterly_price_amount bigint;
ALTER TABLE tiers DROP CONSTRAINT IF EXISTS tiers_check;
ALTER TABLE tiers ADD CONSTRAINT tiers_check CHECK (monthly_amount IS NOT NULL OR quarterly_amount IS NOT NULL OR annual_amount IS NOT NULL);
ALTER TABLE tiers ADD COLUMN includes_delivery boolean NOT NULL DEFAULT false;
ALTER TABLE tiers ADD COLUMN delivery_countries text[] NOT NULL DEFAULT '{}' CHECK (array_to_string(delivery_countries, ',') ~ '^([A-Z]{2}(,[A-Z]{2}){0,49})?$' AND cardinality(delivery_countries) <= 50);
ALTER TABLE tiers ADD COLUMN pickup_allowed boolean NOT NULL DEFAULT false;
ALTER TABLE tiers ADD COLUMN pickup_text text NOT NULL DEFAULT '' CHECK (length(pickup_text) <= 500);
ALTER TABLE tiers ADD COLUMN perks_text text NOT NULL DEFAULT '' CHECK (length(perks_text) <= 2000);
ALTER TABLE tiers ADD COLUMN perks_code text NOT NULL DEFAULT '' CHECK (length(perks_code) <= 100);
ALTER TABLE tiers ADD COLUMN confirm_text text NOT NULL DEFAULT '' CHECK (length(confirm_text) <= 500);
ALTER TABLE members DROP CONSTRAINT IF EXISTS members_plan_interval_check;
ALTER TABLE members ADD CONSTRAINT members_plan_interval_check CHECK (plan_interval IN ('month','quarter','year'));
ALTER TABLE pending_claims DROP CONSTRAINT IF EXISTS pending_claims_plan_interval_check;
ALTER TABLE pending_claims ADD CONSTRAINT pending_claims_plan_interval_check CHECK (plan_interval IN ('month','quarter','year'));
ALTER TABLE import_rows DROP CONSTRAINT IF EXISTS import_rows_plan_interval_check;
ALTER TABLE import_rows ADD CONSTRAINT import_rows_plan_interval_check CHECK (plan_interval IS NULL OR plan_interval IN ('month','quarter','year'));
ALTER TABLE members ADD COLUMN fulfilment text CHECK (fulfilment IN ('delivery','pickup'));
ALTER TABLE members ADD COLUMN delivery_address jsonb CHECK (delivery_address IS NULL OR (jsonb_typeof(delivery_address) = 'object' AND octet_length(delivery_address::text) <= 2000));
ALTER TABLE pending_claims ADD COLUMN fulfilment text CHECK (fulfilment IN ('delivery','pickup'));
ALTER TABLE pending_claims ADD COLUMN delivery_address jsonb CHECK (delivery_address IS NULL OR (jsonb_typeof(delivery_address) = 'object' AND octet_length(delivery_address::text) <= 2000));
CREATE TABLE delivery_runs (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  tier bigint NOT NULL REFERENCES tiers(id) ON DELETE CASCADE,
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  date date NOT NULL,
  state text NOT NULL DEFAULT 'open' CHECK (state IN ('open','closed')),
  created_at timestamptz NOT NULL,
  UNIQUE (tier, date, name)
);
CREATE INDEX delivery_runs_tier_idx ON delivery_runs (tier, date DESC);
CREATE TABLE delivery_items (
  run bigint NOT NULL REFERENCES delivery_runs(id) ON DELETE CASCADE,
  member bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  method text NOT NULL CHECK (method IN ('delivery','pickup')),
  state text NOT NULL CHECK (state IN ('to_send','sent','to_collect','collected','hold','problem')),
  reason text NOT NULL DEFAULT '' CHECK (reason IN ('','no_address','outside')),
  address jsonb CHECK (address IS NULL OR (jsonb_typeof(address) = 'object' AND octet_length(address::text) <= 2000)),
  paid_through timestamptz,
  done_at timestamptz,
  mailed_at timestamptz,
  ready_mailed_at timestamptz,
  PRIMARY KEY (run, member)
);
CREATE INDEX delivery_items_member_idx ON delivery_items (member);

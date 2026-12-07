-- +goose Up
CREATE TABLE tiers (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  slug text NOT NULL UNIQUE CHECK (slug ~ '^[a-z]([a-z0-9]|-[a-z0-9]){0,39}$'),
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  benefits text NOT NULL DEFAULT '' CHECK (length(benefits) <= 2000),
  currency text NOT NULL DEFAULT 'EUR' CHECK (currency ~ '^[A-Z]{3}$'),
  monthly_amount bigint CHECK (monthly_amount IS NULL OR monthly_amount > 0),
  annual_amount bigint CHECK (annual_amount IS NULL OR annual_amount > 0),
  founding boolean NOT NULL DEFAULT false,
  founding_cap integer CHECK (founding_cap IS NULL OR founding_cap > 0),
  trial_days integer NOT NULL DEFAULT 0 CHECK (trial_days BETWEEN 0 AND 730),
  sort_order integer NOT NULL DEFAULT 0,
  stripe_product_id text,
  monthly_price_id text,
  monthly_price_amount bigint,
  annual_price_id text,
  annual_price_amount bigint,
  price_currency text,
  synced_at timestamptz,
  archived_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (monthly_amount IS NOT NULL OR annual_amount IS NOT NULL));
CREATE TABLE stripe_events (
  event_id text PRIMARY KEY CHECK (length(event_id) BETWEEN 1 AND 255),
  type text NOT NULL CHECK (length(type) <= 100),
  received_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX stripe_events_received_at ON stripe_events (received_at);
ALTER TABLE members
  ADD COLUMN tier_slug text,
  ADD COLUMN plan_status text CHECK (plan_status IN ('trialing','active','past_due','canceled','unpaid','incomplete','incomplete_expired','paused')),
  ADD COLUMN plan_interval text CHECK (plan_interval IN ('month','year')),
  ADD COLUMN current_period_end timestamptz,
  ADD COLUMN cancel_at_period_end boolean NOT NULL DEFAULT false,
  ADD COLUMN stripe_customer_id text,
  ADD COLUMN stripe_subscription_id text,
  ADD COLUMN plan_event_at timestamptz,
  ADD COLUMN invoice_event_at timestamptz,
  ADD COLUMN past_due_since timestamptz,
  ADD COLUMN checkout_ref text,
  ADD COLUMN comp_tier text CHECK (comp_tier IS NULL OR comp_tier ~ '^[a-z]([a-z0-9]|-[a-z0-9]){0,39}$');
CREATE UNIQUE INDEX members_stripe_customer ON members (stripe_customer_id) WHERE stripe_customer_id IS NOT NULL;
CREATE UNIQUE INDEX members_stripe_subscription ON members (stripe_subscription_id) WHERE stripe_subscription_id IS NOT NULL;
ALTER TABLE consents DROP CONSTRAINT IF EXISTS consents_how_check;
ALTER TABLE consents ADD CONSTRAINT consents_how_check CHECK (how IN ('form','admin','import','checkout'));
-- A subscription paid at an anonymous Checkout by an address that already belongs
-- to a member waits here, away from the member row, until that member opens the
-- claim link mailed to them.
CREATE TABLE pending_claims (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  session_hash text NOT NULL UNIQUE CHECK (length(session_hash) = 32),
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  customer_id text,
  subscription_id text,
  tier_slug text NOT NULL,
  plan_status text NOT NULL CHECK (plan_status IN ('trialing','active','past_due','canceled','unpaid','incomplete','incomplete_expired','paused')),
  plan_interval text CHECK (plan_interval IN ('month','year')),
  current_period_end timestamptz,
  cancel_at_period_end boolean NOT NULL DEFAULT false,
  plan_event_at timestamptz,
  invoice_event_at timestamptz,
  past_due_since timestamptz,
  created_at timestamptz NOT NULL);
CREATE INDEX pending_claims_customer ON pending_claims (customer_id);
CREATE INDEX pending_claims_subscription ON pending_claims (subscription_id);
CREATE INDEX pending_claims_created_idx ON pending_claims (created_at);
ALTER TABLE sign_in_tokens DROP CONSTRAINT IF EXISTS sign_in_tokens_purpose_check;
ALTER TABLE sign_in_tokens ADD CONSTRAINT sign_in_tokens_purpose_check CHECK (purpose IN ('confirm','signin','claim'));
ALTER TABLE sign_in_tokens ADD COLUMN claim_id bigint REFERENCES pending_claims(id) ON DELETE CASCADE;

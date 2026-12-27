-- +goose Up
-- Allowances: what a membership product includes each paid period (desk days, room hours),
-- member discounts, member info, and the plan units in the credit ledger (appended to, never edited).
CREATE TABLE IF NOT EXISTS cb_plan_grants (
  product_id bigint NOT NULL CONSTRAINT cb_plan_grants_product_fk REFERENCES cb_products (id) ON DELETE CASCADE,
  kind text NOT NULL CONSTRAINT cb_plan_grants_kind_chk CHECK (kind IN ('day', 'hour')),
  quantity integer NULL CONSTRAINT cb_plan_grants_quantity_chk CHECK (quantity IS NULL OR quantity BETWEEN 1 AND 10000),
  rollover_cap integer NULL CONSTRAINT cb_plan_grants_rollover_chk CHECK (rollover_cap IS NULL OR rollover_cap BETWEEN 0 AND 10000),
  CONSTRAINT cb_plan_grants_pkey PRIMARY KEY (product_id, kind)
);
CREATE TABLE IF NOT EXISTS cb_grant_runs (
  id bigserial CONSTRAINT cb_grant_runs_pkey PRIMARY KEY,
  invoice_id text NOT NULL CONSTRAINT cb_grant_runs_invoice_key UNIQUE,
  membership_id bigint NOT NULL CONSTRAINT cb_grant_runs_membership_fk REFERENCES cb_memberships (id),
  purchase_id bigint NOT NULL CONSTRAINT cb_grant_runs_purchase_fk REFERENCES cb_purchases (id),
  period_start timestamptz NULL,
  period_end timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS cb_discounts (
  product_id bigint NOT NULL CONSTRAINT cb_discounts_product_fk REFERENCES cb_products (id) ON DELETE CASCADE,
  applies_to text NOT NULL CONSTRAINT cb_discounts_applies_chk CHECK (applies_to IN ('room', 'day')),
  percent integer NOT NULL CONSTRAINT cb_discounts_percent_chk CHECK (percent BETWEEN 1 AND 100),
  CONSTRAINT cb_discounts_pkey PRIMARY KEY (product_id, applies_to)
);
ALTER TABLE cb_products ADD COLUMN IF NOT EXISTS member_info text NULL CONSTRAINT cb_products_member_info_chk CHECK (member_info IS NULL OR length(member_info) <= 2000);
ALTER TABLE cb_bookings ADD COLUMN IF NOT EXISTS allowance_used integer NOT NULL DEFAULT 0 CONSTRAINT cb_bookings_allowance_used_chk CHECK (allowance_used >= 0);
ALTER TABLE cb_bookings ADD COLUMN IF NOT EXISTS card_amount integer NULL CONSTRAINT cb_bookings_card_amount_chk CHECK (card_amount IS NULL OR card_amount >= 0);
ALTER TABLE cb_purchases ADD COLUMN IF NOT EXISTS charged_cents integer NULL CONSTRAINT cb_purchases_charged_chk CHECK (charged_cents IS NULL OR charged_cents >= 0);
ALTER TABLE cb_credits DROP CONSTRAINT IF EXISTS cb_credits_kind_chk;
ALTER TABLE cb_credits ADD CONSTRAINT cb_credits_kind_chk CHECK (kind IN ('session', 'day', 'hour'));
CREATE UNIQUE INDEX IF NOT EXISTS cb_credits_plan_spend_key ON cb_credits (booking_id) WHERE kind IN ('day', 'hour') AND reason = 'booking';
CREATE UNIQUE INDEX IF NOT EXISTS cb_credits_plan_return_key ON cb_credits (booking_id) WHERE kind IN ('day', 'hour') AND reason = 'cancel';
CREATE INDEX IF NOT EXISTS cb_credits_purchase_kind_idx ON cb_credits (purchase_id, kind) WHERE purchase_id IS NOT NULL;

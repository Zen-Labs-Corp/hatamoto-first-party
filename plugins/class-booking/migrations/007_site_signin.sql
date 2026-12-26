-- +goose Up
-- Site sign-in: per session type booking rules, the provider's subject on a
-- customer, the included flag on a waitlist entry, and the included booking source.
CREATE TABLE IF NOT EXISTS cb_class_rules (
  class_id text PRIMARY KEY CONSTRAINT cb_class_rules_id_chk CHECK (length(class_id) BETWEEN 1 AND 64),
  booking text NOT NULL DEFAULT 'open' CONSTRAINT cb_class_rules_booking_chk CHECK (booking IN ('open','none')),
  who text NOT NULL DEFAULT 'everyone' CONSTRAINT cb_class_rules_who_chk CHECK (who IN ('everyone','members','tiers')),
  tiers text[] NOT NULL DEFAULT '{}',
  included_tiers text[] NOT NULL DEFAULT '{}',
  updated_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE cb_customers ADD COLUMN IF NOT EXISTS access_subject text NULL;
CREATE UNIQUE INDEX IF NOT EXISTS cb_customers_access_subject_key ON cb_customers (access_subject) WHERE access_subject IS NOT NULL;
ALTER TABLE cb_waitlist ADD COLUMN IF NOT EXISTS included boolean NOT NULL DEFAULT false;
ALTER TABLE cb_bookings DROP CONSTRAINT IF EXISTS cb_bookings_source_chk;
ALTER TABLE cb_bookings ADD CONSTRAINT cb_bookings_source_chk CHECK (source IN ('credit','card','desk','membership','included'));

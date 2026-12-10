-- +goose Up
-- Online booking: signing key, rate counters, mail texts, row versions that
-- serialise bookings and credit spends, and the reminder marker.
CREATE TABLE IF NOT EXISTS cb_meta (
  key text NOT NULL CONSTRAINT cb_meta_key_chk CHECK (length(key) BETWEEN 1 AND 40),
  value text NOT NULL,
  CONSTRAINT cb_meta_pkey PRIMARY KEY (key)
);
CREATE TABLE IF NOT EXISTS cb_rate_counters (
  key text NOT NULL CONSTRAINT cb_rate_counters_key_chk CHECK (length(key) BETWEEN 1 AND 64),
  window_start timestamptz NOT NULL,
  n integer NOT NULL DEFAULT 0,
  CONSTRAINT cb_rate_counters_pkey PRIMARY KEY (key, window_start)
);
CREATE TABLE IF NOT EXISTS cb_mail_templates (
  kind text NOT NULL CONSTRAINT cb_mail_templates_kind_chk CHECK (kind IN ('signin_link', 'booked', 'cancelled', 'late_cancel', 'waitlist_joined', 'waitlist_promoted', 'reminder')),
  subject text NOT NULL DEFAULT '' CONSTRAINT cb_mail_templates_subject_chk CHECK (length(subject) <= 200),
  intro text NOT NULL DEFAULT '' CONSTRAINT cb_mail_templates_intro_chk CHECK (length(intro) <= 2000),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT cb_mail_templates_pkey PRIMARY KEY (kind)
);
ALTER TABLE cb_sessions ADD COLUMN IF NOT EXISTS claim_seq bigint NOT NULL DEFAULT 0;
ALTER TABLE cb_customers ADD COLUMN IF NOT EXISTS spend_seq bigint NOT NULL DEFAULT 0;
ALTER TABLE cb_customers ADD COLUMN IF NOT EXISTS signed_in_at timestamptz NULL;
ALTER TABLE cb_bookings ADD COLUMN IF NOT EXISTS reminder_queued_at timestamptz NULL;
CREATE UNIQUE INDEX IF NOT EXISTS cb_terms_acceptances_version_key ON cb_terms_acceptances (customer_id, version);
CREATE INDEX IF NOT EXISTS cb_signin_tokens_expires_idx ON cb_signin_tokens (expires_at);
CREATE INDEX IF NOT EXISTS cb_auth_sessions_expires_idx ON cb_auth_sessions (expires_at);

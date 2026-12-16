-- +goose Up
-- Saved-search email alerts: the status history the back-on-market trigger
-- reads, the alerts themselves, what was already mailed and the sign-up limits.
ALTER TABLE lst_entries ADD COLUMN previous_status text;
ALTER TABLE lst_entries ADD COLUMN status_changed_at timestamptz;

CREATE TABLE lst_alerts (
  id bigserial PRIMARY KEY,
  email text NOT NULL,
  email_hash text NOT NULL,
  filters jsonb NOT NULL,
  frequency text NOT NULL CHECK (frequency IN ('instant', 'daily', 'weekly')),
  status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'active', 'stopped')),
  token text NOT NULL UNIQUE,
  view_token_hash text UNIQUE,
  view_expires_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  confirmed_at timestamptz,
  last_sent_at timestamptz,
  checked_at timestamptz,
  confirm_sent_at timestamptz,
  renewal_sent_at timestamptz
);
CREATE INDEX lst_alerts_email_idx ON lst_alerts (email_hash);
CREATE INDEX lst_alerts_status_idx ON lst_alerts (status, created_at);

CREATE TABLE lst_alert_sends (
  alert_id bigint NOT NULL REFERENCES lst_alerts (id) ON DELETE CASCADE,
  entity_id text NOT NULL,
  sent_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (alert_id, entity_id)
);

CREATE TABLE lst_alert_limits (
  key_hash text NOT NULL,
  kind text NOT NULL CHECK (kind IN ('addr', 'net', 'email', 'glob', 'mail')),
  day date NOT NULL,
  count integer NOT NULL DEFAULT 0,
  PRIMARY KEY (kind, key_hash, day)
);

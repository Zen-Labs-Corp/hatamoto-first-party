-- +goose Up
-- Mails the host quota refused (rate_limited) wait here and are tried again by the mailretry cron until they expire.
CREATE TABLE mail_retry (
  id bigserial PRIMARY KEY,
  kind text NOT NULL CHECK (char_length(kind) <= 40),
  to_email text NOT NULL CHECK (char_length(to_email) <= 254),
  subject text NOT NULL CHECK (char_length(subject) <= 300),
  body_text text NOT NULL,
  body_html text NOT NULL DEFAULT '',
  attempts int NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL
);
CREATE INDEX mail_retry_expires_idx ON mail_retry (expires_at);

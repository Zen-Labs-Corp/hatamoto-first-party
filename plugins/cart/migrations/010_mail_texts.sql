-- +goose Up
-- Owner texts of the shop emails (no row is the built-in text) and the hourly counters of the order lookup and test sends.
CREATE TABLE mail_texts (
  name text PRIMARY KEY CHECK (char_length(name) <= 40),
  subject text NOT NULL DEFAULT '' CHECK (char_length(subject) <= 150),
  intro text NOT NULL DEFAULT '' CHECK (char_length(intro) <= 2000),
  footer text NOT NULL DEFAULT '' CHECK (char_length(footer) <= 2000),
  updated_by text NOT NULL DEFAULT '' CHECK (char_length(updated_by) <= 64),
  updated_at timestamptz NOT NULL
);

-- scope is the hex sha-256 of a case-folded email, 'site' or 'test'; never an address. maintain deletes rows older than 2 hours.
CREATE TABLE mail_limits (
  scope text NOT NULL CHECK (char_length(scope) <= 64),
  hour timestamptz NOT NULL,
  n integer NOT NULL DEFAULT 0,
  PRIMARY KEY (scope, hour)
);

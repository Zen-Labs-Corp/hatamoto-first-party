-- +goose Up
CREATE TABLE members (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  email text NOT NULL UNIQUE CHECK (email = lower(email) AND length(email) BETWEEN 3 AND 254),
  name text NOT NULL DEFAULT '' CHECK (length(name) <= 200),
  note text NOT NULL DEFAULT '' CHECK (length(note) <= 2000),
  status text NOT NULL CHECK (status IN ('pending','active','unsubscribed','lapsed')),
  source text NOT NULL DEFAULT '' CHECK (length(source) <= 512),
  added_by text NOT NULL DEFAULT 'form' CHECK (added_by IN ('form','admin','import')),
  comp_until timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  confirmed_at timestamptz,
  last_active_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX members_status_active_idx ON members (status, last_active_at);
CREATE TABLE consents (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  kind text NOT NULL CHECK (kind IN ('signup','prefs')),
  text_version text NOT NULL, page text NOT NULL DEFAULT '',
  how text NOT NULL CHECK (how IN ('form','admin','import')),
  confirmed boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now(), confirmed_at timestamptz);
CREATE TABLE sign_in_tokens (
  token_hash text PRIMARY KEY CHECK (length(token_hash) = 64),
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  purpose text NOT NULL CHECK (purpose IN ('confirm','signin')),
  from_path text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL, used_at timestamptz);
CREATE INDEX sign_in_tokens_created_idx ON sign_in_tokens (created_at);
CREATE TABLE sessions (
  id_hash text PRIMARY KEY CHECK (length(id_hash) = 64),
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  csrf text NOT NULL, created_at timestamptz NOT NULL, expires_at timestamptz NOT NULL, slid_at timestamptz NOT NULL);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);
CREATE TABLE segments (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  kind text NOT NULL CHECK (kind IN ('list','label','tag')),
  slug text NOT NULL CHECK (slug ~ '^[a-z0-9][a-z0-9-]{0,63}$'),
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
  default_on boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now(), UNIQUE (kind, slug));
CREATE TABLE member_segments (
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  segment_id bigint NOT NULL REFERENCES segments(id) ON DELETE CASCADE,
  created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (member_id, segment_id));
CREATE TABLE saved (
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  entity_id text NOT NULL CHECK (length(entity_id) <= 64),
  created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (member_id, entity_id));
CREATE TABLE events (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  kind text NOT NULL CHECK (kind IN ('signup','confirmed','signin','signout','prefs','saved','unsaved','export','comp','labels')),
  ref text NOT NULL DEFAULT '' CHECK (length(ref) <= 512),
  created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX events_member_idx ON events (member_id, created_at);
CREATE TABLE rate_counters (
  key text NOT NULL CHECK (length(key) <= 64),
  window_start timestamptz NOT NULL,
  n int NOT NULL, PRIMARY KEY (key, window_start));
CREATE INDEX rate_counters_window_idx ON rate_counters (window_start);

-- +goose Up
-- Signing key (one winner across instances), one off report per link, standings cache, fx_matches indexes.

CREATE TABLE fx_secrets (
  name text PRIMARY KEY CHECK (length(name) BETWEEN 1 AND 40),
  value text NOT NULL CHECK (length(value) <= 200),
  created_at timestamptz NOT NULL DEFAULT now());

ALTER TABLE fx_result_tokens ADD COLUMN off_at timestamptz;

CREATE TABLE fx_cache_gen (
  id boolean PRIMARY KEY DEFAULT true CHECK (id),
  gen bigint NOT NULL DEFAULT 1);

INSERT INTO fx_cache_gen (id, gen) VALUES (true, 1);

CREATE TABLE fx_standings_cache (
  key text PRIMARY KEY CHECK (length(key) <= 120),
  gen bigint NOT NULL,
  body jsonb NOT NULL,
  built_at timestamptz NOT NULL DEFAULT now());

CREATE INDEX fx_matches_division ON fx_matches (division_id) WHERE division_id IS NOT NULL;
CREATE INDEX fx_matches_home_side ON fx_matches (home_side_id);
CREATE INDEX fx_matches_away_side ON fx_matches (away_side_id);
CREATE INDEX fx_matches_result ON fx_matches (result_id) WHERE result_id IS NOT NULL;

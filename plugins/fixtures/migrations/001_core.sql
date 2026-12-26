-- +goose Up
CREATE TABLE fx_seasons (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  starts_on date,
  ends_on date,
  deleting boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (starts_on IS NULL OR ends_on IS NULL OR ends_on >= starts_on));
CREATE TABLE fx_competitions (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  season_id bigint NOT NULL REFERENCES fx_seasons(id) ON DELETE CASCADE,
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  points_win int NOT NULL DEFAULT 3 CHECK (points_win BETWEEN -99 AND 99),
  points_draw int NOT NULL DEFAULT 1 CHECK (points_draw BETWEEN -99 AND 99),
  points_loss int NOT NULL DEFAULT 0 CHECK (points_loss BETWEEN -99 AND 99),
  points_forfeit int NOT NULL DEFAULT 0 CHECK (points_forfeit BETWEEN -99 AND 99),
  bonus_enabled boolean NOT NULL DEFAULT false,
  tie_breakers text[] NOT NULL DEFAULT ARRAY['difference','scored','head_to_head','wins']
    CHECK (tie_breakers <@ ARRAY['difference','scored','head_to_head','wins'] AND cardinality(tie_breakers) <= 4),
  created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE fx_divisions (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  competition_id bigint NOT NULL REFERENCES fx_competitions(id) ON DELETE CASCADE,
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  sort int NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE fx_sides (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  season_id bigint NOT NULL REFERENCES fx_seasons(id) ON DELETE CASCADE,
  division_id bigint REFERENCES fx_divisions(id) ON DELETE SET NULL,
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  team_entity_id text CHECK (length(team_entity_id) <= 64),
  team_slug text CHECK (length(team_slug) <= 255),
  team_name text CHECK (length(team_name) <= 255),
  venue_entity_id text CHECK (length(venue_entity_id) <= 64),
  venue_slug text CHECK (length(venue_slug) <= 255),
  venue_name text CHECK (length(venue_name) <= 255),
  manager_name text CHECK (length(manager_name) <= 120),
  manager_email text CHECK (length(manager_email) <= 254),
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (season_id, name));
CREATE TABLE fx_jobs (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  kind text NOT NULL CHECK (kind IN ('generate','import','delete_season')),
  season_id bigint REFERENCES fx_seasons(id) ON DELETE SET NULL,
  status text NOT NULL DEFAULT 'running' CHECK (status IN ('running','done')),
  total int NOT NULL DEFAULT 0 CHECK (total >= 0),
  created_by text CHECK (length(created_by) <= 64),
  created_at timestamptz NOT NULL DEFAULT now(),
  finished_at timestamptz);
CREATE TABLE fx_matches (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  season_id bigint NOT NULL REFERENCES fx_seasons(id) ON DELETE CASCADE,
  competition_id bigint REFERENCES fx_competitions(id) ON DELETE SET NULL,
  division_id bigint REFERENCES fx_divisions(id) ON DELETE SET NULL,
  round int CHECK (round BETWEEN 1 AND 999),
  home_side_id bigint NOT NULL REFERENCES fx_sides(id),
  away_side_id bigint NOT NULL REFERENCES fx_sides(id),
  CHECK (home_side_id <> away_side_id),
  kickoff timestamptz NOT NULL,
  venue_entity_id text CHECK (length(venue_entity_id) <= 64),
  venue_slug text CHECK (length(venue_slug) <= 255),
  venue_text text CHECK (length(venue_text) <= 200),
  state text NOT NULL DEFAULT 'scheduled' CHECK (state IN ('scheduled','played','postponed','cancelled','abandoned')),
  state_reason text CHECK (length(state_reason) <= 200),
  slug text NOT NULL CHECK (length(slug) BETWEEN 1 AND 120),
  entity_id text UNIQUE CHECK (length(entity_id) <= 64),
  version int NOT NULL DEFAULT 1,
  sync text NOT NULL DEFAULT 'create' CHECK (sync IN ('create','update','delete','none','error')),
  create_tried_at timestamptz,
  claimed_until timestamptz,
  attempts int NOT NULL DEFAULT 0,
  sync_error text CHECK (length(sync_error) <= 80),
  job_id bigint REFERENCES fx_jobs(id) ON DELETE SET NULL,
  result_id bigint,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX fx_matches_pending ON fx_matches (id) WHERE sync IN ('create','update','delete');
CREATE INDEX fx_matches_season_kickoff ON fx_matches (season_id, kickoff);
-- A repeated import or generate request must not write the same fixture twice.
-- A match without a competition is not covered (NULLs differ); the code checks that case.
CREATE UNIQUE INDEX fx_matches_fixture ON fx_matches (season_id, competition_id, home_side_id, away_side_id, kickoff);
CREATE INDEX fx_matches_job ON fx_matches (job_id) WHERE job_id IS NOT NULL;
CREATE TABLE fx_results (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  match_id bigint NOT NULL REFERENCES fx_matches(id) ON DELETE CASCADE,
  home_score int CHECK (home_score BETWEEN 0 AND 999),
  away_score int CHECK (away_score BETWEEN 0 AND 999),
  score_text text CHECK (length(score_text) <= 40),
  source text NOT NULL CHECK (source IN ('office','link')),
  entered_by text CHECK (length(entered_by) <= 120),
  created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE fx_deductions (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  competition_id bigint NOT NULL REFERENCES fx_competitions(id) ON DELETE CASCADE,
  side_id bigint NOT NULL REFERENCES fx_sides(id) ON DELETE CASCADE,
  points int NOT NULL CHECK (points BETWEEN 1 AND 999),
  reason text CHECK (length(reason) <= 200),
  created_at timestamptz NOT NULL DEFAULT now());

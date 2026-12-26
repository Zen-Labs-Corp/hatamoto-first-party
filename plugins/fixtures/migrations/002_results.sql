-- +goose Up
-- Result history details, result links, the mail queue and manual tables.

ALTER TABLE fx_results
  ADD COLUMN outcome text CHECK (outcome IN ('home','draw','away')),
  ADD COLUMN forfeit_side text CHECK (forfeit_side IN ('home','away')),
  ADD COLUMN home_bonus int NOT NULL DEFAULT 0 CHECK (home_bonus BETWEEN 0 AND 99),
  ADD COLUMN away_bonus int NOT NULL DEFAULT 0 CHECK (away_bonus BETWEEN 0 AND 99),
  ADD COLUMN report_line text CHECK (length(report_line) <= 120),
  ADD COLUMN side_id bigint REFERENCES fx_sides(id) ON DELETE SET NULL,
  ADD COLUMN off_reason text CHECK (length(off_reason) <= 200);

CREATE INDEX fx_results_match ON fx_results (match_id);

CREATE TABLE fx_result_tokens (
  token_hash text PRIMARY KEY CHECK (length(token_hash) = 64),
  match_id bigint NOT NULL REFERENCES fx_matches(id) ON DELETE CASCADE,
  side_id bigint NOT NULL REFERENCES fx_sides(id) ON DELETE CASCADE,
  expires_at timestamptz NOT NULL,
  used_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now());

CREATE INDEX fx_result_tokens_expires ON fx_result_tokens (expires_at);

-- The manager email is not copied here; it is read from fx_sides when a mail is sent.
CREATE TABLE fx_mail_queue (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  match_id bigint NOT NULL REFERENCES fx_matches(id) ON DELETE CASCADE,
  side_id bigint NOT NULL REFERENCES fx_sides(id) ON DELETE CASCADE,
  kind text NOT NULL CHECK (kind IN ('morning','after','resend','received')),
  due_at timestamptz NOT NULL,
  status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','sent','failed','skipped')),
  attempts int NOT NULL DEFAULT 0,
  claimed_until timestamptz,
  sent_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (match_id, side_id, kind));

CREATE INDEX fx_mail_queue_due ON fx_mail_queue (due_at) WHERE status = 'queued';

CREATE TABLE fx_manual_rows (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  division_id bigint NOT NULL REFERENCES fx_divisions(id) ON DELETE CASCADE,
  position int NOT NULL CHECK (position BETWEEN 1 AND 999),
  team text NOT NULL CHECK (length(team) BETWEEN 1 AND 80),
  played int NOT NULL DEFAULT 0 CHECK (played BETWEEN 0 AND 999),
  won int NOT NULL DEFAULT 0 CHECK (won BETWEEN 0 AND 999),
  drawn int NOT NULL DEFAULT 0 CHECK (drawn BETWEEN 0 AND 999),
  lost int NOT NULL DEFAULT 0 CHECK (lost BETWEEN 0 AND 999),
  goals_for int NOT NULL DEFAULT 0 CHECK (goals_for BETWEEN 0 AND 9999),
  goals_against int NOT NULL DEFAULT 0 CHECK (goals_against BETWEEN 0 AND 9999),
  points int NOT NULL DEFAULT 0 CHECK (points BETWEEN -999 AND 9999),
  updated_on date NOT NULL,
  UNIQUE (division_id, position));

-- +goose Up
-- One private podcast feed link per supporter. The link is derived from the
-- random nonce and the plugin's key; the table keeps the nonce and the hash of
-- the token, so a copy of the database can rebuild the link.
CREATE TABLE podcast_tokens (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  nonce text NOT NULL CHECK (length(nonce) = 32),
  token_hash text NOT NULL UNIQUE CHECK (length(token_hash) = 64),
  created_at timestamptz NOT NULL,
  revoked_at timestamptz,
  last_fetch_at timestamptz
);
CREATE UNIQUE INDEX podcast_tokens_live ON podcast_tokens (member_id) WHERE revoked_at IS NULL;
CREATE INDEX podcast_tokens_revoked ON podcast_tokens (revoked_at) WHERE revoked_at IS NOT NULL;
CREATE INDEX podcast_tokens_member ON podcast_tokens (member_id);

-- Fetch counters per link, UTC day and hashed app name.
CREATE TABLE podcast_fetches (
  token_id bigint NOT NULL REFERENCES podcast_tokens(id) ON DELETE CASCADE,
  day date NOT NULL,
  app text NOT NULL CHECK (length(app) <= 16),
  n int NOT NULL DEFAULT 1 CHECK (n > 0),
  PRIMARY KEY (token_id, day, app)
);
CREATE INDEX podcast_fetches_day ON podcast_fetches (day);

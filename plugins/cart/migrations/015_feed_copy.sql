-- +goose Up
-- The stored copy of the public product feed: built by one request or the maintain cron at a time,
-- served to every other request. Never the source of truth.

CREATE TABLE feed_state (
  id smallint PRIMARY KEY CHECK (id = 1),
  build bigint NOT NULL DEFAULT 0 CHECK (build >= 0), -- 0: no copy yet
  head text NOT NULL DEFAULT '', -- the XML up to the first item; '' means no site address
  parts integer NOT NULL DEFAULT 0 CHECK (parts >= 0),
  settings_key text NOT NULL DEFAULT '',
  built_at timestamptz,
  stale boolean NOT NULL DEFAULT false,
  gen bigint NOT NULL DEFAULT 0, -- raised by every stale mark: a build that began before one leaves the copy stale
  claimed_at timestamptz -- the running build, NULL when none
);

INSERT INTO feed_state (id) VALUES (1);

CREATE TABLE feed_parts (
  build bigint NOT NULL,
  n integer NOT NULL CHECK (n >= 0),
  body text NOT NULL,
  PRIMARY KEY (build, n)
);

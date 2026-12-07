-- +goose Up
-- Newsletter: issues, the send queue, suppressions and the small tables that
-- support them. No address is stored here: suppressions hold a keyed hash.

CREATE TABLE newsletter_meta (
  key text PRIMARY KEY,
  value text NOT NULL
);

CREATE TABLE issues (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  entity_id text NOT NULL,
  subject text NOT NULL CHECK (length(subject) BETWEEN 1 AND 200),
  audience jsonb NOT NULL,
  mode text NOT NULL CHECK (mode IN ('now', 'on_publish')),
  state text NOT NULL CHECK (state IN ('planned', 'started', 'sending', 'done', 'cancelled', 'stopped')),
  post_status_at_plan text NOT NULL DEFAULT '',
  provider text NOT NULL,
  fanout_after text NOT NULL DEFAULT '',
  blocked_reason text NOT NULL DEFAULT '',
  access jsonb,
  planned_by text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  started_at timestamptz,
  finished_at timestamptz
);
CREATE UNIQUE INDEX issues_one_per_entity ON issues (entity_id) WHERE state <> 'cancelled';
CREATE INDEX issues_state_idx ON issues (state);

CREATE TABLE issue_links (
  issue_id bigint NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
  idx int NOT NULL,
  path text NOT NULL,
  PRIMARY KEY (issue_id, idx)
);

CREATE TABLE sends (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  issue_id bigint NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  code text NOT NULL UNIQUE,
  variant text NOT NULL CHECK (variant IN ('full', 'teaser')),
  state text NOT NULL CHECK (state IN ('queued', 'sending', 'sent', 'failed', 'suppressed', 'unknown', 'cancelled')),
  attempts int NOT NULL DEFAULT 0,
  next_attempt_at timestamptz NOT NULL DEFAULT now(),
  lease_until timestamptz NOT NULL DEFAULT '-infinity',
  provider_message_id text NOT NULL DEFAULT '',
  reason text NOT NULL DEFAULT '',
  opened_at timestamptz,
  clicked_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  sent_at timestamptz,
  UNIQUE (issue_id, member_id)
);
CREATE INDEX sends_due_idx ON sends (state, next_attempt_at, id);
CREATE INDEX sends_msgid_idx ON sends (provider_message_id) WHERE provider_message_id <> '';

CREATE TABLE suppressions (
  hash text PRIMARY KEY CHECK (hash ~ '^[0-9a-f]{64}$'),
  reason text NOT NULL CHECK (reason IN ('bounce', 'complaint', 'unsubscribe')),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE webhook_events (
  provider text NOT NULL,
  event_id text NOT NULL,
  received_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (provider, event_id)
);

CREATE TABLE welcomes (
  member_id bigint PRIMARY KEY REFERENCES members(id) ON DELETE CASCADE,
  code text NOT NULL UNIQUE,
  state text NOT NULL CHECK (state IN ('queued', 'sent', 'failed')),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE email_segments (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name text NOT NULL UNIQUE CHECK (length(name) BETWEEN 1 AND 80),
  filter jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO newsletter_meta (key, value) VALUES ('welcome_since', now()::text) ON CONFLICT DO NOTHING;

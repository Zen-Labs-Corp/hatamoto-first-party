-- +goose Up
-- Contributors' posts and the expiry of each entry they made (contract section 24).
-- Ownership is an approved lst_claims row of method 'submission'; lst_entry_expiry holds no contributor.
ALTER TABLE lst_contributors ADD COLUMN last_active_at timestamptz;
CREATE TABLE lst_pending (
  id bigserial PRIMARY KEY,
  contributor_id bigint REFERENCES lst_contributors (id) ON DELETE CASCADE,
  kind text NOT NULL CHECK (kind IN ('create', 'edit', 'update')),
  action text NOT NULL DEFAULT '' CHECK (action ~ '^[a-z_]{0,20}$'),
  entity_id text CHECK (entity_id IS NULL OR length(entity_id) BETWEEN 1 AND 64),
  schema_slug text NOT NULL CHECK (length(schema_slug) BETWEEN 1 AND 64),
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  attrs jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (octet_length(attrs::text) <= 12000),
  state text NOT NULL DEFAULT 'draft' CHECK (state IN ('draft', 'waiting_review', 'queued', 'ready', 'staged', 'published', 'rejected')),
  reason text NOT NULL DEFAULT '' CHECK (reason IN ('', 'first_post', 'all_posts', 'link', 'text_edit', 'not_auto', 'not_covered', 'not_staged')),
  days integer NOT NULL DEFAULT 30 CHECK (days BETWEEN 1 AND 365),
  ready_at timestamptz,
  decided_at timestamptz,
  decided_by text NOT NULL DEFAULT '' CHECK (length(decided_by) <= 80),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (contributor_id IS NOT NULL OR kind = 'update'),
  CHECK (kind = 'create' OR entity_id IS NOT NULL)
);
CREATE INDEX lst_pending_state_idx ON lst_pending (state, updated_at, id);
CREATE INDEX lst_pending_contributor_idx ON lst_pending (contributor_id, created_at DESC);
CREATE UNIQUE INDEX lst_pending_open_idx ON lst_pending (entity_id) WHERE entity_id IS NOT NULL AND state IN ('waiting_review', 'queued', 'ready', 'staged');
-- pending_id has no foreign key on purpose: pending rows are deleted after publishing,
-- but its source key is what core maps every later update to.
CREATE TABLE lst_entry_expiry (
  entity_id text PRIMARY KEY CHECK (length(entity_id) BETWEEN 1 AND 64),
  ends_at date NOT NULL,
  pending_id bigint NOT NULL,
  days integer NOT NULL DEFAULT 30 CHECK (days BETWEEN 1 AND 365),
  reopen text NOT NULL DEFAULT '' CHECK (length(reopen) <= 40),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX lst_entry_expiry_ends_idx ON lst_entry_expiry (ends_at);

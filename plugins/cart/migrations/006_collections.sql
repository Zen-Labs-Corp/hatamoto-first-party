-- +goose Up
-- Collections: rule based or hand picked groups of products, and a cache of their members.

CREATE TABLE collections (
  id bigserial PRIMARY KEY,
  slug text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9-]{1,80}$' AND slug <> 'all'),
  title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 120),
  description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 1000),
  kind text NOT NULL CHECK (kind IN ('rules', 'manual')),
  match text NOT NULL DEFAULT 'all' CHECK (match IN ('all', 'any')),
  rules jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(rules) = 'array' AND jsonb_array_length(rules) <= 12),
  entry_ids jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(entry_ids) = 'array' AND jsonb_array_length(entry_ids) <= 500),
  sort text NOT NULL DEFAULT 'new' CHECK (sort IN ('new', 'price_asc', 'price_desc', 'title', 'manual')),
  published boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL
);

-- Member summaries per collection slug, recomputed when a product changes. Never the source of truth.
CREATE TABLE collection_members (
  slug text PRIMARY KEY CHECK (slug ~ '^[a-z0-9-]{1,80}$'),
  items jsonb NOT NULL DEFAULT '[]',
  stale boolean NOT NULL DEFAULT false,
  gen bigint NOT NULL DEFAULT 0, -- raised by every stale mark: a walk that began before one must not clear it
  computed_at timestamptz NOT NULL
);

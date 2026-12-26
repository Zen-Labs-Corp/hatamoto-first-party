-- +goose Up
CREATE TABLE podcast_show (
  id smallint PRIMARY KEY DEFAULT 1 CHECK (id = 1),
  content_type text NOT NULL DEFAULT 'episode' CHECK (content_type ~ '^[a-z][a-z0-9_-]{0,63}$'),
  title text NOT NULL DEFAULT '' CHECK (length(title) <= 255),
  description text NOT NULL DEFAULT '' CHECK (length(description) <= 4000),
  author text NOT NULL DEFAULT '' CHECK (length(author) <= 255),
  owner_name text NOT NULL DEFAULT '' CHECK (length(owner_name) <= 255),
  owner_email text NOT NULL DEFAULT '' CHECK (length(owner_email) <= 254),
  category text NOT NULL DEFAULT '' CHECK (length(category) <= 64),
  subcategory text NOT NULL DEFAULT '' CHECK (length(subcategory) <= 64),
  language text NOT NULL DEFAULT '' CHECK (length(language) <= 35),
  explicit boolean NOT NULL DEFAULT false,
  show_type text NOT NULL DEFAULT 'episodic' CHECK (show_type IN ('episodic', 'serial')),
  artwork_url text NOT NULL DEFAULT '' CHECK (length(artwork_url) <= 2048),
  funding_url text NOT NULL DEFAULT '/subscribe' CHECK (length(funding_url) <= 2048),
  funding_label text NOT NULL DEFAULT 'Support the show' CHECK (length(funding_label) <= 128),
  locked boolean NOT NULL DEFAULT true,
  new_feed_url text NOT NULL DEFAULT '' CHECK (length(new_feed_url) <= 2048),
  podcast_guid text NOT NULL DEFAULT '' CHECK (length(podcast_guid) <= 36),
  feed_gen bigint NOT NULL DEFAULT 0,
  build_seq bigint NOT NULL DEFAULT 0,
  reconcile_cursor text NOT NULL DEFAULT '' CHECK (length(reconcile_cursor) <= 1024),
  reconcile_started_at timestamptz,
  updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO podcast_show (id) VALUES (1);
CREATE TABLE podcast_items (
  entity_id text PRIMARY KEY CHECK (length(entity_id) <= 64),
  version bigint NOT NULL,
  fmt int NOT NULL,
  guid text NOT NULL CHECK (length(guid) <= 255),
  access_level text NOT NULL CHECK (length(access_level) <= 16),
  access_tiers jsonb NOT NULL DEFAULT '[]',
  published_at timestamptz,
  title text NOT NULL DEFAULT '' CHECK (length(title) <= 512),
  xml text NOT NULL,
  esc_len int NOT NULL DEFAULT 0,
  problems jsonb NOT NULL DEFAULT '[]',
  seen_at timestamptz NOT NULL,
  built_at timestamptz NOT NULL
);
CREATE INDEX podcast_items_order ON podcast_items (access_level, published_at DESC);
CREATE TABLE podcast_feed (
  gen bigint NOT NULL,
  part int NOT NULL CHECK (part >= 0 AND part < 16),
  body text NOT NULL CHECK (octet_length(body) <= 524288),
  etag text NOT NULL CHECK (length(etag) <= 64),
  built_at timestamptz NOT NULL,
  PRIMARY KEY (gen, part)
);

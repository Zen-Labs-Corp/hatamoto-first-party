-- +goose Up
CREATE TABLE lst_geocode (
  address_hash text PRIMARY KEY,
  latitude double precision,
  longitude double precision,
  provider text NOT NULL DEFAULT '',
  fetched_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE lst_geocode_queue (
  subject text PRIMARY KEY,
  address_hash text NOT NULL,
  address text NOT NULL,
  ua_host text NOT NULL DEFAULT '',
  attempts integer NOT NULL DEFAULT 0,
  next_at timestamptz NOT NULL DEFAULT now(),
  queued_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX lst_geocode_queue_next_idx ON lst_geocode_queue (next_at);
CREATE TABLE lst_map_pages (
  entity_id text PRIMARY KEY,
  seen_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE lst_entries ADD COLUMN address_hash text NOT NULL DEFAULT '';
CREATE INDEX lst_entries_address_hash_idx ON lst_entries (address_hash);

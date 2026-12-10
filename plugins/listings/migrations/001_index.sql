-- +goose Up
CREATE TABLE lst_entries (
  entity_id text PRIMARY KEY,
  schema_slug text NOT NULL,
  status text NOT NULL DEFAULT '',
  market text NOT NULL DEFAULT '',
  price_minor bigint CHECK (price_minor >= 0),
  currency text NOT NULL DEFAULT '',
  featured boolean NOT NULL DEFAULT false,
  area_id text,
  contact_id text,
  latitude double precision,
  longitude double precision,
  location_precision text NOT NULL DEFAULT 'area' CHECK (location_precision IN ('exact', 'area')),
  published boolean NOT NULL DEFAULT true,
  facets jsonb NOT NULL DEFAULT '{}'::jsonb,
  updated_at timestamptz NOT NULL DEFAULT now(),
  name text NOT NULL DEFAULT '',
  previous_price_minor bigint,
  price_changed_at timestamptz,
  listed_at timestamptz NOT NULL DEFAULT now(),
  version integer NOT NULL DEFAULT 0
);
CREATE INDEX lst_entries_facets_idx ON lst_entries USING gin (facets jsonb_path_ops);
CREATE INDEX lst_entries_schema_idx ON lst_entries (schema_slug);
CREATE INDEX lst_entries_status_idx ON lst_entries (status);
CREATE INDEX lst_entries_price_idx ON lst_entries (price_minor);
CREATE INDEX lst_entries_listed_idx ON lst_entries (listed_at);

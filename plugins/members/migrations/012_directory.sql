-- +goose Up
-- Directory listings: one per member, removed with the member.
CREATE TABLE listings (
  member_id bigint PRIMARY KEY REFERENCES members(id) ON DELETE CASCADE,
  slug text UNIQUE CHECK (slug IS NULL OR slug ~ '^[a-z0-9]([a-z0-9]|-[a-z0-9]){0,79}$'),
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','listed','hidden','declined')),
  approved_at timestamptz,
  changed_at timestamptz,
  member_since_year int CHECK (member_since_year IS NULL OR member_since_year BETWEEN 1800 AND 2200),
  created_at timestamptz NOT NULL DEFAULT now()
);
-- The directory reads listed rows in name order.
CREATE INDEX listings_state_name_idx ON listings (state, lower(name));
-- Field values: one row per value (a multi-select stores one row per option).
CREATE TABLE listing_values (
  id bigserial PRIMARY KEY,
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  field_key text NOT NULL CHECK (field_key ~ '^[a-z0-9_]{1,40}$'),
  value text NOT NULL CHECK (char_length(value) <= 2000)
);
-- Values of one listing.
CREATE INDEX listing_values_member_idx ON listing_values (member_id);
-- Filters look a value up by field.
CREATE INDEX listing_values_key_value_idx ON listing_values (field_key, value);
-- Consent to be listed: wording version, when given, when withdrawn (kept as proof).
CREATE TABLE listing_consents (
  id bigserial PRIMARY KEY,
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  version int NOT NULL CHECK (version >= 1),
  given_at timestamptz NOT NULL DEFAULT now(),
  withdrawn_at timestamptz
);
-- Consents of one member.
CREATE INDEX listing_consents_member_idx ON listing_consents (member_id);

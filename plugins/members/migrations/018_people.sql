-- +goose Up
-- People on a membership: the payer's members row holds the plan; people have no sign-in.
CREATE TABLE people (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  tier_id bigint REFERENCES tiers(id) ON DELETE SET NULL,
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  dob date,
  is_payer boolean NOT NULL DEFAULT false,
  emergency_sealed text CHECK (emergency_sealed IS NULL OR length(emergency_sealed) <= 8192),
  medical_sealed text CHECK (medical_sealed IS NULL OR length(medical_sealed) <= 8192),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
-- People of one membership, in the order they were added.
CREATE INDEX people_member_idx ON people (member_id, id);
-- At most one person is the payer.
CREATE UNIQUE INDEX people_one_payer_idx ON people (member_id) WHERE is_payer;
CREATE TABLE person_answers (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  person_id bigint REFERENCES people(id) ON DELETE CASCADE,
  field_key text NOT NULL CHECK (field_key ~ '^[a-z0-9_]{1,40}$'),
  value text CHECK (value IS NULL OR length(value) <= 2000),
  sealed text CHECK (sealed IS NULL OR length(sealed) <= 8192),
  CHECK ((value IS NULL) <> (sealed IS NULL))
);
-- One answer per field per person (a null person is a payer-scope answer, one per membership).
CREATE UNIQUE INDEX person_answers_key_idx ON person_answers (member_id, coalesce(person_id, 0), field_key);
CREATE TABLE consents_people (
  person_id bigint NOT NULL REFERENCES people(id) ON DELETE CASCADE,
  kind text NOT NULL CHECK (kind IN ('photo', 'parental', 'conduct')),
  granted boolean NOT NULL,
  version integer NOT NULL DEFAULT 0 CHECK (version >= 0),
  given_at timestamptz NOT NULL,
  given_by bigint,
  PRIMARY KEY (person_id, kind)
);
-- Audit of sealed openings; no FK and no names, so it outlives the person without personal data.
CREATE TABLE seal_opens (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  user_id text NOT NULL CHECK (length(user_id) BETWEEN 1 AND 128),
  person_id bigint NOT NULL,
  field text NOT NULL CHECK (field ~ '^[a-z0-9_]{1,40}$'),
  action text NOT NULL CHECK (action IN ('open', 'trip_sheet', 'csv', 'export')),
  at timestamptz NOT NULL
);
-- Prune by age.
CREATE INDEX seal_opens_at_idx ON seal_opens (at);
-- List the openings of one person.
CREATE INDEX seal_opens_person_idx ON seal_opens (person_id, at);
ALTER TABLE tiers ADD COLUMN pricing text NOT NULL DEFAULT 'single' CHECK (pricing IN ('single', 'person', 'family'));
ALTER TABLE tiers ADD COLUMN max_adults integer CHECK (max_adults BETWEEN 1 AND 20);
ALTER TABLE tiers ADD COLUMN min_age integer CHECK (min_age BETWEEN 0 AND 120);
ALTER TABLE tiers ADD COLUMN max_age integer CHECK (max_age BETWEEN 0 AND 120);
ALTER TABLE tiers ADD CONSTRAINT tiers_age_range_check CHECK (min_age IS NULL OR max_age IS NULL OR min_age <= max_age);

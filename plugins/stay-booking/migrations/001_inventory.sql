-- +goose Up
-- Room types mirror the owner's room entries (id = entry id, no FK).
CREATE TABLE stay_room_types (
  id text PRIMARY KEY,
  slug text NOT NULL DEFAULT '',
  name text NOT NULL DEFAULT '',
  max_adults int NOT NULL DEFAULT 2 CHECK (max_adults BETWEEN 1 AND 20),
  max_children int NOT NULL DEFAULT 0 CHECK (max_children BETWEEN 0 AND 20),
  size_m2 int CHECK (size_m2 IS NULL OR size_m2 BETWEEN 1 AND 10000),
  active boolean NOT NULL DEFAULT true,
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- A unit is one bookable room. Units of a room type are interchangeable.
CREATE TABLE stay_units (
  id bigserial PRIMARY KEY,
  room_type_id text NOT NULL REFERENCES stay_room_types (id),
  label text NOT NULL CHECK (length(label) BETWEEN 1 AND 20),
  active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (label)
);
CREATE INDEX stay_units_room_type_id_idx ON stay_units (room_type_id);

-- Owner blocks: one unit, one room type, or the whole hotel when both are NULL.
-- Nights first_night..last_night inclusive.
CREATE TABLE stay_closed_dates (
  id bigserial PRIMARY KEY,
  unit_id bigint REFERENCES stay_units (id) ON DELETE CASCADE,
  room_type_id text REFERENCES stay_room_types (id),
  first_night date NOT NULL,
  last_night date NOT NULL,
  note text NOT NULL DEFAULT '' CHECK (length(note) <= 200),
  CHECK (last_night >= first_night)
);

-- A hold keeps one unit for a stay until expires_at. The rate plan reference
-- is added by 002_rates.sql. The price snapshot is the quote at hold time.
CREATE TABLE stay_holds (
  id bigserial PRIMARY KEY,
  code text NOT NULL CHECK (length(code) BETWEEN 8 AND 16),
  unit_id bigint NOT NULL REFERENCES stay_units (id),
  room_type_id text NOT NULL,
  rate_plan_id bigint NOT NULL,
  check_in date NOT NULL,
  check_out date NOT NULL,
  adults int NOT NULL CHECK (adults BETWEEN 1 AND 20),
  children jsonb NOT NULL DEFAULT '[]',
  price jsonb NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  nights_held int NOT NULL,
  CONSTRAINT stay_holds_code_key UNIQUE (code),
  CHECK (check_out > check_in AND check_out - check_in <= 30),
  -- All-or-nothing: the hold statement counts the nights it really took.
  CONSTRAINT stay_holds_all_nights CHECK (nights_held = check_out - check_in)
);
CREATE INDEX stay_holds_expires_at_idx ON stay_holds (expires_at);

-- One row per sold or held unit night. hold_id and booking_id have no FK:
-- bookings arrive with a later migration and expiry deletes nights explicitly.
CREATE TABLE stay_nights (
  unit_id bigint NOT NULL REFERENCES stay_units (id),
  night date NOT NULL,
  hold_id bigint,
  booking_id bigint,
  expires_at timestamptz,
  CHECK (hold_id IS NOT NULL OR booking_id IS NOT NULL),
  CONSTRAINT stay_nights_unit_night UNIQUE (unit_id, night)
);
CREATE INDEX stay_nights_hold_id_idx ON stay_nights (hold_id);

-- +goose Up
-- A rate plan is a way to sell a room. The offer rate_code of a room entry
-- matches code. payment_mode and the child and extra adult prices live here.
CREATE TABLE stay_rate_plans (
  id bigserial PRIMARY KEY,
  code text NOT NULL CHECK (code ~ '^[a-z0-9_-]{1,40}$'),
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  payment_mode text NOT NULL DEFAULT 'full' CHECK (payment_mode IN ('full', 'deposit', 'pay_at_hotel')),
  deposit_percent int NOT NULL DEFAULT 0 CHECK (deposit_percent BETWEEN 0 AND 100),
  child_supplement_cents bigint NOT NULL DEFAULT 0 CHECK (child_supplement_cents >= 0),
  extra_adult_cents bigint NOT NULL DEFAULT 0 CHECK (extra_adult_cents >= 0),
  cancellation_key text NOT NULL DEFAULT '' CHECK (length(cancellation_key) <= 40),
  active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (payment_mode <> 'deposit' OR deposit_percent BETWEEN 1 AND 100),
  UNIQUE (code)
);

-- Season for a night: highest priority, then narrowest range, then lowest id.
-- A NULL rate plan applies to all plans. Nights first_night..last_night inclusive.
CREATE TABLE stay_seasons (
  id bigserial PRIMARY KEY,
  rate_plan_id bigint REFERENCES stay_rate_plans (id) ON DELETE CASCADE,
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  first_night date NOT NULL,
  last_night date NOT NULL,
  priority int NOT NULL DEFAULT 0 CHECK (priority BETWEEN -1000 AND 1000),
  CHECK (last_night >= first_night)
);

-- Price per night by occupancy (adults), in minor units. season_id NULL is the
-- base price of the plan for that room type.
CREATE TABLE stay_prices (
  id bigserial PRIMARY KEY,
  rate_plan_id bigint NOT NULL REFERENCES stay_rate_plans (id) ON DELETE CASCADE,
  room_type_id text NOT NULL REFERENCES stay_room_types (id),
  season_id bigint REFERENCES stay_seasons (id) ON DELETE CASCADE,
  adults int NOT NULL CHECK (adults BETWEEN 1 AND 20),
  cents bigint NOT NULL CHECK (cents >= 0)
);
CREATE UNIQUE INDEX stay_prices_base_idx ON stay_prices (rate_plan_id, room_type_id, adults) WHERE season_id IS NULL;
CREATE UNIQUE INDEX stay_prices_season_idx ON stay_prices (rate_plan_id, room_type_id, season_id, adults) WHERE season_id IS NOT NULL;

-- Stay rules. NULL rate plan or room type means all of them.
CREATE TABLE stay_restrictions (
  id bigserial PRIMARY KEY,
  rate_plan_id bigint REFERENCES stay_rate_plans (id) ON DELETE CASCADE,
  room_type_id text REFERENCES stay_room_types (id),
  first_night date NOT NULL,
  last_night date NOT NULL,
  min_stay int CHECK (min_stay IS NULL OR min_stay BETWEEN 1 AND 30),
  closed_arrival boolean NOT NULL DEFAULT false,
  closed_departure boolean NOT NULL DEFAULT false,
  CHECK (last_night >= first_night)
);

-- Extra charges added to every quote.
CREATE TABLE stay_fees (
  id bigserial PRIMARY KEY,
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  kind text NOT NULL CHECK (kind IN ('per_stay', 'per_night', 'per_person_night')),
  cents bigint NOT NULL CHECK (cents >= 0),
  taxable boolean NOT NULL DEFAULT false,
  active boolean NOT NULL DEFAULT true
);

ALTER TABLE stay_holds ADD CONSTRAINT stay_holds_rate_plan_fk FOREIGN KEY (rate_plan_id) REFERENCES stay_rate_plans (id);

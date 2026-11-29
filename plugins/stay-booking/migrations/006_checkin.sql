-- +goose Up
-- Online check-in. One row per booking holds the arrival details and the
-- status (none, partial, done). No foreign key to stay_bookings: the booking
-- table belongs to the booking flow, and retention removes orphans.
CREATE TABLE stay_checkin (
  booking_id bigint PRIMARY KEY,
  status text NOT NULL DEFAULT 'none' CHECK (status IN ('none', 'partial', 'done')),
  preset text NOT NULL DEFAULT 'off' CHECK (preset IN ('off', 'basic', 'es', 'it', 'de', 'pt')),
  arrival_time text NOT NULL DEFAULT '' CHECK (arrival_time = '' OR arrival_time ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
  car_plate text NOT NULL DEFAULT '' CHECK (length(car_plate) <= 20),
  requests text NOT NULL DEFAULT '' CHECK (length(requests) <= 500),
  signed_name text NOT NULL DEFAULT '' CHECK (length(signed_name) <= 120),
  signed_at timestamptz,
  prearrival_sent_at timestamptz,
  id_deleted_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX stay_checkin_status_idx ON stay_checkin (status);

-- One row per adult. The names, nationality and birth date are plain columns.
-- Every other field (document, address, preset fields) lives only inside
-- fields_sealed, one sealed JSON text per guest that the plugin never parses.
-- fields_masked keeps the last four characters of the document for display.
CREATE TABLE stay_checkin_guests (
  id bigserial PRIMARY KEY,
  booking_id bigint NOT NULL,
  guest_no int NOT NULL CHECK (guest_no BETWEEN 1 AND 20),
  first_name text NOT NULL DEFAULT '' CHECK (length(first_name) <= 80),
  surname text NOT NULL DEFAULT '' CHECK (length(surname) <= 80),
  nationality text NOT NULL DEFAULT '' CHECK (length(nationality) <= 56),
  birth_date date,
  fields_sealed text NOT NULL DEFAULT '' CHECK (length(fields_sealed) <= 100000),
  fields_masked jsonb NOT NULL DEFAULT '{}'::jsonb,
  complete boolean NOT NULL DEFAULT false,
  deleted_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT stay_checkin_guests_booking_guest UNIQUE (booking_id, guest_no)
);

CREATE INDEX stay_checkin_guests_live_idx ON stay_checkin_guests (booking_id) WHERE deleted_at IS NULL;

-- +goose Up
-- The booking engine: holds, bookings, guests, inventory rows and the mail
-- queue. Inventory is a set of rows that one statement claims or fails to
-- claim, never a count taken first and acted on later.

ALTER TABLE tb_services ADD COLUMN confirm_text text NOT NULL DEFAULT '' CONSTRAINT tb_services_confirm_chk CHECK (length(confirm_text) <= 300);

-- Plugin key and single-use form tokens (key ft:<mac>, expires_at set).
CREATE TABLE tb_meta (
  key text PRIMARY KEY,
  value text NOT NULL,
  expires_at timestamptz NULL
);

CREATE TABLE tb_guests (
  id bigserial PRIMARY KEY,
  email text NOT NULL, -- stored lower-case
  name text NULL,
  phone text NULL,
  news_opt_in boolean NOT NULL DEFAULT false,
  news_consent_at timestamptz NULL,
  news_consent_text text NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT tb_guests_email_key UNIQUE (email)
);

CREATE TABLE tb_holds (
  id bigserial PRIMARY KEY,
  service_id bigint NOT NULL,
  starts_at timestamptz NOT NULL,
  party integer NOT NULL,
  table_ids bigint[] NOT NULL DEFAULT '{}',
  slots timestamptz[] NOT NULL,
  claims_expected integer NOT NULL,
  claims_held integer NOT NULL,
  counts_expected integer NOT NULL,
  counts_held integer NOT NULL,
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT tb_holds_taken_chk CHECK (claims_held = claims_expected AND counts_held = counts_expected)
);
CREATE INDEX tb_holds_expires_at_idx ON tb_holds (expires_at);

CREATE TABLE tb_bookings (
  id bigserial PRIMARY KEY,
  ref text NULL CONSTRAINT tb_bookings_ref_key UNIQUE,
  status text NOT NULL CONSTRAINT tb_bookings_status_chk CHECK (status IN ('held', 'confirmed', 'cancelled', 'expired')),
  hold_id bigint NULL,
  service_id bigint NOT NULL, -- no foreign key: past bookings never block deleting a setup row
  service_name text NOT NULL,
  area_id bigint NULL,
  area_name text NOT NULL DEFAULT '',
  starts_at timestamptz NOT NULL,
  ends_at timestamptz NOT NULL,
  party integer NOT NULL,
  table_ids bigint[] NOT NULL DEFAULT '{}',
  slots timestamptz[] NOT NULL,
  claims_expected integer NOT NULL DEFAULT 0,
  claims_taken integer NOT NULL DEFAULT 0,
  counts_expected integer NOT NULL DEFAULT 0,
  counts_taken integer NOT NULL DEFAULT 0,
  guest_id bigint NULL CONSTRAINT tb_bookings_guest_fk REFERENCES tb_guests (id),
  name text NULL,
  email text NULL,
  phone text NULL,
  occasion text NOT NULL DEFAULT '',
  diet_sealed text NULL,
  confirm_ticked boolean NOT NULL DEFAULT false,
  manage_hash text NOT NULL CONSTRAINT tb_bookings_manage_key UNIQUE,
  ics_hash text NOT NULL CONSTRAINT tb_bookings_ics_key UNIQUE,
  token_sealed text NULL,
  seq integer NOT NULL DEFAULT 0,
  reminder_queued_at timestamptz NULL,
  confirmed_at timestamptz NULL,
  cancelled_at timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT tb_bookings_taken_chk CHECK (claims_taken = claims_expected AND counts_taken = counts_expected)
);
CREATE INDEX tb_bookings_status_starts_idx ON tb_bookings (status, starts_at);
CREATE INDEX tb_bookings_hold_id_idx ON tb_bookings (hold_id);

-- One row per table per 15 minute cell the booking occupies. A hold owns a
-- row until it is confirmed (booking_id set) or lapses (expires_at passed).
CREATE TABLE tb_table_claims (
  table_id bigint NOT NULL, -- no foreign key, as above
  slot_at timestamptz NOT NULL,
  hold_id bigint NULL,
  booking_id bigint NULL,
  expires_at timestamptz NOT NULL,
  CONSTRAINT tb_table_claims_owner_chk CHECK (hold_id IS NOT NULL OR booking_id IS NOT NULL),
  CONSTRAINT tb_table_claims_pkey PRIMARY KEY (table_id, slot_at)
);
CREATE INDEX tb_table_claims_hold_id_idx ON tb_table_claims (hold_id);
CREATE INDEX tb_table_claims_booking_id_idx ON tb_table_claims (booking_id);

-- Covers present and covers arriving per service and 15 minute cell.
CREATE TABLE tb_slot_counts (
  service_id bigint NOT NULL,
  slot_at timestamptz NOT NULL,
  covers integer NOT NULL DEFAULT 0,
  arrivals integer NOT NULL DEFAULT 0,
  CONSTRAINT tb_slot_counts_nonneg_chk CHECK (covers >= 0 AND arrivals >= 0),
  CONSTRAINT tb_slot_counts_pkey PRIMARY KEY (service_id, slot_at)
);

CREATE TABLE tb_mail_queue (
  id bigserial PRIMARY KEY,
  kind text NOT NULL CONSTRAINT tb_mail_queue_kind_chk CHECK (kind IN ('confirm', 'change', 'cancel', 'reminder', 'owner')),
  booking_id bigint NOT NULL,
  at_most_once boolean NOT NULL DEFAULT false,
  attempts integer NOT NULL DEFAULT 0,
  next_at timestamptz NOT NULL DEFAULT now(),
  sending_at timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tb_mail_queue_next_at_idx ON tb_mail_queue (next_at);

CREATE SEQUENCE tb_booking_ref_seq START 1000;

-- +goose Down
DROP SEQUENCE tb_booking_ref_seq;
DROP TABLE tb_mail_queue;
DROP TABLE tb_slot_counts;
DROP TABLE tb_table_claims;
DROP TABLE tb_bookings;
DROP TABLE tb_holds;
DROP TABLE tb_guests;
DROP TABLE tb_meta;
ALTER TABLE tb_services DROP COLUMN confirm_text;

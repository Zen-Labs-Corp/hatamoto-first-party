-- +goose Up
-- Attendees: a booking holds 1..10 named attendees, a waitlist entry keeps them
-- until promotion, a customer's attendees are saved for the next booking, and a
-- class rule may set an age range.
ALTER TABLE cb_bookings ADD COLUMN IF NOT EXISTS attendee_count smallint NOT NULL DEFAULT 1;
ALTER TABLE cb_bookings DROP CONSTRAINT IF EXISTS cb_bookings_attendee_count_chk;
ALTER TABLE cb_bookings ADD CONSTRAINT cb_bookings_attendee_count_chk CHECK (attendee_count BETWEEN 1 AND 10);
ALTER TABLE cb_waitlist ADD COLUMN IF NOT EXISTS attendee_count smallint NOT NULL DEFAULT 1;
ALTER TABLE cb_waitlist ADD COLUMN IF NOT EXISTS attendees jsonb NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE cb_waitlist DROP CONSTRAINT IF EXISTS cb_waitlist_attendee_count_chk;
ALTER TABLE cb_waitlist ADD CONSTRAINT cb_waitlist_attendee_count_chk CHECK (attendee_count BETWEEN 1 AND 10);
ALTER TABLE cb_waitlist DROP CONSTRAINT IF EXISTS cb_waitlist_attendees_chk;
ALTER TABLE cb_waitlist ADD CONSTRAINT cb_waitlist_attendees_chk CHECK (jsonb_typeof(attendees) = 'array' AND jsonb_array_length(attendees) <= 10);
ALTER TABLE cb_class_rules ADD COLUMN IF NOT EXISTS min_age smallint NULL;
ALTER TABLE cb_class_rules ADD COLUMN IF NOT EXISTS max_age smallint NULL;
ALTER TABLE cb_class_rules DROP CONSTRAINT IF EXISTS cb_class_rules_age_chk;
ALTER TABLE cb_class_rules ADD CONSTRAINT cb_class_rules_age_chk CHECK ((min_age IS NULL OR min_age BETWEEN 0 AND 120) AND (max_age IS NULL OR max_age BETWEEN 0 AND 120) AND (min_age IS NULL OR max_age IS NULL OR min_age <= max_age));
CREATE TABLE IF NOT EXISTS cb_attendees (
  id bigserial PRIMARY KEY,
  booking_id bigint NOT NULL CONSTRAINT cb_attendees_booking_fk REFERENCES cb_bookings(id) ON DELETE CASCADE,
  position smallint NOT NULL CONSTRAINT cb_attendees_position_chk CHECK (position BETWEEN 1 AND 10),
  first_name text NOT NULL CONSTRAINT cb_attendees_first_name_chk CHECK (length(first_name) BETWEEN 1 AND 40),
  dob date NOT NULL,
  CONSTRAINT cb_attendees_position_key UNIQUE (booking_id, position)
);
CREATE TABLE IF NOT EXISTS cb_saved_attendees (
  id bigserial PRIMARY KEY,
  customer_id bigint NOT NULL CONSTRAINT cb_saved_attendees_customer_fk REFERENCES cb_customers(id) ON DELETE CASCADE,
  first_name text NOT NULL CONSTRAINT cb_saved_attendees_first_name_chk CHECK (length(first_name) BETWEEN 1 AND 40),
  dob date NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS cb_saved_attendees_key ON cb_saved_attendees (customer_id, lower(first_name), dob);

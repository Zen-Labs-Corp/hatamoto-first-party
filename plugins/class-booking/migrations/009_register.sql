-- +goose Up
-- Register link: instructor emails (never on the public entry), register marks
-- and walk-ins taken from the instructor's link, the per-session mail marker and
-- the register_link mail kind.
CREATE TABLE IF NOT EXISTS cb_instructor_emails (
  instructor_id text CONSTRAINT cb_instructor_emails_pkey PRIMARY KEY CONSTRAINT cb_instructor_emails_id_chk CHECK (length(instructor_id) BETWEEN 1 AND 64),
  email text NOT NULL CONSTRAINT cb_instructor_emails_email_chk CHECK (length(email) BETWEEN 3 AND 254),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS cb_register (
  id bigserial PRIMARY KEY,
  session_id bigint NOT NULL CONSTRAINT cb_register_session_fk REFERENCES cb_sessions(id) ON DELETE CASCADE,
  booking_id bigint NULL CONSTRAINT cb_register_booking_fk REFERENCES cb_bookings(id) ON DELETE CASCADE,
  attendee_id bigint NULL CONSTRAINT cb_register_attendee_fk REFERENCES cb_attendees(id) ON DELETE CASCADE,
  walkin_name text NULL CONSTRAINT cb_register_walkin_chk CHECK (walkin_name IS NULL OR length(walkin_name) BETWEEN 1 AND 60),
  mark text NOT NULL CONSTRAINT cb_register_mark_chk CHECK (mark IN ('present', 'late', 'absent')),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT cb_register_shape_chk CHECK ((booking_id IS NOT NULL AND walkin_name IS NULL) OR (booking_id IS NULL AND attendee_id IS NULL AND walkin_name IS NOT NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS cb_register_attendee_key ON cb_register (attendee_id) WHERE attendee_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS cb_register_booking_key ON cb_register (booking_id) WHERE booking_id IS NOT NULL AND attendee_id IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS cb_register_walkin_key ON cb_register (session_id, lower(walkin_name)) WHERE walkin_name IS NOT NULL;
CREATE INDEX IF NOT EXISTS cb_register_session_idx ON cb_register (session_id);
ALTER TABLE cb_sessions ADD COLUMN IF NOT EXISTS register_mailed_to text NULL;
ALTER TABLE cb_sessions ADD COLUMN IF NOT EXISTS register_mailed_at timestamptz NULL;
ALTER TABLE cb_mail_queue DROP CONSTRAINT IF EXISTS cb_mail_queue_kind_chk;
ALTER TABLE cb_mail_queue ADD CONSTRAINT cb_mail_queue_kind_chk CHECK (kind IN ('signin_link', 'booked', 'cancelled', 'late_cancel', 'waitlist_joined', 'waitlist_promoted', 'reminder', 'session_cancelled', 'purchase_receipt', 'membership_failed', 'register_link'));
ALTER TABLE cb_mail_templates DROP CONSTRAINT IF EXISTS cb_mail_templates_kind_chk;
ALTER TABLE cb_mail_templates ADD CONSTRAINT cb_mail_templates_kind_chk CHECK (kind IN ('signin_link', 'booked', 'cancelled', 'late_cancel', 'waitlist_joined', 'waitlist_promoted', 'reminder', 'session_cancelled', 'purchase_receipt', 'membership_failed', 'register_link'));

-- +goose Up
-- Hourly rooms: per-room rules, owner blocks, room bookings without a session, purchases without a product.
CREATE TABLE IF NOT EXISTS cb_room_hours (
  room_id bigint PRIMARY KEY CONSTRAINT cb_room_hours_room_fk REFERENCES cb_rooms (id) ON DELETE CASCADE,
  enabled boolean NOT NULL DEFAULT false,
  open_hours jsonb NOT NULL DEFAULT '[]' CONSTRAINT cb_room_hours_open_chk CHECK (jsonb_typeof(open_hours) = 'array' AND jsonb_array_length(open_hours) <= 21),
  step_minutes integer NULL CONSTRAINT cb_room_hours_step_chk CHECK (step_minutes IS NULL OR step_minutes IN (15, 30, 60)),
  min_minutes integer NOT NULL DEFAULT 30 CONSTRAINT cb_room_hours_min_chk CHECK (min_minutes BETWEEN 15 AND 1440),
  max_minutes integer NOT NULL DEFAULT 480 CONSTRAINT cb_room_hours_max_chk CHECK (max_minutes BETWEEN 15 AND 1440),
  buffer_minutes integer NOT NULL DEFAULT 0 CONSTRAINT cb_room_hours_buffer_chk CHECK (buffer_minutes BETWEEN 0 AND 240),
  lead_minutes integer NOT NULL DEFAULT 60 CONSTRAINT cb_room_hours_lead_chk CHECK (lead_minutes BETWEEN 0 AND 10080),
  horizon_days integer NOT NULL DEFAULT 60 CONSTRAINT cb_room_hours_horizon_chk CHECK (horizon_days BETWEEN 1 AND 365),
  hour_price integer NOT NULL DEFAULT 0 CONSTRAINT cb_room_hours_hour_price_chk CHECK (hour_price >= 0),
  half_day_price integer NULL CONSTRAINT cb_room_hours_half_day_price_chk CHECK (half_day_price IS NULL OR half_day_price >= 0),
  day_price integer NULL CONSTRAINT cb_room_hours_day_price_chk CHECK (day_price IS NULL OR day_price >= 0),
  cancel_window_hours integer NULL CONSTRAINT cb_room_hours_cancel_chk CHECK (cancel_window_hours IS NULL OR cancel_window_hours BETWEEN 0 AND 168),
  entry_id text NULL CONSTRAINT cb_room_hours_entry_chk CHECK (entry_id IS NULL OR entry_id ~ '^[A-Za-z0-9_-]{1,64}$'),
  hold_seq bigint NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT cb_room_hours_minmax_chk CHECK (min_minutes <= max_minutes)
);
CREATE UNIQUE INDEX IF NOT EXISTS cb_room_hours_entry_key ON cb_room_hours (entry_id) WHERE entry_id IS NOT NULL;
CREATE TABLE IF NOT EXISTS cb_room_blocks (
  id bigserial PRIMARY KEY,
  room_id bigint NOT NULL CONSTRAINT cb_room_blocks_room_fk REFERENCES cb_rooms (id) ON DELETE CASCADE,
  starts_at timestamptz NOT NULL,
  ends_at timestamptz NOT NULL,
  note text NOT NULL DEFAULT '' CONSTRAINT cb_room_blocks_note_chk CHECK (length(note) <= 200),
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT cb_room_blocks_time_chk CHECK (ends_at > starts_at)
);
CREATE INDEX IF NOT EXISTS cb_room_blocks_room_time_idx ON cb_room_blocks (room_id, starts_at);
ALTER TABLE cb_bookings ALTER COLUMN session_id DROP NOT NULL;
ALTER TABLE cb_bookings ADD COLUMN IF NOT EXISTS room_id bigint NULL CONSTRAINT cb_bookings_room_fk REFERENCES cb_rooms (id);
ALTER TABLE cb_bookings ADD COLUMN IF NOT EXISTS price_cents integer NULL CONSTRAINT cb_bookings_price_chk CHECK (price_cents IS NULL OR price_cents >= 0);
ALTER TABLE cb_bookings DROP CONSTRAINT IF EXISTS cb_bookings_target_chk;
ALTER TABLE cb_bookings ADD CONSTRAINT cb_bookings_target_chk CHECK ((session_id IS NULL) <> (room_id IS NULL));
CREATE INDEX IF NOT EXISTS cb_bookings_room_time_idx ON cb_bookings (room_id, starts_at) WHERE room_id IS NOT NULL AND status IN ('held', 'booked', 'attended', 'no_show');
ALTER TABLE cb_purchases ALTER COLUMN product_id DROP NOT NULL;

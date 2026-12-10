-- +goose Up
-- The public schedule counts the places of each listed session in one query.
CREATE INDEX IF NOT EXISTS cb_bookings_session_idx ON cb_bookings (session_id);

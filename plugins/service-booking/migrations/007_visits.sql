-- +goose Up
-- Visits at the customer's address (contract section 27). Columns only: a
-- NULL arrival_windows means the default windows kept in code.
ALTER TABLE sbk_services
  ADD COLUMN location text NOT NULL DEFAULT 'at_business'
    CONSTRAINT sbk_services_location_check CHECK (location IN ('at_business', 'at_customer')),
  ADD COLUMN arrival_windows jsonb
    CONSTRAINT sbk_services_windows_check CHECK (arrival_windows IS NULL OR (jsonb_typeof(arrival_windows) = 'array' AND jsonb_array_length(arrival_windows) BETWEEN 1 AND 6));

ALTER TABLE sbk_booking_items
  ADD COLUMN travel_minutes int NOT NULL DEFAULT 0
    CONSTRAINT sbk_booking_items_travel_check CHECK (travel_minutes BETWEEN 0 AND 240 AND travel_minutes % 5 = 0);

ALTER TABLE sbk_holds ADD COLUMN visit jsonb;

ALTER TABLE sbk_bookings
  ADD COLUMN location text NOT NULL DEFAULT 'at_business'
    CONSTRAINT sbk_bookings_location_check CHECK (location IN ('at_business', 'at_customer')),
  ADD COLUMN address text NOT NULL DEFAULT '' CHECK (length(address) <= 300),
  ADD COLUMN postcode text NOT NULL DEFAULT '' CHECK (length(postcode) <= 10),
  ADD COLUMN access_notes text NOT NULL DEFAULT '' CHECK (length(access_notes) <= 500),
  ADD COLUMN window_starts_at timestamptz,
  ADD COLUMN window_ends_at timestamptz,
  ADD COLUMN after_visit_queued_at timestamptz,
  ADD CONSTRAINT sbk_bookings_window_check CHECK ((window_starts_at IS NULL) = (window_ends_at IS NULL)
    AND (window_starts_at IS NULL OR window_ends_at > window_starts_at));

CREATE INDEX sbk_bookings_after_visit_idx ON sbk_bookings (ends_at)
  WHERE after_visit_queued_at IS NULL AND status IN ('confirmed', 'arrived', 'done');

-- +goose Up
-- Appointment modes, the form to send, the follow-up rule and two sealed
-- values (contract section 28). Columns only: video_link and birth_date hold
-- sealed text, NULL means none.
ALTER TABLE sbk_services
  ADD COLUMN mode text NOT NULL DEFAULT 'in_person'
    CONSTRAINT sbk_services_mode_check CHECK (mode IN ('in_person', 'video', 'either')),
  ADD COLUMN intake_form text NOT NULL DEFAULT '' CHECK (length(intake_form) <= 63),
  ADD COLUMN requires_mode text NOT NULL DEFAULT 'offer'
    CONSTRAINT sbk_services_requires_mode_check CHECK (requires_mode IN ('offer', 'only_after'));

ALTER TABLE sbk_staff ADD COLUMN video_link text;

ALTER TABLE sbk_bookings
  ADD COLUMN mode text NOT NULL DEFAULT 'in_person'
    CONSTRAINT sbk_bookings_mode_check CHECK (mode IN ('in_person', 'video'));

ALTER TABLE sbk_clients ADD COLUMN birth_date text;

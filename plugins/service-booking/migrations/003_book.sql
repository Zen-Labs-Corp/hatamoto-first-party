-- +goose Up
-- Test records (contract section 10): written by the desk, read by online booking.
CREATE TABLE sbk_test_records (
  id bigserial PRIMARY KEY,
  client_id bigint NOT NULL REFERENCES sbk_clients (id),
  service_id text NOT NULL REFERENCES sbk_services (service_id),
  tested_on date NOT NULL,
  product_line text NOT NULL DEFAULT '' CHECK (length(product_line) <= 100),
  result text NOT NULL CHECK (result IN ('pass', 'fail')),
  by_staff_id bigint REFERENCES sbk_staff (id),
  notes_sealed text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sbk_test_records_client_idx ON sbk_test_records (client_id, service_id, tested_on);

-- Online booking: the secret behind the manage and calendar links, the hold a
-- held booking came from, the reminder claim, the move count and the moment
-- the client accepted the cancellation policy.
ALTER TABLE sbk_bookings ADD COLUMN secret text CONSTRAINT sbk_bookings_secret_hex CHECK (secret ~ '^[0-9a-f]{32}$');
ALTER TABLE sbk_bookings ADD CONSTRAINT sbk_bookings_secret_key UNIQUE (secret);
ALTER TABLE sbk_bookings ADD COLUMN hold_id bigint;
ALTER TABLE sbk_bookings ADD CONSTRAINT sbk_bookings_hold_key UNIQUE (hold_id);
ALTER TABLE sbk_bookings ADD COLUMN reminder_queued_at timestamptz;
ALTER TABLE sbk_bookings ADD COLUMN moves int NOT NULL DEFAULT 0;
ALTER TABLE sbk_bookings ADD COLUMN policy_accepted_at timestamptz;
-- The name typed on this booking: public pages and mails greet with it, never with the stored client.
ALTER TABLE sbk_bookings ADD COLUMN guest_name text NOT NULL DEFAULT '' CHECK (length(guest_name) <= 200);
-- The form token a hold was made with: one hold per page view.
ALTER TABLE sbk_holds ADD COLUMN form_token_hash text;
ALTER TABLE sbk_holds ADD CONSTRAINT sbk_holds_form_token_key UNIQUE (form_token_hash);
CREATE INDEX sbk_bookings_status_starts_idx ON sbk_bookings (status, starts_at);

-- One mail per kind and ref: queueing twice is a no-op.
ALTER TABLE sbk_mail_queue ADD CONSTRAINT sbk_mail_queue_kind_ref_key UNIQUE (kind, ref);

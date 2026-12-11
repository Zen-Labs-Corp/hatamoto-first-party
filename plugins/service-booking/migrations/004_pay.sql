-- +goose Up
-- Online payments (contract sections 9 and 14). Only Stripe ids are kept
-- (cs_, pi_, re_, cus_, pm_): no card data, no name, no email.
CREATE TABLE sbk_payments (
  id bigserial PRIMARY KEY,
  booking_id bigint REFERENCES sbk_bookings (id) ON DELETE CASCADE,
  voucher_id bigint,
  kind text NOT NULL CHECK (length(kind) BETWEEN 1 AND 20),
  method text CHECK (method IS NULL OR method IN ('cash', 'card', 'voucher')),
  stripe_session_id text CHECK (stripe_session_id ~ '^cs_[A-Za-z0-9_]{1,250}$'),
  stripe_intent_id text CHECK (stripe_intent_id ~ '^pi_[A-Za-z0-9_]{1,250}$'),
  stripe_refund_id text CHECK (stripe_refund_id ~ '^re_[A-Za-z0-9_]{1,250}$'),
  checkout_url text CHECK (length(checkout_url) <= 2000),
  session_expires_at timestamptz,
  amount_cents bigint NOT NULL DEFAULT 0 CHECK (amount_cents >= 0),
  refunded_cents bigint NOT NULL DEFAULT 0 CHECK (refunded_cents >= 0),
  currency text NOT NULL CHECK (length(currency) = 3),
  status text NOT NULL CHECK (length(status) BETWEEN 1 AND 20),
  refund_attempts int NOT NULL DEFAULT 0,
  refund_next_at timestamptz,
  refund_error text CHECK (refund_error IS NULL OR length(refund_error) <= 40),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT sbk_payments_session_key UNIQUE (stripe_session_id)
);
CREATE INDEX sbk_payments_booking_idx ON sbk_payments (booking_id, kind);
CREATE INDEX sbk_payments_intent_idx ON sbk_payments (stripe_intent_id);
CREATE INDEX sbk_payments_status_idx ON sbk_payments (status);
-- One live no-show fee per booking: a second charge loses this race.
CREATE UNIQUE INDEX sbk_payments_fee_once ON sbk_payments (booking_id) WHERE kind = 'fee' AND status IN ('pending', 'paid', 'requires_action');

-- Stripe event ids already handled, so a replayed delivery changes nothing.
CREATE TABLE sbk_webhook_events (
  event_id text PRIMARY KEY CHECK (event_id ~ '^evt_[A-Za-z0-9_]{1,250}$'),
  type text NOT NULL CHECK (length(type) <= 80),
  booking_id bigint,
  outcome text NOT NULL DEFAULT '' CHECK (length(outcome) <= 40),
  received_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sbk_webhook_events_received_idx ON sbk_webhook_events (received_at);

ALTER TABLE sbk_bookings ADD COLUMN stripe_customer_id text CHECK (stripe_customer_id ~ '^cus_[A-Za-z0-9_]{1,250}$');
ALTER TABLE sbk_bookings ADD COLUMN stripe_payment_method_id text CHECK (stripe_payment_method_id ~ '^pm_[A-Za-z0-9_]{1,250}$');
ALTER TABLE sbk_bookings ADD COLUMN noshow_fee_cents bigint NOT NULL DEFAULT 0 CHECK (noshow_fee_cents >= 0);
ALTER TABLE sbk_bookings ADD COLUMN fee_agreed_at timestamptz;

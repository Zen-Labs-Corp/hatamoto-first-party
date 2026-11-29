-- +goose Up
-- One row per Stripe Checkout session of a booking. Only Stripe ids are kept
-- (cs_, pi_, re_): no card data, no customer data.
CREATE TABLE stay_payments (
  id bigserial PRIMARY KEY,
  booking_id bigint NOT NULL REFERENCES stay_bookings (id) ON DELETE CASCADE,
  provider text NOT NULL DEFAULT 'stripe' CHECK (provider IN ('stripe')),
  session_id text NOT NULL CHECK (session_id ~ '^cs_[A-Za-z0-9_]{1,250}$'),
  checkout_url text NOT NULL DEFAULT '' CHECK (length(checkout_url) <= 2000),
  payment_intent text CHECK (payment_intent IS NULL OR payment_intent ~ '^pi_[A-Za-z0-9_]{1,250}$'),
  amount_cents bigint NOT NULL CHECK (amount_cents >= 0),
  currency text NOT NULL CHECK (length(currency) = 3),
  status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'paid', 'expired', 'refunded', 'failed')),
  refund_id text CHECK (refund_id IS NULL OR refund_id ~ '^re_[A-Za-z0-9_]{1,250}$'),
  refunded_cents bigint NOT NULL DEFAULT 0 CHECK (refunded_cents >= 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT stay_payments_session_key UNIQUE (session_id)
);
CREATE INDEX stay_payments_booking_idx ON stay_payments (booking_id);

-- Stripe webhook events already handled, so a repeated delivery changes nothing.
CREATE TABLE stay_webhook_events (
  provider text NOT NULL CHECK (provider IN ('stripe')),
  event_id text NOT NULL CHECK (length(event_id) BETWEEN 1 AND 255),
  booking_id bigint,
  outcome text NOT NULL DEFAULT '' CHECK (length(outcome) <= 40),
  at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (provider, event_id)
);

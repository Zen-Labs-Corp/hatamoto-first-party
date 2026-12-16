-- +goose Up
-- Online payments: deposit and card guarantee rules, prepaid experiences, the
-- Stripe rows and the event log. Only Stripe ids are kept (cs_, pi_, seti_,
-- re_, cus_, pm_, evt_): no card data, no name, no email.

CREATE TABLE tb_payment_rules (
  id bigserial PRIMARY KEY,
  name text NOT NULL CONSTRAINT tb_payment_rules_name_chk CHECK (length(name) BETWEEN 1 AND 60),
  priority integer NOT NULL DEFAULT 100 CONSTRAINT tb_payment_rules_priority_chk CHECK (priority BETWEEN 0 AND 999),
  party_min integer NOT NULL DEFAULT 1,
  party_max integer NULL,
  service_id bigint NULL CONSTRAINT tb_payment_rules_service_fk REFERENCES tb_services (id),
  weekdays smallint[] NOT NULL DEFAULT '{}', -- empty = every day
  first_day date NULL,
  last_day date NULL,
  kind text NOT NULL CONSTRAINT tb_payment_rules_kind_chk CHECK (kind IN ('deposit', 'guarantee')),
  per_guest_cents bigint NOT NULL CONSTRAINT tb_payment_rules_amount_chk CHECK (per_guest_cents BETWEEN 1 AND 99999999),
  cancel_hours integer NULL CONSTRAINT tb_payment_rules_cancel_chk CHECK (cancel_hours BETWEEN 0 AND 720), -- NULL = use the cancel_window_hours setting
  online boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT tb_payment_rules_party_chk CHECK (party_min >= 1 AND (party_max IS NULL OR party_max >= party_min)),
  CONSTRAINT tb_payment_rules_days_chk CHECK (last_day IS NULL OR first_day IS NULL OR last_day >= first_day)
);

-- WHEN and WHERE an experience can be booked; what it sells (price, options,
-- guest bounds) is read from the published entry with the same code.
CREATE TABLE tb_experiences (
  id bigserial PRIMARY KEY,
  code text NOT NULL CONSTRAINT tb_experiences_code_chk CHECK (code ~ '^[a-z0-9][a-z0-9-]{0,39}$'),
  name text NOT NULL CONSTRAINT tb_experiences_name_chk CHECK (length(name) BETWEEN 1 AND 60),
  service_id bigint NOT NULL CONSTRAINT tb_experiences_service_fk REFERENCES tb_services (id),
  area_id bigint NULL CONSTRAINT tb_experiences_area_fk REFERENCES tb_areas (id),
  weekdays smallint[] NOT NULL,
  times text[] NOT NULL CONSTRAINT tb_experiences_times_chk CHECK (cardinality(times) BETWEEN 1 AND 24),
  online boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT tb_experiences_code_key UNIQUE (code)
);

-- No cascade: money rows outlive the booking retention step.
CREATE TABLE tb_payments (
  id bigserial PRIMARY KEY,
  booking_id bigint NOT NULL CONSTRAINT tb_payments_booking_fk REFERENCES tb_bookings (id),
  kind text NOT NULL CONSTRAINT tb_payments_kind_chk CHECK (kind IN ('deposit', 'prepaid', 'guarantee', 'fee')),
  stripe_session_id text CONSTRAINT tb_payments_session_chk CHECK (stripe_session_id ~ '^cs_[A-Za-z0-9_]{1,250}$'),
  stripe_intent_id text CONSTRAINT tb_payments_intent_chk CHECK (stripe_intent_id ~ '^pi_[A-Za-z0-9_]{1,250}$'),
  stripe_setup_intent_id text CONSTRAINT tb_payments_setup_chk CHECK (stripe_setup_intent_id ~ '^seti_[A-Za-z0-9_]{1,250}$'),
  stripe_refund_id text CONSTRAINT tb_payments_refund_chk CHECK (stripe_refund_id ~ '^re_[A-Za-z0-9_]{1,250}$'),
  checkout_url text CONSTRAINT tb_payments_url_chk CHECK (length(checkout_url) <= 2000 AND checkout_url LIKE 'https://checkout.stripe.com/%'),
  session_expires_at timestamptz NULL,
  amount_cents bigint NOT NULL DEFAULT 0 CONSTRAINT tb_payments_amount_chk CHECK (amount_cents >= 0),
  refunded_cents bigint NOT NULL DEFAULT 0 CONSTRAINT tb_payments_refunded_chk CHECK (refunded_cents >= 0),
  currency text NOT NULL CONSTRAINT tb_payments_currency_chk CHECK (length(currency) = 3),
  status text NOT NULL CONSTRAINT tb_payments_status_chk CHECK (status IN ('pending', 'paid', 'saved', 'refund_due', 'refunded', 'refund_failed', 'failed', 'expired', 'requires_action', 'unsettled')),
  refund_attempts integer NOT NULL DEFAULT 0,
  refund_next_at timestamptz NULL,
  refund_error text NULL CONSTRAINT tb_payments_refund_error_chk CHECK (length(refund_error) <= 40),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT tb_payments_session_key UNIQUE (stripe_session_id)
);
CREATE INDEX tb_payments_booking_idx ON tb_payments (booking_id, kind);
CREATE INDEX tb_payments_intent_idx ON tb_payments (stripe_intent_id);
CREATE INDEX tb_payments_status_idx ON tb_payments (status);
-- One live no-show fee per booking: a second charge loses this race.
CREATE UNIQUE INDEX tb_payments_fee_once ON tb_payments (booking_id) WHERE kind = 'fee' AND status IN ('pending', 'paid', 'requires_action', 'unsettled');

-- Stripe event ids already handled, so a replayed delivery changes nothing.
CREATE TABLE tb_stripe_events (
  event_id text PRIMARY KEY CONSTRAINT tb_stripe_events_id_chk CHECK (event_id ~ '^evt_[A-Za-z0-9_]{1,250}$'),
  type text NOT NULL CONSTRAINT tb_stripe_events_type_chk CHECK (length(type) <= 80),
  booking_id bigint NULL,
  outcome text NOT NULL DEFAULT '' CONSTRAINT tb_stripe_events_outcome_chk CHECK (length(outcome) <= 40),
  received_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tb_stripe_events_received_idx ON tb_stripe_events (received_at);

-- The plan agreed at hold time is a snapshot on the booking: no foreign key
-- to the rule or the experience, later edits never change agreed terms.
ALTER TABLE tb_bookings ADD COLUMN pay_kind text NOT NULL DEFAULT 'none' CONSTRAINT tb_bookings_pay_kind_chk CHECK (pay_kind IN ('none', 'deposit', 'guarantee', 'prepaid'));
ALTER TABLE tb_bookings ADD COLUMN pay_rule_id bigint NULL;
ALTER TABLE tb_bookings ADD COLUMN experience_id bigint NULL;
ALTER TABLE tb_bookings ADD COLUMN experience_name text NOT NULL DEFAULT '';
ALTER TABLE tb_bookings ADD COLUMN price_option text NOT NULL DEFAULT '' CONSTRAINT tb_bookings_option_chk CHECK (length(price_option) <= 60);
ALTER TABLE tb_bookings ADD COLUMN per_guest_cents bigint NOT NULL DEFAULT 0;
ALTER TABLE tb_bookings ADD COLUMN pay_cents bigint NOT NULL DEFAULT 0;
ALTER TABLE tb_bookings ADD COLUMN noshow_fee_cents bigint NOT NULL DEFAULT 0;
ALTER TABLE tb_bookings ADD COLUMN currency text NOT NULL DEFAULT 'EUR' CONSTRAINT tb_bookings_currency_chk CHECK (length(currency) = 3);
ALTER TABLE tb_bookings ADD COLUMN cancel_by timestamptz NULL;
ALTER TABLE tb_bookings ADD COLUMN details_saved_at timestamptz NULL;
ALTER TABLE tb_bookings ADD COLUMN news_wanted boolean NOT NULL DEFAULT false;
ALTER TABLE tb_bookings ADD COLUMN fee_agreed_at timestamptz NULL;
ALTER TABLE tb_bookings ADD COLUMN stripe_customer_id text NULL CONSTRAINT tb_bookings_customer_chk CHECK (stripe_customer_id ~ '^cus_[A-Za-z0-9_]{1,250}$');
ALTER TABLE tb_bookings ADD COLUMN stripe_payment_method_id text NULL CONSTRAINT tb_bookings_pm_chk CHECK (stripe_payment_method_id ~ '^pm_[A-Za-z0-9_]{1,250}$');
ALTER TABLE tb_bookings ADD COLUMN no_show_at timestamptz NULL;

ALTER TABLE tb_bookings DROP CONSTRAINT tb_bookings_status_chk;
ALTER TABLE tb_bookings ADD CONSTRAINT tb_bookings_status_chk CHECK (status IN ('held', 'confirmed', 'cancelled', 'expired', 'no_show'));
ALTER TABLE tb_mail_queue DROP CONSTRAINT tb_mail_queue_kind_chk;
ALTER TABLE tb_mail_queue ADD CONSTRAINT tb_mail_queue_kind_chk CHECK (kind IN ('confirm', 'change', 'cancel', 'reminder', 'owner', 'pay_link', 'refund', 'lost'));

-- +goose Down
DELETE FROM tb_mail_queue WHERE kind IN ('pay_link', 'refund', 'lost');
UPDATE tb_bookings SET status = 'cancelled' WHERE status = 'no_show';
ALTER TABLE tb_mail_queue DROP CONSTRAINT tb_mail_queue_kind_chk;
ALTER TABLE tb_mail_queue ADD CONSTRAINT tb_mail_queue_kind_chk CHECK (kind IN ('confirm', 'change', 'cancel', 'reminder', 'owner'));
ALTER TABLE tb_bookings DROP CONSTRAINT tb_bookings_status_chk;
ALTER TABLE tb_bookings ADD CONSTRAINT tb_bookings_status_chk CHECK (status IN ('held', 'confirmed', 'cancelled', 'expired'));
DROP TABLE tb_stripe_events;
DROP TABLE tb_payments;
DROP TABLE tb_experiences;
DROP TABLE tb_payment_rules;
ALTER TABLE tb_bookings DROP COLUMN no_show_at;
ALTER TABLE tb_bookings DROP COLUMN stripe_payment_method_id;
ALTER TABLE tb_bookings DROP COLUMN stripe_customer_id;
ALTER TABLE tb_bookings DROP COLUMN fee_agreed_at;
ALTER TABLE tb_bookings DROP COLUMN news_wanted;
ALTER TABLE tb_bookings DROP COLUMN details_saved_at;
ALTER TABLE tb_bookings DROP COLUMN cancel_by;
ALTER TABLE tb_bookings DROP COLUMN currency;
ALTER TABLE tb_bookings DROP COLUMN noshow_fee_cents;
ALTER TABLE tb_bookings DROP COLUMN pay_cents;
ALTER TABLE tb_bookings DROP COLUMN per_guest_cents;
ALTER TABLE tb_bookings DROP COLUMN price_option;
ALTER TABLE tb_bookings DROP COLUMN experience_name;
ALTER TABLE tb_bookings DROP COLUMN experience_id;
ALTER TABLE tb_bookings DROP COLUMN pay_rule_id;
ALTER TABLE tb_bookings DROP COLUMN pay_kind;

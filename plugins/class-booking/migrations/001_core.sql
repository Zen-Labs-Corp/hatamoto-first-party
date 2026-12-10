-- +goose Up
-- The whole mvp data model: every table the studio kit uses, created once.
-- Later releases add columns or tables in new files and never edit this one.

-- Rooms a class can run in.
CREATE TABLE IF NOT EXISTS cb_rooms (
  id bigserial PRIMARY KEY,
  name text NOT NULL CONSTRAINT cb_rooms_name_chk CHECK (length(name) BETWEEN 1 AND 80),
  capacity integer NOT NULL CONSTRAINT cb_rooms_capacity_chk CHECK (capacity BETWEEN 1 AND 500),
  active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT cb_rooms_name_key UNIQUE (name)
);

-- Weekly repeating classes. class_id and instructor_id are entry ids; the
-- names are a cache refreshed by the entity hooks.
CREATE TABLE IF NOT EXISTS cb_rules (
  id bigserial PRIMARY KEY,
  class_id text NOT NULL CONSTRAINT cb_rules_class_chk CHECK (length(class_id) BETWEEN 1 AND 64),
  class_name text NOT NULL DEFAULT '',
  instructor_id text NULL CONSTRAINT cb_rules_instructor_chk CHECK (instructor_id IS NULL OR length(instructor_id) BETWEEN 1 AND 64),
  instructor_name text NOT NULL DEFAULT '',
  room_id bigint NOT NULL CONSTRAINT cb_rules_room_fk REFERENCES cb_rooms (id),
  weekday smallint NOT NULL CONSTRAINT cb_rules_weekday_chk CHECK (weekday BETWEEN 1 AND 7),
  start_local text NOT NULL CONSTRAINT cb_rules_start_chk CHECK (start_local ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
  duration_minutes integer NOT NULL CONSTRAINT cb_rules_duration_chk CHECK (duration_minutes BETWEEN 5 AND 480),
  capacity integer NULL CONSTRAINT cb_rules_capacity_chk CHECK (capacity IS NULL OR capacity BETWEEN 1 AND 500),
  valid_from date NOT NULL,
  valid_until date NULL,
  active boolean NOT NULL DEFAULT true,
  class_missing boolean NOT NULL DEFAULT false,
  instructor_missing boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT cb_rules_valid_chk CHECK (valid_until IS NULL OR valid_until >= valid_from)
);

-- One class on one day. rule_id and occurs_on are NULL for a one-off session.
CREATE TABLE IF NOT EXISTS cb_sessions (
  id bigserial PRIMARY KEY,
  rule_id bigint NULL CONSTRAINT cb_sessions_rule_fk REFERENCES cb_rules (id),
  occurs_on date NULL,
  class_id text NOT NULL CONSTRAINT cb_sessions_class_chk CHECK (length(class_id) BETWEEN 1 AND 64),
  class_name text NOT NULL DEFAULT '',
  instructor_id text NULL CONSTRAINT cb_sessions_instructor_chk CHECK (instructor_id IS NULL OR length(instructor_id) BETWEEN 1 AND 64),
  instructor_name text NOT NULL DEFAULT '',
  room_id bigint NOT NULL CONSTRAINT cb_sessions_room_fk REFERENCES cb_rooms (id),
  starts_at timestamptz NOT NULL,
  ends_at timestamptz NOT NULL,
  capacity integer NOT NULL CONSTRAINT cb_sessions_capacity_chk CHECK (capacity BETWEEN 1 AND 500),
  status text NOT NULL DEFAULT 'scheduled' CONSTRAINT cb_sessions_status_chk CHECK (status IN ('scheduled', 'cancelled')),
  detached boolean NOT NULL DEFAULT false,
  rule_changed boolean NOT NULL DEFAULT false,
  class_missing boolean NOT NULL DEFAULT false,
  instructor_missing boolean NOT NULL DEFAULT false,
  cancelled_at timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT cb_sessions_time_chk CHECK (ends_at > starts_at),
  CONSTRAINT cb_sessions_occurrence_key UNIQUE (rule_id, occurs_on)
);
CREATE INDEX IF NOT EXISTS cb_sessions_starts_idx ON cb_sessions (starts_at);

CREATE TABLE IF NOT EXISTS cb_customers (
  id bigserial PRIMARY KEY,
  email text NOT NULL CONSTRAINT cb_customers_email_chk CHECK (length(email) BETWEEN 3 AND 254),
  name text NOT NULL DEFAULT '' CONSTRAINT cb_customers_name_chk CHECK (length(name) <= 120),
  phone text NULL CONSTRAINT cb_customers_phone_chk CHECK (phone IS NULL OR length(phone) <= 40),
  stripe_customer_id text NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_seen_at timestamptz NOT NULL DEFAULT now(),
  anonymised_at timestamptz NULL,
  CONSTRAINT cb_customers_email_key UNIQUE (email)
);

-- Sign-in links; only the hash of the token is stored.
CREATE TABLE IF NOT EXISTS cb_signin_tokens (
  id bigserial PRIMARY KEY,
  token_hash text NOT NULL,
  customer_id bigint NOT NULL CONSTRAINT cb_signin_tokens_customer_fk REFERENCES cb_customers (id),
  next text NOT NULL DEFAULT '' CONSTRAINT cb_signin_tokens_next_chk CHECK (length(next) <= 200),
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT cb_signin_tokens_hash_key UNIQUE (token_hash)
);

CREATE TABLE IF NOT EXISTS cb_auth_sessions (
  id bigserial PRIMARY KEY,
  token_hash text NOT NULL,
  customer_id bigint NOT NULL CONSTRAINT cb_auth_sessions_customer_fk REFERENCES cb_customers (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  CONSTRAINT cb_auth_sessions_hash_key UNIQUE (token_hash)
);

CREATE TABLE IF NOT EXISTS cb_terms_acceptances (
  id bigserial PRIMARY KEY,
  customer_id bigint NOT NULL CONSTRAINT cb_terms_acceptances_customer_fk REFERENCES cb_customers (id),
  version integer NOT NULL CONSTRAINT cb_terms_acceptances_version_chk CHECK (version >= 1),
  accepted_at timestamptz NOT NULL DEFAULT now()
);

-- Products: drop-in, pack, intro offer or membership. applies_to is all,
-- category:<class category> or room:<room id>. A membership allows
-- allowance_count sessions per allowance_period; both NULL means unlimited.
CREATE TABLE IF NOT EXISTS cb_products (
  id bigserial PRIMARY KEY,
  name text NOT NULL CONSTRAINT cb_products_name_chk CHECK (length(name) BETWEEN 1 AND 120),
  kind text NOT NULL CONSTRAINT cb_products_kind_chk CHECK (kind IN ('drop-in', 'pack', 'intro', 'membership')),
  credits integer NULL CONSTRAINT cb_products_credits_chk CHECK (credits IS NULL OR credits BETWEEN 1 AND 1000),
  validity_days integer NULL CONSTRAINT cb_products_validity_chk CHECK (validity_days IS NULL OR validity_days BETWEEN 1 AND 3650),
  allowance_count integer NULL CONSTRAINT cb_products_allowance_count_chk CHECK (allowance_count IS NULL OR allowance_count BETWEEN 1 AND 1000),
  allowance_period text NULL CONSTRAINT cb_products_allowance_period_chk CHECK (allowance_period IS NULL OR allowance_period IN ('week', 'month')),
  price_cents integer NOT NULL CONSTRAINT cb_products_price_chk CHECK (price_cents >= 0),
  currency text NOT NULL CONSTRAINT cb_products_currency_chk CHECK (currency ~ '^[A-Z]{3}$'),
  applies_to text NOT NULL DEFAULT 'all' CONSTRAINT cb_products_applies_to_chk CHECK (applies_to = 'all' OR applies_to ~ '^category:.{1,80}$' OR applies_to ~ '^room:[0-9]{1,19}$'),
  stripe_price_id text NULL,
  active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT cb_products_allowance_chk CHECK ((allowance_count IS NULL) = (allowance_period IS NULL) AND (allowance_count IS NULL OR kind = 'membership'))
);

CREATE TABLE IF NOT EXISTS cb_purchases (
  id bigserial PRIMARY KEY,
  customer_id bigint NULL CONSTRAINT cb_purchases_customer_fk REFERENCES cb_customers (id),
  product_id bigint NOT NULL CONSTRAINT cb_purchases_product_fk REFERENCES cb_products (id),
  amount_cents integer NOT NULL CONSTRAINT cb_purchases_amount_chk CHECK (amount_cents >= 0),
  currency text NOT NULL CONSTRAINT cb_purchases_currency_chk CHECK (currency ~ '^[A-Z]{3}$'),
  method text NOT NULL DEFAULT 'stripe' CONSTRAINT cb_purchases_method_chk CHECK (method IN ('stripe', 'cash', 'card')),
  status text NOT NULL DEFAULT 'pending' CONSTRAINT cb_purchases_status_chk CHECK (status IN ('pending', 'paid', 'refunded', 'expired')),
  stripe_checkout_id text NULL,
  paid_at timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT cb_purchases_checkout_key UNIQUE (stripe_checkout_id)
);

CREATE TABLE IF NOT EXISTS cb_memberships (
  id bigserial PRIMARY KEY,
  customer_id bigint NOT NULL CONSTRAINT cb_memberships_customer_fk REFERENCES cb_customers (id),
  product_id bigint NOT NULL CONSTRAINT cb_memberships_product_fk REFERENCES cb_products (id),
  stripe_subscription_id text NOT NULL,
  status text NOT NULL DEFAULT 'active' CONSTRAINT cb_memberships_status_chk CHECK (status IN ('active', 'past_due', 'cancelled')),
  current_period_end timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT cb_memberships_subscription_key UNIQUE (stripe_subscription_id)
);

-- A booking keeps the session's start and end so a time change can move both
-- in one statement.
CREATE TABLE IF NOT EXISTS cb_bookings (
  id bigserial PRIMARY KEY,
  session_id bigint NOT NULL CONSTRAINT cb_bookings_session_fk REFERENCES cb_sessions (id),
  customer_id bigint NOT NULL CONSTRAINT cb_bookings_customer_fk REFERENCES cb_customers (id),
  starts_at timestamptz NOT NULL,
  ends_at timestamptz NOT NULL,
  first_class boolean NOT NULL DEFAULT false,
  status text NOT NULL CONSTRAINT cb_bookings_status_chk CHECK (status IN ('held', 'booked', 'cancelled', 'late_cancelled', 'cancelled_by_studio', 'attended', 'no_show')),
  source text NOT NULL CONSTRAINT cb_bookings_source_chk CHECK (source IN ('credit', 'card', 'desk', 'membership')),
  purchase_id bigint NULL CONSTRAINT cb_bookings_purchase_fk REFERENCES cb_purchases (id),
  membership_id bigint NULL CONSTRAINT cb_bookings_membership_fk REFERENCES cb_memberships (id),
  hold_expires_at timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  cancelled_at timestamptz NULL,
  attended_at timestamptz NULL,
  CONSTRAINT cb_bookings_time_chk CHECK (ends_at > starts_at)
);
CREATE UNIQUE INDEX IF NOT EXISTS cb_bookings_active_key ON cb_bookings (session_id, customer_id) WHERE status IN ('held', 'booked');
CREATE INDEX IF NOT EXISTS cb_bookings_customer_idx ON cb_bookings (customer_id, starts_at);

CREATE TABLE IF NOT EXISTS cb_waitlist (
  id bigserial PRIMARY KEY,
  session_id bigint NOT NULL CONSTRAINT cb_waitlist_session_fk REFERENCES cb_sessions (id) ON DELETE CASCADE,
  customer_id bigint NOT NULL CONSTRAINT cb_waitlist_customer_fk REFERENCES cb_customers (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  notified_at timestamptz NULL,
  CONSTRAINT cb_waitlist_entry_key UNIQUE (session_id, customer_id)
);

-- Append-only ledger of session credits.
CREATE TABLE IF NOT EXISTS cb_credits (
  id bigserial PRIMARY KEY,
  customer_id bigint NOT NULL CONSTRAINT cb_credits_customer_fk REFERENCES cb_customers (id),
  kind text NOT NULL DEFAULT 'session' CONSTRAINT cb_credits_kind_chk CHECK (kind IN ('session')),
  delta integer NOT NULL CONSTRAINT cb_credits_delta_chk CHECK (delta <> 0),
  reason text NOT NULL CONSTRAINT cb_credits_reason_chk CHECK (reason IN ('purchase', 'booking', 'cancel', 'late_cancel', 'session_cancelled', 'expiry', 'adjust', 'refund')),
  purchase_id bigint NULL CONSTRAINT cb_credits_purchase_fk REFERENCES cb_purchases (id),
  booking_id bigint NULL CONSTRAINT cb_credits_booking_fk REFERENCES cb_bookings (id),
  expires_at timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS cb_credits_customer_idx ON cb_credits (customer_id);

-- Stripe event ids already handled.
CREATE TABLE IF NOT EXISTS cb_webhook_events (
  id text PRIMARY KEY,
  type text NOT NULL,
  received_at timestamptz NOT NULL DEFAULT now()
);

-- Mail to send, one row per message and reference.
CREATE TABLE IF NOT EXISTS cb_mail_queue (
  id bigserial PRIMARY KEY,
  kind text NOT NULL CONSTRAINT cb_mail_queue_kind_chk CHECK (kind IN ('signin_link', 'booked', 'cancelled', 'late_cancel', 'waitlist_joined', 'waitlist_promoted', 'reminder', 'session_cancelled', 'purchase_receipt', 'membership_failed')),
  ref_id bigint NOT NULL,
  attempts integer NOT NULL DEFAULT 0,
  next_at timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT cb_mail_queue_kind_ref_key UNIQUE (kind, ref_id)
);
CREATE INDEX IF NOT EXISTS cb_mail_queue_next_idx ON cb_mail_queue (next_at);

-- Who changed what. Never holds customer data.
CREATE TABLE IF NOT EXISTS cb_audit (
  id bigserial PRIMARY KEY,
  created_at timestamptz NOT NULL DEFAULT now(),
  actor_role text NOT NULL CONSTRAINT cb_audit_role_chk CHECK (actor_role IN ('owner', 'editor', 'system')),
  actor_id text NOT NULL DEFAULT '',
  action text NOT NULL CONSTRAINT cb_audit_action_chk CHECK (length(action) BETWEEN 1 AND 40),
  ref_kind text NOT NULL DEFAULT '',
  ref_id bigint NOT NULL DEFAULT 0,
  detail text NOT NULL DEFAULT '' CONSTRAINT cb_audit_detail_chk CHECK (length(detail) <= 200)
);

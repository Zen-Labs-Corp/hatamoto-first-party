-- +goose Up
-- A booking is one stay of one guest in one unit. A held booking exists from the
-- moment the guest picks a room and has no guest details yet. room_type_id,
-- unit_id, rate_plan_id and hold_id carry no foreign key: bookings outlive
-- the room copies and the holds they came from.
CREATE TABLE stay_bookings (
  id bigserial PRIMARY KEY,
  code text NOT NULL CHECK (length(code) BETWEEN 4 AND 16),
  secret text NOT NULL CHECK (secret ~ '^[0-9a-f]{32}$'),
  pay_code text NOT NULL CHECK (length(pay_code) BETWEEN 8 AND 40),
  source text NOT NULL DEFAULT 'direct' CHECK (source IN ('direct', 'manual')),
  status text NOT NULL DEFAULT 'held' CHECK (status IN
    ('held', 'confirmed', 'cancelled', 'expired', 'failed', 'attention', 'no_show', 'arrived', 'departed')),
  room_type_id text NOT NULL,
  unit_id bigint,
  rate_plan_id bigint,
  rate_plan_name text NOT NULL DEFAULT '' CHECK (length(rate_plan_name) <= 80),
  hold_id bigint,
  check_in date NOT NULL,
  check_out date NOT NULL,
  adults int NOT NULL CHECK (adults BETWEEN 1 AND 20),
  children int NOT NULL DEFAULT 0 CHECK (children BETWEEN 0 AND 20),
  guest_name text NOT NULL DEFAULT '' CHECK (length(guest_name) <= 200),
  guest_email text NOT NULL DEFAULT '' CHECK (length(guest_email) <= 254),
  guest_phone text NOT NULL DEFAULT '' CHECK (length(guest_phone) <= 40),
  arrival_time text NOT NULL DEFAULT '' CHECK (length(arrival_time) <= 20),
  marketing_opt_in boolean NOT NULL DEFAULT false,
  terms_accepted_at timestamptz,
  pay_mode text NOT NULL DEFAULT 'full' CHECK (pay_mode IN ('full', 'deposit', 'pay_at_hotel')),
  currency text NOT NULL DEFAULT 'EUR' CHECK (length(currency) = 3),
  total_cents bigint NOT NULL DEFAULT 0 CHECK (total_cents >= 0),
  pay_now_cents bigint NOT NULL DEFAULT 0 CHECK (pay_now_cents >= 0),
  balance_cents bigint NOT NULL DEFAULT 0 CHECK (balance_cents >= 0),
  city_tax_cents bigint NOT NULL DEFAULT 0 CHECK (city_tax_cents >= 0),
  paid_cents bigint NOT NULL DEFAULT 0 CHECK (paid_cents >= 0),
  refunded_cents bigint NOT NULL DEFAULT 0 CHECK (refunded_cents >= 0),
  quote jsonb NOT NULL DEFAULT '[]',
  cancel_deadline date,
  notes text NOT NULL DEFAULT '' CHECK (length(notes) <= 1000),
  problem text NOT NULL DEFAULT '' CHECK (length(problem) <= 80),
  site_origin text NOT NULL DEFAULT '' CHECK (length(site_origin) <= 200),
  offer_slug text,
  mailed_at timestamptz,
  cancel_claimed_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  confirmed_at timestamptz,
  cancelled_at timestamptz,
  CONSTRAINT stay_bookings_code_key UNIQUE (code),
  CONSTRAINT stay_bookings_secret_key UNIQUE (secret),
  CONSTRAINT stay_bookings_pay_code_key UNIQUE (pay_code),
  CHECK (check_out > check_in)
);
CREATE INDEX stay_bookings_status_idx ON stay_bookings (status, created_at);
CREATE INDEX stay_bookings_dates_idx ON stay_bookings (check_in, check_out);
CREATE INDEX stay_bookings_hold_idx ON stay_bookings (hold_id);

-- Paid extras the owner offers with a stay. cap_per_night NULL means no limit.
CREATE TABLE stay_extras (
  id bigserial PRIMARY KEY,
  code text NOT NULL CHECK (code ~ '^[a-z0-9_-]{1,40}$'),
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  price_cents bigint NOT NULL CHECK (price_cents >= 0),
  unit text NOT NULL DEFAULT 'stay' CHECK (unit IN ('stay', 'night', 'guest', 'guest_night')),
  cap_per_night int CHECK (cap_per_night IS NULL OR cap_per_night >= 0),
  active boolean NOT NULL DEFAULT true,
  sort int NOT NULL DEFAULT 0,
  CONSTRAINT stay_extras_code_key UNIQUE (code)
);

-- The extras of a booking, priced when the room is held.
CREATE TABLE stay_booking_extras (
  booking_id bigint NOT NULL REFERENCES stay_bookings (id) ON DELETE CASCADE,
  extra_id bigint NOT NULL REFERENCES stay_extras (id),
  qty int NOT NULL CHECK (qty BETWEEN 1 AND 20),
  unit_cents bigint NOT NULL CHECK (unit_cents >= 0),
  total_cents bigint NOT NULL CHECK (total_cents >= 0),
  PRIMARY KEY (booking_id, extra_id)
);
CREATE INDEX stay_booking_extras_extra_idx ON stay_booking_extras (extra_id);

-- Internal values of the plugin, for example the signing key of booking links.
CREATE TABLE stay_meta (
  key text PRIMARY KEY,
  value text NOT NULL
);

-- Mail to send, one row per message. The cron job drains it and retries.
CREATE TABLE stay_mail_queue (
  id bigserial PRIMARY KEY,
  kind text NOT NULL CHECK (length(kind) BETWEEN 1 AND 40),
  ref_id bigint NOT NULL,
  payload text NOT NULL DEFAULT '',
  attempts int NOT NULL DEFAULT 0,
  next_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX stay_mail_queue_next_idx ON stay_mail_queue (next_at);

-- Days before check-in up to which a booking of the plan can be cancelled for a
-- refund. NULL means non-refundable.
ALTER TABLE stay_rate_plans ADD COLUMN IF NOT EXISTS cancel_days_before int
  CHECK (cancel_days_before BETWEEN 0 AND 365);

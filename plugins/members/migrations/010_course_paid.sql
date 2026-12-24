-- +goose Up
-- Course sales. course_offers are what the owner sells (one course or a bundle), course_orders one purchase each.
-- Orders keep Stripe ids, amounts and dates only, never payment details, and stay when their member is deleted.
CREATE TABLE course_offers (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  kind text NOT NULL CHECK (kind IN ('course','bundle')),
  title text NOT NULL CHECK (length(title) BETWEEN 1 AND 120),
  courses bigint[] NOT NULL CHECK (cardinality(courses) BETWEEN 1 AND 20),
  amount bigint NOT NULL CHECK (amount >= 0),
  currency text NOT NULL DEFAULT 'EUR' CHECK (currency ~ '^[A-Z]{3}$'),
  open boolean NOT NULL DEFAULT true,
  stripe_product_id text,
  stripe_price_id text,
  price_amount bigint,
  price_currency text,
  synced_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (kind = 'bundle' OR cardinality(courses) = 1),
  CHECK (kind = 'course' OR (cardinality(courses) >= 2 AND amount > 0)));
CREATE UNIQUE INDEX course_offers_open_course_idx ON course_offers ((courses[1])) WHERE kind = 'course' AND open;
CREATE TABLE course_orders (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  offer_id bigint NOT NULL REFERENCES course_offers(id),
  member_id bigint REFERENCES members(id) ON DELETE SET NULL,
  email text NOT NULL DEFAULT '' CHECK (length(email) <= 254),
  name text NOT NULL DEFAULT '' CHECK (length(name) <= 120),
  courses bigint[] NOT NULL CHECK (cardinality(courses) BETWEEN 1 AND 20),
  amount bigint NOT NULL CHECK (amount > 0),
  currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_total bigint,
  tax bigint,
  refunded_amount bigint NOT NULL DEFAULT 0,
  status text NOT NULL DEFAULT 'open' CHECK (status IN ('open','held','paid','expired','refunded','withdrawn')),
  newsletter boolean NOT NULL DEFAULT false,
  stripe_session_id text UNIQUE,
  payment_intent_id text UNIQUE,
  waiver_at timestamptz,
  paid_at timestamptz,
  withdrawn_at timestamptz,
  refunded_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX course_orders_member_idx ON course_orders (member_id);
ALTER TABLE course_enrolments ADD CONSTRAINT course_enrolments_order_fk FOREIGN KEY (order_id) REFERENCES course_orders(id) ON DELETE SET NULL;
ALTER TABLE events DROP CONSTRAINT IF EXISTS events_kind_check;
ALTER TABLE events ADD CONSTRAINT events_kind_check CHECK (kind IN ('signup','confirmed','signin','signout','prefs','saved','unsaved','export','comp','labels','enrol','complete','withdraw','refund','certificate'));
ALTER TABLE consents DROP CONSTRAINT IF EXISTS consents_how_check;
ALTER TABLE consents ADD CONSTRAINT consents_how_check CHECK (how IN ('form','admin','import','checkout','enrol'));

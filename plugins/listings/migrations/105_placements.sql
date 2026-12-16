-- +goose Up
-- Paid placements (contract section 22). No card data is ever stored.
CREATE TABLE lst_plans (
  id bigserial PRIMARY KEY,
  title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 80),
  scope_kind text NOT NULL CHECK (scope_kind IN ('category', 'area', 'site')),
  scope_ids text[] NOT NULL DEFAULT '{}' CHECK (cardinality(scope_ids) <= 50),
  days integer NOT NULL CHECK (days BETWEEN 1 AND 366),
  price_minor bigint NOT NULL CHECK (price_minor BETWEEN 1 AND 99999999),
  currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  spots integer NOT NULL CHECK (spots BETWEEN 1 AND 20),
  active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz
);
CREATE TABLE lst_placements (
  id bigserial PRIMARY KEY,
  plan_id bigint NOT NULL REFERENCES lst_plans (id),
  scope_id text NOT NULL,
  entity_id text NOT NULL,
  contributor_id bigint REFERENCES lst_contributors (id) ON DELETE SET NULL,
  slot integer NOT NULL CHECK (slot BETWEEN 1 AND 20),
  status text NOT NULL CHECK (status IN ('held', 'active', 'ended', 'refunded', 'cancelled')),
  comp boolean NOT NULL DEFAULT false,
  hold_until timestamptz,
  starts_at timestamptz,
  ends_at timestamptz,
  reminded_at timestamptz,
  session_id text NOT NULL DEFAULT '',
  checkout_url text NOT NULL DEFAULT '' CHECK (octet_length(checkout_url) <= 2048),
  payment_intent text NOT NULL DEFAULT '',
  refund_id text NOT NULL DEFAULT '',
  amount_minor bigint NOT NULL CHECK (amount_minor >= 0),
  currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  created_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL
);
CREATE UNIQUE INDEX lst_placements_slot_idx ON lst_placements (plan_id, scope_id, slot) WHERE status IN ('held', 'active');
CREATE UNIQUE INDEX lst_placements_entry_idx ON lst_placements (plan_id, scope_id, entity_id) WHERE status IN ('held', 'active');
CREATE UNIQUE INDEX lst_placements_session_idx ON lst_placements (session_id) WHERE session_id <> '';
CREATE INDEX lst_placements_live_idx ON lst_placements (scope_id, starts_at) WHERE status = 'active';
CREATE INDEX lst_placements_list_idx ON lst_placements (status, ends_at);
CREATE INDEX lst_placements_contributor_idx ON lst_placements (contributor_id);
CREATE TABLE lst_stripe_events (
  event_id text PRIMARY KEY CHECK (char_length(event_id) BETWEEN 1 AND 255),
  type text NOT NULL,
  placement_id bigint,
  received_at timestamptz NOT NULL
);
CREATE INDEX lst_stripe_events_received_idx ON lst_stripe_events (received_at);

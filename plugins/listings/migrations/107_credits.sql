-- +goose Up
-- Credit plans and the credit ledger (jobs contract section 6). No card data, no address, no email.
CREATE TABLE lst_credit_plans (
  id bigserial PRIMARY KEY,
  title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 80),
  price_minor bigint NOT NULL CHECK (price_minor BETWEEN 1 AND 99999999),
  currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  credits integer NOT NULL CHECK (credits BETWEEN 0 AND 100),
  days integer NOT NULL CHECK (days BETWEEN 1 AND 365),
  featured_days integer NOT NULL DEFAULT 0 CHECK (featured_days BETWEEN 0 AND 366),
  active boolean NOT NULL DEFAULT true,
  sort integer NOT NULL DEFAULT 0 CHECK (sort BETWEEN 0 AND 999),
  created_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL,
  deleted_at timestamptz,
  CONSTRAINT lst_credit_plans_grants_chk CHECK (credits > 0 OR featured_days > 0)
);
CREATE TABLE lst_credits (
  id bigserial PRIMARY KEY,
  contributor_id bigint REFERENCES lst_contributors (id) ON DELETE SET NULL,
  delta integer NOT NULL CHECK (delta BETWEEN -100 AND 100 AND delta <> 0),
  reason text NOT NULL CHECK (reason IN ('purchase', 'addon', 'free', 'entry', 'renew', 'feature', 'returned', 'removed')),
  kind text NOT NULL CHECK (kind IN ('entry', 'feature')),
  plan_id bigint REFERENCES lst_credit_plans (id),
  grant_id bigint REFERENCES lst_credits (id) ON DELETE SET NULL,
  entity_id text NOT NULL DEFAULT '' CHECK (char_length(entity_id) <= 64),
  pending_id bigint,
  remaining integer NOT NULL DEFAULT 0 CHECK (remaining >= 0 AND remaining <= greatest(delta, 0)),
  days integer NOT NULL DEFAULT 0 CHECK (days BETWEEN 0 AND 365),
  featured_days integer NOT NULL DEFAULT 0 CHECK (featured_days BETWEEN 0 AND 366),
  status text NOT NULL CHECK (status IN ('open', 'paid', 'expired', 'cancelled', 'done')),
  addon_plan_id bigint REFERENCES lst_credit_plans (id),
  plan_title text NOT NULL DEFAULT '' CHECK (char_length(plan_title) <= 170),
  session_id text NOT NULL DEFAULT '',
  checkout_url text NOT NULL DEFAULT '' CHECK (octet_length(checkout_url) <= 2048),
  payment_intent text NOT NULL DEFAULT '',
  amount_minor bigint NOT NULL DEFAULT 0 CHECK (amount_minor BETWEEN 0 AND 199999998),
  paid_minor bigint NOT NULL DEFAULT 0 CHECK (paid_minor >= 0),
  currency text NOT NULL DEFAULT '' CHECK (currency = '' OR currency ~ '^[A-Z]{3}$'),
  expires_at timestamptz,
  paid_at timestamptz,
  applied_at timestamptz,
  featured_until date,
  unfeatured_at timestamptz,
  created_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL
);
CREATE UNIQUE INDEX lst_credits_session_idx ON lst_credits (session_id) WHERE session_id <> '';
CREATE UNIQUE INDEX lst_credits_once_idx ON lst_credits (grant_id) WHERE reason IN ('addon', 'returned');
CREATE UNIQUE INDEX lst_credits_free_idx ON lst_credits (contributor_id) WHERE reason = 'free';
CREATE INDEX lst_credits_spend_idx ON lst_credits (contributor_id, kind, expires_at) WHERE remaining > 0;
CREATE INDEX lst_credits_sales_idx ON lst_credits (status, created_at) WHERE reason = 'purchase';
CREATE INDEX lst_credits_contributor_idx ON lst_credits (contributor_id);
CREATE INDEX lst_credits_featured_idx ON lst_credits (created_at) WHERE applied_at IS NULL AND featured_days > 0 AND delta < 0;
CREATE INDEX lst_credits_unfeature_idx ON lst_credits (featured_until) WHERE applied_at IS NOT NULL AND unfeatured_at IS NULL;
CREATE INDEX lst_credits_pending_idx ON lst_credits (pending_id) WHERE pending_id IS NOT NULL;

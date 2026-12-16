-- +goose Up
-- Recurring gifts (Stripe subscriptions). Only Stripe ids (sub_, cus_, in_) are kept: no card data.

-- One Stripe customer per donor email, kept so a returning donor reuses it at checkout.
ALTER TABLE donors ADD COLUMN stripe_customer_id text CHECK (stripe_customer_id IS NULL OR stripe_customer_id ~ '^cus_[A-Za-z0-9_]{1,250}$');

-- One row per Stripe subscription; each paid instalment is a gifts row.
CREATE TABLE subscriptions (
  id bigserial PRIMARY KEY,
  gift_id bigint NOT NULL REFERENCES gifts (id),            -- the origin gift created at checkout
  donor_id bigint REFERENCES donors (id) ON DELETE SET NULL, -- cleared by retention, the sub_ id stays
  stripe_subscription_id text NOT NULL UNIQUE CHECK (stripe_subscription_id ~ '^sub_[A-Za-z0-9_]{1,250}$'),
  stripe_customer_id text CHECK (stripe_customer_id IS NULL OR stripe_customer_id ~ '^cus_[A-Za-z0-9_]{1,250}$'), -- billing portal hand-off
  frequency text NOT NULL CHECK (frequency IN ('monthly', 'yearly', 'weekly')),
  amount_minor bigint NOT NULL CHECK (amount_minor > 0),
  currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  status text NOT NULL DEFAULT 'incomplete' CHECK (status IN ('incomplete', 'active', 'past_due', 'cancelled')),
  status_at timestamptz,                                    -- Stripe event time of the current status, orders events
  rev bigint NOT NULL DEFAULT 0,                            -- compare-and-set counter for concurrent webhooks
  started_at timestamptz,
  current_period_end timestamptz,
  cancel_at_period_end boolean NOT NULL DEFAULT false,
  failed_at timestamptz,                                    -- last failed payment, for the owner view
  cancelled_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX subscriptions_donor_idx ON subscriptions (donor_id);
CREATE INDEX subscriptions_status_idx ON subscriptions (status, created_at);
CREATE UNIQUE INDEX subscriptions_gift_idx ON subscriptions (gift_id);

-- Instalments: the unique invoice id makes a repeated delivery a no-op.
ALTER TABLE gifts ADD COLUMN subscription_id bigint REFERENCES subscriptions (id) ON DELETE SET NULL;
ALTER TABLE gifts ADD COLUMN invoice_id text UNIQUE CHECK (invoice_id IS NULL OR invoice_id ~ '^in_[A-Za-z0-9_]{1,250}$');
CREATE INDEX gifts_subscription_idx ON gifts (subscription_id);

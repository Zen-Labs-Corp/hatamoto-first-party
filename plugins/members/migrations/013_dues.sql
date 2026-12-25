-- +goose Up
ALTER TABLE tiers ADD COLUMN invoice_allowed boolean NOT NULL DEFAULT false;
ALTER TABLE members ADD COLUMN collection text CHECK (collection IN ('card','invoice'));
ALTER TABLE members ADD COLUMN billing_company text CHECK (length(billing_company) <= 200);
ALTER TABLE members ADD COLUMN invoice_due_at timestamptz;
CREATE TABLE invoices (
  stripe_invoice_id text PRIMARY KEY CHECK (stripe_invoice_id ~ '^in_[A-Za-z0-9]{1,250}$'),
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  subscription_id text NOT NULL,
  status text NOT NULL CHECK (status IN ('draft','open','paid','uncollectible','void')),
  is_first boolean NOT NULL DEFAULT false,
  amount bigint NOT NULL CHECK (amount >= 0),
  currency text NOT NULL CHECK (currency ~ '^[a-z]{3}$'),
  due_at timestamptz,
  paid_at timestamptz,
  created_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL
);
CREATE INDEX invoices_member_idx ON invoices (member_id);
CREATE INDEX invoices_subscription_idx ON invoices (subscription_id);
CREATE INDEX invoices_paid_idx ON invoices (paid_at) WHERE status = 'paid';
CREATE TABLE renewal_reminders (
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  period_end timestamptz NOT NULL,
  sent_at timestamptz NOT NULL,
  PRIMARY KEY (member_id, period_end)
);
ALTER TABLE sign_in_tokens DROP CONSTRAINT IF EXISTS sign_in_tokens_purpose_check;
ALTER TABLE sign_in_tokens ADD CONSTRAINT sign_in_tokens_purpose_check CHECK (purpose IN ('confirm','signin','claim','invoice'));

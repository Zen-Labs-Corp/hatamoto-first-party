-- +goose Up
-- Payments: Stripe ids of products and purchases, a purchase snapshot of
-- what it grants, one purchase per paid invoice, subscription event order,
-- and the three payment mail kinds in the owner's templates.
ALTER TABLE cb_products ADD COLUMN IF NOT EXISTS stripe_product_id text NULL;
ALTER TABLE cb_products ADD COLUMN IF NOT EXISTS stripe_price_key text NOT NULL DEFAULT '';
ALTER TABLE cb_purchases ADD COLUMN IF NOT EXISTS credits integer NULL CONSTRAINT cb_purchases_credits_chk CHECK (credits IS NULL OR credits BETWEEN 1 AND 1000);
ALTER TABLE cb_purchases ADD COLUMN IF NOT EXISTS validity_days integer NULL CONSTRAINT cb_purchases_validity_chk CHECK (validity_days IS NULL OR validity_days BETWEEN 1 AND 3650);
ALTER TABLE cb_purchases ADD COLUMN IF NOT EXISTS stripe_payment_intent_id text NULL;
ALTER TABLE cb_purchases ADD COLUMN IF NOT EXISTS stripe_invoice_id text NULL;
ALTER TABLE cb_purchases ADD COLUMN IF NOT EXISTS membership_id bigint NULL CONSTRAINT cb_purchases_membership_fk REFERENCES cb_memberships (id);
ALTER TABLE cb_purchases ADD COLUMN IF NOT EXISTS checkout_url text NULL CONSTRAINT cb_purchases_checkout_url_chk CHECK (checkout_url IS NULL OR length(checkout_url) <= 2000);
ALTER TABLE cb_purchases ADD COLUMN IF NOT EXISTS checkout_expires_at timestamptz NULL;
CREATE UNIQUE INDEX IF NOT EXISTS cb_purchases_invoice_key ON cb_purchases (stripe_invoice_id);
CREATE INDEX IF NOT EXISTS cb_purchases_customer_idx ON cb_purchases (customer_id);
CREATE INDEX IF NOT EXISTS cb_purchases_payment_intent_idx ON cb_purchases (stripe_payment_intent_id);
ALTER TABLE cb_memberships ADD COLUMN IF NOT EXISTS cancel_at_period_end boolean NOT NULL DEFAULT false;
ALTER TABLE cb_memberships ADD COLUMN IF NOT EXISTS stripe_event_at timestamptz NULL;
-- The Stripe mode the subscription was made in. A key of the other mode cannot
-- see it (Stripe answers 404), so such a membership is never ended by that answer.
ALTER TABLE cb_memberships ADD COLUMN IF NOT EXISTS stripe_mode text NULL;
CREATE INDEX IF NOT EXISTS cb_webhook_events_received_idx ON cb_webhook_events (received_at);
ALTER TABLE cb_mail_templates DROP CONSTRAINT IF EXISTS cb_mail_templates_kind_chk;
ALTER TABLE cb_mail_templates ADD CONSTRAINT cb_mail_templates_kind_chk CHECK (kind IN ('signin_link', 'booked', 'cancelled', 'late_cancel', 'waitlist_joined', 'waitlist_promoted', 'reminder', 'session_cancelled', 'purchase_receipt', 'membership_failed'));

-- The Stripe mode (test or live) the stored Stripe ids were made in; one row.
CREATE TABLE IF NOT EXISTS cb_stripe_state (
  id smallint PRIMARY KEY CONSTRAINT cb_stripe_state_id_chk CHECK (id = 1),
  mode text NOT NULL CONSTRAINT cb_stripe_state_mode_chk CHECK (mode IN ('test', 'live'))
);

-- The Stripe mode a customer's stripe_customer_id was made in. An id of the
-- other mode than the current one is kept but not used.
ALTER TABLE cb_customers ADD COLUMN IF NOT EXISTS stripe_customer_mode text NULL;

-- A one-way hash of the normalised email, kept when an account that used the
-- intro offer is deleted, so the offer is one per person.
ALTER TABLE cb_customers ADD COLUMN IF NOT EXISTS email_key text NULL;
CREATE INDEX IF NOT EXISTS cb_customers_email_key_idx ON cb_customers (email_key) WHERE email_key IS NOT NULL;

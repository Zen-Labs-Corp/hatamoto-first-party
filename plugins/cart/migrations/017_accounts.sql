-- +goose Up
-- Member accounts (cart-accounts): the access subject of the member who ordered, and one Stripe
-- customer per member and Stripe mode. subject is a per-plugin pseudonym from core access.visitor.
ALTER TABLE orders ADD COLUMN subject text NOT NULL DEFAULT '' CHECK (char_length(subject) <= 256);
CREATE INDEX orders_subject ON orders (subject) WHERE subject <> '';
CREATE INDEX orders_email_lower ON orders (lower(email)) WHERE email <> '';
CREATE INDEX orders_checkout_email_lower ON orders (lower(checkout_email)) WHERE checkout_email <> '';
CREATE TABLE stripe_customers (
  subject text NOT NULL CHECK (char_length(subject) BETWEEN 1 AND 256),
  live boolean NOT NULL,
  customer_id text NOT NULL CHECK (customer_id ~ '^cus_[A-Za-z0-9]{1,250}$'),
  created_at timestamptz NOT NULL,
  PRIMARY KEY (subject, live)
);

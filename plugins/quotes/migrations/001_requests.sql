-- +goose Up
-- Customers are matched on email_key (trimmed lowercase email), or on
-- phone_key (digits only) when a request carries no email.
CREATE TABLE customers (
  id bigserial PRIMARY KEY,
  name text NOT NULL DEFAULT '' CHECK (char_length(name) <= 200),
  email text NOT NULL DEFAULT '' CHECK (char_length(email) <= 254),
  email_key text NOT NULL DEFAULT '' CHECK (char_length(email_key) <= 254),
  phone text NOT NULL DEFAULT '' CHECK (char_length(phone) <= 40),
  phone_key text NOT NULL DEFAULT '' CHECK (char_length(phone_key) <= 20),
  postcode text NOT NULL DEFAULT '' CHECK (char_length(postcode) <= 16),
  created_at timestamptz NOT NULL DEFAULT now(),
  last_request_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX customers_email_key_idx ON customers (email_key) WHERE email_key <> '';
CREATE INDEX customers_phone_key_idx ON customers (phone_key) WHERE phone_key <> '';

-- One request per form answer. extras holds the unmapped answers as
-- "Label: value" lines; photos stay in core forms, only their count is kept.
CREATE TABLE requests (
  id bigserial PRIMARY KEY,
  form_id text NOT NULL CHECK (char_length(form_id) BETWEEN 1 AND 64),
  form_slug text NOT NULL CHECK (char_length(form_slug) BETWEEN 1 AND 64),
  submission_id text NOT NULL CHECK (char_length(submission_id) BETWEEN 1 AND 64),
  customer_id bigint NOT NULL REFERENCES customers (id),
  service text NOT NULL DEFAULT '' CHECK (char_length(service) <= 200),
  message text NOT NULL DEFAULT '' CHECK (char_length(message) <= 4000),
  urgency text NOT NULL DEFAULT '' CHECK (char_length(urgency) <= 100),
  extras text NOT NULL DEFAULT '' CHECK (octet_length(extras) <= 4096),
  photo_count integer NOT NULL DEFAULT 0 CHECK (photo_count BETWEEN 0 AND 50),
  consent boolean NOT NULL DEFAULT false,
  source_path text NOT NULL DEFAULT '' CHECK (char_length(source_path) <= 512),
  status text NOT NULL DEFAULT 'new' CHECK (status IN ('new','quoted','accepted','done','lost')),
  lost_reason text NOT NULL DEFAULT '' CHECK (char_length(lost_reason) <= 200),
  address text NOT NULL DEFAULT '' CHECK (char_length(address) <= 300),
  notes text NOT NULL DEFAULT '' CHECK (char_length(notes) <= 4000),
  submitted_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT requests_submission_key UNIQUE (form_id, submission_id)
);
CREATE INDEX requests_status_idx ON requests (status, id DESC);
CREATE INDEX requests_customer_idx ON requests (customer_id);
CREATE INDEX requests_created_idx ON requests (created_at);

-- actor is "form" or the admin user id.
CREATE TABLE request_events (
  id bigserial PRIMARY KEY,
  request_id bigint NOT NULL REFERENCES requests (id) ON DELETE CASCADE,
  from_status text NOT NULL DEFAULT '' CHECK (from_status IN ('','new','quoted','accepted','done','lost')),
  to_status text NOT NULL CHECK (to_status IN ('new','quoted','accepted','done','lost')),
  actor text NOT NULL DEFAULT '' CHECK (char_length(actor) <= 64),
  reason text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 200),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX request_events_request_idx ON request_events (request_id, id);
CREATE INDEX request_events_month_idx ON request_events (to_status, created_at);

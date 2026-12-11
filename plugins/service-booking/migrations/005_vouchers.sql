-- +goose Up
-- Gift vouchers (contract sections 9 and 25). The ledger is append-only: SUM(delta_cents) = balance_cents.
CREATE TABLE sbk_vouchers (
  id bigserial PRIMARY KEY,
  code text NOT NULL CONSTRAINT sbk_vouchers_code_shape CHECK (code ~ '^([A-Z]{1,4}-)?[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}$'),
  secret text NOT NULL CONSTRAINT sbk_vouchers_secret_hex CHECK (secret ~ '^[0-9a-f]{32}$'),
  form_token_hash text,
  status text NOT NULL DEFAULT 'pending' CONSTRAINT sbk_vouchers_status CHECK (status IN ('pending', 'active', 'void')),
  currency text NOT NULL CONSTRAINT sbk_vouchers_currency CHECK (currency ~ '^[A-Z]{3}$'),
  amount_cents bigint NOT NULL CONSTRAINT sbk_vouchers_amount_pos CHECK (amount_cents > 0),
  balance_cents bigint NOT NULL DEFAULT 0 CONSTRAINT sbk_vouchers_balance_nonneg CHECK (balance_cents >= 0),
  service_id text REFERENCES sbk_services (service_id) ON DELETE SET NULL,
  service_name text NOT NULL DEFAULT '' CHECK (length(service_name) <= 200),
  buyer_name text NOT NULL DEFAULT '' CHECK (length(buyer_name) <= 100),
  buyer_email text NOT NULL DEFAULT '' CHECK (length(buyer_email) <= 254),
  to_name text NOT NULL DEFAULT '' CHECK (length(to_name) <= 100),
  to_email text NOT NULL DEFAULT '' CHECK (length(to_email) <= 254),
  message text NOT NULL DEFAULT '' CHECK (length(message) <= 1200),
  send_on date NOT NULL,
  expires_on date NOT NULL,
  sold_by text NOT NULL DEFAULT 'online' CHECK (length(sold_by) BETWEEN 1 AND 20),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  activated_at timestamptz,
  CONSTRAINT sbk_vouchers_code_key UNIQUE (code),
  CONSTRAINT sbk_vouchers_secret_key UNIQUE (secret),
  CONSTRAINT sbk_vouchers_form_token_key UNIQUE (form_token_hash)
);
CREATE INDEX sbk_vouchers_status_idx ON sbk_vouchers (status, expires_on);
CREATE INDEX sbk_vouchers_to_email_idx ON sbk_vouchers (lower(to_email), created_at);

CREATE TABLE sbk_voucher_ledger (
  id bigserial PRIMARY KEY,
  voucher_id bigint NOT NULL REFERENCES sbk_vouchers (id) ON DELETE CASCADE,
  booking_id bigint REFERENCES sbk_bookings (id) ON DELETE SET NULL,
  delta_cents bigint NOT NULL,
  reason text NOT NULL,
  by_role text NOT NULL CHECK (length(by_role) BETWEEN 1 AND 20),
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT sbk_voucher_ledger_reason CHECK ((reason IN ('sale', 'refund') AND delta_cents > 0) OR (reason IN ('redeem', 'expire') AND delta_cents < 0))
);
-- A booking credits a voucher back at most once.
CREATE UNIQUE INDEX sbk_voucher_ledger_refund_once ON sbk_voucher_ledger (voucher_id, booking_id) WHERE reason = 'refund';
CREATE INDEX sbk_voucher_ledger_voucher_idx ON sbk_voucher_ledger (voucher_id);

-- Failed code checks per 15-minute window, site-wide.
CREATE TABLE sbk_voucher_fails (
  bucket timestamptz PRIMARY KEY,
  failures int NOT NULL DEFAULT 0 CHECK (failures >= 0)
);

ALTER TABLE sbk_bookings ADD COLUMN voucher_id bigint REFERENCES sbk_vouchers (id) ON DELETE SET NULL;
ALTER TABLE sbk_bookings ADD COLUMN voucher_cents bigint NOT NULL DEFAULT 0 CONSTRAINT sbk_bookings_voucher_cents CHECK (voucher_cents >= 0);
-- No foreign key: the history outlives the rows.
ALTER TABLE sbk_audit ADD COLUMN voucher_id bigint;
ALTER TABLE sbk_payments ADD CONSTRAINT sbk_payments_voucher_fk FOREIGN KEY (voucher_id) REFERENCES sbk_vouchers (id) ON DELETE SET NULL;

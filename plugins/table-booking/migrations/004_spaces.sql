-- +goose Up
-- Private-space enquiries and the paid hold that closes an area for a date.
-- The deposit money row stays in tb_payments (kind enquiry, enquiry_id set).

CREATE TABLE tb_enquiries (
  id bigserial PRIMARY KEY,
  status text NOT NULL DEFAULT 'new' CONSTRAINT tb_enquiries_status_chk CHECK (status IN ('new', 'replied', 'deposit_requested', 'booked', 'lost')),
  day date NOT NULL,
  at_time text NOT NULL DEFAULT '' CONSTRAINT tb_enquiries_time_chk CHECK (at_time = '' OR at_time ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
  party int NOT NULL CONSTRAINT tb_enquiries_party_chk CHECK (party BETWEEN 1 AND 1000),
  space_slug text NOT NULL DEFAULT '' CONSTRAINT tb_enquiries_space_slug_chk CHECK (length(space_slug) <= 200),
  space_name text NOT NULL DEFAULT '' CONSTRAINT tb_enquiries_space_name_chk CHECK (length(space_name) <= 200),
  area_code text NOT NULL DEFAULT '' CONSTRAINT tb_enquiries_area_code_chk CHECK (length(area_code) <= 40),
  exclusive boolean NOT NULL DEFAULT false,
  occasion text NOT NULL DEFAULT '' CONSTRAINT tb_enquiries_occasion_chk CHECK (length(occasion) <= 80),
  budget text NOT NULL DEFAULT '' CONSTRAINT tb_enquiries_budget_chk CHECK (length(budget) <= 40),
  name text NOT NULL CONSTRAINT tb_enquiries_name_chk CHECK (length(name) <= 100),
  email text NOT NULL CONSTRAINT tb_enquiries_email_chk CHECK (length(email) <= 254),
  phone text NOT NULL DEFAULT '' CONSTRAINT tb_enquiries_phone_chk CHECK (length(phone) <= 30),
  notes text NOT NULL DEFAULT '' CONSTRAINT tb_enquiries_notes_chk CHECK (length(notes) <= 1000),
  replies jsonb NOT NULL DEFAULT '[]' CONSTRAINT tb_enquiries_replies_chk CHECK (jsonb_typeof(replies) = 'array' AND jsonb_array_length(replies) <= 20),
  deposit_cents bigint NULL CONSTRAINT tb_enquiries_deposit_chk CHECK (deposit_cents BETWEEN 50 AND 99999999),
  currency text NOT NULL DEFAULT 'EUR' CONSTRAINT tb_enquiries_currency_chk CHECK (currency ~ '^[A-Z]{3}$'),
  hold_area_id bigint NULL,
  hold_all boolean NOT NULL DEFAULT false,
  owner_mailed boolean NOT NULL DEFAULT false,
  guest_mailed boolean NOT NULL DEFAULT false,
  anonymised_at timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tb_enquiries_status_idx ON tb_enquiries (status, day);
CREATE INDEX tb_enquiries_email_idx ON tb_enquiries (email, created_at);
CREATE INDEX tb_enquiries_created_idx ON tb_enquiries (created_at) WHERE anonymised_at IS NULL;

-- One row per held enquiry: the whole date, for one area or for every area.
CREATE TABLE tb_area_holds (
  id bigserial PRIMARY KEY,
  enquiry_id bigint NOT NULL CONSTRAINT tb_area_holds_enquiry_fk REFERENCES tb_enquiries (id) ON DELETE CASCADE,
  day date NOT NULL,
  area_id bigint NULL CONSTRAINT tb_area_holds_area_fk REFERENCES tb_areas (id) ON DELETE CASCADE,
  all_areas boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT tb_area_holds_scope_chk CHECK (all_areas OR area_id IS NOT NULL),
  CONSTRAINT tb_area_holds_enquiry_key UNIQUE (enquiry_id)
);
CREATE INDEX tb_area_holds_day_idx ON tb_area_holds (day);

-- A payment row belongs to a booking or to an enquiry. No cascade: money rows
-- outlive the enquiry retention step.
ALTER TABLE tb_payments ALTER COLUMN booking_id DROP NOT NULL;
ALTER TABLE tb_payments ADD COLUMN enquiry_id bigint NULL CONSTRAINT tb_payments_enquiry_fk REFERENCES tb_enquiries (id);
ALTER TABLE tb_payments ADD CONSTRAINT tb_payments_owner_chk CHECK (num_nonnulls(booking_id, enquiry_id) = 1);
ALTER TABLE tb_payments ADD CONSTRAINT tb_payments_enquiry_kind_chk CHECK ((kind = 'enquiry') = (enquiry_id IS NOT NULL));
ALTER TABLE tb_payments DROP CONSTRAINT tb_payments_kind_chk;
ALTER TABLE tb_payments ADD CONSTRAINT tb_payments_kind_chk CHECK (kind IN ('deposit', 'prepaid', 'guarantee', 'fee', 'enquiry'));
CREATE INDEX tb_payments_enquiry_idx ON tb_payments (enquiry_id);

-- +goose Down
DELETE FROM tb_payments WHERE enquiry_id IS NOT NULL;
DROP INDEX tb_payments_enquiry_idx;
ALTER TABLE tb_payments DROP CONSTRAINT tb_payments_enquiry_kind_chk;
ALTER TABLE tb_payments DROP CONSTRAINT tb_payments_owner_chk;
ALTER TABLE tb_payments DROP COLUMN enquiry_id;
ALTER TABLE tb_payments DROP CONSTRAINT tb_payments_kind_chk;
ALTER TABLE tb_payments ADD CONSTRAINT tb_payments_kind_chk CHECK (kind IN ('deposit', 'prepaid', 'guarantee', 'fee'));
ALTER TABLE tb_payments ALTER COLUMN booking_id SET NOT NULL;
DROP TABLE tb_area_holds;
DROP TABLE tb_enquiries;

-- +goose Up
-- UK Gift Aid declarations, made on the donation form when the owner turns Gift Aid on.
-- Each row keeps its own identity snapshot, so it outlives the anonymisation of gifts and donors.
CREATE TABLE giftaid_declarations (
  id bigserial PRIMARY KEY,
  gift_id bigint REFERENCES gifts (id) ON DELETE SET NULL,   -- the gift the declaration was made with; it counts once that gift is paid
  donor_id bigint REFERENCES donors (id) ON DELETE SET NULL,
  email_lc text NOT NULL CHECK (length(email_lc) BETWEEN 3 AND 320), -- match key for later gifts, kept after the donor row is anonymised
  first_name text NOT NULL CHECK (length(first_name) BETWEEN 1 AND 100),
  last_name text NOT NULL CHECK (length(last_name) BETWEEN 1 AND 100),
  house text NOT NULL CHECK (length(house) BETWEEN 1 AND 100),
  postcode text NOT NULL CHECK (postcode ~ '^[A-Z]{1,2}[0-9][A-Z0-9]? [0-9][A-Z]{2}$'),
  scope text NOT NULL CHECK (scope IN ('enduring', 'this_gift')),
  declaration_text text NOT NULL CHECK (length(declaration_text) BETWEEN 1 AND 4000), -- the wording the donor saw
  declared_at timestamptz NOT NULL DEFAULT now(),
  ended_at timestamptz,                                      -- NULL while in force
  end_reason text CHECK (end_reason IS NULL OR end_reason IN ('cancelled', 'single_gift', 'lapsed'))
);
CREATE UNIQUE INDEX giftaid_declarations_gift_idx ON giftaid_declarations (gift_id);
CREATE INDEX giftaid_declarations_donor_idx ON giftaid_declarations (donor_id);
CREATE INDEX giftaid_declarations_email_idx ON giftaid_declarations (email_lc);
CREATE INDEX giftaid_declarations_ended_idx ON giftaid_declarations (ended_at);

-- +goose Up
-- When the customer used the opt-out link of a review mail; null means not opted out.
ALTER TABLE customers ADD COLUMN opted_out_at timestamptz;

-- One row per request that was sent a review mail, claimed before the send: the
-- primary key makes it at most one per request, whatever its status does later.
-- optout_hash is the SHA-256 of the opt-out token in that mail; the token is never stored.
CREATE TABLE review_requests (
  request_id bigint PRIMARY KEY REFERENCES requests (id) ON DELETE CASCADE,
  optout_hash text NOT NULL UNIQUE CHECK (char_length(optout_hash) = 64),
  sent_at timestamptz NOT NULL
);

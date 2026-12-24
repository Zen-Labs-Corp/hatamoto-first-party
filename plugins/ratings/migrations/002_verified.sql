-- +goose Up
-- Verified votes come from cart review links. Only the hex sha-256 of a link
-- token is kept, with its product and expiry; event keys dedupe redeliveries.
ALTER TABLE votes ADD COLUMN verified boolean NOT NULL DEFAULT false;
CREATE TABLE purchase_tokens (
    token_hash text        PRIMARY KEY CHECK (token_hash ~ '^[0-9a-f]{64}$'),
    product_id uuid        NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX purchase_tokens_expires ON purchase_tokens (expires_at);
CREATE TABLE review_events (
    event_key  text        PRIMARY KEY CHECK (length(event_key) BETWEEN 1 AND 120),
    expires_at timestamptz NOT NULL
);
CREATE INDEX review_events_expires ON review_events (expires_at);

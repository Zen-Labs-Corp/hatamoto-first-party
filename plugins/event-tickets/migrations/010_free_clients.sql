-- +goose Up
-- Free bookings per visitor (0.8.1). A counter per keyed hash of the host's addr_key or net_key, or of the
-- form token, within one window; never an address. The row is deleted by the hourly upkeep once its window is over.
CREATE TABLE free_clients (
    kind         text NOT NULL CHECK (kind IN ('addr', 'net', 'token')),
    key_hash     text NOT NULL CHECK (length(key_hash) = 32),
    n            int NOT NULL DEFAULT 1,
    window_start timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (kind, key_hash)
);
CREATE INDEX free_clients_window_idx ON free_clients (window_start);
-- A free booking was stored with pay_code '' and orders.pay_code is UNIQUE: only the first one could ever be made.
UPDATE orders SET pay_code = NULL WHERE pay_code = '';

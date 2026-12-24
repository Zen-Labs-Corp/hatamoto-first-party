-- +goose Up
-- Open unpaid holds of times per connection (client.key). key_hash is a keyed hash of the host's
-- addr_key or net_key, never an address. A lease is {"c": pay code, "p": places, "u": hold end}.
CREATE TABLE hold_clients (
    kind     text NOT NULL CHECK (kind IN ('addr', 'net')),
    key_hash text NOT NULL CHECK (length(key_hash) = 32),
    leases   jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(leases) = 'array'),
    touched  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (kind, key_hash)
);
CREATE INDEX hold_clients_touched_idx ON hold_clients (touched);

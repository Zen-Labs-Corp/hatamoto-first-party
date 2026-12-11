-- +goose Up
-- Front desk (contract sections 9 and 15). A note is kept only sealed with
-- the context client:<id>:note. It goes when its client goes.
CREATE TABLE sbk_client_notes (
  id bigserial PRIMARY KEY,
  client_id bigint NOT NULL CONSTRAINT sbk_client_notes_client_fk REFERENCES sbk_clients (id) ON DELETE CASCADE,
  body_sealed text NOT NULL CHECK (length(body_sealed) BETWEEN 1 AND 100000),
  by_role text NOT NULL CHECK (length(by_role) BETWEEN 1 AND 20),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sbk_client_notes_client_idx ON sbk_client_notes (client_id, created_at);
-- Retention reads these.
CREATE INDEX sbk_test_records_created_idx ON sbk_test_records (created_at);
CREATE INDEX sbk_clients_last_seen_idx ON sbk_clients ((COALESCE(last_visit_at, created_at)));

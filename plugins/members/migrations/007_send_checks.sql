-- +goose Up
-- A send whose outcome is unknown is looked up at the provider before it is sent again.
-- check_after: when the next look-up is due (NULL: none pending). checks: look-ups made.
ALTER TABLE sends ADD COLUMN checks smallint NOT NULL DEFAULT 0;
ALTER TABLE sends ADD COLUMN check_after timestamptz;
CREATE INDEX sends_check_after_idx ON sends (check_after) WHERE state = 'unknown' AND check_after IS NOT NULL;

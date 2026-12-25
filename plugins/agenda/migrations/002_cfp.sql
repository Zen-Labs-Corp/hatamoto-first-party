-- +goose Up

-- Signing key and single-use form tokens: key 'hmac' holds 32 random bytes as hex;
-- keys 'ft:<signature>' mark a used form token until expires_at. No personal data.
CREATE TABLE meta (
    key        text PRIMARY KEY,
    value      text NOT NULL,
    expires_at timestamptz
);
CREATE INDEX meta_expires_idx ON meta (expires_at);

-- Slot 1..cfp_per_email of a live proposal of one speaker: the partial unique index
-- makes the per-email limit hold under parallel posts. Withdrawn proposals free their slot.
ALTER TABLE proposals ADD COLUMN slot smallint;
CREATE UNIQUE INDEX proposals_speaker_slot_uq ON proposals (speaker_id, slot) WHERE status <> 'withdrawn';

-- "Show speaker" during anonymous review is recorded on the proposal's decisions row
-- (who and when). A row may now exist before any decision: outcome, decided_by and
-- decided_at stay null until the owner decides; the first reveal is kept.
ALTER TABLE decisions ALTER COLUMN outcome DROP NOT NULL;
ALTER TABLE decisions ALTER COLUMN decided_by DROP NOT NULL;
ALTER TABLE decisions ALTER COLUMN decided_at DROP NOT NULL;
ALTER TABLE decisions ALTER COLUMN decided_at DROP DEFAULT;
ALTER TABLE decisions ADD COLUMN revealed_by text;
ALTER TABLE decisions ADD COLUMN revealed_at timestamptz;
ALTER TABLE decisions ADD CONSTRAINT decisions_decided_ck CHECK (outcome IS NULL OR (decided_by IS NOT NULL AND decided_at IS NOT NULL));
ALTER TABLE decisions ADD CONSTRAINT decisions_reveal_ck CHECK ((revealed_by IS NULL) = (revealed_at IS NULL));
ALTER TABLE decisions ADD CONSTRAINT decisions_row_ck CHECK (outcome IS NOT NULL OR revealed_at IS NOT NULL);

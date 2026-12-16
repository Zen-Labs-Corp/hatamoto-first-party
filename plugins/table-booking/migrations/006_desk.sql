-- +goose Up
-- The front-of-house desk: how a booking arrived, when the party sat down and
-- left, a staff note, table blocks and a sealed note on the guest record.
ALTER TABLE tb_bookings ADD COLUMN source text NOT NULL DEFAULT 'online' CONSTRAINT tb_bookings_source_chk CHECK (source IN ('online', 'phone', 'walk_in'));
ALTER TABLE tb_bookings ADD COLUMN seated_at timestamptz NULL;
ALTER TABLE tb_bookings ADD COLUMN left_at timestamptz NULL;
ALTER TABLE tb_bookings ADD COLUMN staff_note text NULL CONSTRAINT tb_bookings_staff_note_chk CHECK (length(staff_note) <= 300);
ALTER TABLE tb_bookings ADD COLUMN anonymised_at timestamptz NULL;

ALTER TABLE tb_bookings DROP CONSTRAINT tb_bookings_status_chk;
ALTER TABLE tb_bookings ADD CONSTRAINT tb_bookings_status_chk CHECK (status IN ('held', 'confirmed', 'cancelled', 'expired', 'no_show', 'seated', 'left'));

ALTER TABLE tb_guests ADD COLUMN note_sealed text NULL;

CREATE TABLE tb_table_blocks (
  id bigserial PRIMARY KEY,
  table_id bigint NOT NULL CONSTRAINT tb_table_blocks_table_fk REFERENCES tb_tables (id) ON DELETE CASCADE,
  starts_at timestamptz NOT NULL,
  ends_at timestamptz NOT NULL,
  reason text NOT NULL DEFAULT '' CONSTRAINT tb_table_blocks_reason_chk CHECK (length(reason) <= 80),
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT tb_table_blocks_span_chk CHECK (ends_at > starts_at AND ends_at <= starts_at + interval '24 hours')
);
CREATE INDEX tb_table_blocks_at_idx ON tb_table_blocks (starts_at);
CREATE INDEX tb_bookings_ends_idx ON tb_bookings (ends_at) WHERE anonymised_at IS NULL;

-- +goose Down
UPDATE tb_bookings SET status = 'confirmed' WHERE status IN ('seated', 'left');
ALTER TABLE tb_bookings DROP CONSTRAINT tb_bookings_status_chk;
ALTER TABLE tb_bookings ADD CONSTRAINT tb_bookings_status_chk CHECK (status IN ('held', 'confirmed', 'cancelled', 'expired', 'no_show'));
DROP INDEX tb_bookings_ends_idx;
DROP TABLE tb_table_blocks;
ALTER TABLE tb_guests DROP COLUMN note_sealed;
ALTER TABLE tb_bookings DROP COLUMN anonymised_at;
ALTER TABLE tb_bookings DROP COLUMN staff_note;
ALTER TABLE tb_bookings DROP COLUMN left_at;
ALTER TABLE tb_bookings DROP COLUMN seated_at;
ALTER TABLE tb_bookings DROP COLUMN source;

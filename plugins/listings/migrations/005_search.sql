-- +goose Up
ALTER TABLE lst_entries ADD COLUMN path text NOT NULL DEFAULT '';
ALTER TABLE lst_entries ADD COLUMN photo text NOT NULL DEFAULT '';
CREATE INDEX lst_entries_area_idx ON lst_entries (area_id);

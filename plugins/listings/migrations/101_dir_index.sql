-- +goose Up
ALTER TABLE lst_entries ADD COLUMN refs text[] NOT NULL DEFAULT '{}';
ALTER TABLE lst_entries ADD COLUMN ancestors text[] NOT NULL DEFAULT '{}';
ALTER TABLE lst_entries ADD COLUMN rating_avg numeric(3,2);
ALTER TABLE lst_entries ADD COLUMN rating_count integer NOT NULL DEFAULT 0 CHECK (rating_count >= 0);
ALTER TABLE lst_entries ADD COLUMN claimed boolean NOT NULL DEFAULT false;
ALTER TABLE lst_entries ADD COLUMN search_text text NOT NULL DEFAULT '';
ALTER TABLE lst_entries ADD COLUMN ld jsonb;
CREATE INDEX lst_entries_refs_idx ON lst_entries USING gin (refs);
CREATE INDEX lst_entries_ancestors_idx ON lst_entries USING gin (ancestors);

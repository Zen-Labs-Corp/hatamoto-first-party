-- +goose Up
ALTER TABLE lst_enquiries DROP CONSTRAINT lst_enquiries_kind_check;
ALTER TABLE lst_enquiries ADD CONSTRAINT lst_enquiries_kind_format CHECK (kind ~ '^[a-z0-9_]{0,32}$');
CREATE INDEX lst_enquiries_kind_idx ON lst_enquiries (kind);

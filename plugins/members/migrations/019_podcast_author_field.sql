-- +goose Up
-- Item author: the entry attribute whose text becomes each item's itunes:author ('' = none).
ALTER TABLE podcast_show ADD COLUMN author_field text NOT NULL DEFAULT ''
  CHECK (author_field = '' OR author_field ~ '^[a-z][a-z0-9_-]{0,63}$');

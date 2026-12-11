-- +goose Up
-- A short description per email list, shown under the list name on the welcome and account pages.
ALTER TABLE segments ADD COLUMN description text NOT NULL DEFAULT '' CHECK (length(description) <= 300);

-- +goose Up
-- An optional fixed renewal date per tier (month 1-12, day 1-28; both or neither),
-- and whether monthly instalments stop at that date.
ALTER TABLE tiers ADD COLUMN renews_month integer CHECK (renews_month BETWEEN 1 AND 12);
ALTER TABLE tiers ADD COLUMN renews_day integer CHECK (renews_day BETWEEN 1 AND 28);
ALTER TABLE tiers ADD COLUMN instalments_end_at_renewal boolean NOT NULL DEFAULT false;
ALTER TABLE tiers ADD CONSTRAINT tiers_renews_check CHECK ((renews_month IS NULL) = (renews_day IS NULL));

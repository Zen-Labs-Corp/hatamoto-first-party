-- +goose Up
-- How a gift was given: card through Stripe (every gift so far), or cash, cheque or bank transfer entered by hand.
ALTER TABLE gifts ADD COLUMN method text NOT NULL DEFAULT 'card' CHECK (method IN ('card', 'cash', 'cheque', 'bank'));
-- The admin user id who entered a gift by hand; NULL for online gifts.
ALTER TABLE gifts ADD COLUMN entered_by text CHECK (entered_by IS NULL OR length(entered_by) <= 64);
-- Totals per designation (template funcs, thanks page, admin summary).
CREATE INDEX gifts_designation_idx ON gifts (designation_kind, designation_ref, status);

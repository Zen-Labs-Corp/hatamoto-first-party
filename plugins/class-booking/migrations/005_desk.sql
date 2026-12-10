-- +goose Up
-- Front desk: a key per desk sale so a repeated click records one sale.
ALTER TABLE cb_purchases ADD COLUMN IF NOT EXISTS desk_key text NULL;
ALTER TABLE cb_purchases DROP CONSTRAINT IF EXISTS cb_purchases_desk_key_chk;
ALTER TABLE cb_purchases ADD CONSTRAINT cb_purchases_desk_key_chk CHECK (desk_key IS NULL OR desk_key ~ '^[A-Za-z0-9-]{16,64}$');
CREATE UNIQUE INDEX IF NOT EXISTS cb_purchases_desk_key ON cb_purchases (desk_key) WHERE desk_key IS NOT NULL;

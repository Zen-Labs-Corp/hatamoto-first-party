-- +goose Up
-- Pay at the desk: the product a desk booking names (intro or drop-in), so the
-- roster and Paid at desk use its price. NULL: the lowest drop-in.
ALTER TABLE cb_bookings ADD COLUMN IF NOT EXISTS desk_product_id bigint NULL CONSTRAINT cb_bookings_desk_product_fk REFERENCES cb_products (id);

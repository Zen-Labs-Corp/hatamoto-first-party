-- +goose Up
-- A cart has at most one live hold. Two submits of "Continue to payment" that
-- run at once cannot both hold stock: the second insert fails and its whole
-- reserve statement is undone, so no hold is left without a buyer.
CREATE UNIQUE INDEX orders_one_hold ON orders (cart_id) WHERE status = 'pending' AND hold_state = 'held' AND cart_id <> '';


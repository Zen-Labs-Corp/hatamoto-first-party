-- +goose Up
-- The guests of a booking per price option of its experience: label ("" = the price per person) and count.
ALTER TABLE tb_bookings ADD COLUMN party_options jsonb NOT NULL DEFAULT '[]'::jsonb
  CONSTRAINT tb_bookings_party_options_chk CHECK (jsonb_typeof(party_options) = 'array' AND jsonb_array_length(party_options) <= 50);

-- +goose Down
ALTER TABLE tb_bookings DROP COLUMN party_options;

-- +goose Up
-- Sale window per ticket type and company details on orders (0.8.0).
ALTER TABLE ticket_types ADD COLUMN sale_starts_at timestamptz, ADD COLUMN sale_ends_at timestamptz,
  ADD CONSTRAINT ticket_types_sale_window CHECK (sale_starts_at IS NULL OR sale_ends_at IS NULL OR sale_ends_at > sale_starts_at);
ALTER TABLE orders ADD COLUMN company text CHECK (char_length(company) <= 120),
  ADD COLUMN company_address text CHECK (char_length(company_address) <= 300),
  ADD COLUMN tax_id text CHECK (char_length(tax_id) <= 40);


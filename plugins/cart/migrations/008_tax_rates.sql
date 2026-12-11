-- +goose Up
-- Tax table: one rate per country, optional region and class. region '' is the whole country.
CREATE TABLE tax_rates (
  country text NOT NULL CHECK (country ~ '^[A-Z]{2}$'),
  region text NOT NULL DEFAULT '' CHECK (region ~ '^[A-Z0-9]{0,3}$'),
  class text NOT NULL CHECK (class IN ('standard', 'reduced', 'zero')),
  rate_bp integer NOT NULL CHECK (rate_bp >= 0 AND rate_bp <= 10000),
  shipping_taxed boolean NOT NULL DEFAULT true,
  PRIMARY KEY (country, region, class)
);

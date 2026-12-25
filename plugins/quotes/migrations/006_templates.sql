-- +goose Up
-- Quote templates (owner content), the minimum spend a quote carries from its
-- template, and the date, units, space and budget an enquiry asks for.
CREATE TABLE templates (
  id bigserial PRIMARY KEY,
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  package_entry_id text,
  min_total_minor bigint NOT NULL DEFAULT 0 CHECK (min_total_minor BETWEEN 0 AND 1000000000000),
  min_by_day_group jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(min_by_day_group) = 'object'),
  notes text NOT NULL DEFAULT '' CHECK (char_length(notes) <= 2000),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE template_lines (
  id bigserial PRIMARY KEY,
  template_id bigint NOT NULL REFERENCES templates (id) ON DELETE CASCADE,
  position integer NOT NULL CHECK (position BETWEEN 0 AND 48),
  kind text NOT NULL CHECK (kind IN ('fixed','per_unit','date_price')),
  label text NOT NULL CHECK (char_length(label) BETWEEN 1 AND 200),
  unit_price_minor bigint NOT NULL DEFAULT 0 CHECK (unit_price_minor BETWEEN -10000000000 AND 10000000000),
  min_units integer NOT NULL DEFAULT 0 CHECK (min_units BETWEEN 0 AND 100000),
  optional boolean NOT NULL DEFAULT false,
  UNIQUE (template_id, position)
);
CREATE TABLE quote_minimums (
  quote_id bigint PRIMARY KEY REFERENCES quotes (id) ON DELETE CASCADE,
  template_id bigint REFERENCES templates (id) ON DELETE SET NULL,
  min_total_minor bigint NOT NULL CHECK (min_total_minor BETWEEN 0 AND 1000000000000),
  updated_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE requests ADD COLUMN asked_date date;
ALTER TABLE requests ADD COLUMN units integer CHECK (units BETWEEN 1 AND 100000);
ALTER TABLE requests ADD COLUMN resource text NOT NULL DEFAULT '' CHECK (char_length(resource) <= 200);
ALTER TABLE requests ADD COLUMN budget text NOT NULL DEFAULT '' CHECK (char_length(budget) <= 200);
CREATE INDEX requests_asked_date ON requests (asked_date) WHERE asked_date IS NOT NULL;

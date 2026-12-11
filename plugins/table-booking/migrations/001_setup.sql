-- +goose Up
-- Setup of the venue: services, areas, tables, combinations and closed dates.
-- Later releases add columns or tables in new files and never edit this one.

CREATE TABLE tb_services (
  id bigserial PRIMARY KEY,
  name text NOT NULL CONSTRAINT tb_services_name_chk CHECK (length(name) BETWEEN 1 AND 60),
  weekdays smallint[] NOT NULL CONSTRAINT tb_services_weekdays_chk
    CHECK (cardinality(weekdays) BETWEEN 1 AND 7 AND weekdays <@ '{1,2,3,4,5,6,7}'::smallint[]),
  first_seating text NOT NULL CONSTRAINT tb_services_first_chk CHECK (first_seating ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
  last_seating text NOT NULL CONSTRAINT tb_services_last_chk CHECK (last_seating ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
  turn_1_2 integer NOT NULL,
  turn_3_4 integer NOT NULL,
  turn_5_6 integer NOT NULL,
  turn_7_plus integer NOT NULL,
  pacing_covers integer NOT NULL DEFAULT 0, -- 0 = no pacing limit
  mode text NOT NULL DEFAULT 'tables' CONSTRAINT tb_services_mode_chk CHECK (mode IN ('tables', 'covers')),
  covers_cap integer NULL,
  walkin_pct integer NULL CONSTRAINT tb_services_walkin_chk CHECK (walkin_pct BETWEEN 0 AND 100), -- NULL = use the walkin_default_pct setting,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT tb_services_order_chk CHECK (last_seating >= first_seating),
  CONSTRAINT tb_services_turn_chk CHECK (turn_1_2 BETWEEN 15 AND 480 AND turn_3_4 BETWEEN 15 AND 480
    AND turn_5_6 BETWEEN 15 AND 480 AND turn_7_plus BETWEEN 15 AND 480),
  CONSTRAINT tb_services_pacing_chk CHECK (pacing_covers BETWEEN 0 AND 500),
  CONSTRAINT tb_services_cap_chk CHECK ((mode = 'tables' AND covers_cap IS NULL)
    OR (mode = 'covers' AND covers_cap IS NOT NULL AND covers_cap BETWEEN 1 AND 500)),
  CONSTRAINT tb_services_name_key UNIQUE (name)
);

CREATE TABLE tb_areas (
  id bigserial PRIMARY KEY,
  name text NOT NULL CONSTRAINT tb_areas_name_chk CHECK (length(name) BETWEEN 1 AND 60),
  code text NOT NULL CONSTRAINT tb_areas_code_chk CHECK (code ~ '^[a-z0-9-]{1,40}$'),
  online boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT tb_areas_name_key UNIQUE (name),
  CONSTRAINT tb_areas_code_key UNIQUE (code)
);

CREATE TABLE tb_tables (
  id bigserial PRIMARY KEY,
  label text NOT NULL CONSTRAINT tb_tables_label_chk CHECK (length(label) BETWEEN 1 AND 20),
  area_id bigint NOT NULL CONSTRAINT tb_tables_area_fk REFERENCES tb_areas (id),
  min_seats integer NOT NULL,
  max_seats integer NOT NULL,
  online boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT tb_tables_seats_chk CHECK (min_seats BETWEEN 1 AND 50 AND max_seats BETWEEN min_seats AND 50),
  CONSTRAINT tb_tables_label_key UNIQUE (label)
);
CREATE INDEX tb_tables_area_id_idx ON tb_tables (area_id);

CREATE TABLE tb_combos (
  id bigserial PRIMARY KEY,
  min_seats integer NOT NULL,
  max_seats integer NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT tb_combos_seats_chk CHECK (min_seats BETWEEN 1 AND 99 AND max_seats BETWEEN min_seats AND 99)
);

CREATE TABLE tb_combo_tables (
  combo_id bigint NOT NULL CONSTRAINT tb_combo_tables_combo_fk REFERENCES tb_combos (id) ON DELETE CASCADE,
  table_id bigint NOT NULL CONSTRAINT tb_combo_tables_table_fk REFERENCES tb_tables (id),
  CONSTRAINT tb_combo_tables_pkey PRIMARY KEY (combo_id, table_id)
);
CREATE INDEX tb_combo_tables_table_id_idx ON tb_combo_tables (table_id);

CREATE TABLE tb_closures (
  id bigserial PRIMARY KEY,
  first_day date NOT NULL,
  last_day date NOT NULL,
  service_id bigint NULL CONSTRAINT tb_closures_service_fk REFERENCES tb_services (id), -- NULL = the whole day
  reason text NOT NULL DEFAULT '' CONSTRAINT tb_closures_reason_chk CHECK (length(reason) <= 200),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT tb_closures_range_chk CHECK (last_day >= first_day AND last_day - first_day <= 366)
);
CREATE INDEX tb_closures_service_id_idx ON tb_closures (service_id);

-- +goose Down
DROP TABLE tb_closures;
DROP TABLE tb_combo_tables;
DROP TABLE tb_combos;
DROP TABLE tb_tables;
DROP TABLE tb_areas;
DROP TABLE tb_services;

-- +goose Up
-- Small key/value store of the plugin: token_key, entries_synced_at.
CREATE TABLE sbk_meta (
  key text PRIMARY KEY,
  value text NOT NULL
);

-- A person who takes appointments. entry_id is the team-member entry (NULL for
-- a person without a page); entry-derived columns are rewritten by the sync,
-- email and bookable belong to the owner.
CREATE TABLE sbk_staff (
  id bigserial PRIMARY KEY,
  entry_id text,
  slug text NOT NULL DEFAULT '',
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
  email text NOT NULL DEFAULT '' CHECK (length(email) <= 254),
  role text NOT NULL DEFAULT '' CHECK (length(role) <= 80),
  sort int NOT NULL DEFAULT 0,
  active boolean NOT NULL DEFAULT true,
  bookable boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT sbk_staff_entry_key UNIQUE (entry_id)
);

-- Weekly working hours: minutes from local midnight, ISO weekday 1 (Monday)
-- to 7. A break is a gap between two rows.
CREATE TABLE sbk_hours (
  staff_id bigint NOT NULL REFERENCES sbk_staff (id),
  weekday smallint NOT NULL CHECK (weekday BETWEEN 1 AND 7),
  start_minute int NOT NULL CHECK (start_minute BETWEEN 0 AND 1435 AND start_minute % 5 = 0),
  end_minute int NOT NULL CHECK (end_minute BETWEEN 5 AND 1440 AND end_minute % 5 = 0),
  CHECK (end_minute > start_minute),
  CONSTRAINT sbk_hours_key UNIQUE (staff_id, weekday, start_minute)
);

-- Time off of one person. Its cells keep the person busy; all or nothing.
CREATE TABLE sbk_time_off (
  id bigserial PRIMARY KEY,
  staff_id bigint NOT NULL REFERENCES sbk_staff (id),
  starts_at timestamptz NOT NULL,
  ends_at timestamptz NOT NULL,
  note text NOT NULL DEFAULT '' CHECK (length(note) <= 200),
  cells_wanted int NOT NULL DEFAULT 0,
  cells_taken int NOT NULL DEFAULT 0,
  created_by text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (ends_at > starts_at),
  CONSTRAINT sbk_time_off_all_cells CHECK (cells_taken = cells_wanted)
);
CREATE INDEX sbk_time_off_staff_id_idx ON sbk_time_off (staff_id, starts_at);

-- A room or a chair (shown as Rooms in the admin page).
CREATE TABLE sbk_resources (
  id bigserial PRIMARY KEY,
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
  kind text NOT NULL DEFAULT '' CHECK (length(kind) <= 60),
  sort int NOT NULL DEFAULT 0,
  active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT sbk_resources_name_key UNIQUE (name)
);

-- Services mirror the owner's service entries (service_id = entry id, no FK).
-- The first block is rewritten by the entry sync; the rest are the owner's rules.
CREATE TABLE sbk_services (
  service_id text PRIMARY KEY CHECK (service_id ~ '^[A-Za-z0-9_-]{1,64}$'),
  slug text NOT NULL DEFAULT '',
  name text NOT NULL DEFAULT '',
  duration_minutes int NOT NULL DEFAULT 60 CHECK (duration_minutes BETWEEN 5 AND 600 AND duration_minutes % 5 = 0),
  price_from_cents bigint CHECK (price_from_cents >= 0),
  sort int NOT NULL DEFAULT 0,
  active boolean NOT NULL DEFAULT true,
  payment_mode text NOT NULL DEFAULT 'none' CHECK (payment_mode IN ('none', 'deposit', 'card')),
  deposit_percent int CHECK (deposit_percent BETWEEN 0 AND 100),
  deposit_cents bigint CHECK (deposit_cents >= 0),
  noshow_fee_cents bigint CHECK (noshow_fee_cents >= 0),
  buffer_after_minutes int NOT NULL DEFAULT 0 CHECK (buffer_after_minutes BETWEEN 0 AND 240 AND buffer_after_minutes % 5 = 0),
  bookable_online boolean NOT NULL DEFAULT true,
  requires_service_id text CHECK (requires_service_id <> service_id),
  requires_lead_hours int CHECK (requires_lead_hours BETWEEN 0 AND 720),
  requires_valid_days int CHECK (requires_valid_days BETWEEN 1 AND 730),
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- Who does a service. A row means the person does it; NULL duration or price
-- means the entry's value.
CREATE TABLE sbk_staff_services (
  staff_id bigint NOT NULL REFERENCES sbk_staff (id),
  service_id text NOT NULL REFERENCES sbk_services (service_id),
  duration_minutes int CHECK (duration_minutes BETWEEN 5 AND 600 AND duration_minutes % 5 = 0),
  price_cents bigint CHECK (price_cents >= 0),
  PRIMARY KEY (staff_id, service_id)
);

-- Rooms a service can use: the visit needs one free resource of the list.
CREATE TABLE sbk_service_resources (
  service_id text NOT NULL REFERENCES sbk_services (service_id),
  resource_id bigint NOT NULL REFERENCES sbk_resources (id),
  PRIMARY KEY (service_id, resource_id)
);

-- Clients. Notes and test records come with later migrations.
CREATE TABLE sbk_clients (
  id bigserial PRIMARY KEY,
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  email text NOT NULL DEFAULT '' CHECK (length(email) <= 254),
  phone text NOT NULL DEFAULT '' CHECK (length(phone) <= 40),
  marketing_opt_in boolean NOT NULL DEFAULT false,
  no_show_count int NOT NULL DEFAULT 0,
  last_visit_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sbk_clients_email_idx ON sbk_clients (lower(email)) WHERE email <> '';

-- A booking. cells_taken = cells_wanted is the all-or-nothing check of the
-- statement that creates it.
CREATE TABLE sbk_bookings (
  id bigserial PRIMARY KEY,
  ref text NOT NULL CHECK (length(ref) BETWEEN 8 AND 16),
  client_id bigint REFERENCES sbk_clients (id),
  staff_id bigint REFERENCES sbk_staff (id),
  status text NOT NULL DEFAULT 'confirmed' CHECK (status IN ('held', 'confirmed', 'arrived', 'done', 'no_show', 'cancelled', 'expired')),
  starts_at timestamptz NOT NULL,
  ends_at timestamptz NOT NULL,
  source text NOT NULL CHECK (source IN ('online', 'phone', 'desk')),
  payment_mode text NOT NULL DEFAULT 'none' CHECK (payment_mode IN ('none', 'deposit', 'card')),
  deposit_cents bigint NOT NULL DEFAULT 0 CHECK (deposit_cents >= 0),
  paid_cents bigint NOT NULL DEFAULT 0 CHECK (paid_cents >= 0),
  parent_booking_id bigint REFERENCES sbk_bookings (id),
  cells_wanted int NOT NULL DEFAULT 0,
  cells_taken int NOT NULL DEFAULT 0,
  total_cents bigint NOT NULL DEFAULT 0 CHECK (total_cents >= 0),
  currency text NOT NULL DEFAULT 'EUR' CHECK (length(currency) = 3),
  created_by text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  cancelled_at timestamptz,
  CHECK (ends_at > starts_at),
  CONSTRAINT sbk_bookings_ref_key UNIQUE (ref),
  CONSTRAINT sbk_bookings_all_cells CHECK (cells_taken = cells_wanted)
);
CREATE INDEX sbk_bookings_starts_at_idx ON sbk_bookings (starts_at);
CREATE INDEX sbk_bookings_client_id_idx ON sbk_bookings (client_id);
CREATE INDEX sbk_bookings_staff_id_idx ON sbk_bookings (staff_id, starts_at);

-- What a booking is made of: one row per service (or test) with its own time.
CREATE TABLE sbk_booking_items (
  id bigserial PRIMARY KEY,
  booking_id bigint NOT NULL REFERENCES sbk_bookings (id) ON DELETE CASCADE,
  position smallint NOT NULL CHECK (position >= 1),
  kind text NOT NULL DEFAULT 'service' CHECK (kind IN ('service', 'test')),
  service_id text NOT NULL REFERENCES sbk_services (service_id),
  staff_id bigint NOT NULL REFERENCES sbk_staff (id),
  resource_id bigint REFERENCES sbk_resources (id),
  starts_at timestamptz NOT NULL,
  ends_at timestamptz NOT NULL,
  duration_minutes int NOT NULL CHECK (duration_minutes % 5 = 0),
  buffer_after_minutes int NOT NULL DEFAULT 0 CHECK (buffer_after_minutes % 5 = 0),
  price_cents bigint NOT NULL DEFAULT 0 CHECK (price_cents >= 0),
  CHECK (ends_at > starts_at),
  UNIQUE (booking_id, position)
);
CREATE INDEX sbk_booking_items_staff_id_idx ON sbk_booking_items (staff_id, starts_at);

-- One row per taken 5-minute cell of a person or a resource. A cell is free
-- when booking_id IS NULL AND block_id IS NULL AND expires_at <= now(); every
-- writer reclaims such a cell in its own statement. Time-off cells keep
-- expires_at NULL, so they are never free. No FKs: the parents are written in
-- the same statement.
CREATE TABLE sbk_cells (
  owner_kind text NOT NULL CHECK (owner_kind IN ('staff', 'resource')),
  owner_id bigint NOT NULL,
  cell_start timestamptz NOT NULL CHECK (extract(epoch FROM cell_start)::bigint % 300 = 0),
  hold_id bigint,
  booking_id bigint,
  block_id bigint,
  time_off_id bigint,
  expires_at timestamptz,
  CONSTRAINT sbk_cells_has_ref CHECK (num_nonnulls(booking_id, hold_id, block_id, time_off_id) >= 1),
  CONSTRAINT sbk_cells_owner_cell UNIQUE (owner_kind, owner_id, cell_start)
);
CREATE INDEX sbk_cells_booking_id_idx ON sbk_cells (booking_id);
CREATE INDEX sbk_cells_hold_id_idx ON sbk_cells (hold_id);
CREATE INDEX sbk_cells_block_id_idx ON sbk_cells (block_id);
CREATE INDEX sbk_cells_time_off_id_idx ON sbk_cells (time_off_id);

-- A hold keeps the cells of a chosen time until expires_at. The online booking
-- writes it; maintain releases the lapsed ones.
CREATE TABLE sbk_holds (
  id bigserial PRIMARY KEY,
  token_hash text NOT NULL,
  items jsonb NOT NULL DEFAULT '[]',
  staff_id bigint,
  starts_at timestamptz NOT NULL,
  expires_at timestamptz NOT NULL,
  voucher_checks int NOT NULL DEFAULT 0,
  cells_wanted int NOT NULL DEFAULT 0,
  cells_taken int NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT sbk_holds_token_hash_key UNIQUE (token_hash),
  CONSTRAINT sbk_holds_all_cells CHECK (cells_taken = cells_wanted)
);
CREATE INDEX sbk_holds_expires_at_idx ON sbk_holds (expires_at);

-- Owner blocks: one person or one resource is busy for a stretch of one day.
CREATE TABLE sbk_blocks (
  id bigserial PRIMARY KEY,
  owner_kind text NOT NULL CHECK (owner_kind IN ('staff', 'resource')),
  owner_id bigint NOT NULL,
  starts_at timestamptz NOT NULL,
  ends_at timestamptz NOT NULL,
  note text NOT NULL DEFAULT '' CHECK (length(note) <= 200),
  cells_wanted int NOT NULL DEFAULT 0,
  cells_taken int NOT NULL DEFAULT 0,
  created_by text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (ends_at > starts_at),
  CONSTRAINT sbk_blocks_all_cells CHECK (cells_taken = cells_wanted)
);
CREATE INDEX sbk_blocks_owner_idx ON sbk_blocks (owner_kind, owner_id, starts_at);

-- Emails waiting to be sent. Nothing writes it in this version.
CREATE TABLE sbk_mail_queue (
  id bigserial PRIMARY KEY,
  kind text NOT NULL CHECK (length(kind) BETWEEN 1 AND 40),
  ref text NOT NULL,
  to_email text NOT NULL CHECK (length(to_email) <= 254),
  send_after timestamptz NOT NULL DEFAULT now(),
  sent_at timestamptz,
  attempts int NOT NULL DEFAULT 0
);
CREATE INDEX sbk_mail_queue_send_after_idx ON sbk_mail_queue (send_after);

-- Who did what for a client or a booking. No FKs: the history outlives the rows.
CREATE TABLE sbk_audit (
  id bigserial PRIMARY KEY,
  actor_role text NOT NULL CHECK (length(actor_role) BETWEEN 1 AND 20),
  action text NOT NULL CHECK (length(action) BETWEEN 1 AND 60),
  booking_id bigint,
  client_id bigint,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sbk_audit_created_at_idx ON sbk_audit (created_at);

-- +goose Up
-- One row per gallery. The owner's client name, email and message live here only. Kept until the owner deletes the gallery.
CREATE TABLE cg_galleries (
  id bigserial PRIMARY KEY,
  code text NOT NULL UNIQUE CHECK (code ~ '^[a-z0-9]{10}$'),
  entry_id text UNIQUE,
  entry_url text CHECK (entry_url IS NULL OR length(entry_url) <= 2048),
  title text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  client_name text NOT NULL DEFAULT '' CHECK (length(client_name) <= 200),
  client_email text NOT NULL DEFAULT '' CHECK (length(client_email) <= 254),
  gallery_date date,
  access text NOT NULL CHECK (access IN ('password','email','both','link')),
  password_hash text,
  password_version int NOT NULL DEFAULT 1,
  downloads text NOT NULL DEFAULT 'all' CHECK (downloads IN ('all','favourites','none')),
  pin_hash text,
  pick_limit int NOT NULL DEFAULT 0 CHECK (pick_limit BETWEEN 0 AND 10000),
  closes_on date,
  closed_at timestamptz,
  invited_at timestamptz,
  picks_open boolean NOT NULL DEFAULT true,
  cover_media_id text,
  message text NOT NULL DEFAULT '' CHECK (length(message) <= 2000),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- The private media folders shown as sets. One folder belongs to one gallery. Kept with the gallery.
CREATE TABLE cg_sets (
  id bigserial PRIMARY KEY,
  gallery_id bigint NOT NULL REFERENCES cg_galleries (id) ON DELETE CASCADE,
  folder text NOT NULL CHECK (length(folder) BETWEEN 1 AND 61),
  folder_key text NOT NULL UNIQUE,
  set_key text NOT NULL CHECK (set_key ~ '^[a-z0-9-]{1,61}$'),
  label text NOT NULL,
  position int NOT NULL,
  file_count int NOT NULL DEFAULT 0,
  UNIQUE (gallery_id, set_key),
  UNIQUE (gallery_id, position)
);
CREATE INDEX cg_sets_gallery_id_idx ON cg_sets (gallery_id);

-- Files of each set in display order (images only, by file name), refreshed when the gallery is saved. Kept with the gallery.
CREATE TABLE cg_files (
  gallery_id bigint NOT NULL REFERENCES cg_galleries (id) ON DELETE CASCADE,
  set_id bigint NOT NULL REFERENCES cg_sets (id) ON DELETE CASCADE,
  pos int NOT NULL CHECK (pos >= 0),
  media_id text NOT NULL,
  filename text NOT NULL CHECK (length(filename) <= 255),
  PRIMARY KEY (set_id, pos),
  UNIQUE (set_id, media_id)
);
CREATE INDEX cg_files_gallery_id_idx ON cg_files (gallery_id);

-- Visitors who entered a gallery. The email is kept only for email doors. Deleted after the retention period or on request.
CREATE TABLE cg_visitors (
  id bigserial PRIMARY KEY,
  gallery_id bigint NOT NULL REFERENCES cg_galleries (id) ON DELETE CASCADE,
  email text,
  first_seen timestamptz NOT NULL DEFAULT now(),
  last_seen timestamptz NOT NULL DEFAULT now(),
  unsubscribed_at timestamptz,
  unsub_token_hash text UNIQUE,
  -- pick_count is the visitor's list size; pick_cap is the limit applied at the last pick (0 = none); the CHECK keeps concurrent picks inside the limit.
  pick_count int NOT NULL DEFAULT 0,
  pick_cap int NOT NULL DEFAULT 0,
  CONSTRAINT cg_visitors_pick_cap CHECK (pick_count >= 0 AND (pick_cap = 0 OR pick_count <= pick_cap)),
  UNIQUE (gallery_id, email)
);
CREATE INDEX cg_visitors_gallery_id_idx ON cg_visitors (gallery_id);

-- Door sessions. Only a hash of the cookie token is stored. Deleted when they expire.
CREATE TABLE cg_sessions (
  id bigserial PRIMARY KEY,
  token_hash text NOT NULL,
  gallery_id bigint NOT NULL REFERENCES cg_galleries (id) ON DELETE CASCADE,
  visitor_id bigint REFERENCES cg_visitors (id) ON DELETE CASCADE,
  preview boolean NOT NULL DEFAULT false,
  password_version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  UNIQUE (token_hash, gallery_id)
);
CREATE INDEX cg_sessions_expires_at_idx ON cg_sessions (expires_at);

-- Files a visitor picked. Deleted with the visitor data after the retention period.
CREATE TABLE cg_picks (
  gallery_id bigint NOT NULL REFERENCES cg_galleries (id) ON DELETE CASCADE,
  visitor_id bigint NOT NULL REFERENCES cg_visitors (id) ON DELETE CASCADE,
  media_id text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (visitor_id, media_id)
);
CREATE INDEX cg_picks_gallery_id_idx ON cg_picks (gallery_id);

-- Notes a visitor wrote on a file. Deleted with the visitor data after the retention period.
CREATE TABLE cg_notes (
  gallery_id bigint NOT NULL REFERENCES cg_galleries (id) ON DELETE CASCADE,
  visitor_id bigint NOT NULL REFERENCES cg_visitors (id) ON DELETE CASCADE,
  media_id text NOT NULL,
  body text NOT NULL CHECK (length(body) BETWEEN 1 AND 500),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (visitor_id, media_id)
);
CREATE INDEX cg_notes_gallery_id_idx ON cg_notes (gallery_id);

-- Each time a visitor sent their picks, with the optional message. Deleted with the visitor data after the retention period.
CREATE TABLE cg_sends (
  id bigserial PRIMARY KEY,
  gallery_id bigint NOT NULL REFERENCES cg_galleries (id) ON DELETE CASCADE,
  visitor_id bigint NOT NULL REFERENCES cg_visitors (id) ON DELETE CASCADE,
  pick_count int NOT NULL,
  message text NOT NULL DEFAULT '' CHECK (length(message) <= 2000),
  sent_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cg_sends_gallery_id_idx ON cg_sends (gallery_id);

-- Days a visitor entered or downloaded, one row per visitor and UTC day, for the owner's activity view. Deleted with the visitor data after the retention period.
CREATE TABLE cg_visits (
  gallery_id bigint NOT NULL REFERENCES cg_galleries (id) ON DELETE CASCADE,
  visitor_id bigint NOT NULL REFERENCES cg_visitors (id) ON DELETE CASCADE,
  day date NOT NULL,
  PRIMARY KEY (visitor_id, day)
);
CREATE INDEX cg_visits_gallery_id_day_idx ON cg_visits (gallery_id, day);

-- Download log used for the daily ZIP limit and the owner's activity view. Deleted after the retention period.
CREATE TABLE cg_downloads (
  id bigserial PRIMARY KEY,
  gallery_id bigint NOT NULL REFERENCES cg_galleries (id) ON DELETE CASCADE,
  visitor_id bigint REFERENCES cg_visitors (id) ON DELETE CASCADE,
  media_id text,
  bundle boolean NOT NULL DEFAULT false,
  what text NOT NULL DEFAULT 'file' CHECK (what IN ('file','favourites','all','set')),
  set_key text CHECK (set_key IS NULL OR set_key ~ '^[a-z0-9-]{1,61}$'),
  size text NOT NULL CHECK (size IN ('thumbnail','medium','large','original')),
  bytes bigint NOT NULL DEFAULT 0,
  at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cg_downloads_gallery_id_at_idx ON cg_downloads (gallery_id, at);
CREATE INDEX cg_downloads_visitor_id_at_idx ON cg_downloads (visitor_id, at);

-- Mail log for the hourly limit and duplicate guard. Holds a hash of the address, never the address. Kept 90 days.
CREATE TABLE cg_mail_log (
  id bigserial PRIMARY KEY,
  gallery_id bigint REFERENCES cg_galleries (id) ON DELETE CASCADE,
  visitor_id bigint REFERENCES cg_visitors (id) ON DELETE CASCADE,
  kind text NOT NULL CHECK (kind IN ('invite','picks_sent_owner','picks_sent_client','reminder','closed','find_links')),
  recipient_hash text NOT NULL,
  reminder_days int,
  closes_on date,
  sent_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cg_mail_log_sent_at_idx ON cg_mail_log (sent_at);
CREATE INDEX cg_mail_log_recipient_hash_sent_at_idx ON cg_mail_log (recipient_hash, sent_at);
CREATE UNIQUE INDEX cg_mail_log_reminder_once_idx ON cg_mail_log (gallery_id, recipient_hash, reminder_days, closes_on) WHERE kind = 'reminder';

-- Find mail limit: one row per address hash, so one atomic upsert decides who sends. Holds a hash, never the address. Purged after 1 hour.
CREATE TABLE cg_find_limits (
  recipient_hash text PRIMARY KEY,
  sent_at timestamptz NOT NULL DEFAULT now()
);

-- Failed door attempts per gallery and per client key, for the lockout window. Deleted when the window ends.
CREATE TABLE cg_door_fails (
  gallery_id bigint NOT NULL REFERENCES cg_galleries (id) ON DELETE CASCADE,
  scope text NOT NULL,
  kind text NOT NULL CHECK (kind IN ('password','pin')),
  fails int NOT NULL DEFAULT 0,
  window_start timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (gallery_id, scope, kind)
);

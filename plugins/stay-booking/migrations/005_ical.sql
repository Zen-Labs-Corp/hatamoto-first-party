-- +goose Up
-- iCal channels: one feed per room type and channel. url is a secret: no route returns it.
CREATE TABLE stay_ical_feeds (
  id bigserial PRIMARY KEY,
  room_type_id text NOT NULL REFERENCES stay_room_types (id),
  channel text NOT NULL CHECK (channel IN ('booking', 'airbnb', 'expedia', 'vrbo', 'google', 'other')),
  url text NOT NULL CHECK (length(url) BETWEEN 9 AND 2048),
  url_host text NOT NULL CHECK (length(url_host) <= 253),
  url_tail text NOT NULL CHECK (length(url_tail) <= 8),
  last_ok_at timestamptz,
  last_error text CHECK (last_error IS NULL OR length(last_error) <= 200),
  last_count int NOT NULL DEFAULT 0,
  next_due timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (room_type_id, channel)
);
CREATE INDEX stay_ical_feeds_due_idx ON stay_ical_feeds (next_due);

-- One reservation read from a feed. Nights are [check_in, check_out).
CREATE TABLE stay_ical_events (
  id bigserial PRIMARY KEY,
  feed_id bigint NOT NULL REFERENCES stay_ical_feeds (id) ON DELETE CASCADE,
  uid text NOT NULL CHECK (length(uid) BETWEEN 1 AND 512),
  summary text NOT NULL DEFAULT '' CHECK (length(summary) <= 200),
  check_in date NOT NULL,
  check_out date NOT NULL,
  seen_at timestamptz NOT NULL DEFAULT now(),
  CHECK (check_out > check_in),
  UNIQUE (feed_id, uid)
);

-- Imported nights have no hold and no booking and expires_at = 'infinity' (written by
-- the import), so the live-night rule (booking_id IS NOT NULL OR expires_at > now())
-- counts them and no hold takes them over.
ALTER TABLE stay_nights ADD COLUMN source text NOT NULL DEFAULT 'direct' CHECK (source IN ('direct', 'ical'));
ALTER TABLE stay_nights ADD COLUMN ical_event_id bigint REFERENCES stay_ical_events (id) ON DELETE CASCADE;
ALTER TABLE stay_nights ADD CONSTRAINT stay_nights_ical_source CHECK ((source = 'ical') = (ical_event_id IS NOT NULL));
ALTER TABLE stay_nights ADD CONSTRAINT stay_nights_ical_alone CHECK (ical_event_id IS NULL OR (hold_id IS NULL AND booking_id IS NULL));
ALTER TABLE stay_nights DROP CONSTRAINT stay_nights_check;
ALTER TABLE stay_nights ADD CONSTRAINT stay_nights_owner CHECK (hold_id IS NOT NULL OR booking_id IS NOT NULL OR ical_event_id IS NOT NULL);
CREATE INDEX stay_nights_ical_idx ON stay_nights (ical_event_id) WHERE ical_event_id IS NOT NULL;

-- Nights of an event that could not be placed on any unit.
CREATE TABLE stay_ical_clashes (
  event_id bigint NOT NULL REFERENCES stay_ical_events (id) ON DELETE CASCADE,
  night date NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (event_id, night)
);

-- Export link: only the SHA-256 of the token, on the room type (the room sync never touches these columns).
ALTER TABLE stay_room_types ADD COLUMN ical_token_sha256 text CHECK (ical_token_sha256 IS NULL OR ical_token_sha256 ~ '^[0-9a-f]{64}$');
ALTER TABLE stay_room_types ADD COLUMN ical_token_created_at timestamptz;

-- Staff notes on a booking. The cascade keeps the pruning of old bookings working.
CREATE TABLE stay_notes (
  id bigserial PRIMARY KEY,
  booking_id bigint NOT NULL REFERENCES stay_bookings (id) ON DELETE CASCADE,
  body text NOT NULL CHECK (length(body) BETWEEN 1 AND 2000),
  author_id text NOT NULL DEFAULT '' CHECK (length(author_id) <= 64),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX stay_notes_booking_idx ON stay_notes (booking_id, created_at DESC);

-- Owner-edited guest email texts.
CREATE TABLE stay_email_templates (
  kind text PRIMARY KEY CHECK (kind IN ('confirmation', 'cancellation', 'pre_arrival')),
  subject text NOT NULL CHECK (length(subject) BETWEEN 1 AND 200),
  body text NOT NULL CHECK (length(body) BETWEEN 1 AND 8000),
  updated_at timestamptz NOT NULL DEFAULT now()
);

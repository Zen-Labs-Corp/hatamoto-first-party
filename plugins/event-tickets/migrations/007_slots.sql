-- +goose Up
-- Timed slots. An entry with schedules gets slots; a booking takes places from one slot row in
-- the statement that checks it. Rows of 0.6 events keep slot_id NULL and their type pool.

-- Weekly pattern of times of one entry.
CREATE TABLE schedules (
    id               bigserial PRIMARY KEY,
    entity_id        text NOT NULL,
    starts_on        date NOT NULL,
    ends_on          date CHECK (ends_on IS NULL OR ends_on >= starts_on),
    weekdays         smallint[] NOT NULL CHECK (weekdays <@ ARRAY[1, 2, 3, 4, 5, 6, 7]::smallint[]), -- ISO, Monday 1
    times            jsonb NOT NULL CHECK (jsonb_typeof(times) = 'array'), -- [{"at":"HH:MM","weekdays":[6]}]
    duration_minutes int NOT NULL CHECK (duration_minutes BETWEEN 1 AND 1440),
    capacity         int NOT NULL CHECK (capacity BETWEEN 1 AND 100000),
    closed_dates     date[] NOT NULL DEFAULT '{}',
    time_zone        text NOT NULL CHECK (length(time_zone) BETWEEN 1 AND 64),
    notice_hours     int NOT NULL DEFAULT 0 CHECK (notice_hours >= 0),
    min_party        int NOT NULL DEFAULT 1 CHECK (min_party >= 1), -- tickets, not places
    max_party        int CHECK (max_party IS NULL OR (max_party BETWEEN 1 AND 100 AND max_party >= min_party)), -- NULL = 10
    min_guests       int CHECK (min_guests IS NULL OR min_guests >= 1),
    decide_hours     int CHECK (decide_hours IS NULL OR decide_hours >= 0),
    filled_until     date -- materialiser bookkeeping: slots exist up to this local date; NULL = fill again
);
CREATE INDEX schedules_entity_idx ON schedules (entity_id);
CREATE INDEX schedules_due_idx ON schedules (filled_until NULLS FIRST, id);

-- One bookable time; schedule_id NULL is a one-off time.
CREATE TABLE slots (
    id            bigserial PRIMARY KEY,
    entity_id     text NOT NULL,
    schedule_id   bigint REFERENCES schedules (id),
    starts_at     timestamptz NOT NULL,
    ends_at       timestamptz NOT NULL CHECK (ends_at > starts_at),
    capacity      int NOT NULL CHECK (capacity >= 1),
    taken         int NOT NULL DEFAULT 0 CHECK (taken >= 0 AND taken <= capacity),
    status        text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed', 'cancelled')),
    cancel_reason text,
    alerted_at    timestamptz,
    UNIQUE (entity_id, starts_at)
);
CREATE INDEX slots_schedule_idx ON slots (schedule_id) WHERE schedule_id IS NOT NULL;
CREATE INDEX slots_ends_idx ON slots (ends_at);

-- Which ticket types a time sells; no rows means all types.
CREATE TABLE slot_types (
    slot_id bigint NOT NULL REFERENCES slots (id) ON DELETE CASCADE,
    type_id bigint NOT NULL REFERENCES ticket_types (id),
    PRIMARY KEY (slot_id, type_id)
);
CREATE INDEX slot_types_type_idx ON slot_types (type_id);

ALTER TABLE ticket_types ADD COLUMN seats_each int NOT NULL DEFAULT 1 CHECK (seats_each BETWEEN 1 AND 100),
    ADD COLUMN whole_slot boolean NOT NULL DEFAULT false;

ALTER TABLE orders ADD COLUMN slot_id bigint REFERENCES slots (id),
    ADD COLUMN manage_hash text UNIQUE;
CREATE INDEX orders_slot_idx ON orders (slot_id) WHERE slot_id IS NOT NULL;

ALTER TABLE attendees ADD COLUMN slot_id bigint REFERENCES slots (id),
    ADD COLUMN places int NOT NULL DEFAULT 1 CHECK (places BETWEEN 1 AND 100000);
CREATE INDEX attendees_slot_idx ON attendees (slot_id, status) WHERE slot_id IS NOT NULL;

-- New mail kinds.
ALTER TABLE mail_queue DROP CONSTRAINT mail_queue_kind_check;
ALTER TABLE mail_queue ADD CONSTRAINT mail_queue_kind_check
    CHECK (kind IN ('confirm', 'waitlist_joined', 'waitlist_offer', 'refund', 'booking_cancelled', 'booking_moved'));
ALTER TABLE email_sends DROP CONSTRAINT email_sends_kind_check;
ALTER TABLE email_sends ADD CONSTRAINT email_sends_kind_check
    CHECK (kind IN ('changed', 'reminder', 'thanks', 'campaign', 'slot_cancelled', 'min_guests'));

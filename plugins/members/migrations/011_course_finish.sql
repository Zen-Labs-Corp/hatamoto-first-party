-- +goose Up
-- Certificates of completion. One per member and course, with a snapshot of the name, title and size at issue time.
CREATE TABLE course_certificates (
  id bigserial PRIMARY KEY,
  code text NOT NULL UNIQUE CHECK (code ~ '^[2-9A-HJ-NP-Z]{8}$'),
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  course_id bigint NOT NULL REFERENCES course_map(id),
  name text NOT NULL DEFAULT '' CHECK (char_length(name) <= 120),
  title text NOT NULL DEFAULT '' CHECK (char_length(title) <= 300),
  lessons int NOT NULL DEFAULT 0 CHECK (lessons >= 0),
  minutes int NOT NULL DEFAULT 0 CHECK (minutes >= 0),
  issued_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (member_id, course_id)
);
CREATE INDEX course_certificates_course_idx ON course_certificates (course_id);
-- Orders of members deleted before this release still hold the buyer's address and name; blank them like erase does.
-- An open order of a buyer who is not a member yet has no member_id either, and the access step needs its address, so
-- only orders that left 'open' and are over 30 days old are touched.
UPDATE course_orders SET email = '', name = '' WHERE member_id IS NULL AND status <> 'open' AND created_at < now() - interval '30 days' AND (email <> '' OR name <> '');

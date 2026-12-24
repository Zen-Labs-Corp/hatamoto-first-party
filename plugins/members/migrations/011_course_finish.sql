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
UPDATE course_orders SET email = '', name = '' WHERE member_id IS NULL;

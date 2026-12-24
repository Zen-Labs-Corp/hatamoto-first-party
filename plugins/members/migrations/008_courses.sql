-- +goose Up
-- Courses. course_map mirrors the site's course entries (kept when a course is unpublished or deleted: enrolments point at it).
-- course_enrolments says which member may read the lessons of which course. A row goes with its member.
CREATE TABLE course_map (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  entity_id text NOT NULL UNIQUE CHECK (length(entity_id) BETWEEN 1 AND 64),
  key text NOT NULL UNIQUE CHECK (length(key) <= 33 AND key ~ '^[a-z0-9]([a-z0-9]|-[a-z0-9]){0,32}$'),
  slug text NOT NULL DEFAULT '' CHECK (length(slug) <= 200), -- the course slug at first sight, kept on rename
  title text NOT NULL DEFAULT '' CHECK (length(title) <= 300),
  open boolean NOT NULL DEFAULT true,
  published boolean NOT NULL DEFAULT true,
  lessons integer NOT NULL DEFAULT 0 CHECK (lessons >= 0),
  previews integer NOT NULL DEFAULT 0 CHECK (previews >= 0),
  updated_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE course_enrolments (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  course_id bigint NOT NULL REFERENCES course_map(id),
  source text NOT NULL CHECK (source IN ('comp','free','order')),
  order_id bigint,
  starts_at timestamptz NOT NULL DEFAULT now(),
  ends_at timestamptz,
  revoked_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (member_id, course_id));
CREATE INDEX course_enrolments_course_idx ON course_enrolments (course_id);
ALTER TABLE events DROP CONSTRAINT IF EXISTS events_kind_check;
ALTER TABLE events ADD CONSTRAINT events_kind_check CHECK (kind IN ('signup','confirmed','signin','signout','prefs','saved','unsaved','export','comp','labels','enrol','complete','withdraw','refund','certificate'));
ALTER TABLE consents DROP CONSTRAINT IF EXISTS consents_how_check;
ALTER TABLE consents ADD CONSTRAINT consents_how_check CHECK (how IN ('form','admin','import','checkout','enrol'));

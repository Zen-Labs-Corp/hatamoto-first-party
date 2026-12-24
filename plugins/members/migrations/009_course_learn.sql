-- +goose Up
-- Course progress: which lessons a member marked complete. A row goes with its member.
CREATE TABLE course_progress (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  lesson text NOT NULL CHECK (length(lesson) BETWEEN 1 AND 64),
  course_id bigint NOT NULL REFERENCES course_map(id),
  completed_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (member_id, lesson));
CREATE INDEX course_progress_member_course_idx ON course_progress (member_id, course_id);
ALTER TABLE events DROP CONSTRAINT IF EXISTS events_kind_check;
ALTER TABLE events ADD CONSTRAINT events_kind_check CHECK (kind IN ('signup','confirmed','signin','signout','prefs','saved','unsaved','export','comp','labels','enrol','complete','withdraw','refund','certificate'));
ALTER TABLE consents DROP CONSTRAINT IF EXISTS consents_how_check;
ALTER TABLE consents ADD CONSTRAINT consents_how_check CHECK (how IN ('form','admin','import','checkout','enrol'));

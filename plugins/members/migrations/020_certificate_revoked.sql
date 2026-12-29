-- +goose Up
-- A certificate whose paid enrolment ended in a refund or a withdrawal is marked, not deleted: the check page says so.
ALTER TABLE course_certificates ADD COLUMN revoked_at timestamptz;

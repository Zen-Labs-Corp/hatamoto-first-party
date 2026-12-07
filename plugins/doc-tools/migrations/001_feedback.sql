-- +goose Up
-- One row per vote. No visitor data: no IP address, user agent, cookie or key.
CREATE TABLE feedback (
    id         bigserial PRIMARY KEY,
    page_path  text NOT NULL CHECK (length(page_path) BETWEEN 1 AND 512),
    vote       text NOT NULL CHECK (vote IN ('yes', 'no')),
    comment    text CHECK (comment IS NULL OR octet_length(comment) BETWEEN 1 AND 1000),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX feedback_created_at ON feedback (created_at);
CREATE INDEX feedback_page_created ON feedback (page_path, created_at);

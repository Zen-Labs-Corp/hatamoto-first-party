-- +goose Up
-- Reviews, replies, reports and review caps (contract section 21).
CREATE TABLE lst_reviews (
  id bigserial PRIMARY KEY,
  entity_id text NOT NULL,
  stars smallint NOT NULL CHECK (stars BETWEEN 1 AND 5),
  body text NOT NULL CHECK (length(body) BETWEEN 1 AND 4000),
  visit_month text NOT NULL CHECK (visit_month ~ '^[0-9]{4}-(0[1-9]|1[0-2])$'),
  public_name text NOT NULL CHECK (length(public_name) BETWEEN 1 AND 60),
  email text NOT NULL CHECK (length(email) BETWEEN 3 AND 254),
  declared boolean NOT NULL CHECK (declared),
  status text NOT NULL DEFAULT 'unconfirmed' CHECK (status IN ('unconfirmed','held','published','removed')),
  confirm_hash text UNIQUE,
  confirm_expires_at timestamptz,
  manage_hash text NOT NULL UNIQUE,
  removed_reasons text NOT NULL DEFAULT '' CHECK (length(removed_reasons) <= 2000),
  created_at timestamptz NOT NULL DEFAULT now(),
  confirmed_at timestamptz,
  published_at timestamptz,
  edited_at timestamptz,
  removed_at timestamptz
);
CREATE UNIQUE INDEX lst_reviews_one_idx ON lst_reviews (entity_id, lower(email)) WHERE status <> 'removed';
CREATE INDEX lst_reviews_entry_idx ON lst_reviews (entity_id, status, published_at DESC, id DESC);
CREATE INDEX lst_reviews_status_idx ON lst_reviews (status, created_at);
CREATE INDEX lst_reviews_email_idx ON lst_reviews (lower(email), status);
CREATE TABLE lst_review_replies (
  review_id bigint PRIMARY KEY REFERENCES lst_reviews (id) ON DELETE CASCADE,
  contributor_id bigint REFERENCES lst_contributors (id) ON DELETE SET NULL,
  body text NOT NULL CHECK (length(body) BETWEEN 1 AND 2000),
  created_at timestamptz NOT NULL DEFAULT now(),
  edited_at timestamptz
);
CREATE TABLE lst_review_reports (
  id bigserial PRIMARY KEY,
  review_id bigint NOT NULL REFERENCES lst_reviews (id) ON DELETE CASCADE,
  target text NOT NULL DEFAULT 'review' CHECK (target IN ('review','reply')),
  reporter_email text NOT NULL CHECK (length(reporter_email) BETWEEN 3 AND 254),
  from_manager boolean NOT NULL DEFAULT false,
  reason text NOT NULL CHECK (reason IN ('fake','conflict','offensive','personal_data','illegal','other')),
  details text NOT NULL DEFAULT '' CHECK (length(details) <= 1000),
  status text NOT NULL DEFAULT 'open' CHECK (status IN ('open','asked','kept','removed')),
  reasons text NOT NULL DEFAULT '' CHECK (length(reasons) <= 2000),
  decided_by text NOT NULL DEFAULT '',
  decided_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX lst_review_reports_open_idx ON lst_review_reports (review_id, target, lower(reporter_email)) WHERE status IN ('open','asked');
CREATE INDEX lst_review_reports_list_idx ON lst_review_reports (status, created_at DESC, id DESC);
CREATE TABLE lst_review_limits (
  key_hash text NOT NULL,
  kind text NOT NULL CHECK (kind IN ('addr','net','email','entry','glob','report')),
  day date NOT NULL,
  count integer NOT NULL DEFAULT 0,
  PRIMARY KEY (kind, key_hash, day)
);

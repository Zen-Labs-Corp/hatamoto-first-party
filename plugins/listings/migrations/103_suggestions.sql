-- +goose Up
-- Suggested edits and new-entry submissions (contract section 21).
CREATE TABLE lst_suggestions (
  id bigserial PRIMARY KEY,
  entity_id text NOT NULL,
  contributor_id bigint NOT NULL REFERENCES lst_contributors (id) ON DELETE CASCADE,
  fields jsonb NOT NULL CHECK (jsonb_typeof(fields) = 'object' AND octet_length(fields::text) <= 3500),
  status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'sent', 'published', 'declined')),
  created_at timestamptz NOT NULL DEFAULT now(),
  sent_at timestamptz,
  decided_at timestamptz,
  decided_by text NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX lst_suggestions_open_idx ON lst_suggestions (entity_id) WHERE status IN ('open', 'sent');
CREATE INDEX lst_suggestions_list_idx ON lst_suggestions (status, created_at DESC, id DESC);
CREATE INDEX lst_suggestions_contributor_idx ON lst_suggestions (contributor_id);
CREATE TABLE lst_submissions (
  id bigserial PRIMARY KEY,
  contributor_id bigint NOT NULL REFERENCES lst_contributors (id) ON DELETE CASCADE,
  fields jsonb NOT NULL CHECK (jsonb_typeof(fields) = 'object' AND octet_length(fields::text) <= 3500),
  name_key text NOT NULL,
  postcode_key text NOT NULL DEFAULT '',
  phone_key text NOT NULL DEFAULT '',
  duplicate_of text NOT NULL DEFAULT '',
  status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'sent', 'published', 'declined')),
  entity_id text,
  created_at timestamptz NOT NULL DEFAULT now(),
  sent_at timestamptz,
  decided_at timestamptz,
  decided_by text NOT NULL DEFAULT ''
);
CREATE INDEX lst_submissions_list_idx ON lst_submissions (status, created_at DESC, id DESC);
CREATE INDEX lst_submissions_match_idx ON lst_submissions (name_key, postcode_key) WHERE status IN ('open', 'sent');
CREATE INDEX lst_submissions_phone_idx ON lst_submissions (phone_key) WHERE status IN ('open', 'sent') AND phone_key <> '';
CREATE INDEX lst_submissions_contributor_idx ON lst_submissions (contributor_id);
ALTER TABLE lst_claims DROP CONSTRAINT lst_claims_method_check;
ALTER TABLE lst_claims ADD CONSTRAINT lst_claims_method_check CHECK (method IN ('listed_code', 'domain_code', 'manual', 'submission'));

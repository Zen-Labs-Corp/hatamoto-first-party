-- +goose Up
-- Contributors, sign-in links, sessions and claims (contract section 9).
CREATE TABLE lst_contributors (
  id bigserial PRIMARY KEY,
  email text NOT NULL CHECK (length(email) BETWEEN 3 AND 254),
  email_hash text NOT NULL UNIQUE,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_signin_at timestamptz
);
CREATE TABLE lst_signin_tokens (
  token_hash text PRIMARY KEY,
  email text NOT NULL CHECK (length(email) BETWEEN 3 AND 254),
  email_hash text NOT NULL,
  back text NOT NULL CHECK (length(back) <= 512),
  expires_at timestamptz NOT NULL,
  used_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX lst_signin_tokens_email_idx ON lst_signin_tokens (email_hash, created_at);
CREATE INDEX lst_signin_tokens_expires_idx ON lst_signin_tokens (expires_at);
CREATE TABLE lst_sessions (
  sid_hash text PRIMARY KEY,
  contributor_id bigint NOT NULL REFERENCES lst_contributors (id) ON DELETE CASCADE,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_seen_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL
);
CREATE INDEX lst_sessions_contributor_idx ON lst_sessions (contributor_id);
CREATE INDEX lst_sessions_expires_idx ON lst_sessions (expires_at);
CREATE TABLE lst_claims (
  id bigserial PRIMARY KEY,
  entity_id text NOT NULL,
  contributor_id bigint NOT NULL REFERENCES lst_contributors (id) ON DELETE CASCADE,
  method text NOT NULL CHECK (method IN ('listed_code', 'domain_code', 'manual')),
  status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'waiting', 'approved', 'rejected', 'revoked')),
  slot smallint CHECK (slot BETWEEN 1 AND 10),
  attempts integer NOT NULL DEFAULT 0,
  locked_until timestamptz,
  codes_sent integer NOT NULL DEFAULT 0,
  last_code_at timestamptz,
  decided_by text NOT NULL DEFAULT '',
  decided_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK ((status = 'approved') = (slot IS NOT NULL))
);
CREATE UNIQUE INDEX lst_claims_active_idx ON lst_claims (contributor_id, entity_id) WHERE status IN ('pending', 'waiting', 'approved');
CREATE UNIQUE INDEX lst_claims_slot_idx ON lst_claims (entity_id, slot) WHERE slot IS NOT NULL;
CREATE INDEX lst_claims_entity_idx ON lst_claims (entity_id, status);
CREATE INDEX lst_claims_list_idx ON lst_claims (status, created_at DESC, id DESC);
CREATE TABLE lst_claim_codes (
  claim_id bigint PRIMARY KEY REFERENCES lst_claims (id) ON DELETE CASCADE,
  code_hash text NOT NULL,
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE lst_claim_notes (
  claim_id bigint PRIMARY KEY REFERENCES lst_claims (id) ON DELETE CASCADE,
  note text NOT NULL CHECK (length(note) BETWEEN 1 AND 1000),
  created_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE lst_enquiries DROP CONSTRAINT lst_enquiries_routed_check;
ALTER TABLE lst_enquiries ADD CONSTRAINT lst_enquiries_routed_check CHECK (routed IN ('', 'contact', 'owner', 'none', 'contributors'));

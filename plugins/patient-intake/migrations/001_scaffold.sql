-- +goose Up
-- Small key/value store of the plugin. Values are sealed: the person key, and
-- later the link keys.
CREATE TABLE pti_meta (
  key text PRIMARY KEY CHECK (length(key) BETWEEN 1 AND 40),
  value text NOT NULL CHECK (length(value) <= 4096),
  rotated_at timestamptz NOT NULL DEFAULT now()
);

-- A form. status is draft until the first publish; current_version is the
-- latest published version (0 = never published). A starter is a shipped form:
-- it is copied, never published. A live form always has a retention period.
CREATE TABLE pti_forms (
  id bigserial PRIMARY KEY,
  slug text NOT NULL CHECK (length(slug) BETWEEN 1 AND 60),
  title text NOT NULL CHECK (length(title) BETWEEN 1 AND 120),
  status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'live', 'archived')),
  starter boolean NOT NULL DEFAULT false,
  retention_months int CHECK (retention_months BETWEEN 1 AND 600),
  valid_months int NOT NULL DEFAULT 12 CHECK (valid_months BETWEEN 1 AND 60),
  short_form boolean NOT NULL DEFAULT false,
  site_start boolean NOT NULL DEFAULT false,
  current_version int NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT pti_forms_slug_key UNIQUE (slug),
  CHECK (NOT (starter AND status = 'live')),
  CHECK (status <> 'live' OR retention_months IS NOT NULL)
);

-- The definitions of a form. A row with published_at set is frozen; the row
-- with published_at NULL is the draft (at most one per form).
CREATE TABLE pti_form_versions (
  form bigint NOT NULL REFERENCES pti_forms (id) ON DELETE CASCADE,
  version int NOT NULL CHECK (version >= 1),
  definition jsonb NOT NULL CHECK (octet_length(definition::text) <= 262144),
  published_at timestamptz,
  "by" text NOT NULL DEFAULT '' CHECK (length("by") <= 64),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (form, version)
);
CREATE UNIQUE INDEX pti_form_versions_draft_idx ON pti_form_versions (form) WHERE published_at IS NULL;

-- Consent texts, one row per version; an edit adds a version.
CREATE TABLE pti_consent_texts (
  key text NOT NULL CHECK (length(key) BETWEEN 1 AND 40),
  version int NOT NULL CHECK (version >= 1),
  title text NOT NULL CHECK (length(title) BETWEEN 1 AND 120),
  body text NOT NULL CHECK (length(body) BETWEEN 1 AND 20000),
  created_at timestamptz NOT NULL DEFAULT now(),
  "by" text NOT NULL DEFAULT '' CHECK (length("by") <= 64),
  PRIMARY KEY (key, version)
);

-- A person who fills in forms. email_key and birth_key are keyed hashes, never
-- the plain values.
CREATE TABLE pti_people (
  id bigserial PRIMARY KEY,
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  email text NOT NULL DEFAULT '' CHECK (length(email) <= 254),
  email_key text NOT NULL DEFAULT '',
  birth_key text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  last_seen_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pti_people_email_key_idx ON pti_people (email_key);

-- One filled-in form. Answers live in pti_response_steps, sealed.
CREATE TABLE pti_responses (
  id bigserial PRIMARY KEY,
  person bigint NOT NULL REFERENCES pti_people (id),
  form bigint NOT NULL REFERENCES pti_forms (id),
  form_version int NOT NULL,
  kind text NOT NULL CHECK (kind IN ('full', 'unchanged')),
  status text NOT NULL CHECK (status IN ('started', 'done', 'reviewed')),
  booking_ref text NOT NULL DEFAULT '',
  appointment_at timestamptz,
  staff_name text NOT NULL DEFAULT '',
  flags int NOT NULL DEFAULT 0,
  source text NOT NULL CHECK (source IN ('booking', 'sent', 'site')),
  created_at timestamptz NOT NULL DEFAULT now(),
  submitted_at timestamptz,
  reviewed_by text,
  reviewed_at timestamptz,
  draft_until timestamptz,
  keep_until timestamptz
);
CREATE UNIQUE INDEX pti_responses_booking_idx ON pti_responses (booking_ref, form) WHERE booking_ref <> '';

-- The sealed answers of one step of a response.
CREATE TABLE pti_response_steps (
  response bigint NOT NULL REFERENCES pti_responses (id) ON DELETE CASCADE,
  step int NOT NULL,
  sealed text NOT NULL CHECK (length(sealed) <= 100000),
  saved_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (response, step)
);

-- The consents signed with a response: which text version, who signed.
CREATE TABLE pti_consents (
  response bigint NOT NULL REFERENCES pti_responses (id) ON DELETE CASCADE,
  person bigint NOT NULL,
  text_key text NOT NULL,
  version int NOT NULL,
  typed_name text NOT NULL CHECK (length(typed_name) <= 200),
  signer text NOT NULL CHECK (signer IN ('self', 'guardian')),
  guardian_name text NOT NULL DEFAULT '' CHECK (length(guardian_name) <= 200),
  signed_at timestamptz NOT NULL DEFAULT now(),
  marketing boolean NOT NULL DEFAULT false,
  PRIMARY KEY (response, text_key)
);

-- Links to a response, stored as the sha256 of the token.
CREATE TABLE pti_links (
  id bigserial PRIMARY KEY,
  token_hash text NOT NULL CHECK (length(token_hash) = 64),
  response bigint NOT NULL REFERENCES pti_responses (id) ON DELETE CASCADE,
  kind text NOT NULL CHECK (kind IN ('booking', 'sent', 'site')),
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT pti_links_token_hash_key UNIQUE (token_hash)
);

-- Site users who may read answers.
CREATE TABLE pti_readers (
  user_id text PRIMARY KEY,
  added_by text NOT NULL DEFAULT '',
  added_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE pti_access_requests (
  user_id text PRIMARY KEY,
  requested_at timestamptz NOT NULL DEFAULT now()
);

-- Who opened what. No foreign keys: the history outlives the rows it names.
CREATE TABLE pti_access_log (
  id bigserial PRIMARY KEY,
  user_id text NOT NULL,
  response_id bigint,
  person_id bigint,
  action text NOT NULL CHECK (action IN ('open', 'print', 'review', 'export', 'erase')),
  at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pti_access_log_at_idx ON pti_access_log (at);

-- Mail waiting to go out. A body never holds answers.
CREATE TABLE pti_mail_queue (
  id bigserial PRIMARY KEY,
  kind text NOT NULL CHECK (kind IN ('receipt', 'staff_notice', 'form_link', 'access_request')),
  "to" text NOT NULL CHECK (length("to") <= 254),
  subject text NOT NULL CHECK (length(subject) BETWEEN 1 AND 200),
  body text NOT NULL CHECK (length(body) <= 20000),
  attempts int NOT NULL DEFAULT 0,
  next_at timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Up
-- Responses to posted entries: ids, stage and the submitter's note only; applicant data stays in the core submission.
ALTER TABLE lst_enquiries DROP CONSTRAINT lst_enquiries_routed_check;
ALTER TABLE lst_enquiries ADD CONSTRAINT lst_enquiries_routed_check CHECK (routed IN ('', 'contact', 'owner', 'none', 'contributors', 'submitter'));
CREATE TABLE lst_responses (
  enquiry_id bigint PRIMARY KEY REFERENCES lst_enquiries (id) ON DELETE CASCADE,
  entity_id text NOT NULL CHECK (length(entity_id) BETWEEN 1 AND 64),
  contributor_id bigint REFERENCES lst_contributors (id) ON DELETE SET NULL,
  stage text NOT NULL DEFAULT '' CHECK (stage ~ '^([a-z][a-z0-9_]{0,31})?$'),
  note text NOT NULL DEFAULT '' CHECK (length(note) <= 1000),
  file_field text NOT NULL DEFAULT '' CHECK (file_field ~ '^([a-z][a-z0-9_]{0,63})?$'),
  notify_mail text NOT NULL DEFAULT '' CHECK (notify_mail IN ('', 'sent', 'unavailable', 'rate_limited', 'failed', 'none')),
  notified_at timestamptz,
  decline_mail text NOT NULL DEFAULT '' CHECK (decline_mail IN ('', 'sent', 'unavailable', 'rate_limited', 'failed', 'none')),
  declined_at timestamptz,
  received_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX lst_responses_entity_idx ON lst_responses (entity_id, received_at DESC, enquiry_id DESC);
CREATE INDEX lst_responses_pending_idx ON lst_responses (contributor_id, received_at) WHERE notified_at IS NULL;
CREATE TABLE lst_out_clicks (
  entity_id text NOT NULL CHECK (length(entity_id) BETWEEN 1 AND 64),
  day date NOT NULL,
  count integer NOT NULL DEFAULT 0 CHECK (count >= 0),
  PRIMARY KEY (entity_id, day));
CREATE TABLE lst_digest_prefs (
  contributor_id bigint PRIMARY KEY REFERENCES lst_contributors (id) ON DELETE CASCADE,
  mode text NOT NULL CHECK (mode IN ('instant', 'daily')),
  hour smallint NOT NULL DEFAULT 8 CHECK (hour BETWEEN 0 AND 23),
  last_sent_at timestamptz,
  updated_at timestamptz NOT NULL DEFAULT now());

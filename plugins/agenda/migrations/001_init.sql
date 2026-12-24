-- +goose Up

-- Index of the published session entries; rebuilt by the index cron, no personal data.
CREATE TABLE idx_sessions (
    entry_id    text PRIMARY KEY,
    slug        text NOT NULL DEFAULT '',
    title       text NOT NULL DEFAULT '',
    url         text NOT NULL DEFAULT '',
    day         date,
    start_min   integer,
    end_min     integer,
    room        text NOT NULL DEFAULT '',
    track       text NOT NULL DEFAULT '',
    format      text NOT NULL DEFAULT '',
    level       text NOT NULL DEFAULT '',
    kind        text NOT NULL DEFAULT 'session' CHECK (kind IN ('session', 'break')),
    speaker_ids text[] NOT NULL DEFAULT '{}',
    updated_at  timestamptz NOT NULL DEFAULT now(),
    locale      text NOT NULL DEFAULT ''
);
CREATE INDEX idx_sessions_day_idx ON idx_sessions (day, start_min);

-- Index of the published speaker entries; rebuilt by the index cron.
CREATE TABLE idx_speakers (
    entry_id   text PRIMARY KEY,
    slug       text NOT NULL DEFAULT '',
    name       text NOT NULL DEFAULT '',
    url        text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- One row per speaker email. Erased speaker_retention_months after last_talk_on:
-- the row is deleted, or while a talk is still scheduled the personal columns are nulled.
CREATE TABLE speakers_map (
    id           bigserial PRIMARY KEY,
    email        text UNIQUE,
    name         text,
    role         text,
    company      text,
    bio          text,
    links        jsonb,
    entry_id     text,
    last_talk_on date,
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- The speaker link is cleared when a speaker is erased; the proposal stays.
CREATE TABLE proposals (
    id               bigserial PRIMARY KEY,
    speaker_id       bigint REFERENCES speakers_map (id) ON DELETE SET NULL,
    title            text NOT NULL,
    abstract         text NOT NULL DEFAULT '',
    format           text NOT NULL DEFAULT '',
    level            text NOT NULL DEFAULT '',
    track            text NOT NULL DEFAULT '',
    notes            text NOT NULL DEFAULT '',
    status           text NOT NULL DEFAULT 'submitted'
        CHECK (status IN ('submitted', 'withdrawn', 'accepted', 'waitlisted', 'declined', 'confirmed', 'cancelled')),
    consent_at       timestamptz,
    answer_by        date,
    session_entry_id text,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX proposals_speaker_idx ON proposals (speaker_id);
CREATE INDEX proposals_status_idx ON proposals (status);

CREATE TABLE scores (
    proposal_id bigint NOT NULL REFERENCES proposals (id) ON DELETE CASCADE,
    reviewer    text NOT NULL,
    criterion   text NOT NULL,
    score       smallint NOT NULL CHECK (score BETWEEN 1 AND 5),
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (proposal_id, reviewer, criterion)
);

CREATE TABLE comments (
    id          bigserial PRIMARY KEY,
    proposal_id bigint NOT NULL REFERENCES proposals (id) ON DELETE CASCADE,
    author      text NOT NULL,
    body        text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX comments_proposal_idx ON comments (proposal_id);

CREATE TABLE decisions (
    proposal_id bigint PRIMARY KEY REFERENCES proposals (id) ON DELETE CASCADE,
    outcome     text NOT NULL CHECK (outcome IN ('accepted', 'waitlisted', 'declined')),
    decided_by  text NOT NULL,
    decided_at  timestamptz NOT NULL DEFAULT now(),
    answer      text CHECK (answer IN ('confirmed', 'declined')),
    answered_at timestamptz
);

-- SHA-256 of the token, never the token itself.
CREATE TABLE tokens (
    hash        bytea PRIMARY KEY,
    proposal_id bigint NOT NULL REFERENCES proposals (id) ON DELETE CASCADE,
    purpose     text NOT NULL CHECK (purpose IN ('edit', 'answer')),
    expires_at  timestamptz NOT NULL,
    used_at     timestamptz
);
CREATE INDEX tokens_expires_idx ON tokens (expires_at);
CREATE INDEX tokens_proposal_idx ON tokens (proposal_id);

-- Mails waiting to be sent; (mail, proposal_id, ref) is the retry-safe key.
CREATE TABLE outbox (
    id          bigserial PRIMARY KEY,
    mail        text NOT NULL,
    proposal_id bigint NOT NULL REFERENCES proposals (id) ON DELETE CASCADE,
    ref         text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    sent_at     timestamptz,
    tries       integer NOT NULL DEFAULT 0,
    last_error  text,
    UNIQUE (mail, proposal_id, ref)
);

# Agenda contract

Canonical names for agenda and the themes, site types and kits built on it. Later releases may
append; never rename or renumber. A part that adds a shared name adds it here in the same pull
request.

Every name here is generic: agenda serves a festival, an association's annual meeting or a talk
series. Content type slugs are settings values. The Phase/owner column names the part that ships
each item: `contract`, `new-agenda-scaffold`, `agenda-schedule`, `agenda-mine`, `agenda-cfp`,
`agenda-decisions`, `agenda-release`.

`scripts/new-plugin.sh` refuses an existing folder: the scaffold moves this file aside and back.

## 1. Plugin

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `name` | `agenda` | new-agenda-scaffold | manifest `name` |
| `description` | Agenda grid by day, room and track, personal agendas, calendar files, and a call for proposals with review and decisions for events with many sessions. | new-agenda-scaffold | at most 200 characters, exactly this text |
| `version` | `0.1.0` | agenda-release | the plugin's own semver |
| `sdk` | `^0.36` | new-agenda-scaffold | decision D2: `mail.send` accepts `private` from SDK 0.36; `plugin.json` `sdk` must match the `hatamoto.dev/sdk` version in `go.mod` (`v0.36.0`) |
| `plugin_agenda` | DB schema | new-agenda-scaffold | one schema per plugin |

## 2. Permissions

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `entities.read` | permission | new-agenda-scaffold | sessions, speakers and the main Calendar event |
| `db` | permission | new-agenda-scaffold | own tables, section 10 |
| `settings` | permission | new-agenda-scaffold | section 12 |
| `mail.send` | permission | agenda-cfp | receipts, decisions, reminders; every mail is sent with `private: true` |
| `builder.data` | permission | agenda-schedule | builder source, section 6 |

Not requested: `builder.island` (decision D5: core serves `island.js` only for builder widgets,
never for sections), `site.scripts`, `http.fetch`, `forms.read`, `entities.write.own`, `kv`,
`client.key`.

## 3. Manifest

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `/agenda` | page path | agenda-schedule | `render.page` fills the section; uncached by core; flat paths because built-in pages are `/{slug}` |
| `/my-agenda` | page path | agenda-mine | same |
| `/call-for-proposals` | page path | agenda-cfp | same |
| `/cfp-edit` | page path | agenda-cfp | same; the edit form, reached with `token` |
| `/cfp-confirm` | page path | agenda-decisions | same; the answer page, reached with `token` |
| `day` | page query key | agenda-schedule | filter links `?day=` on the grid |
| `track` | page query key | agenda-schedule | filter links `?track=` on the grid |
| `token` | page query key | agenda-cfp | edit and answer links |
| `mine` | cookie | agenda-mine | session entry ids, 32 hex characters without dashes, comma-joined, at most 50; browser name `hmp_agenda_mine`; value at most 2 KiB; max_age one year; decision D5 |
| `filter_render_page` | hook `render.page` | agenda-schedule | fills the section content of the five page paths |
| `filter_builder_data` | hook `builder.data` | agenda-schedule | serves the builder source `ext.agenda.sessions` |
| `filter_jsonld_enrich` | hook `jsonld.enrich` | agenda-schedule | adds `performer`, `startDate`, `endDate`, `location` to a session node (section 14) |
| `on_entity_published` | hook `entity.published` | agenda-schedule | matches `source_uid`, records `speakers_map.entry_id`, reindexes |
| `on_entity_updated` | hook `entity.updated` | agenda-schedule | reindexes the entry |
| `on_entity_deleted` | hook `entity.deleted` | agenda-schedule | drops the entry from the index |
| `on_run_step` | hook `run.step` | agenda-cfp | runs `create-session-pages` |
| `http_handle` | hook `http.handle` | new-agenda-scaffold | serves the public and admin routes |

## 4. Sections and partials

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `agenda_grid` | section; content field `mode`: `all` or `mine` | agenda-schedule | the agenda and the personal agenda; filters are server links `?day=` `?track=`; each session has a star form posting to `POST /mine` |
| `cfp_status` | section | agenda-cfp | open, soon or closed text with the dates |
| `cfp_form` | section | agenda-cfp | new proposal; on `/cfp-edit` with `token` the edit form |
| `cfp_answer` | section | agenda-decisions | confirm or decline an accepted talk; `/cfp-confirm?token=` |
| `partials/session_meta` | partial, file `partials/session_meta.html` | agenda-schedule | a partial runs no plugin code: it reads data through funcs and core `fromJSON` |
| `partials/speaker_sessions` | partial, file `partials/speaker_sessions.html` | agenda-schedule | same; qualified because `speaker_sessions` is also a func |

## 5. Funcs

Template call form: `{{ plugin_agenda_session_when .ID }}`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `session_when` | argument: session entry id; text such as "Thu 3 June, 10:30-11:00" | agenda-schedule | local to the setting `time_zone` |
| `session_speakers` | argument: session entry id; JSON `[{"name","url"}]` | agenda-schedule | |
| `speaker_sessions` | argument: speaker entry id; JSON `[{"title","url","when","room"}]` | agenda-schedule | |
| `cfp_open` | no argument; `open`, `soon` or `closed` | agenda-cfp | from `cfp_opens_at` and `cfp_closes_at` |

## 6. Builder source

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `ext.agenda.sessions` | items; params `day` text, `track` text, `limit` number 1-48 | agenda-schedule | item title and url are the session's; item attrs `when`, `day`, `start`, `end`, `room`, `track`, `format`, `speakers` (names joined by ", ") |

## 7. Routes

Public routes are served at `/p/agenda/<path>`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `GET /token` | public route, served at `/p/agenda/token` | agenda-cfp | signed form token |
| `POST /cfp` | public route | agenda-cfp | new proposal |
| `POST /cfp/edit` | public route | agenda-cfp | edit with a `token` |
| `POST /cfp/withdraw` | public route | agenda-cfp | withdraw with a `token` |
| `POST /cfp/answer` | public route | agenda-decisions | confirm or decline |
| `GET /agenda.ics` | public route, served at `/p/agenda/agenda.ics` | agenda-schedule | whole agenda |
| `GET /session/{file}` | public route, served at `/p/agenda/session/<slug>.ics` | agenda-schedule | one session, file `<slug>.ics` |
| `GET /mine.ics` | public route, query `ids`, at most 50 ids | agenda-mine | nothing stored |
| `POST /mine` | public route; form fields `id`, `action` (`add` or `remove`), `back` (same-site path) | agenda-mine | sets cookie `mine`; answers 303 to `back`; decision D5 |
| `GET /admin/overview` | admin route, owner and editor | agenda-cfp | |
| `GET /admin/clashes` | admin route, owner and editor | agenda-schedule | same room or speaker at the same time |
| `GET /admin/proposals` | admin route, owner and editor | agenda-cfp | |
| `GET /admin/proposal/{id}` | admin route, owner and editor | agenda-cfp | |
| `POST /admin/score` | admin route, owner and editor | agenda-decisions | |
| `POST /admin/comment` | admin route, owner and editor | agenda-decisions | |
| `POST /admin/decision` | admin route, owner | agenda-decisions | |
| `POST /admin/reveal` | admin route, owner | agenda-decisions | shows names during anonymous review |
| `GET /admin/proposals.csv` | admin route, owner and editor | agenda-cfp | |
| `GET /admin/drafts` | admin route, owner | agenda-decisions | packs the run inputs, section 8 |

## 8. Run

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `create-session-pages` | run, title "Create speaker and session pages"; phase transform | agenda-decisions | owner-started from the agenda admin page; reads no plugin data, everything comes through its inputs |
| `inputs.step` | select: `speakers` or `sessions` | agenda-decisions | which drafts this click stages |
| `inputs.batch_N` | batch_1 to batch_15, text, packed JSON chunks, each at most 4096 bytes | agenda-decisions | 16 inputs is the core maximum |
| `speaker-<id>` | source key of a staged speaker draft; id = `speakers_map.id` | agenda-decisions | the entry attribute `source_uid` holds the same value |
| `session-<id>` | source key of a staged session draft; id = `proposals.id` | agenda-decisions | the entry attribute `source_uid` holds the same value |

One changeset cannot link a new speaker to a session: **not resolved**. Core resolves only
`parent_key` and `translation_of` from source keys at publish; attributes are stored as given
(core `backend/internal/changeset/writers.go`, `entityPayload` and `EntityWriter.Apply`;
`docs/PLUGIN_API.md`, `changeset.entity.upsert`). Evidence: reading core's code,
not a run on a site. So the run is used twice, about 15 talks per click:

1. Step `speakers` stages speaker drafts for speakers with no entry yet.
2. The owner publishes them.
3. The `entity.published` hook matches `source_uid` and writes `speakers_map.entry_id`.
4. Step `sessions` stages session drafts with `speakers` set to published speaker entry ids
   (packed by `GET /admin/drafts`). A session whose speaker has no entry yet is held back and listed.

## 9. Crons

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `index` | cron, every hour | agenda-schedule | reconciles `idx_sessions` and `idx_speakers` with the entries |
| `mail` | cron, every 5 minutes | agenda-cfp | sends the `outbox` |
| `tidy` | cron, every 24 hours | agenda-decisions | retention, token expiry, answer reminders |

## 10. Tables and columns

All tables are created in `001_init.sql`. Columns are an author decision and append-only: a later
part may add a column, never rename or drop one.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `idx_sessions` | table | agenda-schedule | index of session entries |
| `idx_sessions.entry_id` | text, primary key | agenda-schedule | |
| `idx_sessions.slug` | text | agenda-schedule | |
| `idx_sessions.title` | text | agenda-schedule | |
| `idx_sessions.url` | text | agenda-schedule | |
| `idx_sessions.day` | date | agenda-schedule | |
| `idx_sessions.start_min` | integer | agenda-schedule | minutes after midnight, local |
| `idx_sessions.end_min` | integer | agenda-schedule | minutes after midnight, local |
| `idx_sessions.room` | text | agenda-schedule | |
| `idx_sessions.track` | text | agenda-schedule | |
| `idx_sessions.format` | text | agenda-schedule | |
| `idx_sessions.level` | text | agenda-schedule | |
| `idx_sessions.kind` | text | agenda-schedule | `session` or `break` |
| `idx_sessions.speaker_ids` | text[] | agenda-schedule | speaker entry ids |
| `idx_sessions.updated_at` | timestamptz | agenda-schedule | |
| `idx_speakers` | table | agenda-schedule | index of speaker entries |
| `idx_speakers.entry_id` | text, primary key | agenda-schedule | |
| `idx_speakers.slug` | text | agenda-schedule | |
| `idx_speakers.name` | text | agenda-schedule | |
| `idx_speakers.url` | text | agenda-schedule | |
| `idx_speakers.updated_at` | timestamptz | agenda-schedule | |
| `proposals` | table | agenda-cfp | one speaker per proposal |
| `proposals.id` | bigserial | agenda-cfp | |
| `proposals.speaker_id` | bigint, references `speakers_map.id` | agenda-cfp | |
| `proposals.title` | text | agenda-cfp | |
| `proposals.abstract` | text | agenda-cfp | |
| `proposals.format` | text | agenda-cfp | |
| `proposals.level` | text | agenda-cfp | |
| `proposals.track` | text | agenda-cfp | |
| `proposals.notes` | text | agenda-cfp | for reviewers only |
| `proposals.status` | text | agenda-cfp | `submitted`, `withdrawn`, `accepted`, `waitlisted`, `declined`, `confirmed`, `cancelled` |
| `proposals.consent_at` | timestamptz | agenda-cfp | when the speaker agreed to the consent line |
| `proposals.answer_by` | date | agenda-decisions | |
| `proposals.session_entry_id` | text, null | agenda-decisions | set once the session page is published |
| `proposals.created_at` | timestamptz | agenda-cfp | |
| `proposals.updated_at` | timestamptz | agenda-cfp | |
| `scores` | table | agenda-decisions | |
| `scores.proposal_id` | bigint | agenda-decisions | primary key with `reviewer` and `criterion` |
| `scores.reviewer` | text | agenda-decisions | user id |
| `scores.criterion` | text | agenda-decisions | one of `review_criteria` |
| `scores.score` | smallint, 1 to 5 | agenda-decisions | |
| `scores.created_at` | timestamptz | agenda-decisions | |
| `comments` | table | agenda-decisions | |
| `comments.id` | bigserial | agenda-decisions | |
| `comments.proposal_id` | bigint | agenda-decisions | |
| `comments.author` | text | agenda-decisions | user id |
| `comments.body` | text | agenda-decisions | |
| `comments.created_at` | timestamptz | agenda-decisions | |
| `decisions` | table | agenda-decisions | |
| `decisions.proposal_id` | bigint, primary key | agenda-decisions | |
| `decisions.outcome` | text | agenda-decisions | `accepted`, `waitlisted` or `declined` |
| `decisions.decided_by` | text | agenda-decisions | user id |
| `decisions.decided_at` | timestamptz | agenda-decisions | |
| `decisions.answer` | text, null | agenda-decisions | `confirmed` or `declined` |
| `decisions.answered_at` | timestamptz, null | agenda-decisions | |
| `tokens` | table | agenda-cfp | SHA-256 hashes, never the token itself |
| `tokens.hash` | bytea, primary key | agenda-cfp | SHA-256 of the token |
| `tokens.proposal_id` | bigint | agenda-cfp | |
| `tokens.purpose` | text | agenda-cfp | `edit` or `answer` |
| `tokens.expires_at` | timestamptz | agenda-cfp | |
| `tokens.used_at` | timestamptz, null | agenda-cfp | |
| `speakers_map` | table | agenda-cfp | erased after `speaker_retention_months` |
| `speakers_map.id` | bigserial | agenda-cfp | |
| `speakers_map.email` | text, unique, lower-cased | agenda-cfp | matching and mail only; never copied to an entry |
| `speakers_map.name` | text | agenda-cfp | |
| `speakers_map.role` | text | agenda-cfp | |
| `speakers_map.company` | text | agenda-cfp | |
| `speakers_map.bio` | text | agenda-cfp | |
| `speakers_map.links` | jsonb | agenda-cfp | |
| `speakers_map.entry_id` | text, null | agenda-schedule | speaker entry id once published |
| `speakers_map.last_talk_on` | date | agenda-cfp | basis of the retention date |
| `speakers_map.created_at` | timestamptz | agenda-cfp | |
| `outbox` | table | agenda-cfp | mails waiting to be sent |
| `outbox.id` | bigserial | agenda-cfp | |
| `outbox.mail` | text | agenda-cfp | a name from section 11; unique with `proposal_id`, the retry-safe key |
| `outbox.proposal_id` | bigint | agenda-cfp | |
| `outbox.created_at` | timestamptz | agenda-cfp | |
| `outbox.sent_at` | timestamptz, null | agenda-cfp | |
| `outbox.tries` | integer | agenda-cfp | |
| `outbox.last_error` | text, null | agenda-cfp | |

## 11. Mails

All mails are sent with `private: true`; no personal data in subjects.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `proposal-received` | mail | agenda-cfp | receipt with the edit link |
| `proposal-edited` | mail | agenda-cfp | |
| `decision-accepted` | mail | agenda-decisions | text from `mail_accepted`; answer link |
| `decision-waitlisted` | mail | agenda-decisions | text from `mail_waitlisted` |
| `decision-declined` | mail | agenda-decisions | text from `mail_declined` |
| `answer-reminder` | mail | agenda-decisions | text from `mail_reminder` |
| `answer-received` | mail | agenda-decisions | notice to the owner |

## 12. Settings

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `session_type` | string, default `session` | new-agenda-scaffold | content type slug of sessions |
| `speaker_type` | string, default `speaker` | new-agenda-scaffold | content type slug of speakers |
| `main_event` | string, slug of a Calendar event, optional | agenda-schedule | venue for JSON-LD |
| `time_zone` | IANA name, default `UTC` | new-agenda-scaffold | all session times are local to it |
| `rooms` | ordered list of names | agenda-schedule | |
| `tracks` | list of name and colour | agenda-schedule | |
| `formats` | list of name and minutes | agenda-schedule | |
| `levels` | list of names | agenda-schedule | |
| `cfp_opens_at` | local date-time in `time_zone` | agenda-cfp | |
| `cfp_closes_at` | local date-time in `time_zone` | agenda-cfp | |
| `cfp_per_email` | integer 1-10, default 3 | agenda-cfp | proposals per email address |
| `cfp_consent` | text | agenda-cfp | the publish and record line |
| `review_criteria` | 2-4 names, default "Relevance", "Clarity" | agenda-decisions | |
| `anonymous_review` | boolean, default true | agenda-decisions | |
| `mail_accepted` | plain text with `{name}`, `{title}`, `{link}`, `{answer_by}` | agenda-decisions | |
| `mail_waitlisted` | plain text, same placeholders | agenda-decisions | |
| `mail_declined` | plain text, same placeholders | agenda-decisions | |
| `mail_reminder` | plain text, same placeholders | agenda-decisions | |
| `answer_days` | integer, default 14 | agenda-decisions | days to answer an acceptance |
| `retention_months` | integer, default 6 | agenda-decisions | declined and withdrawn proposals |
| `speaker_retention_months` | integer, default 24 | agenda-decisions | `speakers_map` rows |
| `sender_name` | string | agenda-cfp | |
| `site_url` | string | agenda-cfp | fallback for links in mails sent by cron |

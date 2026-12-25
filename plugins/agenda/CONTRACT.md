# Agenda contract

Canonical names for agenda and the themes, site types and kits built on it. Later releases may
append; never rename or renumber. A part that adds a shared name adds it here in the same pull
request.

Every name here is generic: agenda serves a festival, an association's annual meeting or a talk
series. Content type slugs are settings values. The Phase/owner column names the part that ships
each item: `contract`, `new-agenda-scaffold`, `agenda-schedule`, `agenda-mine`, `agenda-cfp`,
`agenda-decisions`, `agenda-release`.

Amended 2026-12-25 (agenda-mine): stars in the browser with site.scripts (D5a); cookie mine and POST /mine withdrawn; see § 2, § 3, § 4, § 13, § 16.

Amended 2026-12-25 (agenda-cfp): scoring, team comments and "Show speaker" moved from agenda-decisions to agenda-cfp; see § 7, § 10, § 12.

Amended 2026-12-25 (agenda-decisions): status mapping, outbox refs, notify_email, linking after publish, speaker erasure moved to a later part; see § 7, § 8, § 9, § 10, § 11, § 12.

`scripts/new-plugin.sh` refuses an existing folder: the scaffold moves this file aside and back.

## 1. Plugin

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `name` | `agenda` | new-agenda-scaffold | manifest `name` |
| `description` | Agenda grid by day, room and track, personal agendas, calendar files, and a call for proposals with review and decisions for events with many sessions. | new-agenda-scaffold | at most 200 characters, exactly this text |
| `version` | `0.1.2` | agenda-release | the plugin's own semver |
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
| `site.scripts` | permission | agenda-mine | `assets/plugin.js` (stars, count, my agenda); decision D5a |

Not requested: `builder.island` (decision D5: core serves `island.js` only for builder widgets,
never for sections), `http.fetch`, `forms.read`, `entities.write.own`, `kv`,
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
| `f` | page query key | agenda-cfp | with `cfp=invalid`: the invalid form fields, names from a fixed list joined with `,`, never visitor text |
| `If-None-Match` | request header (`request_headers`, not a permission) | agenda-schedule | read by `agenda.ics` for the 304; declaring it makes the host ask the owner to confirm the update |
| `cfp` | page query key | agenda-cfp | outcome message after a form post: `sent`, `saved`, `withdrawn`, `closed`, `limit`, `full`, `busy`, `invalid`, `expired`, `error`, `confirmed`, `declined`, `answered` |
| `mine` | cookie | agenda-mine | Withdrawn by D5a: not declared. Session entry ids, 32 hex characters without dashes, joined with `.` (core refuses commas in cookie values), at most 50; browser name `hmp_agenda_mine`; value at most 2 KiB; max_age one year; decision D5 |
| `filter_render_page` | hook `render.page` | agenda-schedule | fills the section content of the five page paths |
| `filter_builder_data` | hook `builder.data` | agenda-schedule | serves the builder source `ext.agenda.sessions` |
| `filter_jsonld_enrich` | hook `jsonld.enrich` | agenda-schedule | adds `performer`, `startDate`, `endDate`, `location` to a session node (section 14) |
| `on_entity_published` | hook `entity.published` | agenda-schedule | matches `source_uid`, records `speakers_map.entry_id`, reindexes |
| `on_entity_updated` | hook `entity.updated` | agenda-schedule | reindexes the entry |
| `on_entity_deleted` | hook `entity.deleted` | agenda-schedule | drops the entry from the index |
| `on_run_step` | export (runs) | agenda-cfp | runs `create_session_pages` |
| `http_handle` | export (routes) | new-agenda-scaffold | serves the public and admin routes |

## 4. Sections and partials

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `agenda_grid` | section; content field `mode`: `all` or `mine` | agenda-schedule | the agenda and the personal agenda; filters are server links `?day=` `?track=`; each session has a star button for the island (D5a); mode `mine` on `/my-agenda` |
| `cfp_status` | section | agenda-cfp | open, soon or closed text with the dates |
| `cfp_form` | section | agenda-cfp | new proposal; on `/cfp-edit` with `token` the edit form |
| `cfp_answer` | section | agenda-decisions | confirm or decline an accepted talk; `/cfp-confirm?token=` |
| `partials/session_meta` | partial, file `partials/session_meta.html`; call `{{template "plugin/agenda/session_meta" (dict "entry" .EntityID)}}`, argument `entry`: session entry id | agenda-schedule | a partial runs no plugin code: it prints what the funcs return (plugin templates may call only the plugin's own funcs, `t` and the builtins, not core funcs such as `fromJSON` or `dict`) |
| `partials/speaker_sessions` | partial, file `partials/speaker_sessions.html`; call `{{template "plugin/agenda/speaker_sessions" (dict "entry" .EntityID)}}`, argument `entry`: speaker entry id | agenda-schedule | same; qualified because `speaker_sessions` is also a func |
| `data-agenda-count` | attribute on an element of the theme header | agenda-mine | the island sets its text to the number of stars, empty when none (D5a) |
| `data-agenda-star` | attribute on a star button | agenda-mine | the session entry id, lower case without dashes (D5a) |

## 5. Funcs

Template call form: `{{ plugin_agenda_session_when .ID }}`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `session_when` | argument: session entry id; text such as "Thu 3 June, 10:30-11:00" | agenda-schedule | local to the setting `time_zone` |
| `session_speakers` | argument: session entry id; text, the names joined by ", " ("Ada Okafor, Lee Brandt"), empty when none | agenda-schedule | text only, no links |
| `speaker_sessions` | arguments: speaker entry id, position `n` (0 to 19); text line "Title, Thu 3 June, 10:30-11:00, Room 2" for the n-th session (breaks left out), empty past the last | agenda-schedule | one value per call; used by `partials/speaker_sessions` |
| `speaker_session_url` | arguments: speaker entry id, position `n`; the link of the session `speaker_sessions` gives at `n`, or empty | agenda-schedule | |
| `session_info` | argument: session entry id; text "Studio · Web" (room, then track; either may be missing; empty when neither) | agenda-schedule | used by `partials/session_meta` |
| `session_ics` | argument: session entry id; `/p/agenda/session/<slug>.ics` or empty | agenda-schedule | used by `partials/session_meta` |
| `cfp_open` | no argument; `open`, `soon` or `closed` | agenda-cfp | from `cfp_opens_at` and `cfp_closes_at` |

## 6. Builder source

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `ext.agenda.sessions` | items; params `day` text, `track` text, `limit` number 1-48 | agenda-schedule | item title and url are the session's; item attrs `when`, `day`, `start`, `end`, `room`, `track`, `format`, `speakers` (names joined by ", ") |

## 7. Routes

Public routes are served at `/p/agenda/<path>`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `POST /cfp` | public route | agenda-cfp | new proposal |
| `POST /cfp/edit` | public route | agenda-cfp | edit with a `token` |
| `POST /cfp/withdraw` | public route | agenda-cfp | withdraw with a `token` |
| `POST /cfp/answer` | public route | agenda-decisions | confirm or decline |
| `GET /agenda.ics` | public route, served at `/p/agenda/agenda.ics` | agenda-schedule | whole agenda; sends an `ETag` and answers 304 to a matching `If-None-Match` |
| `GET /session/{file}` | public route, served at `/p/agenda/session/<slug>.ics` | agenda-schedule | one session, file `<slug>.ics` |
| `GET /mine.ics` | public route, query `ids` | agenda-mine | ids joined with `,`, dashed or not, at most 60, 400 beyond; `Cache-Control: no-store`; nothing stored or logged (D5a) |
| `POST /mine` | public route; form fields `id`, `action` (`add` or `remove`), `back` (same-site path) | agenda-mine | Withdrawn by D5a: not declared. |
| `GET /admin/overview` | admin route, owner and editor | agenda-cfp | |
| `GET /admin/clashes` | admin route, owner and editor | agenda-schedule | same room or speaker at the same time |
| `GET /admin/proposals` | admin route, owner and editor | agenda-cfp | |
| `GET /admin/proposal/{id}` | admin route, owner and editor | agenda-cfp | |
| `POST /admin/score` | admin route, owner and editor | agenda-cfp | JSON `{proposal_id, scores:{<criterion>:1-5}}`; every current criterion; upsert per reviewer, proposal and criterion |
| `POST /admin/comment` | admin route, owner and editor | agenda-cfp | JSON `{proposal_id, body}`; 1-2,000 characters; author = user id |
| `POST /admin/decision` | admin route, owner | agenda-decisions | |
| `POST /admin/reveal` | admin route, owner | agenda-cfp | shows names during anonymous review; owner only; recorded on `decisions` (`revealed_by`, `revealed_at`), first reveal kept, no undo |
| `GET /admin/proposals.csv` | admin route, owner and editor | agenda-cfp | |
| `GET /admin/drafts` | admin route, owner | agenda-decisions | packs the run inputs, section 8 |

## 8. Run

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `create_session_pages` | run, title "Create speaker and session pages"; stages `fetch` (finishes at once) and `transform` (stages the drafts) | agenda-decisions | owner-started from the agenda admin page; reads no plugin data, everything comes through its inputs |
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
3. The next `GET /admin/drafts` lists the published speakers and records `speakers_map.entry_id` (a changeset publish fires `import.completed`, not `entity.published`; the plugin also reindexes on `import.completed` when the source is `changeset`, including a change set that only deletes; other import sources are left to the hourly job, and `GET /admin/drafts` still links). Speakers are staged `published`, sessions `draft`; `proposals.session_entry_id` is recorded the same way.
4. Step `sessions` stages session drafts with `speakers` set to published speaker entry ids
   (packed by `GET /admin/drafts`). A session whose speaker has no entry yet is held back and listed.

## 9. Crons

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `index` | cron, every hour | agenda-schedule | reconciles `idx_sessions` and `idx_speakers` with the entries |
| `mail` | cron, every 5 minutes | agenda-cfp | sends the `outbox` |
| `tidy` | cron, every 24 hours | agenda-decisions | retention, token expiry, answer reminders at 7 and 2 days left (outbox ref `<decided_at>:d7` or `:d2`); sent `decision-*` and `answer-reminder` rows are kept until the proposal is deleted; retention of withdrawn and declined proposals, token and form-token expiry ship with agenda-cfp |

## 10. Tables and columns

All tables are created in `001_init.sql`. Columns are an author decision and append-only: a later
part may add a column, never rename or drop one.
`002_cfp.sql` (agenda-cfp) adds `meta`, `proposals.slot` and the reveal columns of `decisions`.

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
| `idx_sessions.locale` | text | agenda-schedule | locale of the entry, empty on a one-language site; each translation is its own entry, so readers group or filter by it |
| `idx_speakers` | table | agenda-schedule | index of speaker entries |
| `idx_speakers.entry_id` | text, primary key | agenda-schedule | |
| `idx_speakers.slug` | text | agenda-schedule | |
| `idx_speakers.name` | text | agenda-schedule | |
| `idx_speakers.url` | text | agenda-schedule | |
| `idx_speakers.updated_at` | timestamptz | agenda-schedule | |
| `proposals` | table | agenda-cfp | one speaker per proposal |
| `proposals.id` | bigserial | agenda-cfp | |
| `proposals.speaker_id` | bigint, null, references `speakers_map.id` ON DELETE SET NULL | agenda-cfp | erasing a speaker never deletes proposals |
| `proposals.title` | text | agenda-cfp | |
| `proposals.abstract` | text | agenda-cfp | |
| `proposals.format` | text | agenda-cfp | |
| `proposals.level` | text | agenda-cfp | |
| `proposals.track` | text | agenda-cfp | |
| `proposals.notes` | text | agenda-cfp | for reviewers only |
| `proposals.status` | text | agenda-cfp | `submitted`, `withdrawn`, `accepted`, `waitlisted`, `declined`, `confirmed`, `cancelled`; a decision sets the status to its outcome, a confirmation sets `confirmed`, a decline by the speaker sets `withdrawn`; `cancelled` is unused |
| `proposals.consent_at` | timestamptz | agenda-cfp | when the speaker agreed to the consent line |
| `proposals.answer_by` | date | agenda-decisions | |
| `proposals.session_entry_id` | text, null | agenda-decisions | set once the session page is published |
| `proposals.created_at` | timestamptz | agenda-cfp | |
| `proposals.updated_at` | timestamptz | agenda-cfp | |
| `proposals.slot` | smallint, null | agenda-cfp | 1 to `cfp_per_email`; unique per speaker among proposals not withdrawn (`002_cfp.sql`) |
| `scores` | table | agenda-cfp | |
| `scores.proposal_id` | bigint | agenda-cfp | primary key with `reviewer` and `criterion` |
| `scores.reviewer` | text | agenda-cfp | user id |
| `scores.criterion` | text | agenda-cfp | one of `review_criteria` |
| `scores.score` | smallint, 1 to 5 | agenda-cfp | |
| `scores.created_at` | timestamptz | agenda-cfp | |
| `comments` | table | agenda-cfp | |
| `comments.id` | bigserial | agenda-cfp | |
| `comments.proposal_id` | bigint | agenda-cfp | |
| `comments.author` | text | agenda-cfp | user id |
| `comments.body` | text | agenda-cfp | |
| `comments.created_at` | timestamptz | agenda-cfp | |
| `decisions` | table | agenda-decisions | a row may exist with `outcome` null once an owner revealed the speaker (agenda-cfp, `002_cfp.sql`); agenda-decisions writes outcomes with `INSERT ... ON CONFLICT (proposal_id) DO UPDATE` and treats `outcome IS NULL` as not decided |
| `decisions.proposal_id` | bigint, primary key | agenda-decisions | |
| `decisions.outcome` | text | agenda-decisions | `accepted`, `waitlisted` or `declined`; null until decided (002_cfp.sql) |
| `decisions.decided_by` | text | agenda-decisions | user id; null until decided (002_cfp.sql) |
| `decisions.decided_at` | timestamptz | agenda-decisions | null until decided (002_cfp.sql) |
| `decisions.answer` | text, null | agenda-decisions | `confirmed` or `declined`; set once by the answer post |
| `decisions.answered_at` | timestamptz, null | agenda-decisions | |
| `decisions.revealed_by` | text, null | agenda-cfp | user id of the owner who pressed "Show speaker" |
| `decisions.revealed_at` | timestamptz, null | agenda-cfp | when; set once |
| `tokens` | table | agenda-cfp | SHA-256 hashes, never the token itself; tokens for mail links are minted by the `mail` cron at send time |
| `tokens.hash` | bytea, primary key | agenda-cfp | SHA-256 of the token |
| `tokens.proposal_id` | bigint | agenda-cfp | |
| `tokens.purpose` | text | agenda-cfp | `edit` or `answer`; an `answer` token expires at local midnight after `answer_by` and gets `used_at` when used |
| `tokens.expires_at` | timestamptz | agenda-cfp | |
| `tokens.used_at` | timestamptz, null | agenda-cfp | |
| `speakers_map` | table | agenda-cfp | erased after `speaker_retention_months`: the `tidy` cron deletes the row (proposals keep their rows, `speaker_id` becomes null) or, while a talk is still scheduled, nulls `email`, `name`, `role`, `company`, `bio`, `links` and keeps the row; not built in agenda-decisions, it comes with a later part |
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
| `outbox.mail` | text | agenda-cfp | a name from section 11; unique with `proposal_id` and `ref`, the retry-safe key |
| `outbox.proposal_id` | bigint | agenda-cfp | |
| `outbox.ref` | text, default empty | agenda-cfp | discriminator in the unique key (`mail`, `proposal_id`, `ref`); empty for one-shot mails; `proposal-edited` sets it to the edit's `updated_at` so each edit sends a mail |
| `outbox.created_at` | timestamptz | agenda-cfp | |
| `outbox.sent_at` | timestamptz, null | agenda-cfp | |
| `outbox.tries` | integer | agenda-cfp | |
| `outbox.last_error` | text, null | agenda-cfp | |
| `meta` | table | agenda-cfp | signing key and used form tokens; no personal data (`002_cfp.sql`) |
| `meta.key` | text, primary key | agenda-cfp | |
| `meta.value` | text | agenda-cfp | |
| `meta.expires_at` | timestamptz, null | agenda-cfp | the `tidy` cron deletes expired rows |

## 11. Mails

All mails are sent with `private: true`; no personal data in subjects.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `proposal-received` | mail | agenda-cfp | receipt with the edit link |
| `proposal-edited` | mail | agenda-cfp | one mail per edit (distinct `outbox.ref`) |
| `decision-accepted` | mail | agenda-decisions | text from `mail_accepted`; answer link; the ref of every `decision-*` row is `decisions.decided_at` in UTC as `YYYY-MM-DDTHH24:MI:SS.US` |
| `decision-waitlisted` | mail | agenda-decisions | text from `mail_waitlisted` |
| `decision-declined` | mail | agenda-decisions | text from `mail_declined` |
| `answer-reminder` | mail | agenda-decisions | text from `mail_reminder`; ref `<decided_at>:d7` or `:d2` |
| `answer-received` | mail | agenda-decisions | notice to `notify_email`; dropped when it is empty |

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
| `review_criteria` | 2-4 names, default "Relevance", "Clarity" | agenda-cfp | |
| `anonymous_review` | boolean, default true | agenda-cfp | |
| `mail_accepted` | plain text with `{name}`, `{title}`, `{link}`, `{answer_by}` | agenda-decisions | |
| `mail_waitlisted` | plain text, same placeholders | agenda-decisions | |
| `mail_declined` | plain text, same placeholders | agenda-decisions | |
| `mail_reminder` | plain text, same placeholders | agenda-decisions | |
| `answer_days` | integer, default 14 | agenda-decisions | days to answer an acceptance |
| `retention_months` | integer, default 6 | agenda-decisions | declined and withdrawn proposals |
| `speaker_retention_months` | integer, default 24 | later part | `speakers_map` erasure: personal columns nulled or row deleted; proposals are kept; not built in agenda-decisions |
| `notify_email` | email address, optional | agenda-decisions | receives `answer-received` notices |
| `sender_name` | string | agenda-cfp | |
| `site_url` | string | agenda-cfp | fallback for links in mails sent by cron |

## 13. Entry attributes read

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `attrs.day` | date | agenda-schedule | session type (`session_type`) |
| `attrs.start` | `HH:MM`, local to `time_zone` | agenda-schedule | session type |
| `attrs.end` | `HH:MM`, local to `time_zone` | agenda-schedule | session type |
| `attrs.room` | text, matched to the setting `rooms` | agenda-schedule | session type |
| `attrs.track` | text, matched to the setting `tracks` | agenda-schedule | session type |
| `attrs.format` | text, matched to the setting `formats` | agenda-schedule | session type |
| `attrs.level` | text, matched to the setting `levels` | agenda-schedule | session type |
| `attrs.kind` | `session` or `break` | agenda-schedule | session type; a break spans all rooms |
| `attrs.speakers` | list of published speaker entry ids | agenda-schedule | session type; never source keys (section 8) |
| `attrs.abstract` | rich text | agenda-schedule | session type |
| `attrs.video_url` | uri | agenda-schedule | session type |
| `attrs.slides_url` | uri | agenda-schedule | session type |
| `attrs.source_uid` | text, same value as the run's source key | agenda-decisions | session type and speaker type |
| `attrs.photo` | image | agenda-schedule | speaker type (`speaker_type`) |
| `attrs.role` | text | agenda-schedule | speaker type |
| `attrs.company` | text | agenda-schedule | speaker type |
| `attrs.bio` | text | agenda-schedule | speaker type |
| `attrs.links` | list of uri | agenda-schedule | speaker type |

## 14. JSON-LD

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `jsonld.enrich` | adds `performer` (a Person with name and url per speaker), `startDate` and `endDate` (day plus start and end in `time_zone`, ISO 8601 with offset), `location` (the room as a Place name; plus the venue of `main_event` when set) | agenda-schedule | decision D6: a reference field prints ids, so these are added by the hook, not by schema annotations |
| `superEvent` / `subEvent` | the session node gets `superEvent` (the `main_event` entry as Event name and url); the `main_event` node gets `subEvent` (at most 200 sessions) | agenda-schedule | brief A4 |

## 15. Other uses

- A festival with stages as rooms.
- An association's annual meeting with one room.
- A monthly talk series: one day per entry, no call for proposals.

## 16. Decisions

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `D2` | `sdk` `^0.36` | contract | `mail.send` `private` keeps speaker mails out of the site's email log (SDK 0.36); it also covers changeset `status` (0.28.1); same as listings |
| `D5` | no JavaScript: cookie `mine`, route `POST /mine`, no `builder.island` | contract | core serves `island.js` only for builder widgets; day and track filters are server links; the personal agenda is the cookie (at most 50 ids joined with `.`, within the 2 KiB limit); the proposal form is a plain HTML POST with the form token rendered by `render.page`; personal agenda part superseded by D5a |
| `D5a` | stars in `localStorage` via `site.scripts` + `assets/plugin.js`; no cookie, no `POST /mine`; still no `builder.island` | agenda-mine | a section plugin loads a script only through `site.scripts`; ids are public session ids, the server stores and logs nothing; `mine.ics` takes up to 60 ids joined with `,` |
| `D6` | JSON-LD root `Event` with `performer`, dates and location added by `jsonld.enrich` | contract | the session schema carries `x-schema-org-site-org: ["organizer"]` and annotates only `abstract` |

Decisions D0, D1 and D3 are in `plugins/event-tickets/CONTRACT-sales.md`. Decision D4: the three
schema files pass `scripts/check-kit.sh` when wrapped in a kit.

## 17. Kit-owned names

Names below belong to the conference kit; vertical words are allowed here and only here.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `session` | content type, `/sessions/{slug}` | conference-kit | file `kits/conference/contract/session.json`, copied verbatim into `kit.json` by the kit; kit-owned, never in `plugins/agenda/schemas/` because a plugin's schemas install everywhere |
| `speaker` | content type, `/speakers/{slug}` | conference-kit | file `kits/conference/contract/speaker.json`; no email field |
| `sponsor` | content type, `/sponsors/{slug}` | conference-kit | file `kits/conference/contract/sponsor.json` |
| `agenda` | kit page, `/agenda` | conference-kit | check-kit rule 6: one kit page per page path |
| `my-agenda` | kit page, `/my-agenda` | conference-kit | |
| `call-for-proposals` | kit page, `/call-for-proposals` | conference-kit | |
| `cfp-edit` | kit page, `/cfp-edit` | conference-kit | |
| `cfp-confirm` | kit page, `/cfp-confirm` | conference-kit | |
| `range:agenda` | `^0.1.0` | conference-kit | |
| `range:event-calendar` | `>=0.8.0 <1.0.0` | conference-kit | |
| `range:event-tickets` | `>=0.8.0 <1.0.0` | conference-kit | decision D1, see `plugins/event-tickets/CONTRACT-sales.md` |
| `range:form-alerts` | `>=0.1.1 <1.0.0` | conference-kit | |
| `range:subscriber-sync` | `>=0.1.0 <1.0.0` | conference-kit | |
| `range:downloads` | `>=0.1.0 <1.0.0` | conference-kit | |
| `range:share-buttons` | `>=0.1.0 <1.0.0` | conference-kit | |

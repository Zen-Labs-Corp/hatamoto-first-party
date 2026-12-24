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

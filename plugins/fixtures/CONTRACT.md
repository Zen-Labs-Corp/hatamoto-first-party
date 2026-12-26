# Fixtures contract

Canonical names for fixtures, the members and class-booking club additions, the club site type, the kasumi club styles and the club kit. Later releases may append; never rename or renumber.

The owner column names the part that ships each item: `contract`, `P1` (manifest, admin, generator, CSV import), `P2` (public pages, calendar feeds, JSON-LD, funcs), `P3` (results, result links, mail, standings), `M1` (members season), `M2` (members household), `CB1` (class-booking site sign-in), `CB2` (attendees), `CB3` (register link), `site-type-club`, `kasumi-club`, `club-kit`.

## 1. Plugin and versions

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| name | `fixtures` | contract | manifest `name`; folder, route `/p/fixtures/` and registry key |
| DB schema | `plugin_fixtures` | P1 | one schema per plugin |
| version | `0.1.0` | contract | the plugin's own semver |
| `sdk` | `^0.27` | contract | no SDK change; the lowest range that covers `entities.write.own` and `entity_schema`, so fixtures can release before newer hosts exist |
| description | Seasons, competitions, fixtures, results and league tables for any two-sided game, with result links for team managers, calendar feeds and a round-robin generator. | contract | manifest `description` |
| CSS prefix | `fx-` | contract | every class the plugin prints |
| table prefix | `fx_` | P1 | every table in the plugin schema |
| Go package | `main` | P1 | as the template |
| module path | `github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/fixtures` | contract | |
| release tag | `fixtures/v0.1.0` | contract | created by the release part; this part tags nothing |
| distribution | listed | contract | public registry |
| members version | the next release after the version on main when M1 starts | M1 | 0.3.0 on 2026-12-27 |
| class-booking version | next `0.1.x` | CB1 | 0.1.3 on 2026-12-27 |
| kit version | `0.1.0` | club-kit | the kit named in section 17 |
| name reservation | one line `fixtures` in core `first_party_plugins.txt` | contract | a core commit handed over before the registry publish; this repository changes no core file |

## 2. Permissions

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `settings` | permission | contract | the stub already has it |
| `entities.write.own` | permission (Handle with care) | contract | core refuses an `entity_schema` without it, so the stub carries it; one published `match` entry per fixture; 60 writes per minute, burst 20; every entry write drops the cached pages |
| `db` | permission | P1 | seasons, sides, matches, results, tokens |
| `kv` | permission | P1 | the result-link signing key `result_key` |
| `entities.read` | permission | P1 | `team` and `venue` entries, to link and show |
| `mail.send` | permission | P1 | result links to side managers (first used by P3); the manifest asks once, in P1 |
| `log` | permission | P1 | |
| `http.fetch` | not used | contract | |
| `data.seal` | not used | contract | manager emails are contact data kept in plugin tables, deleted with the side |
| `site.scripts` | not used | contract | |
| cookies | none | contract | public routes set no cookie |

## 3. Hooks

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `render.page` | the 3 page paths of section 5 | P2 | fail open; the part that adds the manifest entry also sets `limits.hook_timeouts_ms` for `render.page` (the default 250 ms is short for db reads) |
| `jsonld.enrich` | `SportsEvent` node on `match` entries | P2 | `eventStatus`: `scheduled` and `played` give `EventScheduled`, `postponed` gives `EventPostponed`, `cancelled` and `abandoned` give `EventCancelled`; also `homeTeam`, `awayTeam`, `location`, `startDate` |
| `entity.updated` | schemas `team`, `venue` | P1 | refreshes cached names; fail open |
| `entity.deleted` | schemas `team`, `venue` | P1 | fail open |
| `http_handle` | routes of sections 7 and 8 | P1 | |
| sitemap | nothing extra | contract | `match` entries are core entries |

## 4. Content types

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `match` | plugin-owned (`entity_schema`), file `schemas/match.json`, kit `url_pattern` `/matches/{slug}`, no archive | contract | 16 `entity_fields` (the first plan said 15 and listed 16; core allows 16) |
| `entity_fields` | `kickoff`, `competition`, `division`, `round`, `home_name`, `away_name`, `home_team`, `away_team`, `venue`, `venue_text`, `match_state`, `state_reason`, `home_score`, `away_score`, `score_text`, `report` | contract | `kickoff` is a date-time; `round` an integer; `home_team` and `away_team` a `team` entry slug (empty for an opponent); `venue` a `venue` entry slug; `report` a link to a post |
| `match_state` | `scheduled`, `played`, `postponed`, `cancelled`, `abandoned` | contract | its own field, because the entry's publish `status` is another thing |
| slug | `<home>-v-<away>-<yyyy-mm-dd>` | P1 | a taken slug gets core's numeric suffix from `entities.create` (`entities.slug_taken` is run-only) |
| publish rule | published at once, never unpublished | contract | a plugin cannot republish; a postponed or cancelled match stays published with its state |
| `team` | kit-owned | club-kit | read with `entities.read`; schema in the appendices |
| `venue` | kit-owned | club-kit | read with `entities.read`; schema in the appendices |
| `class` | kit-owned, class-booking's type | club-kit | the kit labels it Session (appendices) |
| `instructor` | kit-owned, class-booking's type | club-kit | the kit labels it Coach (appendices) |
| `class-booking-page` | kit-owned neutral page type | club-kit | appendices |
| site type | see section 17 | site-type-club | seeds the same schemas and `match` |

## 5. Page paths and kit pages

The manifest `page_paths` of fixtures are the first three rows (3 of the 25 kit pages, added by P2). Declared paths are served `private, no-store`, so they are never page-cached. Pages that plugins declare use schema `page` (path `/slug`), except class-booking pages, which use `class-booking-page`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `/fixtures` | kit page `fixtures` (`page`), section `fixtures_list` | P2 | |
| `/results` | kit page `results` (`page`), section `results_list` | P2 | |
| `/tables` | kit page `tables` (`page`), section `standings_table` | P3 | |
| `/` | kit page `home` (`page`), homepage switch | club-kit | sections `next_match` and `class_today`; the homepage is exempt from page parity |
| `/subscribe` | kit page `subscribe` (`page`), section `members_pricing` | club-kit | Join |
| `/signin` | kit page `signin` (`page`), sections `members_signin` and `class_signin` | club-kit | members and class-booking both declare it (several plugins may declare one path); `class_signin` prints nothing in `signin_mode` `site` |
| `/welcome` | kit page `welcome` (`page`), section `members_welcome` | club-kit | |
| `/account` | kit page `account` (`page`), sections `members_account` and `class_account` | club-kit | shared like `/signin`; `class_account` is the My bookings card |
| `/schedule` | kit page `schedule` (`class-booking-page`), section `class_schedule` | club-kit | titled Training |
| `/pricing` | kit page `pricing` (`class-booking-page`), section `class_pricing` | club-kit | titled Training prices |
| `/new-here` | kit page `new-here` (`class-booking-page`), section `class_pricing` | club-kit | titled New to training |
| `/book` | kit page `book` (`class-booking-page`), section `class_book` | club-kit | |
| `/find-us` | kit page `find-us` (`page`) | club-kit | plain page |
| `/sponsors` | kit page `sponsors` (`page`) | club-kit | plain page |
| `/sponsor-us` | kit page `sponsor-us` (`page`) | club-kit | plain page |
| `/events` | kit page `events` (`page`) | club-kit | plain page |
| `/news` | kit page `news` (`page`) | club-kit | plain page |
| `/about` | kit page `about` (`page`) | club-kit | plain page |
| `/committee` | kit page `committee` (`page`) | club-kit | plain page |
| `/safeguarding` | kit page `safeguarding` (`page`) | club-kit | plain page |
| `/policies` | kit page `policies` (`page`) | club-kit | plain page |
| `/volunteer` | kit page `volunteer` (`page`) | club-kit | plain page |
| `/members-area` | kit page `members-area` (`page`) | club-kit | plain page gated by core `content.access`; no members section |
| `/contact` | kit page `contact` (`page`) | club-kit | plain page |
| `/privacy` | kit page `privacy` (`page`) | club-kit | plain page |
| Teams | the `team` archive `/teams` | club-kit | no separate page, so the archive path is not shadowed |

## 6. `page_query` (5 keys)

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `team` | team entry slug | P2 | filter on the three pages |
| `competition` | competition id | P2 | |
| `season` | season id | P2 | |
| `venue` | `home` or `away` | P2 | |
| `page` | page number | P2 | 20 rows per page; with no filter `/fixtures` shows the next 14 days and `/results` the last 14 days |

## 7. Public routes

Manifest path; served at `/p/fixtures<path>`; `public: true`, no roles, no cookies.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `GET /calendar/{file}` | public | P2 | `<team slug>.ics` or `all.ics` (a whole-segment wildcard, so not `{team}.ics`); UID `<match id>@<site host>`; SEQUENCE from `fx_matches.version`; `Cache-Control: public, max-age=900`; a side that is not ours has no feed |
| `GET /r/{token}` | public | P3 | the result form |
| `POST /r/{token}` | public | P3 | submits the result; form token and `Origin` check |

## 8. Admin `ui` and admin routes

Manifest `"ui": {"title": "Fixtures", "roles": ["owner","editor"]}`. Tabs: Fixtures (season picker, Import CSV, Generate round robin, Add fixture), Results to add (P3), Competitions (points rules, tie-breakers, divisions, manual table), Sides (name, our team link, manager name and email), Tables (P3), Settings (core's plugin settings tab, no admin route). Role legend: `owner+editor` or `owner`; deletes and settings are owner only.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `GET /admin/status` | owner+editor | P1 | |
| `GET /admin/seasons` | owner+editor | P1 | |
| `POST /admin/seasons` | owner+editor | P1 | |
| `POST /admin/seasons/{id}/delete` | owner | P1 | deletes the season's match entries in batches |
| `GET /admin/competitions` | owner+editor | P1 | |
| `POST /admin/competitions` | owner+editor | P1 | points rules, tie-breakers |
| `POST /admin/competitions/{id}/delete` | owner | P1 | |
| `GET /admin/divisions` | owner+editor | P1 | |
| `POST /admin/divisions` | owner+editor | P1 | |
| `POST /admin/divisions/{id}/delete` | owner | P1 | |
| `GET /admin/sides` | owner+editor | P1 | |
| `POST /admin/sides` | owner+editor | P1 | |
| `POST /admin/sides/{id}/delete` | owner | P1 | deletes the manager contact with the side |
| `GET /admin/matches` | owner+editor | P1 | |
| `POST /admin/matches` | owner+editor | P1 | |
| `POST /admin/matches/{id}/delete` | owner | P1 | |
| `POST /admin/import/dry-run` | owner+editor | P1 | CSV import preview, writes nothing |
| `POST /admin/import/commit` | owner+editor | P1 | |
| `POST /admin/generate/preview` | owner+editor | P1 | byes are shown, never written as matches |
| `POST /admin/generate` | owner+editor | P1 | creates a job row |
| `GET /admin/jobs/{id}` | owner+editor | P1 | the progress poll writes up to 15 entries per call |
| `GET /admin/results` | owner+editor | P3 | Results to add |
| `POST /admin/matches/{id}/result` | owner+editor | P3 | the office enters or corrects a result |
| `POST /admin/matches/{id}/resend` | owner+editor | P3 | sends the result link again |
| `GET /admin/tables` | owner+editor | P3 | |
| `POST /admin/tables` | owner+editor | P3 | manual table rows |
| `POST /admin/deductions` | owner+editor | P3 | points deductions |

## 9. Settings keys (`settings_schema`)

No `writeOnly` key. P1 ships `timezone`, `default_duration_minutes` and `mail_from_name`; P3 adds the rest, in the same manifest.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `timezone` | `""` | P1 | IANA name; empty means the site time zone from `site.info` when the host answers outside a run (newer hosts), else `"UTC"` (older hosts answer `phase_denied`) |
| `result_mail_morning` | true | P3 | send the first result link at 08:00 site time on match day |
| `result_mail_after_hours` | 2 | P3 | hours after kick-off plus the default duration for the second mail |
| `result_link_days` | 2 | P3 | the link lasts until 23:59 site time on this day after kick-off |
| `default_duration_minutes` | 105 | P1 | calendar end time |
| `all_feed` | true | P2 | serves `all.ics` |
| `mail_from_name` | `""` | P1 | signature name in the mail body |

## 10. Cron

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `mail` | 5m, hook `on_cron_mail` | P3 | sends queued result links; retries on `rate_limited`; never marks a row sent on error |
| `maintain` | 1h, hook `on_cron_maintain` | P1, P3 | resumes generator and import batches, up to 15 entity writes per call (P1); deletes expired tokens (P3); deletes job rows 7 days after completion |

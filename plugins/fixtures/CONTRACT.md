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
| description | Seasons, competitions, fixtures, results and league tables for any two-sided game, with result links for managers, calendar feeds and a round-robin generator. | contract | manifest `description` |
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
| site type | see section 17 | site-type-club | seeds only the 5 kit-owned types (`team`, `venue`, `class`, `instructor`, `class-booking-page`), never `match` |

## 5. Page paths and kit pages

The manifest `page_paths` of fixtures are the first three rows (3 of the 25 kit pages), all declared by P2; P3 ships the `standings_table` section that `/tables` shows. Declared paths are served `private, no-store`, so they are never page-cached. Pages that plugins declare use schema `page` (path `/slug`), except class-booking pages, which use `class-booking-page`. The shared `/signin` and `/account` pages use `class-booking-page`, as class-booking's own CONTRACT.md has it.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `/fixtures` | kit page `fixtures` (`page`), section `fixtures_list` | P2 | |
| `/results` | kit page `results` (`page`), section `results_list` | P2 | |
| `/tables` | kit page `tables` (`page`), section `standings_table` | P2 | P2 declares the path; P3 ships the section |
| `/` | kit page `home` (`page`), homepage switch | club-kit | sections `next_match` and `class_today`; the homepage is exempt from page parity |
| `/subscribe` | kit page `subscribe` (`page`), section `members_pricing` | club-kit | Join |
| `/signin` | kit page `signin` (`class-booking-page`), sections `members_signin` and `class_signin` | club-kit | members and class-booking both declare it (several plugins may declare one path); `class_signin` prints nothing in `signin_mode` `site`. The default mode is `own` and a kit cannot set plugin settings, so a fresh install shows two sign-in forms and both react to the `t` token (a members link fails in the class-booking form and the reverse). `class_signin` in `own` mode on a page shared with a provider is unsupported: CB1 selects `site` when a `shares_identity` provider is present, and the kit README tells the owner to set `signin_mode` to `site` |
| `/welcome` | kit page `welcome` (`page`), section `members_welcome` | club-kit | |
| `/account` | kit page `account` (`class-booking-page`), sections `members_account` and `class_account` | club-kit | shared like `/signin`; `class_account` is the My bookings card |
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

## 6. `page_query` (7 keys)

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `team` | team entry slug | P2 | filter on the three pages |
| `competition` | competition id | P2 | |
| `season` | season id | P2 | |
| `venue` | `home` or `away` | P2 | |
| `page` | page number | P2 | 20 rows per page; with no filter `/fixtures` shows the next 14 days and `/results` the last 14 days |
| `t` | result link token | P3 | on `/results`: the result form section; keep it out of analytics and logs |
| `step` | form step | P3 | on `/results`: the screen after a refused or repeated entry |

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

No `writeOnly` key. P1 ships `timezone`, `default_duration_minutes` and `mail_from_name`; P2 adds `all_feed`; P3 adds the result-mail keys, all in the same manifest.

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

## 11. Sections, partials, funcs and CSS hooks

Themes style `.fx-*` only and never redefine a plugin section; they call the sections through section-dispatch. Section markup follows core's plugin template rules (no `dialog`, `svg`, `template`, scripts). Without the plugin a section prints nothing.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `fixtures_list` | section: upcoming fixtures, filtered by `page_query` | P2 | on `/fixtures` |
| `results_list` | section: played matches with scores and `.fx-outcome` | P2 | on `/results` |
| `standings_table` | section: the league table, deductions listed under it | P3 | on `/tables`; cached until the next write (at most 5 minutes); 12 divisions a page with a "More divisions" link |
| `result_form` | section: the result form for the link in `?t=` | P3 | on `/results`; filled by `render.page`, `sections/result_form.html` |
| `next_match` | section: the next fixture, func-backed | P2 | homepage only (check-kit page parity exempts the homepage); if it must sit elsewhere, P2 lists `fixtures next_match` in `scripts/kit-free-sections.txt` |
| `plugin/fixtures/team` | partial, file `partials/team.html` | P2 | themes call `{{ template "plugin/fixtures/team" . }}` on the `team` single layout; uses the funcs below, so it is cached |
| `next_match <team slug or ""> <field>` | func; template `plugin_fixtures_next_match`; fields `date`, `time`, `opponent`, `venue`, `home_away`, `competition`, `url` | P2 | plain text; the section and the func share a name (block type versus template function) |
| `last_result <team slug> <n> <field>` | func; template `plugin_fixtures_last_result` | P2 | plain text; same fields plus `score` and `outcome` |
| `upcoming <team slug> <n> <field>` | func; template `plugin_fixtures_upcoming` | P2 | plain text |
| `form <team slug>` | func; template `plugin_fixtures_form` | P2 | text such as "W W D L W" |
| last meeting | line on the match page | P2 | the previous match of the same two sides; map link from the venue entry `map_url`, else `venue_text` |
| CSS hooks | `.fx`, `.fx-list`, `.fx-row`, `.fx-score`, `.fx-outcome`, `.fx-state`, `.fx-table`, `.fx-deductions`, `.fx-next`, `.fx-form` | P2, P3 | `.fx-outcome` prints the text W, D or L, never colour only |
| state classes | `is-home`, `is-away`, `is-off`, `is-win`, `is-draw`, `is-loss` | P2, P3 | `is-off` marks postponed, cancelled and abandoned |

## 12. Tables and migrations per part

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `001_core.sql` | creates the 8 tables below | P1 | written by P1 alone |
| `002_results.sql` | creates the 3 result tables below | P3 | written by P3 alone |
| migration rules | later parts only `ALTER` or add tables, never edit an applied file | contract | plugin role, no functions or triggers; P2 adds no table; nothing else is numbered here |
| `fx_seasons` | table | P1 | |
| `fx_competitions` | table | P1 | points `win` 3, `draw` 1, `loss` 0, `forfeit` 0; `bonus_enabled` false; `tie_breakers` array, default `difference`, `scored`, `head_to_head`, `wins`, editable per competition |
| `fx_divisions` | table | P1 | |
| `fx_sides` | table | P1 | name, `team_slug` (ours) or NULL, manager name, manager email; deleted with the side |
| `fx_matches` | table | P1 | `entity_id`, `state`, `version` (the ICS SEQUENCE), `result_id` |
| `fx_results` | table | P1 | history: who, when |
| `fx_deductions` | table | P1 | |
| `fx_jobs` | table | P1 | generator and import batches |
| `fx_result_tokens` | table | P3 | `used_at`; token hashes |
| `fx_mail_queue` | table | P3 | |
| `003_club_fixes.sql` | adds the tables and index set below | P3 | |
| `fx_secrets` | table | 0.1.2 | `name`, `value`; the result link signing key |
| `fx_cache_gen` | table | 0.1.2 | one row, `gen`, bumped by each write |
| `fx_standings_cache` | table | 0.1.2 | `key`, `gen`, `body`; a row is valid while `gen` matches |
| `off_at` | column of `fx_result_tokens` | 0.1.2 | set by the first "did not go ahead" report; one per link |
| `fx_manual_rows` | table | P3 | position, team, P, W, D, L, F, A, Pts, `updated_on` |
| reserved, not built | confirm or dispute, `match_moved` mail | contract | no column is needed in the first release |

## 13. Mail templates

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `result_request_morning` | template | P3 | to the side manager, match day morning |
| `result_request_after` | template | P3 | to the side manager, after the match |
| `result_received` | template | P3 | to the office |
| `match_moved` | reserved, not built | contract | full tier |

## 14. Tokens

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| result link | `<match id>.<side id>.<expires unix>.<HMAC-SHA256 base64url>` | P3 | opens the site page `/results?t=<token>`; `GET /r/{token}` redirects there when the site has a `/results` page |
| `result_key` | row in `fx_secrets` | P3 | per site, created on first use; 0.1.1 kept it in `kv`, which 0.1.2 still reads |
| expiry | 23:59 site time on the `result_link_days` day after kick-off | P3 | default the second day |
| one result per match | `UPDATE fx_matches SET result_id=... WHERE id=$1 AND result_id IS NULL` | P3 | the loser of a race sees the stored result |
| storage | hashed in `fx_result_tokens` with `used_at` | P3 | expired rows deleted by `maintain` |
| free score text | needs the sender's outcome pick | P3 | |
| did not go ahead | a reason only | P3 | the office sets `postponed`, `cancelled` or `abandoned` |

## 15. members additions

Names for the two members parts; the parts write the code, this file edits nothing in `plugins/members`. Migration numbers are the next free ones on members main when each part starts (after the association parts; 016 is the last on 2026-12-27). The members version is the next release after the one on main.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `renews_month` | tier column | M1 | month of the season renewal date |
| `renews_day` | tier column | M1 | day of the season renewal date |
| `instalments_end_at_renewal` | tier column | M1 | monthly instalments stop at the renewal date |
| `first_payment` | setting, `prorate` or `full`, default `prorate` | M1 | first period pro-rated or the full season |
| `billing_cycle_anchor` | Stripe parameter | M1 | the next renewal date; the amount is always the server's |
| `cancel_at` | Stripe parameter | M1 | the renewal date, for instalments |
| `cancel_at_period_end` | Stripe parameter | M1 | |
| `subscription_data[metadata][hm_tier]` | Stripe metadata key | M1 | |
| `people` | table | M2 | membership id, name, dob, tier id |
| `person_answers` | table | M2 | sealed value or plain |
| `consents_people` | table | M2 | |
| `seal_opens` | table | M2 | who opened what, when |
| `office_only` | flag on a `directory_fields` entry | M2 | hidden from the member |
| `sensitive` | flag on a `directory_fields` entry | M2 | stored sealed; opened only by `sensitive_roles` |
| `payer` | field scope | M2 | asked once per membership |
| `each_person` | field scope | M2 | asked for every person |
| `age_cutoff_month` | setting, 9 | M2 | month of the cut-off date for age groups |
| `age_cutoff_day` | setting, 1 | M2 | day of the cut-off date |
| `age_groups` | setting, list of name, min age and max age | M2 | ages on the cut-off date |
| `sensitive_roles` | setting, default `owner` | M2 | roles that may open sealed answers |
| `people_retention_seasons` | setting, 2 | M2 | seasons a lapsed person is kept |
| People | admin tab | M2 | |
| `data.seal` | permission | M2 | not a warning permission: a new permission, so the owner ticks it on the update (grants stay) |
| export and erase | the existing `/export/me` route and the erase code | M2 | must cover `people` and sealed answers |
| `prune` | existing cron, 1h | M2 | the retention job for `people_retention_seasons` lives here |
| `stripe_events` | existing table | M1 | webhooks stay signed and idempotent through it |
| `shares_identity` | manifest key, true | M2 | with `access_provider`; core asks the provider for `access.visitor` only when its range admits `0.32.0` (and `access.gate` from `0.33.0`), so the range must admit 0.32.0 and 0.33.0 and not 0.31, for example `>=0.32.0 <0.35.0`; `page_path_fallback` stays unavailable; the form follows the association contract § 20 G1 |

## 16. class-booking additions

Names for the three class-booking parts; this file edits nothing in `plugins/class-booking`. Migration numbers are the next free ones after class-booking main (006 is the last on 2026-12-27); the version is the next `0.1.x`. CB1 and CB3 are consumers: their range must not admit 0.31 (`access.read` and `access.identity` need SDK 0.32 or later in the SDK load check); the provider (members) carries the `0.32.0` rule of section 15.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `signin_mode` | setting gains `site` (enum `own` or `site`, default `own`) | CB1 | in `site` mode the customer is the access provider's per-plugin `subject` plus verified `email` from `access.visitor`; sign-in goes to the provider's `/signin?next=<book url>`; `class_signin` prints nothing; every failure falls back to a public visitor |
| My bookings | card of `class_account` on the provider's `/account` | CB1 | |
| `booking` | class rule (table `cb_class_rules`, keyed by class entry id, created by CB1, altered by CB2; not `cb_rules`, which holds weekly timetable rules, so one-off sessions follow their class), `open` or `none` | CB1 | |
| `who_may_book` | class rule, `everyone`, `members` or `tiers` | CB1 | |
| `book_tiers` | class rule, tier slugs | CB1 | tiers that may book |
| `included_tiers` | class rule, tier slugs | CB1 | tiers for which the booking is included |
| `access.read` | permission | CB1 | needs SDK 0.32 or later |
| `access.identity` | permission (warning) | CB1 | widened access: the owner confirms the update; needs SDK 0.32 or later |
| `cb_bookings`, `cb_waitlist` | existing tables | CB2 | `cb_bookings` has `session_id`, `starts_at`, `ends_at`; attendees are deleted with their booking |
| `retention_months` | existing setting, 24 | CB2 | |
| `cb_attendees` | table | CB2 | booking id, first name, dob, sort |
| `cb_saved_attendees` | table | CB2 | customer id, first name, dob |
| `max_attendees` | setting, 4 | CB2 | |
| `min_age`, `max_age` | columns of `cb_class_rules` | CB2 | kept in that table, not in the `class` schema, so the kit's schema stays equal to the appendix |
| `cb_register` | table | CB3 | booking or attendee, mark `present`, `absent` or `late`, walk-in name |
| `register_link_hours_before` | setting, 2 | CB3 | |
| `GET /register/{token}` | public | CB3 | served at `/p/class-booking/register/{token}`, `private, no-store` |
| `POST /register/{token}` | public | CB3 | |
| Instructors | admin tab | CB3 | instructor entry to email; never on the public `instructor` entry |

The used-by rows of class-booking's contract (neutral page type, ledger kind, time columns, `signin_mode`) are the ones this programme takes.

## 17. Kit `club`, theme and site type

Club and sport words are allowed in this section and in the appendices (kit labels); the plugin names above stay neutral.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| kit | `club` | club-kit | directory `kits/club`, title "Sports club", version `0.1.0`; `sdk` the lowest range that covers its plugins |
| plugins | 8 of 8 | club-kit | `members`, `class-booking`, `fixtures`, `event-calendar`, `event-tickets`, `payment-links`, `popups`, `form-alerts` |
| grants | `members` grant all; the others grant all except care permissions | club-kit | the owner ticks `entities.write.own` for fixtures and `access.identity` for class-booking |
| plugin ranges | fixtures `^0.1`; class-booking from the CB3 release up to `<0.2.0`; members from the M2 release up to `<1.0.0` (the next release after 0.3.0 is outside `^0.1`); the others as released | club-kit | the form `{name, range, grant}` |
| theme | `kasumi`, activate | club-kit | `>=0.<club minor>.0 <1.0.0`, the release that ships the club pieces (expected `>=0.2.0 <1.0.0`) |
| `requires` | `content.access` | club-kit | for the gated Members' area page |
| schemas | 6 of 16 | club-kit | `team`, `venue`, `class`, `instructor`, `class-booking-page`, `match` |
| `match` in the kit | `.schema` = `schemas/match.json` verbatim, settings `{"url_pattern": "/matches/{slug}"}` | club-kit | check-kit step 4 compares it with the plugin file |
| pages | 25 of 32 | club-kit | the table of section 5 |
| menus | `header`, `footer` | club-kit | at most 24 items in all |
| `header` menu | Teams `/teams`, Fixtures `/fixtures`, Results `/results`, Tables `/tables`, Training `/schedule`, Join `/subscribe`, Sponsors `/sponsors`, News `/news`, Sign in `/signin` | club-kit | |
| `footer` menu | Find us `/find-us`, Events `/events`, About `/about`, Committee `/committee`, Safeguarding `/safeguarding`, Policies `/policies`, Volunteer `/volunteer`, Contact `/contact`, Privacy `/privacy` | club-kit | |
| switches | `homepage: home` | club-kit | |
| comments | `settings.comments` off on every type | club-kit | |
| forms | none in the kit | club-kit | kits cannot carry forms until `kit-forms` ships; the kit README tells the owner to build them; a later kit bump adds `requires: kit.forms` |
| check-kit `omit_paths` | `members:/enrol` | club-kit | the club has no courses; the kit lane adds one case line `club) omit_paths+=" members:/enrol"` to `scripts/check-kit.sh` (`/directory` is omitted by default) |
| theme sections list | `kasumi <section>` lines | club-kit | in `scripts/kit-theme-sections.txt` |
| theme work | lane `kasumi-club` adds to theme `kasumi` | kasumi-club | an Extend of kasumi, not a new theme; the kit activates `kasumi`; studio pages render as before |
| theme layouts | `single-team`, `archive-team`, `single-venue`, `archive-venue` | kasumi-club | `archive-team` is grouped by `section` |
| theme settings | `crest`, `primary`, `secondary` (already in kasumi), `sport_name`, `status_bar` | kasumi-club | `sport_name` feeds `SportsTeam` JSON-LD (with `memberOf`); `status_bar` (default off) is the slot for popups in `base.html` |
| theme sections | `logo_strip` (core), `results_strip` (theme-owned, no `fx-` prefix; the kit puts it on `/` and lists `kasumi results_strip` in `scripts/kit-theme-sections.txt`) | kasumi-club | calls the fixtures funcs; never defines `section-<fixtures section>` or `section-members_*` |
| site type | `site-types/club` | site-type-club | seeds only the 5 kit-owned schemas, never `match`; `like: post` |
| site type and `match` | not seeded | site-type-club | fixtures owns `match`, and core refuses to install a plugin whose content type already exists, so a seeded `match` would block the fixtures install or leave entries the plugin cannot update (`not_owned`); a site made from the type gets `match` when fixtures is installed, and demo fixtures come from the plugin's CSV import or generator after that |

## 18. File sets per part

Shared files are written one part at a time, serial P1, then P2, then P3: `plugin.json`, `go.mod`, `go.sum`, `migrations/`, `exports_wasip1.go`, `plugin.go`, the `http_handle` route table file, `README.md`, `manifest_test.go` and `ui/*` (P3 adds its Results and Tables tabs there after P1). `CONTRACT.md` is append only.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| P1 files | `admin_*.go`, `generate*.go`, `csv*.go`, `store*.go`, `entities*.go`, `migrations/001_core.sql`, `ui/*`, `plugin.json` | P1 | the P1 brief also names `admin.go` and `import_*.go`; they belong to P1 |
| P2 files | `page_*.go`, `sections/fixtures_list.html`, `sections/results_list.html`, `sections/next_match.html`, `partials/team.html`, `ics*.go`, `jsonld*.go`, `funcs*.go` | P2 | |
| P3 files | `standings*.go`, `sections/standings_table.html`, `results_*.go`, `token*.go`, `mail*.go`, `migrations/002_results.sql`, admin tabs Results to add and Tables (edits in `ui/*`, after P1) | P3 | |
| M1, M2 files | `plugins/members` only | M1, M2 | names in section 15 |
| CB1 to CB3 files | `plugins/class-booking` only | CB1, CB2, CB3 | names in section 16 |

## 19. Upfront defaults

- Training URL: `/schedule` titled Training, with `/pricing` "Training prices", `/new-here` "New to training" and `/book`.
- Versions: fixtures `0.1.0`; class-booking the next `0.1.x`; members the next release after main's; kit `0.1.0`.
- Family price: both per-person and family tiers.
- Attendees: names are saved in class-booking per customer.
- Instructor notes: no medical marker for instructors.
- Tie-breakers: `difference`, `scored`, `head_to_head`, `wins`, editable per competition.
- Points: 3 for a win, 1 for a draw, 0 for a loss, 0 for a forfeit; bonus points off.
- A postponed or cancelled match stays published with its state.
- Shared `/signin` and `/account`: one kit page each carries the members and the class-booking section.

## 20. Renamed

| Was | Now |
|---|---|
| `email.send` | `mail.send` |
| 15 `entity_fields` | 16 (all listed in section 4) |
| `timezone` default `site.info.time_zone` | `""`: `site.info` when the host answers outside a run, else `"UTC"` |
| `entities.slug_taken` suffix | core's suffix from `entities.create` |
| `fixtures_team` | partial `plugin/fixtures/team` |
| `club_feed` | `all_feed` |
| `age_cutoff` | `age_cutoff_month` and `age_cutoff_day` |
| Coaches tab | Instructors tab |
| SDK `^0.32` for `shares_identity`, `access.read`, `access.identity` | a range that admits 0.32.0 and 0.33.0 and not 0.31 (members); not 0.31 (class-booking) |
| members "next 0.1.x" | the next release after the version on main |
| `/training` Training page | `/schedule` titled Training |
| `/p/fixtures/calendar/<team slug>.ics` and `/p/fixtures/calendar/all.ics` | `GET /calendar/{file}` (`<slug>.ics`, `all.ics`) |
| `SportsOrganization` in site settings | none; core prints the organisation from Settings > Business, the theme prints `SportsTeam` per team only |
| kit ranges `^0.1` for members and class-booking | members from the M2 release; class-booking from the CB3 release |
| Teams intro page | the `team` archive `/teams` |
| "`match` comes with fixtures, not in the kit" | the kit carries `match` verbatim |
| tie-breakers "head-to-head" | `head_to_head` |

Added beyond the first plan: the P3 admin routes of section 8 (`GET /admin/results`, `POST /admin/matches/{id}/result`, `POST /admin/matches/{id}/resend`, `GET /admin/tables`, `POST /admin/tables`, `POST /admin/deductions`); the shared `/signin` and `/account` pages; the Instructors tab for the neutral label.

## 21. Appended by P2

Rows added after the first release of this file; nothing above is changed.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `match <match slug> <field>` | func; template `plugin_fixtures_match`; fields `last_meeting`, `directions_url`, `venue`, `calendar_url`, `state` | P2 | plain text; added by P2 for the match page |
| `plugin/fixtures/match` | partial, file `partials/match.html` | P2 | themes call `{{ template "plugin/fixtures/match" . }}` on the `match` single layout; last meeting, directions, add to calendar; uses the funcs, so it is cached |
| UID host | `<match entry id>@fixtures.hatamoto` | P2 | clarifies the `<site host>` of the calendar route in section 7: plugin routes receive no host, so the UID uses a constant host; the entry id never changes when a match moves |

## Appendix: match schema

The `.schema` of the kit entry is `schemas/match.json` verbatim (kit schema parity); no second copy is kept here, so it cannot drift. Only the entry wrapper is fixed:

```json
{"slug": "match", "name": "Matches", "settings": {"url_pattern": "/matches/{slug}"}}
```

## Appendix: team schema

Kit schema; club words are allowed here.

```json
{
  "slug": "team",
  "name": "Teams",
  "schema": {
    "type": "object",
    "title": "Team",
    "description": "A team of the club.",
    "properties": {
      "section": {
        "type": "string",
        "title": "Section",
        "enum": [
          "senior",
          "junior",
          "masters",
          "social",
          "other"
        ],
        "default": "senior"
      },
      "age_group": {
        "type": "string",
        "title": "Age group",
        "x-hm-field": "plaintext"
      },
      "gender": {
        "type": "string",
        "title": "Gender",
        "x-hm-field": "plaintext"
      },
      "level": {
        "type": "string",
        "title": "Level",
        "x-hm-field": "plaintext"
      },
      "league_url": {
        "type": "string",
        "title": "League page",
        "format": "uri"
      },
      "training_summary": {
        "type": "string",
        "title": "Training",
        "x-hm-field": "plaintext"
      },
      "coach_email": {
        "type": "string",
        "title": "Coach email",
        "description": "A role address; it is public.",
        "format": "email"
      },
      "squad_photo": {
        "type": "string",
        "title": "Squad photo",
        "x-hm-field": "image"
      },
      "sponsor_name": {
        "type": "string",
        "title": "Sponsor",
        "x-hm-field": "plaintext"
      },
      "sponsor_logo": {
        "type": "string",
        "title": "Sponsor logo",
        "x-hm-field": "image"
      },
      "sponsor_url": {
        "type": "string",
        "title": "Sponsor link",
        "format": "uri"
      }
    },
    "x-hm-order": [
      "section",
      "age_group",
      "gender",
      "level",
      "league_url",
      "training_summary",
      "coach_email",
      "squad_photo",
      "sponsor_name",
      "sponsor_logo",
      "sponsor_url"
    ]
  },
  "settings": {
    "url_pattern": "/teams/{slug}",
    "archive_path": "/teams"
  }
}
```

## Appendix: venue schema

Kit schema.

```json
{
  "slug": "venue",
  "name": "Venues",
  "schema": {
    "type": "object",
    "title": "Venue",
    "description": "A ground or hall where the club plays or trains.",
    "properties": {
      "address": {
        "type": "string",
        "title": "Address",
        "x-hm-field": "plaintext"
      },
      "map_url": {
        "type": "string",
        "title": "Map link",
        "format": "uri"
      },
      "parking": {
        "type": "string",
        "title": "Parking",
        "x-hm-field": "plaintext"
      },
      "surfaces": {
        "type": "string",
        "title": "Surfaces",
        "x-hm-field": "plaintext"
      },
      "access_notes": {
        "type": "string",
        "title": "Access notes",
        "x-hm-field": "plaintext"
      }
    },
    "x-hm-order": [
      "address",
      "map_url",
      "parking",
      "surfaces",
      "access_notes"
    ]
  },
  "settings": {
    "url_pattern": "/venues/{slug}",
    "archive_path": "/venues"
  }
}
```

## Appendix: class schema (labelled Session)

class-booking's appendix schema verbatim. Only `name`, the title and `settings` differ from it; properties never change, and class-booking has no `entity_schema`, so there is no parity check. CB2's age rules stay out of the schema.

```json
{
  "slug": "class",
  "name": "Sessions",
  "schema": {
    "type": "object",
    "title": "Session",
    "description": "A class on the timetable, linked from sessions.",
    "properties": {
      "summary": {
        "type": "string",
        "title": "Summary",
        "x-hm-field": "plaintext"
      },
      "duration_minutes": {
        "type": "integer",
        "title": "Length (minutes)",
        "minimum": 5,
        "maximum": 480,
        "default": 50
      },
      "level": {
        "type": "string",
        "title": "Level",
        "enum": [
          "All levels",
          "Beginner",
          "Intermediate",
          "Advanced"
        ],
        "default": "All levels"
      },
      "intensity": {
        "type": "integer",
        "title": "Intensity",
        "description": "1 gentle, 2 moderate, 3 strong.",
        "minimum": 1,
        "maximum": 3,
        "default": 2
      },
      "category": {
        "type": "string",
        "title": "Category",
        "description": "Products that apply to a category match this text.",
        "x-hm-field": "plaintext"
      },
      "what_to_bring": {
        "type": "array",
        "title": "What to bring",
        "items": {
          "type": "string"
        },
        "x-hm-field": "lines"
      },
      "gallery": {
        "type": "array",
        "title": "Gallery",
        "items": {
          "type": "string",
          "x-hm-field": "image"
        },
        "maxItems": 12
      }
    },
    "required": [
      "duration_minutes"
    ],
    "x-hm-order": [
      "summary",
      "duration_minutes",
      "level",
      "intensity",
      "category",
      "what_to_bring",
      "gallery"
    ]
  },
  "settings": {
    "url_pattern": "/training/{slug}"
  }
}
```

## Appendix: instructor schema (labelled Coach)

class-booking's appendix schema verbatim; only `name`, the title and `settings` differ. Instructor emails are never fields of this public type.

```json
{
  "slug": "instructor",
  "name": "Coaches",
  "schema": {
    "type": "object",
    "title": "Coach",
    "description": "A person who teaches classes.",
    "properties": {
      "photo": {
        "type": "string",
        "title": "Photo",
        "x-hm-field": "image"
      },
      "role": {
        "type": "string",
        "title": "Role",
        "x-hm-field": "plaintext"
      },
      "short_bio": {
        "type": "string",
        "title": "Short bio",
        "x-hm-field": "plaintext"
      },
      "specialties": {
        "type": "array",
        "title": "Specialties",
        "items": {
          "type": "string"
        },
        "x-hm-field": "lines"
      },
      "instagram": {
        "type": "string",
        "title": "Instagram",
        "format": "uri",
        "pattern": "^$|^https://(www\\.)?instagram\\.com/[A-Za-z0-9._]{1,30}/?$"
      }
    },
    "x-hm-order": [
      "photo",
      "role",
      "short_bio",
      "specialties",
      "instagram"
    ]
  },
  "settings": {
    "url_pattern": "/coaches/{slug}",
    "archive_path": "/coaches"
  }
}
```

## Appendix: class-booking-page schema

As in class-booking's appendix.

```json
{"slug": "class-booking-page", "name": "Booking pages", "schema": {"type": "object", "properties": {}}, "settings": {"url_pattern": "/{path}"}}
```

## Appended by P3

New rows for the tables above; no existing row changes.

| Section | Name | Value | Phase/owner | Notes |
|---|---|---|---|---|
| §7 | public route order | `publicRoutes` first | P3 | public routes are dispatched before the role check (`publicRoutes` in `routes.go`), so a link needs no session |
| §9 | `office_email` | `""` | P3 | gets `result_received` when a result comes in by link; empty sends none |
| §10 | `maintain` | also drops mail rows | P3 | `maintain` deletes `fx_mail_queue` rows older than 30 days |
| §12 | `fx_results` P3 columns | `outcome`, `forfeit_side`, `home_bonus`, `away_bonus`, `report_line`, `side_id`, `off_reason` | P3 | added by `ALTER` in `002_results.sql`; `report_line` is not an entry field (the schema's `report` is a link), so `results_list` may print it as a P2 follow-up |
| §8 | admin routes | `GET /admin/results`, `POST /admin/matches/{id}/result`, `POST /admin/matches/{id}/resend`, `GET /admin/tables`, `POST /admin/tables`, `POST /admin/deductions` | P3 | roles owner and editor |
| §11 | section `standings_table` | `sections/standings_table.html` | P3 | content from `standingsContent`; the `/tables` page path binds it |

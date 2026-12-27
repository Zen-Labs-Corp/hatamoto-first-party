# fixtures

Seasons, competitions, fixtures, results and league tables for any two-sided game, with result links for managers, calendar feeds and a round-robin generator.

This release covers seasons, competitions, divisions, sides and fixtures (add one by one, import from CSV or generate a round robin), results entered by team managers through a link or by the office, and league tables. It also publishes them: fixtures and results pages, a next-match card, team and match page blocks, calendar feeds and search data.

## Use

Open admin > Plugins > Fixtures. Create a season, then a competition with its points rules and tie-breaker order, then a division inside it. Add the sides of the division (name, an optional link to a `team` entry, a default `venue` entry, and a private manager name and email). Then add fixtures one by one, import them from CSV, or generate a round robin for a division.

Each fixture is a published `match` entry on the site, written by the plugin in small batches. The `match` content type is created from `schemas/match.json` when the plugin is installed. Set its URL pattern to `/matches/{slug}` unless a kit already does. A postponed match stays published with its state and reason.

The owner and editors can add and edit. Only the owner can delete.

### Results

The Results to add tab lists matches that have kicked off without a result, and postponed ones. Enter a score (or a score text with who won, a forfeit, bonus points when the competition has them, and a line for the website), or set what happened: postponed, cancelled, abandoned or rearranged with a new kick-off. A correction adds a new entry to the result history; the match points to the latest one.

Each side's manager gets a signed result link by mail: at 08:00 on match day, and again a few hours after the expected end. The link opens the site page `/results?t=...`, where the result form is a section of the page; links of earlier versions redirect there. Without a `/results` page the plugin keeps the page of its own route, which cannot send the form in browsers. The link works until 23:59 on day N after kick-off (`result_link_days`), accepts one result per match and shows what was sent. The page can also report "the match did not go ahead", which the office sees in the list; a link reports it once. Keep `?t=` out of analytics and logs: the link is the key to the result. Resend link queues the mail again; it goes out within 5 minutes. When a result comes in by link, the office email (if set) gets a note.

### Tables

The Tables tab shows each division's table, computed from the played results with the competition's points rules and tie-breaker order. Points deductions are listed under the table with their reason. A manual table (typed or pasted rows with a last-updated date) replaces the computed one until it is cleared. The section `standings_table` prints the tables on the `/tables` page.

## Settings

Open the plugin's settings tab in admin > Plugins.

- `timezone` (default empty): an IANA name such as `Europe/London`. Empty uses the site time zone when the host provides it, else UTC.
- `default_duration_minutes` (default 105): length of a match, for the calendar end time.
- `mail_from_name` (default empty): the name that signs result mails.
- `all_feed` (default on): serves `all.ics`, the calendar of every team. Team feeds are always served.
- `result_mail_morning` (default on): send the first result link at 08:00 on match day.
- `result_mail_after_hours` (default 2): hours after the expected end of the match for the second link.
- `result_link_days` (default 2): the link works until 23:59 on this day after kick-off.
- `office_email` (default empty): gets a mail when a result comes in by link; empty sends none.

## Permissions

- `db`: seasons, competitions, divisions, sides, fixtures and write batches.
- `kv`: reads the signing key that 0.1.1 kept; 0.1.2 keeps it in its database.
- `settings`: its own settings.
- `entities.read`: links sides and fixtures to team and venue entries.
- `entities.write.own`: creates, updates and deletes its own `match` entries, at most 15 per call within the host limit of 60 a minute (Handle with care).
- `mail.send`: result links to side managers and the result note to the office.
- `log`: operational lines with ids and host error codes only.

## Data kept

- Tables `fx_seasons`, `fx_competitions`, `fx_divisions`, `fx_sides`, `fx_matches`, `fx_jobs`, `fx_results`, `fx_deductions`, `fx_result_tokens`, `fx_mail_queue` and `fx_manual_rows` in the plugin's own schema.
- The manager name and email of a side are kept until the side is deleted or the owner or an editor clears them. They are never shown on the site.
- Season data is kept until the owner deletes the season, which deletes its match entries in batches.
- Generator and import job rows are deleted 7 days after they finish.
- Result history: who entered each result, when, and every correction.
- Result-link tokens are stored hashed and deleted after they expire.
- Mail queue rows hold no addresses (the manager email is read from the side when a mail is sent) and are deleted after 30 days.
- Manual table rows are kept until the division is deleted.
- A season holds one match per competition, two sides and kickoff; entering the same slot again is refused with a message.
- Nothing about visitors is stored.

## Import CSV

Admin > Fixtures > Import CSV. Choose sides or fixtures, paste or pick the file, press Check for a dry run that lists the problem rows by line and writes nothing, then Import valid rows. The first row is the header; column names are lower case.

Sides columns (`name` is required): `name`, `division`, `team`, `manager_name`, `manager_email`.

Fixtures columns (`date`, `time`, `home`, `away` are required): `date`, `time`, `home`, `away`, `competition`, `division`, `round`, `venue`.

At most 2000 rows and 256 KiB per file. Dates look like `2026-09-05`, times like `14:00`, in the plugin time zone.

## Generate

Pick a division and press Generate round robin. The circle method gives every side one match per round; for home and away the second half mirrors the first with home and away swapped. With an odd number of sides one side rests each round: the preview shows the bye, and no match is written for it. A division that already has matches cannot be generated again.

Entries are written in batches of 15 while the progress panel is open and by the hourly job, so a restart resumes where it stopped. 132 matches take about 3 minutes. The host allows 60 entry writes a minute, so a 2,640-match season takes about 45 minutes. Pending entries are also written every 5 minutes by the mail job; until a match entry is written, its block shows the latest score.

## Public pages

`/fixtures` and `/results` list matches as a table with column headers. They are never page-cached, so a new result shows at once. `/tables` shows the league tables of the season.

- `/fixtures` shows the next 14 days; `/results` the last 14 days, newest first. 20 rows a page.
- Filters are plain links, no script: `team` (team entry slug), `competition`, `season` (ids), `venue` (`home` or `away`) and `page`. A filter opens the whole future (fixtures) or past (results). A value that is not valid is ignored and never printed.
- A result prints its score (`3-1`, or the text entered, such as `245/7 v 198 all out`) and, for our team, W, D or L as text, never colour alone. A match between two of our own sides or between two other sides has no W, D or L.
- If the page has no `fixtures_list` or `results_list` block, one is added.

## Sections and partials

Themes style the `.fx-*` classes (`fx`, `fx-list`, `fx-row`, `fx-score`, `fx-outcome`, `fx-state`, `fx-table`, `fx-next`, `fx-form`) and the state classes `is-home`, `is-away`, `is-off`, `is-win`, `is-draw`, `is-loss`.

- Sections: `fixtures_list`, `results_list` and `next_match` (the next match of a team when the block has a `team` field, else of the club).
- Partials, for a theme's single layouts, with the entry as the current data: `{{ template "plugin/fixtures/team" . }}` on a `team` page (next 3 matches, last 5 results, form, calendar link) and `{{ template "plugin/fixtures/match" . }}` on a `match` page (state, last meeting, venue and directions, add to calendar).

Both partials and the next-match section only call the template functions below, so the pages that use them stay cached and refresh when a match changes.

## Template functions

Plain text, empty when there is nothing to show. Fields for the first three: `date`, `time`, `opponent`, `venue`, `home_away`, `competition`, `url`; `last_result` adds `score` and `outcome`.

- `plugin_fixtures_next_match "<team slug or empty>" "<field>"`
- `plugin_fixtures_last_result "<team slug>" <n> "<field>"` (n from 1 to 10)
- `plugin_fixtures_upcoming "<team slug>" <n> "<field>"`
- `plugin_fixtures_form "<team slug>"`: the last five outcomes, oldest first, such as `W W D L W`.
- `plugin_fixtures_match "<match slug>" "<field>"`: `last_meeting`, `directions_url` (the venue entry's map link), `venue`, `calendar_url`, `state`.

## Calendar feeds

`/p/fixtures/calendar/<team slug>.ics` is the feed of one team and `/p/fixtures/calendar/all.ics` of every team of the club. Both are public, set no cookie and are cacheable for 15 minutes. They cover 30 days back to a year ahead, at most 500 matches. A side that is not one of ours has no feed (404), and `all.ics` is 404 when `all_feed` is off.

Each match is one event with the UID `<match entry id>@fixtures.hatamoto`. The entry id never changes, so a moved match updates the event in a subscribed calendar: `SEQUENCE` is the match version, which rises on every change. Times are UTC, the end is the start plus `default_duration_minutes`. A postponed match is `TENTATIVE`; a cancelled or abandoned one is `CANCELLED`.

## Search data

The tables are cached until the next write, at most 5 minutes. A page shows 12 divisions, then a notice and a "More divisions" link. These pages are `private, no-store` by the host, so a CDN does not cache them (a host limit).

The page of a `match` entry gets a `SportsEvent` in its structured data: start and end, home and away team, the venue (with its map link when the venue entry has one) and the event status (scheduled, postponed or cancelled).

## Limits

- The host allows 60 entry writes a minute; the plugin writes at most 15 per call and the progress panel polls every 20 seconds.
- 2000 rows and 256 KiB per CSV import.
- Lists show 50 fixtures per page in admin and 20 on the public pages.
- The mail cron runs every 5 minutes and sends up to 10 mails a run.
- A manual table has up to 40 rows.

## Build

From the repository root: `scripts/build-plugin.sh plugins/fixtures`.

## License

Apache-2.0.

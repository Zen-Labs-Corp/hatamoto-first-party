# fixtures

Seasons, competitions, fixtures, results and league tables for any two-sided game, with result links for team managers, calendar feeds and a round-robin generator.

This release covers seasons, competitions, divisions, sides and fixtures: add one by one, import from CSV or generate a round robin. Results, tables, calendar feeds and result links arrive in later releases.

## Use

Open admin > Plugins > Fixtures. Create a season, then a competition with its points rules and tie-breaker order, then a division inside it. Add the sides of the division (name, an optional link to a `team` entry, a default `venue` entry, and a private manager name and email). Then add fixtures one by one, import them from CSV, or generate a round robin for a division.

Each fixture is a published `match` entry on the site, written by the plugin in small batches. The `match` content type is created from `schemas/match.json` when the plugin is installed. Set its URL pattern to `/matches/{slug}` unless a kit already does. A postponed match stays published with its state and reason.

The owner and editors can add and edit. Only the owner can delete.

## Settings

Open the plugin's settings tab in admin > Plugins.

- `timezone` (default empty): an IANA name such as `Europe/London`. Empty uses the site time zone when the host provides it, else UTC.
- `default_duration_minutes` (default 105): length of a match, for the calendar end time.
- `mail_from_name` (default empty): the name that signs result mails, used by a later release.

## Permissions

- `db`: seasons, competitions, divisions, sides, fixtures and write batches.
- `kv`: the signing key of result links (used by a later release; asked now so the release asks once).
- `settings`: its own settings.
- `entities.read`: links sides and fixtures to team and venue entries.
- `entities.write.own`: creates, updates and deletes its own `match` entries, at most 15 per call within the host limit of 60 a minute (Handle with care).
- `mail.send`: result links to side managers (a later release; asked now).
- `log`: operational lines with ids and host error codes only.

## Data kept

- Tables `fx_seasons`, `fx_competitions`, `fx_divisions`, `fx_sides`, `fx_matches` and `fx_jobs` in the plugin's own schema.
- The manager name and email of a side are kept until the side is deleted or the owner or an editor clears them. They are never shown on the site.
- Season data is kept until the owner deletes the season, which deletes its match entries in batches.
- Generator and import job rows are deleted 7 days after they finish.
- A season holds one match per competition, two sides and kickoff; entering the same slot again is refused with a message.
- Nothing about visitors is stored.

## Import CSV

Admin > Fixtures > Import CSV. Choose sides or fixtures, paste or pick the file, press Check for a dry run that lists the problem rows by line and writes nothing, then Import valid rows. The first row is the header; column names are lower case.

Sides columns (`name` is required): `name`, `division`, `team`, `manager_name`, `manager_email`.

Fixtures columns (`date`, `time`, `home`, `away` are required): `date`, `time`, `home`, `away`, `competition`, `division`, `round`, `venue`.

At most 2000 rows and 256 KiB per file. Dates look like `2026-09-05`, times like `14:00`, in the plugin time zone.

## Generate

Pick a division and press Generate round robin. The circle method gives every side one match per round; for home and away the second half mirrors the first with home and away swapped. With an odd number of sides one side rests each round: the preview shows the bye, and no match is written for it. A division that already has matches cannot be generated again.

Entries are written in batches of 15 while the progress panel is open and by the hourly job, so a restart resumes where it stopped. 132 matches take about 3 minutes.

## Limits

- The host allows 60 entry writes a minute; the plugin writes at most 15 per call and the progress panel polls every 20 seconds.
- 2000 rows and 256 KiB per CSV import.
- Lists show 50 fixtures per page.

## Build

From the repository root: `scripts/build-plugin.sh plugins/fixtures`.

## License

Apache-2.0.

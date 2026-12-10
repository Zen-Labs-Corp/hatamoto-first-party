# stats: install stats receiver as a plugin

Receives the opt-in install stats ping that Hatamoto sends once a day
(`POST /p/stats/v1/ping`, a Basic body of exactly `install`, `version` and `channel`,
or a Detailed body with plugin, theme and health data, and optionally the site's
address and on/off feature flags) and shows the totals to the
site owner on the plugin's admin page. It is only useful on the
site that receives the pings (hatamoto.dev).

## Privacy: what hatamoto.dev keeps

- **Stored, Basic ping**: the install ID (a random 32-character hex string the
  install made for itself), the Hatamoto version, the update channel (`stable`,
  `edge` or `canary`) and the UTC day the ping arrived.
- **Stored, Detailed ping** (installs that opted in to detailed reports), in
  addition: the operating system and CPU architecture, the PostgreSQL major
  version, the install's age as a bucket (0, 1, 3, 6, 12, 24 or 36 months), whether
  the background worker runs, the active theme's name and version, the name,
  version and enabled flag of every installed plugin signed by a first-party key,
  the number of other (self-built or unsigned) plugins, and health counts since the
  last report: panics, 5xx responses, render errors, errors per listed plugin,
  failed and rolled-back updates, failed migrations. An install may also send
  eight on/off or bucket feature flags (comments, static mode, single sign-on,
  forms, off-site backups, CSP enforcement, WordPress import, and a language-count
  bucket of 1, 2-3 or 4+; nothing about content or visitors), and its site's
  address (`host`): the public domain name (for example `example.com`), or its
  public IP address when it has no public domain. Each is stored only when the
  install sends it.
- **Never stored**: the address a ping comes from (the plugin host never passes
  one to a plugin; `host` is an address the install chose to send, never derived
  from the connection),
  request headers (including the User-Agent), cookies, or the request body. The
  plugin reads no header except `Content-Type`, and logs nothing. The names of
  self-built plugins are never sent, only their count.
- **Retention**: one row per install and day for the current month and the 13
  full months before it (up to about 14 months), for Basic data and for each
  detailed table (environment, theme and health in one row, plus one row per plugin).
  After that the daily rows of a month are folded into one row per install and
  month, and the daily rows are deleted. The host lives only in the daily rows and
  is dropped at that fold, whether it is a domain or an IP; monthly rows have no host. The monthly row holds the version, channel,
  environment, theme, plugin versions and feature flags last seen that month; health and error
  counts are summed over the month. The install IDs are kept in those monthly rows
  with no end date.
- **Who sees it**: only the site owner, as totals on the plugin's admin page, plus
  an Active installs table listing every install seen in the last 30 days (host,
  a domain or an IP, when one was reported, version, channel, last seen; no install
  ID), and a Features in use table. The host is self-reported and
  unverified: any install can send any valid domain or public IP. It is
  display-only; the plugin never fetches or links a host. There is no public stats page, no
  per-install page, no export.
- **Request log**: Hatamoto itself logs every request, including these. That log
  keeps method, path, time, status, size, duration, the address of the proxy in
  front of Hatamoto and the user agent, never the body, and is rotated by the
  system journal. The plugin cannot change that.
- **Reset**: an install that resets its ID shows up as a new install; the old ID is
  not linked to the new one.

What an install sends, and how to turn it off, is described in Hatamoto's install
stats documentation on https://hatamoto.dev/docs.

## Set up

1. Install the plugin (Admin > Settings > Plugins) and grant its one permission,
   `db`. Until `db` is granted the ping route answers `503`.
2. Open the **Install stats** page (owner only).

## How it works

- **Ping**: `POST /p/stats/v1/ping` is a public route. It accepts a JSON body
  (`Content-Type: application/json`) in one of two shapes, told apart by the `level` key.
  - Basic (at most 1 KiB): an object with exactly the three keys `install` (32
    lowercase hex), `version` (a release version such as `v1.8.2` or `v1.8.2-rc.1`,
    up to 64 characters, no build metadata) and `channel` (`stable`, `edge`,
    `canary`). Extra, missing, repeated or differently-cased keys, non-string
    values and trailing data answer `400` (a bad value in a known key answers `422`).
  - Detailed (at most 16 KiB): the three keys plus `"level":"detailed"`, `os`,
    `arch`, `postgres`, `age_months`, `worker`, `theme`, `plugins` (at most 100,
    unique, sorted by name), `other_plugins` and `health` (with `plugin_errors`
    keyed by listed plugin name, or `other`), and these optional top-level keys:
    `host`, a lowercase domain name (letters, digits and hyphens), labels of 1-63
    characters, at most 253 in all, at least one dot, no trailing dot, port or
    path, with an all-digit last label not allowed, or a public IP literal in
    canonical form. An IP literal is rejected when it is private, loopback,
    link-local, shared (CGNAT), documentation, multicast or reserved, an
    IPv4-mapped IPv6 address, or written with a zone, brackets, a port, a mask or
    leading zeros; IPv6 must be lowercase, compressed as RFC 5952 writes it and
    inside `2000::/3`. The flags `comments_on`, `static_mode`, `sso_on`,
    `forms_in_use`, `offsite_backups_on`, `csp_enforced` and `wp_imported` are
    JSON booleans and `locales_bucket` is `"1"`, `"2-3"` or `"4+"`. An absent
    flag is stored as NULL (not sent), a same-day report without a flag keeps the
    value stored earlier. An invalid `host` or flag, a wrong type or `null`
    answers `422`; a Basic body with a `host` or flag key still answers `400`. Every nested object is checked the
    same strict way: exact keys, once each, exact case, right types, counts in
    range. Any violation answers `422`; invalid JSON or trailing data answers `400`.
  A body over its cap answers `413`, another content type `415`. Rejected bodies
  never touch the database. A valid ping answers `204` with an empty body. A
  second ping the same UTC day replaces that day's rows for the install, including
  its plugin list (a plugin that is gone vanishes). A Detailed ping also counts as
  a Basic one, so the existing totals do not change.
- **Admin page**: `GET /api/v1/p/stats/overview?days=7|30|90|365` (owner only, default
  30; the admin page opens on 365): active installs (seen in the window), installs seen today, new installs,
  split by version (top 3, then minor groups, then other) and by channel, and a
  13-month trend. With detailed reports it also returns the number of reporting
  installs, plugin and theme adoption (from each install's latest report in the
  window), the count of installs with self-built plugins, health per install-day,
  and errors per install-day by plugin and core version. A plugin's error rate on a
  core version is its error count divided by the install-days that listed it. The
  jump flag marks a plugin on a core version when at least 3 installs report it
  there, its rate is above zero and at least twice the rate on the next lower
  core version with data in the window. It returns `features`: among the installs
  whose newest report in the window carries at least one flag, how many there are
  (`reports`, the denominator of the page's percents; reports from cores that send
  no flags are not counted), how many have each flag on and how many are in each
  language bucket. It also returns `sites`: every install
  active in the last 30 days (whatever `days` says) with the version, channel and
  day of its newest ping and the host (domain or IP) of its newest report that carried one (`""`
  when none did), newest first, installs with a host first, at most 1,000 rows.
- **Rollup**: the `rollup` cron job (hourly) folds months older than the
  retention window, oldest first, up to 3 months per run. It is a cron job, so it
  only runs while Hatamoto's background worker is running; the clock restarts
  when the server or the plugin restarts. Each month is one atomic
  statement, so a partial run loses nothing and re-running changes nothing.
  Reads are correct before the rollup has run.
- **Permissions**: `db` only.
- **Tables**: `installs_daily` (install, day, version, channel) and
  `installs_monthly` (install, month, version, channel); for detailed reports
  `detail_daily` (with the optional `host` and the eight nullable flag columns),
  `plugins_daily`, `detail_monthly` (the flag columns, no host) and `plugins_monthly`.

## Build, test, install

Needs Go 1.27.3 and the public SDK (`hatamoto.dev/sdk`).

```sh
go vet ./... && go test ./...
rm -rf build && mkdir -p build
CGO_ENABLED=0 GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o build/plugin.wasm .
cp plugin.json build/ && cp -r migrations ui build/
```

Release and install, by the site owner:

1. Merge to `main` with CI green, bump `version` in `plugin.json` (start `1.0.0`)
   and tag `vX.Y.Z` on the merge commit.
2. Build into `build/` as above.
3. Pack and sign with the first-party key, using the CLI built from a Hatamoto
   checkout: `go run ./cmd/hatamoto plugin pack <path>/build --key <key file> --out stats-X.Y.Z.hmp`.
   The key stays with the owner, never in the repo or CI.
4. Install on the site: Admin > Settings > Plugins > upload the `.hmp` and tick
   `db`, or `hatamoto package install stats-X.Y.Z.hmp --grant db` on the host.
   Migrations run on the grant. To update, bump the version and repeat; grants are kept.
5. Check it live: send a ping with `curl -X POST -H 'Content-Type: application/json'
   -d '{"install":"6f1c0a9e5b7d4e28a3c1f09d7b2e4a65","version":"v1.8.2","channel":"edge"}' https://hatamoto.dev/p/stats/v1/ping`
   (expect `204`), then open the admin page.

The plugin must be live before a Hatamoto release with install stats reaches the
stable channel. It is not listed in the public plugin registry.

## Limits

- The overview is eleven queries (headline, channels, versions, trend, and seven for
  detailed reports, the last the Active installs list) and builds the splits and the jump flag in the plugin. The
  detailed queries return at most 1,000 rows each (the Active installs list too) and have not been measured at
  scale.
- The first four queries (headline, channels, versions, trend) were measured on a
  local PostgreSQL with 10,000 installs that pinged every day for 13 months (about 4 million daily rows, the worst
  case), the four queries together take under 1 second, for a 7, 30 or 90 day
  window. The 365-day window reads about four times the rows of the 90-day one. More installs scale it about linearly; it has not been measured
  beyond 10,000.
- The version split shows at most 1,000 versions by name; any further versions
  are summed into "other", so the bars always add up to the active installs.
- The public route is rate limited by Hatamoto (10 requests per second, burst 30).
- Days are UTC days, computed in the plugin, not by the database.

## License

Apache License 2.0, see [LICENSE](LICENSE).

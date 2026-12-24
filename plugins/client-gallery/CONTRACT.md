# Client-gallery contract

Canonical names for client-gallery and for the kits, site types and themes that use it. Later releases may append; never rename or renumber. Neutral words only: gallery, set, file, visitor, pick, note, list, download (`photo` appears only in the fixed names `?photo=`, `client_gallery_photo`, `cg-photo`).

The Phase column names the part that ships each item: `contract` (this file, the manifest and the schema file), `scaffold` (data, admin, migration 001), `view` (public pages, door, find), `proof` (picks, notes, send), `deliver` (downloads, mail, cron bodies, data deletion).

## 1. Plugin

| Name | Value | Phase | Notes |
|---|---|---|---|
| name | `client-gallery` | contract | folder, manifest `name`, route prefix `/p/client-gallery/` |
| description | Private galleries on your own domain: sets from private media folders, a door with password or email, picks with a limit, downloads and closing dates. | contract | manifest `description` |
| version | `0.1.0` | contract | released by the release part, not by the contract part |
| `sdk` | `^0.32` | contract | fleet core contract section 1; `go.mod` requires `hatamoto.dev/sdk v0.33.0` (the lowest published SDK at or above 0.32) |
| DB schema | `plugin_client_gallery` | scaffold | one schema per plugin |
| admin `ui` title | `Client galleries` | scaffold | roles owner and editor |

Permissions (manifest `permissions`, all asked from 0.1.0 so the install review never changes between phases):

| Name | Care | Phase | Reason |
|---|---|---|---|
| `db` | plain | scaffold | galleries, sets, visitors, sessions, picks, notes, sends, downloads log, mail log, door failures |
| `settings` | plain | scaffold | gallery defaults (section 8) |
| `mail.send` | plain | view | invite, picks sent, reminders, closing notice, find links (section 9) |
| `media.read` | plain | scaffold | list folders and files for the set picker |
| `media.private` | Handle with care | scaffold | list private folders and mint expiring links to their files (`media.sign`, `media.bundle`) |
| `entities.write.own` | Handle with care | scaffold | one `gallery` entry per gallery so `/g/<code>` resolves; the entry holds no names |
| `client.key` | Handle with care | view | pseudonymous visitor keys to limit wrong passwords and PINs; no address stored |
| `site.scripts` | Handle with care, optional | view | optional `assets/plugin.js` (lightbox, arrow keys, swipe, picks without reload); everything works without it |

## 2. Content type `gallery`

| Name | Value | Phase | Notes |
|---|---|---|---|
| manifest `entity_schema` | `gallery` | contract | needs `entities.write.own`; `entity_fields` is exactly `["no_index","seo"]` (the plugin writes the entry name, status, `no_index` and `seo`, nothing else) |
| schema file | `schemas/gallery.json` | contract | `{"type":"object","title":"Gallery",...,"properties":{}}`; no properties, so no names can be stored in the entry |
| entry name | `Private gallery` | scaffold | never the client's name |
| entry slug | 10 characters `[a-z0-9]`, random | scaffold | the gallery code in `/g/<code>` |
| entry `no_index` | `true` | scaffold | per entry, with `seo.include_in_llms_txt: false` |
| kit settings `url_pattern` | `/g/{slug}` | contract | applied by a kit; the plugin owns the type, a kit applies only settings |
| kit settings `sitemap.exclude` | `true` | contract | `{"sitemap":{"exclude":true}}` |
| kit settings `comments` | `{"mode":"hidden"}` | contract | |
| kit settings `archive_path` | none | contract | no archive, never listed |
| URL pattern check | before the first `entities.create` | scaffold | a plugin package cannot carry type settings, so without a kit the type serves `/{slug}`; the plugin checks that the `gallery` type gives `/g/<slug>` (create the entry, compare the returned path, delete it) and otherwise refuses with a plain message naming the setting: Settings > Content types > Gallery > URL pattern `/g/{slug}` |

## 3. Pages

| Name | Value | Phase | Notes |
|---|---|---|---|
| `page_path_prefixes` | `["/g/"]` | contract | gallery pages `/g/<code>`; uncached, `Vary: Cookie` |
| `page_paths` | `["/galleries"]` | contract | the find page; a kit page with slug `galleries` holds the `client_gallery_find` section |
| `page_query` key `set` | set key (slug of the folder name, `[a-z0-9-]`) | view | missing or unknown: the first set |
| `page_query` key `photo` | file id (media UUID) inside the current set | view | the single file page; unknown: the set grid |
| `page_query` key `view` | `2`..`n` (tile page, 120 tiles each), `favourites`, `send`, `download` | view | `favourites` and `send` by proof, `download` by deliver; anything else: first tile page |
| `view` values of downloads | `download`, `download-wrong`, `download-wait`, `download-off`, `download-error`, `download-preview`, `download-limit-<h>`, `download-parts-<size>-<what>` | deliver | set by the download route on its 303 answer; `<h>` is the hours to wait, `<size>` `web` or `full`, `<what>` `all`, `favourites` or `set` |
| `view` values of unsubscribe | `unsubscribe-<token>`, `unsubscribed` | deliver | the confirm view and its done view, on the door section |
| `page_query` key `preview` | 64 hex, the owner preview token | view | a live preview row of the gallery opens it without the door |
| `view` values `wrong`, `wait`, `sent` | door: wrong answer, locked for now; find: reply | view | set by the routes on their 303 answer; nothing is rendered by a route |
| noindex | `/g/*` by the entry `no_index`; `/galleries` by a `render.head` robots meta | view | `render.page` cannot set headers, so no `X-Robots-Tag` |

## 4. Sections

Shipped by the plugin as section packs (`sections/<type>.html`, defining `section-<type>`) with working default markup and `assets/plugin.css`. A theme restyles them through the classes of section 5 and does not redefine them. Props are the minimum each phase renders; a later phase only adds keys.

| Name | Props | Phase | Notes |
|---|---|---|---|
| `client_gallery_door` | `title`, `date`, `count`, `closes`, `mode` (`password`, `email`, `both`), `password` and `email` (booleans set from `mode`), `action`, `error`, `wait` | view | never shows a file before access; `link` mode skips the door; `mode` empty means an error only, no form; deliver adds `notice` and `unsubscribe_action` for the unsubscribe confirm view |
| `client_gallery_grid` | `title`, `cover`, `message`, `sets` (`[{key, label, href, current}]`), `tiles` (`[{id, thumb, href, name, picked}]`), `more_href`, `picked`, `limit`, `closed`, `error`, `can_pick`, `pick_action`, `favourites_href`, `send_href` (and `tiles[].full`) | view | proof adds `can_pick`; deliver adds `download` (`{action, back, modes, sizes, pin, parts, file, hint, busy, error}`) for `view=download`, and `download_href` on tiles |
| `client_gallery_photo` | `set_label`, `index`, `total`, `prev_href`, `next_href`, `back_href`, `src`, `name`, `picked`, `count`, `limit`, `full`, `set_key`, `id` | view | proof adds `note`, `can_pick`, `pick_action`, `note_action`; deliver adds `download_href` (the single-file download view) |
| `client_gallery_picks` | `count`, `limit`, `left`, `sent`, `sent_at`, `message`, `action`, `tiles`, `view`, `can_send`, `title`, `back_href` | proof | renders `view=favourites` and `view=send` |
| `client_gallery_find` | `heading`, `intro`, `action`, `sent` | view | `heading` and `intro` are set by the kit page; one reply for every address |

## 5. Markup classes

Wrapper on every gallery section: `<div class="cg" data-cg-mode="dark">`. State is in attributes, not modifier classes: `aria-current="page"` on the current tab, `aria-pressed` on the pick button, `disabled` on buttons that do nothing yet.

| Name | Element | Phase | Notes |
|---|---|---|---|
| `cg` | wrapper | view | with `data-cg-mode="dark"` |
| `cg-door` | door form | view | |
| `cg-error` | door and form messages | view | |
| `cg-cover` | cover image above the tabs | view | `large` signed link |
| `cg-message` | the owner's gallery message | view | plain text |
| `cg-tabs` | set tab list | view | |
| `cg-tab` | one set tab | view | `aria-current` on the current |
| `cg-grid` | tile grid | view | |
| `cg-tile` | one tile | view | `loading="lazy"` thumbnail |
| `cg-more` | next tile page link | view | `?view=<n>` |
| `cg-photo` | single file view | view | |
| `cg-nav` | previous and next links | view | work without scripts |
| `cg-heart` | pick button | proof | a labelled button with `aria-pressed` |
| `cg-count` | "38 of 60" pick counter | proof | |
| `cg-note` | note form | proof | |
| `cg-picks` | favourites and send panel | proof | |
| `cg-download` | download form | deliver | |
| `cg-closed` | closed notice | view | no tiles, no links minted |
| `cg-find` | find form | view | |

## 6. Routes

Mounted under `/p/client-gallery`. `{code}` is the gallery code (entry slug), `{id}` the gallery id, `{visitor}` a visitor id, `{token}` an unsubscribe token.

Public (`"public": true`):

| Name | Value | Phase | Notes |
|---|---|---|---|
| door | `POST /door/{code}` | view | password and/or email; sets cookie `s`; lockout per gallery and per `client.key` window |
| pick | `POST /pick/{code}` | proof | add or remove a pick; limit server-side |
| note | `POST /note/{code}` | proof | at most 500 characters, plain text |
| send | `POST /send/{code}` | proof | once; reopened only by the owner |
| download | `POST /download/{code}` | deliver | PIN check, then 303 to a signed link; `Location` is the path of the minted URL (`/-/pm/<token>`), never the absolute URL |
| find | `POST /find` | view | same reply for every address; one mail per address per hour |
| unsubscribe confirm | `GET /unsubscribe/{token}` | deliver | 303 to the confirm view (`view=unsubscribe-<token>`); changes nothing (mail link scanners fetch it) |
| unsubscribe | `POST /unsubscribe/{token}` | deliver | stops reminders for that visitor only; the one-click target of `List-Unsubscribe-Post` |

Admin (roles owner and editor unless marked owner):

| Name | Value | Phase | Notes |
|---|---|---|---|
| list | `GET /admin/galleries` | scaffold | title, files, sets, status, closes, picks in, downloads |
| create | `POST /admin/galleries` | scaffold | |
| read | `GET /admin/galleries/{id}` | scaffold | |
| update | `POST /admin/galleries/{id}` | scaffold | |
| delete | `POST /admin/galleries/{id}/delete` | scaffold | deletes the entry and every row of the gallery |
| folders | `GET /admin/folders` | scaffold | private folders with counts |
| preview | `GET /admin/galleries/{id}/preview` | scaffold | owner preview session, never counted as a visitor |
| picks | `GET /admin/galleries/{id}/picks` | proof | |
| picks CSV | `GET /admin/galleries/{id}/picks.csv` | proof | |
| reopen picks | `POST /admin/galleries/{id}/picks/reopen` | proof | |
| invite | `POST /admin/galleries/{id}/invite` | deliver | |
| extend | `POST /admin/galleries/{id}/extend` | deliver | 30 days or a typed date |
| close | `POST /admin/galleries/{id}/close` | deliver | |
| reopen | `POST /admin/galleries/{id}/reopen` | deliver | new closing date, reminders reset |
| activity | `GET /admin/galleries/{id}/activity` | deliver | |
| delete visitor | `POST /admin/galleries/{id}/visitors/{visitor}/delete` | deliver | owner |
| delete data | `POST /admin/galleries/{id}/data/delete` | deliver | owner; keeps the gallery shell |

## 7. Cookie, cron and hooks

| Name | Value | Phase | Notes |
|---|---|---|---|
| cookie | `s` | contract | browser name `hmp_client-gallery_s`, HttpOnly, Lax; one random token, the browser cookie lasts 30 days; sessions are server-side per (token, gallery) and end at gallery close or expiry; every successful door post mints a fresh token, so unlocking a second gallery in the same browser signs the visitor out of the first (they enter it again). A password or link list belongs to the session that made it: a new session (cleared cookies, a changed password, 30 days gone, a preview) starts an empty list |
| cron `expiry` | every `1h`, export `on_cron_expiry` | contract | view purges expired sessions, door failures after 24 h and the mail log after 90 days; deliver adds reminders and closing |
| cron `retention` | every `24h`, export `on_cron_retention` | contract | deliver deletes visitors (with their picks, notes, sends, downloads, visits, sessions and mail log rows), then the downloads and mail log rows left, of galleries closed more than `retention_months` ago, in batches of 200; the gallery, sets and files stay |
| hook `render.page` | `/g/*` and `/galleries` | scaffold | stub by scaffold; pages by view (door, closed notice, grid, single file, owner preview, find) |
| hook `render.head` | `/galleries` and `/g/*` | view | adds `<meta name="robots" content="noindex, nofollow">`; no host call |
| manifest `render_page.full_blocks` | `true` | view | keeps the kit's find heading and intro when the plugin fills the block |
| manifest `limits.hook_timeouts_ms` `render.page` | `2000` | view | pages make up to two db and two `media.sign` calls |
| hook `http_handle` | routes of section 6 | scaffold | |

## 8. Settings and tables

Settings keys (`settings_schema`; no secrets, no `writeOnly`):

| Name | Default | Phase | Notes |
|---|---|---|---|
| `default_access` | `password` | contract | enum `password`, `email`, `both`, `link` |
| `default_pin_full` | `true` | contract | full-size downloads need a 4-digit PIN |
| `default_close_months` | `12` | contract | 0 means never; counted from the gallery date |
| `default_pick_limit` | `0` | contract | 0 means no limit |
| `retention_months` | `12` | contract | visitor data deleted this many months after close |
| `reminder_days` | `[7, 1]` | contract | days before close, at most 4 |
| `downloads_per_day` | `5` | contract | ZIP downloads per visitor per day; single files are not limited but logged |
| `owner_email` | `""` | contract | where the picks mails go and the address printed in mails; empty: no picks mail to the owner (the Picks panel still lists them) |

Gallery column `downloads` (`cg_galleries`) takes `all`, `favourites` or `none`.

Tables (prefix `cg_`), all created by migration `001_init.sql`, so later phases add no migration:

| Name | Holds | Phase | Notes |
|---|---|---|---|
| `cg_galleries` | gallery, client name and email, entry id and entry address (`entry_url`), access, PIN hash, limits, dates, invite time, message | scaffold | |
| `cg_sets` | ordered private folders of a gallery | scaffold | one folder belongs to one gallery |
| `cg_files` | files of each set in order, file name | view | refreshed at save |
| `cg_visitors` | visitor email or link visitor, first and last seen, unsubscribed, `pick_count`, `pick_cap` (in 001) | scaffold | used from view |
| `cg_sessions` | session token hash, gallery, visitor, password version, expiry | scaffold | used from view |
| `cg_picks` | picks per list | scaffold | used from proof |
| `cg_notes` | notes per file | scaffold | used from proof |
| `cg_sends` | sent picks with message and time | scaffold | used from proof |
| `cg_downloads` | downloads log: visitor, file or bundle, what (file, favourites, all, set), size, time | scaffold | used from deliver |
| `cg_visits` | days a visitor entered or downloaded, one row per visitor and day | deliver | activity view; deleted with the visitor |
| `cg_mail_log` | mails sent, kept 90 days | scaffold | used from view |
| `cg_find_limits` | one row per address hash, one find mail per hour by atomic upsert, purged after 1 h | view | used from view (find) |
| `cg_door_fails` | per-gallery wrong password and PIN counter, 24 h | scaffold | used from view |

## 9. Mail templates

Sent through `mail.send` from the site sender; the body names the owner's address (no Reply-To).

| Name | To | Phase | Notes |
|---|---|---|---|
| `invite` | client | deliver | link, closing date, password only when the owner ticks it |
| `picks_sent_owner` | owner (`owner_email`) | proof | list, message, the admin path to the picks view (the admin address is private) |
| `picks_sent_client` | client | proof | copy of the sent list |
| `reminder` | client and visitors who entered with an email | deliver | at each `reminder_days`, once each; unsubscribe link |
| `closed` | client | deliver | the gallery has closed |
| `find_links` | the address typed on `/galleries` | view | links of its open galleries |

## 10. Core names

Copied verbatim from the fleet core contract (sections 1, 2, 4 and 5). The core contract wins when it differs.

| Name | Kind | Phase | Value |
|---|---|---|---|
| `^0.32` | sdk range | contract | plugins and kits declare `^0.32` |
| `media.private` | permission | scaffold | gates `media.sign` and `media.bundle`; with `media.read`, `media.list` and `media.get` include private items without a URL |
| `media.private` | kit feature name | contract | listed in a kit's `requires` |
| `kit.forms` | kit feature name | contract | a kit may carry `forms[]` |
| `media.sign` | host function | view | `{"ids": [string], "size": "thumbnail\|medium\|large\|original", "ttl_s": int, "download": bool?, "filename": string?}` -> `[{"id": string, "url": string, "expires_at": string}]`; ids at most 500, `ttl_s` 60..86400 |
| `media.bundle` | host function | deliver | `{"ids": [string], "size": "thumbnail\|medium\|large\|original", "name": string, "ttl_s": int}` -> `{"parts": [{"url": string, "bytes": int}]}`; ids at most 10000, parts at most 4 GiB, 2 bundle streams at once per site |
| `/-/pm/<token>` | reserved path | view | signed media links; `Cache-Control: private, no-store`, noindex |

Other core names used (not in the fleet contract; existing SDK names):

| Name | Kind | Phase | Notes |
|---|---|---|---|
| `plugin.entity-write` | kit feature name | contract | a kit that applies `gallery` settings lists it |
| `entities.write.own` | permission | scaffold | SDK 0.27 |
| `client.key` | permission | view | SDK 0.27 |
| `entities.create`, `entities.delete` | host functions | scaffold | own type only |

## 11. Phases

| Phase | Owns |
|---|---|
| contract | `plugin.json` name, description, version, sdk, permissions, `entity_schema`, `page_path_prefixes`, `page_paths`, `page_query`, `cookies`, `cron`, `settings_schema`; `schemas/gallery.json`; empty `migrations/`; this file |
| scaffold | migration `001_init.sql` with every table of section 8; admin `ui/`; admin routes list to preview; entry create and delete; the URL pattern check of section 2; stub exports `render.page`, `on_cron_expiry`, `on_cron_retention`; route declarations of section 6 |
| view | door, grid, single-file and find sections; `assets/plugin.css`, optional `assets/plugin.js`; routes door and find; cookie `s` sessions; lockout; `find_links` mail; `render.head` robots meta for `/galleries` |
| proof | picks section; `cg-heart`, `cg-count`, `cg-note`, `cg-picks`; routes pick, note, send; admin picks, CSV, reopen picks; `picks_sent_owner`, `picks_sent_client` |
| deliver | download keys and `cg-download`; routes download and unsubscribe; admin invite, extend, close, reopen, activity, delete visitor, delete data; `invite`, `reminder`, `closed`; cron bodies |

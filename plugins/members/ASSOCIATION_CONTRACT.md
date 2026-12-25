# Members: association contract

Canonical names for the directory (E1), dues (E2) and gated media (E3) additions to `members`, the `kazahana` association styles, the `association` site type and the `association` kit. Later releases may append; never rename or renumber.

Written 2026-12-20 against members 0.1.12 (`sdk ^0.33`, SDK module v0.33.0), core SDK 0.36.0 and kazahana 1.6.0. Every addition is off by default: a site that updates `members` sees no change until the owner turns a feature on.

## 1. Rules and owners

The owner column of every table uses one of these values.

| Owner | Ships |
|---|---|
| `members-directory` | E1: member directory, profiles, listing consent |
| `members-dues` | E2: invoice payment, free sign-up switch, renewals |
| `members-gated-media` | E3: `access.check` answers for media |
| `members-release` | version bump, `CHANGELOG.md` entry, README "Requires Hatamoto" line, registry |
| `site-type-association` | `site-types/association/` seed |
| `kazahana-association` | association layouts and styles in `kazahana` |
| `kazahana-release` | the kazahana release that carries them |
| `association-kit` | `kits/association/` |
| `association-release` | kit release and registry entry |

Rules:

- Members names are neutral: no "association", "trade body" or "guild" in a key, setting, default copy or section name. Kit, theme file and site-type names may carry "association".
- Each lane adds code in its own new files and touches a shared file only in the block § 8 names. The second lane to merge rebases.
- Lanes do not edit `CHANGELOG.md`, `version` or the README "Requires Hatamoto" line. Each lane puts its changelog lines in its PR body and `members-release` writes the `## 0.1.13` entry.
- Card and bank data never reach the site.
- If another migration lands on main first, a lane takes the next free number and appends a row here. A shipped number is never changed.
- Core owns the SDK media reference and the feature names. This document copies them; the fleet core contract wins on any difference.

## 2. Versions

| Item | Value | Owner | Notes |
|---|---|---|---|
| members release | `0.1.13` | `members-release` | from 0.1.12 on main (the first brief assumed 0.1.1, then 0.1.2; both are superseded). E1, E2 and E3 ship in this one release. Only `members-release` edits `version`. |
| registry today | members 0.1.12 | | the first brief recorded 0.1.1 |
| members `sdk` while the gap in § 20 is open | `^0.33` | `members-directory` | unchanged from today |
| members `sdk` after the core fix | `^0.34` | `members-directory` | needed by `page_path_fallback`; moves in a later release |
| members `sdk` for gated media | no valid range today | `members-gated-media` | see § 20, E3 is blocked. The first brief named `^0.32`. |
| publisher kit | `kits/publisher/kit.json` members range `^0.1.9` | | admits 0.1.13 (`>=0.1.9 <0.2.0`), so the publisher kit needs no change |
| kazahana | `^1.<minor kazahana-release ships>` | `kazahana-release` | main is 1.6.0, so expect `^1.7`; the first brief expected `^1.5` |
| `requires` (kit) | `content.access`, `media.access` | `association-kit` | both present in core |

Kit plugin ranges:

| Plugin | Range | Version on main | Superseded brief value |
|---|---|---|---|
| `members` | `^0.1.13` | 0.1.12 (0.1.13 unreleased) | `^0.1` with a README note "needs 0.1.2" |
| `event-calendar` | `^0.9` | 0.9.0 | `^0.8` |
| `event-tickets` | `^0.7` | 0.7.4 | `^0.6` |
| `downloads` | `^0.1` | 0.1.0 | none |
| `form-alerts` | `^0.1` | 0.1.1 | none |
| `share-buttons` | `^0.1` | 0.1.0 | none |
| theme `kazahana` | `^1.<minor kazahana-release ships>` | 1.6.0 | `^1.5` |

Every plugin in the kit is granted `grant: all`.

## 3. Core facts used

| Name | Value | Notes |
|---|---|---|
| `page_path_prefixes` | SDK 0.27 | already used by members for `/courses/` |
| `page_path_fallback` | SDK 0.34 | manifest `true`; the base page is the prefix without its slash (`/directory`); core calls `render.page` with the full path and `path_found`/`title` come back from the plugin; a real page at the path always wins; one owner per prefix; the response is `private, no-store`; the base page's JSON-LD is dropped |
| `access.check` with media | SDK 0.32 | the value carries `media {id, level}`; the SDK media reference is owned by the fleet core contract |
| `access.gate` | SDK 0.33 | gate section `<plugin>_gate` receives `{media_id, level, tiers?}` for media and answers 403; no `kind: file` is provided |
| `access.visitor` | SDK 0.32 | members is asked for the visitor's level on gated media |
| `render.head` | kind `jsonld` | kinds are `meta`, `link`, `script-src`, `jsonld`; the site organisation id is `<origin>#organization` |
| `sitemap.urls` | file `misc` | additions only |
| features | `content.access`, `media.access` | both present in core (SDK 0.36.0) |
| page query cap | 16 keys | `page` counts when declared |

## 4. Routes, page paths and `page_query`

### Page paths

| Name | Value | Owner | Notes |
|---|---|---|---|
| `page_paths` | `/directory` | `members-directory` | added to `/subscribe /signin /welcome /account /enrol` |
| `page_path_prefixes` | `/directory/` | `members-directory` | added to `/courses/`; no other plugin owns it |
| `page_path_fallback` | `true` | `members-directory` | only after the gap in § 20 closes |
| profile URL, final | `/directory/<slug>` | `members-directory` | through `page_path_fallback`; title is the listing name |
| profile URL, until then | `/directory?member=<slug>` | `members-directory` | key `member` in `page_query`; canonical with the query |

Fallback answer rules: `path_found: true` only for a listed slug under `/directory/`; `path_found: false` for every other fallback call, including `/courses/<x>`, which keeps today's 404. A lapsed, hidden or unknown slug is a 404. A real page at `/directory/<slug>` wins over the fallback, so the kit never ships one (§ 18).

### `page_query`

Sixteen keys, the cap.

| # | Key | Owner | Notes |
|---|---|---|---|
| 1 | `from` | existing | |
| 2 | `join` | existing | |
| 3 | `sent` | existing | |
| 4 | `e` | existing | |
| 5 | `t` | existing | |
| 6 | `session_id` | existing | |
| 7 | `claim` | existing | |
| 8 | `course` | existing | |
| 9 | `offer` | existing | |
| 10 | `q` | `members-directory` | free-text search |
| 11 | `type` | `members-directory` | tier |
| 12 | `letter` | `members-directory` | initial letter, for example `letter=H` |
| 13 | `page` | `members-directory` | result page |
| 14 | `f1` | `members-directory` | first filter field |
| 15 | `f2` | `members-directory` | second filter field |
| 16 | `member` | `members-directory` | profile slug while the clean URL is unavailable |

Owner-defined fields cannot be declared statically, so filters use two fixed slots: `f1` and `f2` are the first and second field with `filter: true` in `directory_fields` order. The Fields form refuses a third filter field. The first brief's example `/directory?q=timber&sector=merchant&page=2` is written `/directory?q=timber&f1=merchant&page=2` when Sector is the first filter field. `sector` and `region` are only the keys of the suggested field set (§ 5), never query keys.

### HTTP routes

| Route | Owner | Notes |
|---|---|---|
| `POST /directory/profile` | `members-directory` | save own listing |
| `POST /directory/withdraw` | `members-directory` | withdraw consent and unlist |
| `GET/POST /admin/directory` | `members-directory` | Waiting, Listed, Hidden |
| `GET/POST /admin/directory/fields` | `members-directory` | owner only |
| `POST /invoice` | `members-dues` | start an invoice sign-up or renewal |
| `GET /invoice/confirm` | `members-dues` | emailed confirm link for a signed-out visitor |
| `GET /admin/renewals` | `members-dues` | owner only |
| `GET /admin/renewals.csv` | `members-dues` | owner only |
| `/admin/members/{id}/delete`, `/export/me`, `/subscribe`, `/signin`, `/welcome`, `/account` | existing | `members-directory` adds data to erase and export (§ 8) |

### Cron

| Name | Every | Owner | Notes |
|---|---|---|---|
| `renewals` | `1h` | `members-dues` | renewal reminders; new, `send` is not reused |
| `prune` | existing | `members-directory` | also hides listings of lapsed members |

## 5. Settings

Existing keys that matter here: `retention_months`, `past_due_grace_days` (7), `stripe_secret_key`, `stripe_webhook_secret`, `stripe_tax`. Kits cannot set plugin settings, so every owner step is in § 18.

| Key | Type | Default | Range or values | Owner | Notes |
|---|---|---|---|---|---|
| `directory_enabled` | bool | `false` | | `members-directory` | off: `/directory` answers 404 and nothing is listed |
| `directory_mode` | string | `public` | `public`, `members` | `members-directory` | `members` needs a current plan to see the directory |
| `directory_approval` | bool | `true` | | `members-directory` | a first listing waits for the office; later edits go live at once |
| `directory_intro` | string | empty | | `members-directory` | text above the search |
| `directory_consent_text` | string | neutral sentence about showing the name and chosen details | | `members-directory` | |
| `directory_consent_version` | int | `1` | >= 1 | `members-directory` | bumps when the consent text changes |
| `directory_fields` | list | empty | at most 16 entries | `members-directory` | entry: `key`, `label`, `kind`, `options`, `visibility`, `filter` |
| `directory_page_size` | int | `24` | 1 to 48 | `members-directory` | |
| `free_signup` | bool | `true` | | `members-dues` | `true` is today's behaviour |
| `invoice_days_until_due` | int | `30` | 7 to 90 | `members-dues` | sent as `days_until_due` |
| `invoice_first_access` | string | `until_due` | `until_due`, `none` | `members-dues` | access while the first invoice is open |
| `renewal_reminder_days` | int | `30` | 0 to 90, 0 is off | `members-dues` | |
| `renewal_reminder_card` | bool | `false` | | `members-dues` | also remind members who pay by card |

`directory_fields` entry:

| Key | Type | Values |
|---|---|---|
| `key` | string | lowercase letters, digits, underscore; unique |
| `label` | string | |
| `kind` | string | `text`, `long_text`, `url`, `email`, `phone`, `select`, `multi_select` |
| `options` | list of strings | for `select` and `multi_select` |
| `visibility` | string | `public`, `members` |
| `filter` | bool | at most two entries may set it; they fill `f1` and `f2` in list order |

Suggested field set (offered by the Fields form, not a default): Sector (`sector`, select, filter), Region (`region`, select, filter), Website (`website`, url), Phone (`phone`, phone, members only), Email (`email`, email, members only), Contacts (`contacts`, long_text, members only).

## 6. Access levels

| Level | Grants | Notes |
|---|---|---|
| `members` | any active session while `free_signup` is `true` (today) | free sign-ups count |
| `members` | a current plan while `free_signup` is `false` | current means paid, in grace (`past_due_grace_days` from `past_due_since`), or complimentary (`holdsPaid` or a comp grant) |
| `paid` | a paid plan, or one in grace | unchanged |
| `tiers` | the named tiers | unchanged |

- With `free_signup` off, `/subscribe` drops the free card and `/signin` signs in existing members only.
- Members-only directory details always need a current plan, whatever `free_signup` says.
- A free sign-up cannot be listed in the directory.
- Media (E3) follows the same level rules as entries.

## 7. Tables and migrations

Filled below.

## 8. Files per part and shared-file ownership

Filled below.

## 9. Sections and props

Filled below.

## 10. Admin tabs

Filled below.

## 11. Stripe invoices

Filled below.

## 12. Mails

Filled below.

## 13. Hooks, sitemap, JSON-LD

Filled below.

## 14. Tests named

Filled below.

## 15. `resource` schema

Filled below.

## 16. Theme

Filled below.

## 17. Site-type seed

Filled below.

## 18. Kit

Filled below.

## 19. Verification

Filled below.

## 20. Gaps and open items

Filled below.

## 21. Name index

Filled below.

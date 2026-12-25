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

Filled below.

## 4. Routes, page paths and `page_query`

Filled below.

## 5. Settings

Filled below.

## 6. Access levels

Filled below.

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

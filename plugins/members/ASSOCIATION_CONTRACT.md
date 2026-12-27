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
| members `sdk` while the gap in § 20 is open | `>=0.32.0 <0.34.0` (release 0.1.13, with E3) | `members-release` | replaces today's `^0.33`; E1 keeps the `?member=<slug>` URL, which needs no fallback. Without E3 it stays `^0.33`. |
| members `sdk` after the core fix | `^0.34` | `members-release` | needed by `page_path_fallback`; moves in a later release |
| members `sdk` for gated media | `>=0.32.0 <0.34.0`, with `limits.hook_timeouts_ms["access.gate"]` dropped | `members-release` | requested by E3; see § 20. The first brief named `^0.32`. It cannot coexist with `page_path_fallback`. |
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
| `access.visitor` | SDK 0.32 | other plugins ask members for the visitor's level; not asked while the members range does not admit 0.32.0 (today: always `public`) |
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

Last migration on main is `011_course_finish.sql`. Both files ship in the one 0.1.13 release, so goose never sees 013 without 012.

| Part | Migration | Owner | Contents |
|---|---|---|---|
| E1 | `012_directory.sql` | `members-directory` | see below |
| E2 | `013_dues.sql` | `members-dues` | see below |
| E3 | none | `members-gated-media` | |

E1 tables:

| Table | Columns |
|---|---|
| `listings` | `member_id` primary key, foreign key `ON DELETE CASCADE`; `slug` unique (a clash gets a `-2` suffix); `name`; `state` (`pending`, `listed`, `hidden`, `declined`); `approved_at`; `changed_at`; `member_since_year` |
| `listing_values` | `member_id`, `field_key`, `value` |
| `listing_consents` | `member_id`, `version`, `given_at`, `withdrawn_at` |

E2 changes:

| Table | Change |
|---|---|
| `tiers` | add `invoice_allowed` |
| `members` | add `collection` (`card` or `invoice`), `billing_company`, `invoice_event_at` |
| `invoices` | new: Stripe invoice id, `member_id`, `status`, `amount`, `currency`, `due_at`, `paid_at` |
| `renewal_reminders` | new: `member_id`, `period_end`, `sent_at` |
| `stripe_events`, `pending_claims` | reused; `pending_claims` holds the invoice confirm tokens |

The two migrations touch no common table, and the new-file sets in § 8 share no path.

## 8. Files per part and shared-file ownership

### New files

| Part | Files |
|---|---|
| E1 `members-directory` | `directory*.go` and their tests, `sections/members_directory.html`, `sections/members_profile.html`, `ui/directory.js`, `ui/directory_test.js`, `migrations/012_directory.sql` |
| E2 `members-dues` | `dues*.go`, `invoice*.go`, `renewals*.go` and their tests, `ui/renewals.js`, `ui/renewals_test.js`, `migrations/013_dues.sql` |
| E3 `members-gated-media` | `access_media.go`, `access_media_test.go` |

No path appears in two rows. E3's `access_media_test.go` overrides the gated-media brief's `TestAccessCheckMedia` table in `access_test.go`: a new file avoids a shared one.

### Shared files

| File | E1 block | E2 block | E3 | `members-release` |
|---|---|---|---|---|
| `plugin.json` | `page_paths`, `page_path_prefixes`, `page_path_fallback`, the new `page_query` keys; `directory_*` settings appended after `stripe_tax`; routes appended at the end | settings after `past_due_grace_days`; routes after the Stripe webhook route; cron `renewals` | none | `version`, `sdk` |
| `README.md` | `## Directory` after `### Courses`; rows in `## Settings` and `## Data kept` | `### Invoices and renewals` in `## Paid subscriptions`; rows in `## Settings` and `## Data kept` | none | the "Requires Hatamoto" line |
| `CHANGELOG.md` | none | none | none | the `## 0.1.13` entry |
| `ui/index.html` | `tab-directory` after `tab-members`, plus its panel | `tab-renewals` after `tab-tiers`, plus its panel | none | none |
| `admin.go` | `directory` after `members` in both tab lists | `renewals` after `tiers` in the owner list only | none | none |
| `routes.go` | one case block after `POST /prefs` | one case block after `POST /hooks/stripe` | none | none |
| `settings.go` | block after the last field | block after `past_due_grace_days` | none | none |
| `account.go`, `sections/members_account.html` | `listing {state, edit_url}` | `renews {date, by}` | none | none |
| `access.go` | none | the members-level predicate call | one media dispatch line | none |
| `page.go` | path dispatch; `welcomeContent` opt-in | `/signin` branch for `free_signup` | none | none |
| `erase.go`, `prune.go` | cascade covers erase; hide-on-lapse in `prune` | none | none | none |
| `account.go` (`serveExportMe`) | one line | one line | none | none |
| `sections/members_gate.html` | none | none | the media copy edits | none |

Rule: the second lane to merge rebases; neither edits the other's block. No lane edits `version` or `CHANGELOG.md`.

## 9. Sections and props

Existing sections kept: `members_signin`, `members_welcome`, `members_signup`, `members_account`, `members_pricing`, `members_gate` and the course sections.

| Section | Owner | `content` props |
|---|---|---|
| `members_directory` | `members-directory` | `title`, `intro`, `query`, `filters[] {key,label,options[],selected}` (key is `f1`, `f2` or `type`), `letters[]`, `results[] {slug,name,initials,line,since,tier}`, `count`, `page`, `pages`, `mode` (`public` or `members`) |
| `members_profile` | `members-directory` | `name`, `tier`, `since`, `current`, `fields[] {label,value,kind}`, `members_only_hidden`, `signin_url`, `not_listed` |
| `members_pricing` | `members-dues` | existing props plus `annual_only`, `show_free`, per-tier `invoice`, and the block `invoice_form` |
| `members_account` | `members-directory`, `members-dues` | existing props plus `listing {state, edit_url}` (E1) and `renews {date, by}` (E2) |
| `members_gate` | `members-gated-media` | core gives `{media_id, level, tiers?}` for files; `kind: file` is not provided, so the section shows the neutral copy "This file is for members" whenever `media_id` is set |

Markup rules for the two new sections: every value is escaped; a `url` field renders only for `https` or `http` and carries `rel="nofollow ugc"`; `email` and `phone` fields never render for an anonymous visitor.

## 10. Admin tabs

Existing tabs: editors see `members`, `emails`; the owner sees `dashboard`, `members`, `emails`, `tiers`, `import`. The panel `tab-courses` also exists in `ui/index.html`.

| Tab | Owner | Who | Contents |
|---|---|---|---|
| `directory` | `members-directory` | editors and owner | Waiting, Listed, Hidden; a Fields sub-tab for the owner only |
| `renewals` | `members-dues` | owner only | due in 30, 60 and 90 days, in grace, lapsed, dues this year by tier; editors see no amounts |

The Tiers form gains the checkbox "Members may pay by invoice" (`tiers.invoice_allowed`, E2).

## 11. Stripe invoices

Subscriptions use `collection_method=send_invoice` with `days_until_due` from `invoice_days_until_due`. A company tax id is sent as `tax_id_data` when the country maps to a Stripe tax id type, otherwise as Stripe customer metadata `tax_id`; the site does not store it. `mapEvent` and `applyStripeEvent` in `events.go` map events to member state.

| Invoice state | Access |
|---|---|
| `open`, before the due date | first invoice: per `invoice_first_access`; renewal: unchanged |
| `past_due`, due date passed | the existing grace rule from `past_due_since` |
| `paid` | `active` |
| `uncollectible` or `void`, subscription canceled | lapsed |

Events handled (owner `members-dues`): `invoice.finalized`, `invoice.paid`, `invoice.overdue`, `invoice.payment_failed`, `invoice.marked_uncollectible`, `invoice.voided`, `customer.subscription.updated`, `customer.subscription.deleted`. `checkout.session.completed` stays as it is.

- Each event is applied once through `stripe_events`.
- Out-of-order events are ignored through `invoice_event_at`.
- The site stores ids, amounts, states and dates only.
- The host `api.stripe.com` is already allowed.
- A signed-out `POST /invoice` mails a confirm link first; Stripe creates the customer and invoice only after `GET /invoice/confirm`. The rate limit per address and per IP is the one `/signup` uses.

## 12. Mails

| Mail | Owner | Notes |
|---|---|---|
| `invoice_sent` | `members-dues` | links to Stripe's hosted invoice |
| `renewal_reminder` | `members-dues` | once per `period_end` (`renewal_reminders`) |
| `listing_approved` | `members-directory` | |
| `office_listing_waiting` | `members-directory` | daily digest to the owner, off by default |
| `listing_hidden_on_lapse` | `members-directory` | none: no mail is sent, the listing hides silently |

## 13. Hooks, sitemap, JSON-LD

| Item | Value | Owner |
|---|---|---|
| `render.page` | answers `/directory` and, through the fallback, `/directory/<slug>` | `members-directory` |
| `sitemap.urls` | file `misc`: `/directory` and one `loc` per listed profile; nothing in `members` mode or when the directory is off | `members-directory` |
| `render.head` | returns early outside `/directory/`; kind `jsonld`, type `Organization` or `Person` (field driven), with `memberOf` `{"@id": "<origin>#organization"}` | `members-directory` |
| pricing JSON-LD | `ProgramMembership` on `/subscribe`, through the same `render.head` filter | `members-dues` |
| caching | plugin pages are `private, no-store`; the sitemap is cached, and a stale `loc` that turns 404 is accepted | |

The fallback drops the base page's JSON-LD, which is why profiles emit their own through `render.head`.

## 14. Tests named

| Test | Part | Checks |
|---|---|---|
| `TestDirectoryNoMembersOnlyLeak` | E1 | members-only values never reach an anonymous page, sitemap or JSON-LD |
| `TestListingGoneOnLapse` | E1 | a lapsed member's profile answers 404 |
| `TestListingApproval` | E1 | a first listing waits when `directory_approval` is on |
| `TestListingConsentVersion` | E1 | a new `directory_consent_version` asks again |
| `TestDirectoryQueryBudget` | E1 | a fixed number of queries per page |
| `TestDirectoryOffIsInert` | E1 | with the setting off nothing changes |
| `TestFreeSignupOff` | E2 | `members` needs a current plan |
| `TestInvoiceNeedsConfirmedEmail` | E2 | no Stripe call before the confirm link |
| `TestInvoiceSignupIgnoresClientValues` | E2 | price and tier come from the server |
| `TestInvoiceStateTable` | E2 | § 11 table |
| `TestRenewalReminderOnce` | E2 | one reminder per period |
| `TestAccessCheckMedia` | E3 | the media value gets the entry level rules |

Extended existing tests: `erase_test.go`, `prune_test.go`, `events_test.go`, `checkout_test.go`, `access_paid_test.go`, `stripe_test.go`, `manifest_test.go`, `readme_test.go`, `access_test.go`.

## 15. `resource` schema

Kit only (`association-kit`); no core part.

| Item | Value |
|---|---|
| slug | `resource` |
| name | Resources |
| `url_pattern` | `/resources/{slug}` |
| `archive_path` | `/resources` |
| `x-schema-org-type` | `DigitalDocument` |

| Field | Type | Notes |
|---|---|---|
| `summary` | plain text | required |
| `file` | media | `x-media` |
| `resource_type` | select | Guide, Template, Standard, Recording, Briefing |
| `year` | integer | |

Topics: the built-in tag kind if core attaches it to custom types; otherwise the kit README tells the owner to add a "Topics" taxonomy, because a kit cannot create one.

## 16. Theme

Theme `kazahana` (`themes/kazahana/`), owner `kazahana-association`; the release is `kazahana-release`. Existing members section styles stay.

| File | Notes |
|---|---|
| `layouts/archive-resource.html` | new |
| `layouts/single-resource.html` | new, shows the gated state. Until E3 ships, gate the entry only and leave its `file` media public |
| `assets/css/association.css` | new, scoped; hooks `.hm-mb`, `[class*="hm-section--members_"] .hm-mb`, `section-members_directory`, `section-members_profile` |
| `assets/css/publisher.css` | kept |
| `themes/kazahana/sections/members_gate.html` | kept; any override keeps every field of the plugin markup |

kazahana has no `page.html` and no directory layout. `/directory` and the fallback profile use the existing page layout, styled through `members_directory` and `members_profile` in `association.css`; `.PathFallback` is available if a layout must branch. The first brief's templates `directory` and `directory-profile` map to that.

Sections styled: `members_pricing`, `members_gate`, `members_signin`, `members_welcome`, `members_account`, `members_directory`, `members_profile`, `share_buttons`, core `team`, `logo_strip`, `faq`, `cta`, `hero`, `card_columns`. The list goes into `scripts/kit-theme-sections.txt`.

## 17. Site-type seed

`site-types/association/seed.json`, owner `site-type-association`. The seed carries no plugin data; plugin sections are blocks with sample `content`. The site type uses `.example` domains and `like: post` for its post-like items.

| Part | Content |
|---|---|
| `/directory` | a page with a `members_directory` block holding 12 sample results |
| `/directory/<slug>` | 3 child pages with `members_profile` blocks, one with `members_only_hidden` |
| resources | 8 entries, 3 gated at members (entry only, the `file` media stays public until E3 ships) |
| events | 4, as plain pages or posts; event-calendar is not seeded |
| news | 6 posts |
| board | a page with a `team` block |

The three profile pages exist only in the seed, as a theme preview with no plugin. `kits/association/kit.json` never ships `/directory/<slug>` pages, because a real page beats the fallback.

## 18. Kit

Owner `association-kit`; released by `association-release`. Path `kits/association/` with `kit.json`, `README.md`, `CHANGELOG.md`, `LICENSE`. First version `0.1.0`.

| Item | Value |
|---|---|
| plugins | `members`, `event-calendar`, `event-tickets`, `downloads`, `form-alerts`, `share-buttons` at the ranges in § 2, each `grant: all` |
| theme | `kazahana`, made the active theme |
| homepage | `home` |
| comments | off |
| `requires` | `content.access`, `media.access` |
| content type | `resource` (§ 15) |
| pages | Home, `/subscribe`, `/signin`, `/welcome`, `/account`, `/directory` (carries a `members_directory` block), Events, Resources, News, About, Board and committees, Governance, Partners, Contact, Privacy, Membership terms |
| header menu | Membership, Find a member, Events, Resources, News, About, Sign in |
| footer menu | Contact, Partners, Governance, Privacy, Membership terms |

The pages `/subscribe`, `/signin`, `/welcome`, `/account` and `/directory` each carry their members section, which `scripts/check-kit.sh` step 6 (page parity) requires. The kit never lists a `/directory/<slug>` page.

Limits a kit must respect: 16 schemas, 32 pages, 8 plugins. A kit cannot set plugin settings or create taxonomies.

README "After applying" (owner steps): add the Stripe keys; turn on Stripe Invoicing and bank transfer; create the membership types; turn `free_signup` off; turn `directory_enabled` on and choose the fields; add Topics if core does not attach tags to resources; gate resources at Members. Until E3 ships, gate the `resource` entry only and leave its `file` media public: gated media is denied for everyone but staff while members is not asked about it. Files uploaded through `downloads` (served at `/p/downloads/f/<id>`) are not gated by `media.access`; gated resources use media at `/media/...`.

Checks: `hatamoto kit check kits/association` and `scripts/check-kit.sh kits/association`; the anchor plugins are listed in `scripts/kit-anchor-plugins.txt`.

## 19. Verification

| # | Check | Method | Result | Date |
|---|---|---|---|---|
| A3 | profile pages under `/directory/` render, a lapsed profile is 404 | the core fallback tests, run on core `d3d01ce85` with `go test ./internal/server/ ./internal/pluginhost/ -run Fallback` and `go test . -run Fallback` in the SDK module | pass: `TestPageFallbackClaimed`, `TestPageFallbackRealPageWins`, `TestPageFallbackNeedsFlag`, `TestPageFallbackFailsClosed`, `TestPageFallbackDropsBaseViewParts`, `TestPageFallbackGatedBase`, `TestPageFallbackTrailingSlash`, `TestPageFallbackCanonicalOverride` (server); `TestPageFallbackPrefix`, `TestPageFallbackRefusedAtLoad` and six more (pluginhost); `TestContractPagePathFallback`, `TestPagePathFallbackValidate` (SDK). Verified by core tests, not by a members build: members has no fallback code yet. A lapsed profile is a 404 by the rule `path_found: false` in § 4. | 2026-12-20 |
| A4 | a gated `resource` entry shows `members_gate` at the cut | fallback method, no local site was brought up: in this repo `cd plugins/members && go test . -run 'Access|Gate' -count=1`; in core `d3d01ce85` `cd backend && go test ./internal/server/ -run 'Gated|AccessCheck' -count=1` | pass, both `ok`. Verified by tests, not by a local site. Media gating (E3) is verified only once it ships on its non-caret range. | 2026-12-20 |

## 20. Gaps and open items

### G1: provider SDK checks admit one minor only (E3 needs a non-caret range; the clean profile URL is blocked)

Core asks a provider about a feature only when the provider's `sdk` range admits the version that introduced it: `access.check` with media and `access.visitor` ask `Satisfies("0.32.0", range)`, `access.gate` asks `Satisfies("0.33.0", range)` (core `internal/pluginhost`, `access_media.go`, `access_visitor.go`, `access_gate.go`). A caret range admits one minor, but an AND range such as `>=0.32.0 <0.34.0` admits two. `page_path_fallback` is refused at load for any range that admits 0.33.0, so it needs `^0.34` or higher.

Probe: a throwaway test in the SDK module on core `d3d01ce85`, deleted afterwards (the core checkout stayed clean), 2026-12-20.

| Members `sdk` | Asked for media and `access.visitor` (admits 0.32.0) | Asked for `access.gate` (admits 0.33.0) |
|---|---|---|
| `^0.33` (today) | false | true |
| `^0.34` | false | false |
| `^0.36` | false | false |
| `>=0.32.0 <0.34.0` | true | true |

The last range passes `Manifest.Validate()` and `Compatible()` in a throwaway SDK test once `limits.hook_timeouts_ms["access.gate"]` is dropped (the load check refuses that key when the range admits 0.32.0; the host default cap is the same 1000 ms). No single members range gets the fallback, the gate and media together, because the fallback is refused for any range that admits 0.33.0.

| Lane | Effect | Fallback |
|---|---|---|
| `members-gated-media` (E3) | a caret range never asks about media | `sdk` `>=0.32.0 <0.34.0` and drop `hook_timeouts_ms["access.gate"]`; not blocked, no core change needed. It cannot ship together with E1's `^0.34` move |
| `members-directory` (E1) | the clean `/directory/<slug>` URL needs `^0.34`, which also stops `access.gate` | ship `/directory?member=<slug>` on `^0.33`; move to `^0.34` and `page_path_fallback` in a later release after the fix |
| `members-dues` (E2) | none | none needed |

Proposed core fix, the clean long-term answer, for the programme to schedule: make the runtime checks test "the range admits no version below X" (lower bound at least X), the way the load checks already work in reverse. E3 does not wait for it; only the clean `/directory/<slug>` URL does.

### members-dues as built

What lane `members-dues` (E2) built where the code forced a shape other than the one named above. Appended; no section above is renamed or renumbered.

| Contract name | As built | Why |
|---|---|---|
| `POST /invoice` (§ 4) | `POST /checkout` with `pay=invoice` | members declares 64 routes, core's `MaxRoutes`; neither E1 nor E2 can add one |
| `GET /invoice/confirm` (§ 4) | token purpose `invoice` through `GET /verify` (never consumes) and `POST /verify` (consumes, signs in, starts the plan) | same |
| `GET /admin/renewals`, `GET /admin/renewals.csv` (§ 4) | `GET /admin/members?view=renewals` and `GET /admin/members.csv?view=renewals`, owner only in the handler | same |
| `routes.go` E2 block (§ 8) | unused: the dispatch is one early line in `serveCheckout`, `serveVerifyPost`, `serveAdminMembers`, `serveMembersCSV` | same |
| `members.invoice_event_at` "add" (§ 7) | not added: the column exists since `002_paid.sql` and keeps ordering invoice events in `sqlApplyInvoice` | the migration would fail on a duplicate column |
| `pending_claims` holds invoice confirm tokens (§ 7) | `sign_in_tokens` (its purpose check gains `invoice` in `013_dues.sql`) plus plugin KV `dues.req.<hash>`, 15 minutes | every `pending_claims` query reads a row as a paid Checkout waiting for its owner |
| `invoices`, `renewal_reminders` columns (§ 7) | `invoices` also has `subscription_id`, `is_first`, `created_at`, `updated_at`; `members` also has `invoice_due_at` | the access rule needs the first-invoice flag and the earliest unpaid due date |
| `members_pricing` props (§ 9) | also per tier `per_year` | annual-only cards say "per year" |
| `members_account` props (§ 9) | also `lapsed` | the account page offers a renewal after the plan ended |
| `page_query` (§ 4) | no key added by E2: the invoice form is part of the one `/subscribe` form and answers with the existing `sent` and `e` keys | the 16 keys are full |
| `prune.go` "none" (§ 8) | untouched: the cron `renewals` also deletes reminder rows older than 13 months | `prune.go` is not E2's file |

Open: § 13 gives `members-dues` a `ProgramMembership` JSON-LD block on `/subscribe` through the `render.head` filter. It is not built: core keeps one function per export and the filter is E1's. A follow-up after E1 merges can add a `dues_head.go` helper that E1's filter calls for `/subscribe`.

### association-kit as built

What lane `association-kit` built where the kit forced a shape other than the one named above. Appended; no section above is renamed or renumbered.

| Contract name | As built | Why |
|---|---|---|
| event-tickets `^0.7` (§ 2) | `^0.8`, kit `sdk` `^0.36` | main and the registry are at 0.8.0; the registry lists one version per name; event-tickets 0.8 declares `^0.36` |
| Resources page (§ 18) | no page; `/resources` is the `resource` type archive | a page at the archive path is served instead of the archive |
| `/events` "plain page" (§ 21) | page_doc page with the event-calendar calendar widget, list view, no-JS seed loop; `requires` gains `kit.page-doc` | the brief's list island; the pinned core has the feature |
| kit pages vs `/enrol` (§ 18) | no `/enrol` page; `scripts/check-kit.sh` omits `members:/enrol` for association | the kit has no courses |
| theme settings | none; the README tells the owner to pick the institutional preset | the preset exists from kazahana 1.7 only; `members_links` would duplicate Sign in |

### members-household (M2) as built

Names added by 0.4.0 (people on a membership). Appended; no section above is renamed or renumbered.

| Kind | Names |
|---|---|
| Migration | `018_people.sql`: tables `people`, `person_answers`, `consents_people`, `seal_opens`; tier columns `pricing` (`single`, `person`, `family`), `max_adults`, `min_age`, `max_age` |
| Permission | `data.seal` (a new permission: existing installs re-grant it) |
| Settings | `age_cutoff_month`, `age_cutoff_day`, `age_groups`, `sensitive_roles`, `people_retention_seasons`; `conduct_version` (0 asks for nothing) and `conduct_url`, which CONTRACT § 15 does not list and this part adds |
| `directory_fields` flags | `scope` (`""`, `payer`, `each_person`), `office_only`, `sensitive` |
| Admin `GET /admin/members` | `view=people` (list, counts), `view=trip_sheet` (print page, `group=` or `tier=`) |
| Admin `POST /admin/members` | `view=person_open` `{id, field}`, `view=person_answers` `{id, key, value}` |
| CSV | `GET /admin/members.csv?view=people` |
| `/admin/me` | `tabs` gains `people`; `sensitive` says whether the role may open sealed details |
| `POST /prefs` marker | `person=add|edit|remove|answers` |
| `page_query` | no key added (the 16 keys are full); the household step is `/account?join=<tier slug>` |
| Hooks | `filter_access_visitor` (`access.visitor`, timeout 1000 ms), manifest `shares_identity: true`; subject `m<member id>`, verified sign-in address, never a person |
| Routes | none added (64 of 64) |
| Cron | `prune` gains `people` and `seal opens` steps |

## 21. Name index

Names the six lane briefs cite that no section above needs. They are listed so one search finds each of them. Line numbers are approximate and drift.

Exclusions: the briefs cite five paths under the programme notes folder and one empty name. They are not copied, because this repository is public. The text says "the fleet core contract" and "the content-access part" instead.

### Commits

| Name | What it is | Owner |
|---|---|---|
| `34ef452` | first-party commit the first brief was written against (members 0.1.1) | |
| `da21527a5` | core commit the first brief was written against | |
| `d5a0eb6` | themes commit the first brief was written against | |
| `f078ef6` | themes commit (kazahana 1.2.1) the theme brief was written against | |
| `git show origin/main:backend/pkg/sdk/version.go` | how the SDK version of core main is read | |
| `git commit -s` | every commit is signed off | all |
| `feat(kazahana): association layouts ...` | commit subject shape for the theme lane | `kazahana-association` |

### Lane names

| Name | What it is | Owner |
|---|---|---|
| `ext-core-release` | the core release that carries the SDK features | |
| `members-household` | club part that builds on the directory fields | |
| `members-season` | club part: season renewal dates and instalments | |
| `members-paid` | the existing paid-subscription part | |
| `media-access` | the core media access part; it owns the 403 page | |
| `new-association-theme` | an earlier name for the theme lane | |
| `kit-forms` | fleet part for forms in kits; not available, so the kit ships no forms | |
| `yuugen` | theme of the hotel kit, a sibling | |
| `kits/hotel`, `site-types/hotel` | sibling kit and site type used as models | |
| `site-types/publisher`, `site-types/publisher/seed.json` | sibling site type used as a model | |
| `publisher-fixture`, `dev/association-fixture.html`, `dev/site-type` | theme preview fixtures | `kazahana-association` |

### Code anchors in members

| Name | What it is |
|---|---|
| `plugins/members/access.go:accessCheck (~L83)`, `accessCheck` | the `access.check` handler; `members` level and the paid levels |
| `plugins/members/access_paid.go:holdsPaid (~L20)`, `access_paid.go:holdsPaid (~L20)`, `paidGrant` | grace rule and paid grant |
| `access_options` | access option list for the editor |
| `plugins/members/events.go:mapEvent (~L119)` | Stripe event mapping |
| `applyStripeEvent (~L207)` | applies a mapped event |
| `plugins/members/checkout.go:serveCheckout` | checkout route |
| `plugins/members/pricing_page.go:tierCard (~L45)`, `priceFor (~L17)` | pricing card |
| `plugins/members/page.go:pageFilter (~L31)`, `page.go:currentSession (~L89)`, `page.go:welcomeContent (~L171)`, `placeBlock (~L110)` | page dispatch |
| `plugins/members/account.go`, `plugins/members/admin.go (~L118)`, `plugins/members/admin_tiers.go`, `plugins/members/claim.go`, `plugins/members/erase.go`, `plugins/members/mail.go` | files the lanes read or touch (§ 8) |
| `plugins/members/sections/members_gate.html`, `sections/members_pricing.html`, `sections/members_welcome.html`, `members_pricing.html` | existing section templates |
| `migrations/002_paid.sql` | `tiers` table |
| `ui/app.js`, `ui/tiers.js` | existing admin scripts |
| `members.collection`, `members.billing_company` | E2 columns on `members` (§ 7) |
| `members_*` | the members section family |
| `http_handle` | plugin HTTP entry |
| `enrolled` | course state used by `welcomeContent` |
| `private-media`, `public_url` | media privacy and URL terms from the core media part |
| `plugins/downloads/download.go (~L84-L91)` | where downloads serves files (not gated by `media.access`) |

### Core anchors and permissions

| Name | What it is |
|---|---|
| `backend/internal/kit/features.go:present` | where core lists its features |
| `backend/internal/server/media_handlers.go:handleServeMedia (~L231)` | media serve path |
| `render_handlers.go:serve (~L471)` | page resolution that 404s before a plugin runs, which the fallback fixes |
| `core/contract.md` | the fleet core contract file, which owns the SDK media reference |
| `docs/KITS.md`, `docs/PLUGIN_API.md` | core docs the facts come from |
| `builder.data`, `http.fetch`, `mail.send`, `db`, `entities.write.own` | permissions seen in plugin manifests |
| `requires: content.access` | the publisher kit's `requires` line |

### Theme and tooling

| Name | What it is |
|---|---|
| `site-types/README.md` | site-type format reference |
| `theme.json`, `themes/kazahana/theme.json`, `themes/kazahana/assets/css/publisher.css` | kazahana files |
| `color_mode`, `density`, `members_links` | kazahana theme settings |
| `/events`, `/events/{slug}` | event-calendar pages; the kit page `/events` is a plain page |
| `*.example`, `.example` | reserved domains used in seeds |
| `https?` | the URL schemes a profile link may use |
| `hatamoto kit apply association` | apply command |
| `scripts/dev-site.sh`, `dev-site.sh association`, `dev-site.sh publisher`, `scripts/dev-site.sh association themes/kazahana` | local preview of a site type |
| `scripts/check.sh`, `scripts/check.sh themes/kazahana` | theme check |
| `scripts/seed-site.py` | seed loader |
| `cdp.mjs`, `screens/`, `shots` | screenshot tooling for the preview |
| `home` | the home page slug |

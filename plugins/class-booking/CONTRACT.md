# Class-booking contract

Canonical names for class-booking, the studio site type, the kasumi theme and the studio kit. Later releases may append; never rename or renumber.

The owner column names the lane that ships each item: `contract`, `scaffold`, `schedule`, `book`, `pay`, `desk`, `site-type-studio`, `kasumi`, `studio-kit`.

## 1. Plugin

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| name | `class-booking` | contract | manifest `name`; folder, route `/p/class-booking/` and registry key |
| DB schema | `plugin_class_booking` | scaffold | one schema per plugin |
| version | `0.1.0` | contract | the plugin's own semver |
| `sdk` | `^0.30` | contract | no SDK change; core v1.5.1 serves 0.31.0; never above `^0.31` |
| description | Class timetable, online booking with waitlists, class packs and memberships through Stripe, and a front desk for yoga, pilates and fitness studios. | contract | manifest `description` |
| CSS prefix | `cb-` | contract | every class the plugin prints |
| table prefix | `cb_` | scaffold | every table in the plugin schema |
| Go package | `main` | scaffold | as the template |
| release tag | `class-booking/v0.1.0` | contract | created by the release part; this part tags nothing |
| distribution | listed | contract | public registry |

## 2. Permissions

All plain; nothing Handle-with-care, so a kit grants all.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `db` | permission | scaffold | |
| `settings` | permission | scaffold | |
| `entities.read` | permission | scaffold | classes and instructors; read only |
| `log` | permission | scaffold | |
| `mail.send` | permission | scaffold | first use: mail template `session_cancelled`; later book and pay |
| `http.fetch` | permission | pay | Stripe (host in section 3) |
| `data.seal` | not used | contract | not in mvp |
| `entities.write.own` | not used | contract | not in mvp |
| `site.scripts` | not used | contract | not in mvp |

## 3. `allowed_hosts` and `request_headers`

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `api.stripe.com` | host | pay | `allowed_hosts` |
| `stripe-signature` | header | pay | `request_headers`, webhook signature check |

## 4. Content types

Kit-owned: the kit (and the studio site type) creates them from the three appendix schemas below. Sessions link entries by entity id; the plugin reads them with `entities.read` and never writes them. The manifest has no `entity_schema` and the repo has no `schemas/` dir, so the kit schema parity check does not run. Field names per type are listed in the appendices.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `class` | `/classes/{slug}`, archive `/classes` | studio-kit | fields: `summary`, `duration_minutes`, `level`, `intensity`, `category`, `what_to_bring`, `gallery` |
| `instructor` | `/team/{slug}`, archive `/team` | studio-kit | fields: `photo`, `role`, `short_bio`, `specialties`, `instagram` |
| `class-booking-page` | `/{path}` | studio-kit | neutral page type for plugin pages; schema `{"type":"object","properties":{}}` |
| site type | `site-types/studio` | site-type-studio | seeds the same three schemas |

## 5. Page paths and kit pages

The manifest `page_paths` are these 7 of the 16 kit paths. Plugin pages use the `class-booking-page` type. Declared paths are served `private, no-store`, so they are never page-cached.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `/` | kit page `home` (schema `page`), homepage switch | schedule | shows `class_today` and the schedule; live spaces need the path declared |
| `/schedule` | kit page `schedule` | schedule | |
| `/pricing` | kit page `pricing` | pay | |
| `/new-here` | kit page `new-here` | pay | the intro product through `class_pricing` |
| `/book` | kit page `book` (`class-booking-page`) | book | every step on one path; `step` picks the screen |
| `/signin` | kit page `signin` (`class-booking-page`) | book | |
| `/account` | kit page `account` (`class-booking-page`) | book | |
| `/waiver` | kit page `waiver` | studio-kit | plain page, not in `page_paths`; the owner writes the terms; default of setting `terms_path` |

Nothing depends on `/classes/` or `/team/`; the manifest declares no path prefixes, so a site can rename them.

## 6. `page_query` (10 keys)

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `session` | session id | schedule, book | `/book`, `/schedule` |
| `day` | `YYYY-MM-DD` | schedule | `/schedule` day filter |
| `week` | week offset | schedule | `/schedule` |
| `class` | class entry id | schedule | `/schedule` filter |
| `instructor` | instructor entry id | schedule | `/schedule` filter |
| `time` | `morning`, `midday`, `evening` | schedule | `/schedule` filter |
| `step` | `/book`: `signin`, `terms`, `confirm`, `pay`, `waitlist`, `cancel`, `booked`; `/signin`: `sent` | book, pay | `signin`: email form; `terms`: accept the current `terms_version`; `confirm`: pays-with line, cancel rule, Book; `pay`: no usable credit, products or pay at desk (pay); `waitlist`: join, used by `/book?session=<id>&step=waitlist`; `cancel`: dialog with the late-cancel text; `booked`: "You're booked"; `sent`: link sent |
| `t` | one-time token | book | |
| `product` | product id | pay | `/book`, `/pricing` |
| `next` | local path | book | where to go after sign-in |

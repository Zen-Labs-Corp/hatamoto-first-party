# Class-booking contract

Canonical names for class-booking, the studio site type, the kasumi theme and the studio kit. Later releases may append; never rename or renumber.

The owner column names the lane that ships each item: `contract`, `scaffold`, `schedule`, `book`, `pay`, `desk`, `site-type-studio`, `kasumi`, `studio-kit`.

## 1. Plugin

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| name | `class-booking` | contract | manifest `name`; folder, route `/p/class-booking/` and registry key |
| DB schema | `plugin_class_booking` | scaffold | one schema per plugin |
| version | `0.1.12` | contract | the plugin's own semver |
| `sdk` | `^0.32` | contract | `access.visitor` arrived in SDK 0.32; go.mod `hatamoto.dev/sdk v0.33.0` |
| description | Class timetable, online booking with waitlists, class packs and memberships through Stripe, and a front desk for yoga, pilates and fitness studios. | contract | manifest `description` |
| CSS prefix | `cb-` | contract | every class the plugin prints |
| table prefix | `cb_` | scaffold | every table in the plugin schema |
| Go package | `main` | scaffold | as the template |
| release tag | `class-booking/v0.1.0` | contract | created by the release part; this part tags nothing |
| distribution | listed | contract | public registry |

## 2. Permissions

All plain except `access.identity`: Handle with care (the provider's per-plugin customer id and verified email, read only in site sign-in mode).

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `db` | permission | scaffold | |
| `settings` | permission | scaffold | |
| `entities.read` | permission | scaffold | classes and instructors; read only |
| `log` | permission | scaffold | |
| `mail.send` | permission | scaffold | first used by book (`signin_link`); later pay (`session_cancelled`, `purchase_receipt`) |
| `http.fetch` | permission | pay | Stripe (host in section 3) |
| `access.read` | permission | site sign-in | visitor level and tiers from the access provider (who may book, included tiers) |
| `access.identity` | permission | site sign-in | Handle with care: subject and verified email of the signed-in visitor, used only when `signin_mode` is `site` |
| `data.seal` | not used | contract | not in mvp |
| `entities.write.own` | not used | contract | not in mvp |
| `site.scripts` | not used | contract | not in mvp |

## 3. `allowed_hosts` and `request_headers`

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `api.stripe.com` | host | pay | `allowed_hosts` |
| `stripe-signature` | header | pay | `request_headers`, webhook signature check |
| `checkout.stripe.com`, `billing.stripe.com` | link targets | pay | not `allowed_hosts`; core refuses an off-site `Location`, so the plugin only prints a checked link to these hosts on a page |

## 4. Content types

Kit-owned: the kit (and the studio site type) creates them from the three appendix schemas below. Sessions link entries by entity id; the plugin reads them with `entities.read` and never writes them. The manifest has no `entity_schema` and the repo has no `schemas/` dir, so the kit schema parity check does not run. Field names per type are listed in the appendices.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `class` | `/classes/{slug}`, archive `/classes` | studio-kit | fields: `summary`, `duration_minutes`, `level`, `intensity`, `category`, `what_to_bring`, `gallery` |
| `instructor` | `/team/{slug}`, archive `/team` | studio-kit | fields: `photo`, `role`, `short_bio`, `specialties`, `instagram` |
| `class-booking-page` | `/{path}` | studio-kit | neutral page type for plugin pages; schema `{"type":"object","properties":{}}` |
| site type | `site-types/studio` | site-type-studio | seeds the same three schemas |

## 5. Page paths and kit pages

The manifest `page_paths` are these 9 of the 17 kit pages. Plugin pages use the `class-booking-page` type. Declared paths are served `private, no-store`, so they are never page-cached.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `/` | kit page `home` (schema `page`), homepage switch | schedule | shows `class_today` and the schedule; live spaces need the path declared |
| `/schedule` | kit page `schedule` (`class-booking-page`) | schedule | |
| `/pricing` | kit page `pricing` (`class-booking-page`) | pay | |
| `/new-here` | kit page `new-here` (`class-booking-page`) | pay | the intro product through `class_pricing` |
| `/book` | kit page `book` (`class-booking-page`) | book | every step on one path; `step` picks the screen |
| `/signin` | kit page `signin` (`class-booking-page`) | book | |
| `/account` | kit page `account` (`class-booking-page`) | book | |
| `/day-pass` | kit page `day-pass` (`class-booking-page`) | E1 | the `day_picker` section: a strip of desk days, ticked dates in `dates`; private no-store, never prints arrival text |
| `/meeting-rooms` | kit page `meeting-rooms` (`class-booking-page`) | E2 | the `room_availability` section: every hourly room with the free starts of `day` for `length` as links to `/book?step=room`; `room` filters to one room; no script; private no-store, never prints arrival text |
| `/register` | kit page from club-kit with the `class_register` section, private no-store | register | the instructor register; reached from `GET /register/{token}`, which redirects to `/register?t=<token>` |
| `/waiver` | kit page `waiver` | studio-kit | plain page, not in `page_paths`; the owner writes the terms; default of setting `terms_path` |

Nothing depends on `/classes/` or `/team/`; the manifest declares no path prefixes, so a site can rename them.

## 6. `page_query` (16 keys)

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `session` | session id | schedule, book | `/book`, `/schedule` |
| `day` | `YYYY-MM-DD` | schedule, E2 | `/schedule` day filter; on `/meeting-rooms` and `/book?step=room` the room date |
| `week` | week offset | schedule | `/schedule` |
| `class` | class entry id | schedule | `/schedule` filter |
| `instructor` | instructor entry id | schedule | `/schedule` filter |
| `time` | `morning`, `midday`, `evening` | schedule, E2 | `/schedule` filter; `HH:MM` on `/meeting-rooms` and `/book?step=room`: the slot start, site time zone |
| `step` | `/book`: `days`, `room`, `details`, `signin`, `terms`, `confirm`, `pay`, `waitlist`, `cancel`, `booked`; `/signin`: `sent`, `deleted`; `/pricing`: `paid`; `/register`: `saved` | book, pay | `signin`: email form; `terms`: accept the current `terms_version`; `confirm`: pays-with line, cancel rule, Book; `pay`: no usable credit, products, pay at desk, or the open Checkout link (pay); `waitlist`: join, used by `/book?session=<id>&step=waitlist`; `cancel`: confirm screen, a plain form with the late-cancel text (no `dialog` element); `room` (E2): the summary of one picked start (`room`, `day`, `time`, `length`) with the server price and a form that holds it; `booked`: "You're booked"; `sent`: link sent; `deleted` (`/signin`): the form with "Your account was deleted." after Delete my account; `paid` (`/pricing`, with `product`): a thanks line after a Stripe success return, not proof of payment |
| `t` | one-time token | book, register | `/signin`: the link token for the Continue form; `/register`: the register link token |
| `owing` | product id | book, pay | `/book?step=booked` after Pay at the desk: the product the desk booking owes; the price is the server's |
| `product` | product id | pay | `/book`, `/pricing` |
| `next` | local path | book | where to go after sign-in |
| `dates` | comma list of `YYYY-MM-DD`, 1 to 14, at most 256 bytes | E1 | `/day-pass`: the ticked days (the host passes only the first value of a repeated key, so the strip posts and redirects with a comma list) |
| `hold` | signed hold token | E1, E2 | `/book?step=details` and `step=booked` for a desk-day hold (a guest reaches both only through it) or a room hold (signing kind `rhold`, the owner only) |
| `e` | message key | E1 | `/day-pass` and `/book` for a hold: why the last step went back (`dates`, `closed`, `busy`, `again`, `email`, `terms`, `pay`); `full`: a ticked day was full when the hold was made; `taken`, `closed` (E2, `/book?step=room`): the room start is gone or not open |
| `room` | room id, space entry id or space slug | E2 | `/meeting-rooms` filter, `/book?step=room` |
| `length` | minutes | E2 | `/meeting-rooms` and `/book?step=room` |

## 7. Public routes

Manifest path; served at `/p/class-booking<path>`; `public: true`, no roles. Every POST carries a form token and checks `Origin`.

In site sign-in mode (`signin_mode` `site`) `POST /signin`, `GET /s/{token}`, `POST /verify` and `POST /signout` answer 404: the manifest keeps them, the handler refuses. Every other route identifies the customer through `access.visitor` and an answer built from that identity is `Cache-Control: private, no-store`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `POST /signin` | public | book | sends the link; 303 to `/signin?step=sent`; never says whether the email exists; capped at `signin_links_per_hour` per address and 100 per hour overall, over the cap it answers the same 303 and sends nothing; reaching the overall cap is logged and shown on `GET /admin/status` ("sign-in links paused: hourly cap reached") |
| `GET /register/{token}` | public | register | the link of the register mail; 303 to `/register?t=<token>`; 403 for an altered, expired, other-session or replaced-instructor token; `private, no-store` |
| `POST /register/{token}` | public | register | the register form: Origin and form token `ft` checked first, then the link; upserts the marks (one row per attendee, booking or walk-in), adds a walk-in; 403 for a bad token, a wrong `ft` or a mark key of another session, nothing written; 303 to `/register?t=<token>&step=saved` |
| `GET /s/{token}` | public | book | never consumes the token (mail scanners fetch links); 303 to `/signin?t=<token>&next=<path>`, whose Continue form posts to `/verify` |
| `POST /verify` | public | book | consumes the one-time token, sets cookie `s`, 303 to `next` if it is a local path, else `/account` |
| `POST /signout` | public | book | |
| `POST /terms/accept` | public | book | stores `terms_version` and the time |
| `POST /book` | public | book | |
| `POST /days/hold` | public | E1 | 1..14 dates, all or none; 303 to `/book?step=details` |
| `POST /rooms/hold` | public | E2 | holds one slot of an hourly room (room, day, time, length; the price is the room's, never the form's); 303 to `/book?step=details`, or back to `/book?step=room` with `e=taken`, `closed`, `busy`, `email` or `again`; a visitor without a session gets a sign-in link back to the summary and no hold |
| `POST /holds/release` | public | E2 | "Let go of this room": the signed-in owner of a room hold (or a desk-day hold) gives it up; the pending purchase expires and its held bookings are cancelled; a paid hold and a replay change nothing; 303 to `/meeting-rooms` (or `/day-pass`); 403 for another customer |
| `POST /cancel` | public | book | applies `cancel_window_hours` and `late_cancel_rule` |
| `POST /waitlist/join` | public | book | |
| `POST /waitlist/leave` | public | book | |
| `GET /ics/{token}` | public | book | calendar file for one booking |
| `GET /account/data` | public | book | Download my data (JSON), signed-in customer only |
| `POST /account/delete` | public | book | anonymises the customer, keeps finance rows (upfront default "Self delete") |
| `POST /account/attendees/delete` | public | book | the signed-in customer forgets one saved attendee (own id only; past bookings keep theirs) |
| `POST /checkout` | public | pay | creates the Stripe Checkout session; 303 to `/book?step=pay` (or `/pricing`), which prints the checked Checkout link (core refuses an off-site `Location`) |
| `GET /portal` | public | pay | answers a page with one checked link to the Stripe billing portal |
| `POST /stripe/webhook` | public | pay | signature checked with `stripe_webhook_secret`; idempotent |

## 8. Admin `ui` and admin routes

Manifest `"ui": {"title": "Class booking", "roles": ["owner","editor"]}`. Screens: Timetable, Rooms (scaffold), Products (pay), Emails (book), Instructors (register), Front desk, Customers (desk), Settings (core's plugin settings tab, no admin route). Role legend: `owner+editor` or `owner`. Refunds happen in Stripe; `charge.refunded` voids unused credits, so there is no refund route. When the studio cancels a class, each booking gets back what it used and every booked customer gets an email (upfront Class cancel): a card payment or a spent drop-in, intro or pack credit comes back as a session credit on the same purchase (same `applies_to`, so a full Stripe refund of that purchase voids it), an unpaid pay-at-desk booking is just cancelled, a membership booking is cancelled with no credit and no longer counts against a limited allowance.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `GET /admin/status` | owner+editor | scaffold | |
| `GET /admin/timetable` | owner+editor | scaffold | |
| `GET /admin/rooms` | owner+editor | scaffold | each room carries `hours`, its hourly rules (the defaults when it has none), prices included, and the answer adds `currency` and `step_default` (`room_step_minutes_default`); the route table is at the host's limit of 64 routes, so the rules are read here |
| `POST /admin/rooms` | owner+editor | scaffold | |
| `POST /admin/rooms/{id}/delete` | owner+editor | scaffold | |
| `POST /admin/rooms/{id}/hours` | owner+editor | hourly | upserts the rules of one room: `enabled`, `open_hours` (at most 21 `{day 0-6, opens, closes}`), `step_minutes`, `min_minutes`, `max_minutes`, `buffer_minutes`, `lead_minutes`, `horizon_days`, `hour_price`, `half_day_price`, `day_price`, `cancel_window_hours`, `entry_id` (a `space` entry, linked to one room only: 409 otherwise); only the owner may change a price (403 for an editor); every save moves the room's `hold_seq` |
| `GET /admin/rooms/grid` | owner+editor | hourly | `?day=YYYY-MM-DD` (today by default): `{from, to, day, prev, next, today, timezone, rooms}`, every active room with hourly rules and its live bookings (customer name, how it is paid, no address) and owner blocks of that local day; `from` and `to` are the settings `rooms_grid_from` and `rooms_grid_to` |
| `POST /admin/rooms/{id}/blocks` | owner+editor | hourly | `{starts_at, ends_at, note}` (RFC 3339, note up to 200 characters): closes the room for the span; 409 when a live booking is in it, blocks may overlap blocks |
| `POST /admin/room-blocks/{id}/delete` | owner+editor | hourly | removes one block |
| `POST /admin/rooms/{id}/book` | owner+editor | hourly | `{customer_id, day, time, length, pay}`: staff book a room for an existing customer; inside the lead time is fine, the past and closed hours are not; `pay` is `desk` (booked at once, source desk, answer `booking_id`) or `link` (held, answer `checkout_url` of a Stripe Checkout to send); the price is the room's, never sent; 409 when taken |
| `POST /admin/room-bookings/{id}/move` | owner+editor | hourly | `{room_id, day, time, length, reprice}`: moves a booked room booking (room and length left out keep the current ones); the price stays unless the owner sends `reprice` (403 for an editor); a paid booking keeps its length and price (409) |
| `POST /admin/room-bookings/{id}/cancel` | owner+editor | hourly | `{refund}`: cancels by the room's cancel window; a card payment cancelled in time is refunded; a late cancel is refunded only when the owner sends `refund` (403 for an editor); writes an audit row |
| `POST /admin/room-bookings/{id}/paid` | owner+editor | hourly | `{method: cash|card}`: records payment at the desk of a room booking that has none (one paid purchase of the booking's price, an audit row) |
| `POST /admin/rules` | owner+editor | scaffold | weekly rule; also generates the horizon for that rule at once, `maintain` only tops it up |
| `POST /admin/rules` body | owner+editor | days | accepts `kind` (`class`, the default, or `day`; a rule never changes kind), `title` (a `day` rule: 1 to 80 characters, with no `class_id` or `instructor_id`) and `cancel_hours` (0 to 168); a `day` rule may run up to 1440 minutes |
| `POST /admin/rooms` body | owner+editor | days | accepts `arrival_text` (at most 1000 characters; absent keeps it, empty clears it); a save of the text moves no session |
| `POST /admin/rules/{id}/delete` | owner+editor | scaffold | |
| `GET /admin/class-rules` | owner+editor | site sign-in | per session type: the stored booking rules and the class entries |
| `POST /admin/class-rules` | owner+editor | site sign-in | upserts one rule (booking, who may book, tiers, included tiers); a rule equal to the default is deleted |
| `POST /admin/sessions` | owner+editor | scaffold | one-off session |
| `GET /admin/sessions/{id}` | owner+editor | scaffold | |
| `POST /admin/sessions/{id}` | owner+editor | scaffold | change time or room |
| `POST /admin/sessions/{id}/cover` | owner+editor | scaffold | change the instructor |
| `GET /admin/today` | owner+editor | desk | |
| `GET /admin/sessions/{id}/roster` | owner+editor | desk | |
| `POST /admin/sessions/{id}/walkin` | owner+editor | desk | |
| `POST /admin/bookings/{id}/checkin` | owner+editor | desk | |
| `POST /admin/bookings/{id}/noshow` | owner+editor | desk | |
| `POST /admin/bookings/{id}/paid` | owner+editor | desk | desk payment |
| `POST /admin/bookings/{id}/cancel` | owner+editor | desk | same rules as `POST /cancel` (`cancel_window_hours`, `late_cancel_rule`), with a staff override to waive the late-cancel rule |
| `POST /admin/customers/{id}/purchases` | owner+editor | desk | records a pack or intro sale paid in person (method cash or card), adds the credits; memberships are never sold here; pays that customer's open desk bookings within the credits sold (answer `settled`) |
| `GET /admin/customers` | owner+editor | desk | |
| `POST /admin/customers` | owner+editor | desk | |
| `GET /admin/customers/{id}` | owner+editor | desk | |
| `POST /admin/sessions/{id}/cancel` | owner+editor | pay | marks the session cancelled, cancels every booking and mails `session_cancelled`; a booking that was paid (card, or a spent drop-in, intro or pack credit) gets one session credit back, linked to the original purchase and keeping its `applies_to` (a full Stripe refund of that purchase voids it); an unpaid pay-at-desk booking gets none; a membership booking gets no credit and no longer counts against a limited allowance; owns this because it needs bookings (book), credits and mail (pay) |
| `GET /admin/products` | owner | pay | each product also carries `includes`, `discounts` and `member_info` (E3) |
| `POST /admin/products` | owner | pay | a membership also takes "Includes each period" (`includes`: `kind` `day` or `hour`, `quantity` or null = unlimited, `rollover_cap` or null = expire at renewal), "Unused credits" (the `rollover_cap`), "Member discount" (`discounts`: `applies_to` `room` or `day`, `percent` 1 to 100) and "Member info" (`member_info`, up to 2000, never public) (E3); none of it changes the Stripe Price |
| `POST /admin/products/{id}/archive` | owner | pay | |
| `GET /admin/stripe` | owner | pay | keys set, last webhook seen |
| `GET /admin/emails` | owner | book | |
| `POST /admin/emails` | owner | book | |
| `GET /admin/instructors` | owner, editor | register | every instructor entry with the email its register link goes to; the email is kept only here, never on the public `instructor` entry |
| `POST /admin/instructors` | owner, editor | register | `{instructor_id, email}`: sets the email of one instructor entry (400 for a bad address, 404 for an unknown entry); an empty email removes it |
| `GET /admin/exports/customers.csv` | owner | desk | formula-injection escaped |
| `POST /admin/customers/{id}/delete` | owner | desk | anonymises the customer at once, same code as self-delete and retention; finance rows stay |

## 9. Settings keys (`settings_schema`)

All keys ship in the first release (`scaffold`). WO = `writeOnly`, never shown again.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `studio_name` | `""` | scaffold | |
| `currency` | `"EUR"` | scaffold | |
| `timezone` | `"UTC"` | scaffold | IANA name, `maxLength` 64; `site.info` is run-only, so it is no fallback; the kit and site type tell the owner to set it |
| `booking_opens_days` | 14 | scaffold | |
| `cancel_window_hours` | 12 | scaffold | |
| `late_cancel_rule` | `"forfeit"` | scaffold | `forfeit` or `free` |
| `waitlist_cutoff_minutes` | 120 | scaffold | |
| `waitlist_max` | 10 | scaffold | |
| `max_attendees` | 4 | attendees | integer 1..10; most attendees one booking holds; 1 = one place per booking, no attendee picker |
| `register_link_hours_before` | 2 | register | integer 1..24; hours before a class its instructor gets the register link by email |
| `hold_minutes` | 30 | scaffold | minimum 30 (Stripe's minimum session life), maximum 120; `POST /checkout` extends the hold to now + `hold_minutes` + 5 minutes; the Checkout link itself lasts 31 minutes |
| `day_strip_days` | 14 | E1 | integer 1..60 |
| `arrival_default` | "" | E1 | text <= 1000; used when a room has none; never public |
| `room_cancel_window_hours` | 24 | E2 | integer 0..168; free-cancel window of an hourly room without its own |
| `room_step_minutes_default` | 30 | E2 | 15, 30 or 60; start step of an hourly room without its own |
| `rooms_grid_from` | `"08:00"` | E2 | `HH:MM`; first hour of the Rooms today grid |
| `rooms_grid_to` | `"20:00"` | E2 | `HH:MM`, after `rooms_grid_from`; last hour of the grid |
| `member_event_code` | `""` | E3 | text <= 64; shown only on My account to a customer with an active plan; never public |
| `checkout_business_fields` | true | E3 | adds the billing address, company name and VAT id to Checkout |
| `checkout_promo_codes` | true | E3 | Checkout accepts promotion codes made in Stripe |
| `signin_link_minutes` | 30 | scaffold | |
| `pay_at_desk` | true | scaffold | |
| `terms_path` | `"/waiver"` | scaffold | |
| `terms_version` | 1 | scaffold | |
| `retention_months` | 24 | scaffold | |
| `signin_mode` | `"own"` | scaffold | enum `own` or `site`; `site` identifies customers through the site's access provider; anything else reads as `own` |
| `label_customer` | `"Client"` | scaffold | |
| `mail_from_name` | `""` | scaffold | signature name in the mail body, falls back to `studio_name`; the From identity is the site's and the plugin cannot change it |
| `signin_links_per_hour` | 3 | scaffold | sign-in links per address per hour; minimum 1, maximum 10 |
| `stripe_secret_key` | `""` WO | scaffold | pattern `^$\|^(sk\|rk)_(test\|live)_[A-Za-z0-9]{10,200}$` |
| `stripe_webhook_secret` | `""` WO | scaffold | pattern `^$\|^whsec_[A-Za-z0-9]{10,200}$` |

## 10. Cookies

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `s` | browser `hmp_class-booking_s` | book | customer session, 30 days sliding, `HttpOnly`, `SameSite=Lax`; 1 of 8 |

## 11. Cron

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `tick` | 1m, hook `on_cron_tick` | book | releases expired holds and also gives plan units back for cancelled holds (500 a run), promotes waitlists up to `waitlist_cutoff_minutes`; for desk days it ends the open Checkout of a lapsed hold (20 a run) and retries refunds that are due (10 a run) |
| `mail` | 5m, hook `on_cron_mail` | book | reminders at 18:00 local the day before; the `register_link` mail to an instructor `register_link_hours_before` before a class (while the site has a `/register` page); sends queued mail; retries on `rate_limited` (default 360 recipients per hour per plugin), never marks a row sent on error |
| `maintain` | 1h, hook `on_cron_maintain` | scaffold, desk, pay | generates sessions for the rolling horizon (scaffold); retention (desk); webhook ids older than 90 days (pay); owner room blocks 30 days after they end (E2) |

## 12. Hooks

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `render.page` | the 8 page paths of section 5 | schedule, book, pay | fail open; the lane that adds the manifest entry also sets `limits.hook_timeouts_ms` for `render.page` (default 250 ms is short for db reads) |
| `jsonld.enrich` | `Event` nodes nested in the one entity node (`doc` is never a `@graph`) | schedule | on `/schedule`: `eventStatus` `EventScheduled` or `EventCancelled`, `offers.availability` `InStock` or `SoldOut`; on class entries (page-cached, not purged by plugin writes) only stable fields: `name`, `startDate`, `location`; `location` = studio name + room name; no business node (core prints HealthClub from Settings > Business) |
| `jsonld.enrich` (space entry) | on a space entry an active hourly room is linked to: `@type` `MeetingRoom` with `maximumAttendeeCapacity`, `floorSize` (square metres, when set) and `amenityFeature` from the equipment | E2 | same filter as above, never a second one; stable facts only (no price, no availability); an unlinked space entry is left as it is; a host error is returned so the cached page is not kept without the facts |
| `jsonld.enrich` (location entry) | on a location entry with `public_hours` (`days` one of `Mon-Fri`, `Sat`, `Sun`, `Every day`, `opens`, `closes`): `@type` `LocalBusiness`, one `openingHoursSpecification` per row in the same order, `address` as text when set, `parentOrganization` `@id` `<site address>#organization` only when the site address is absolute | E2 | rows with another `days` value or a bad time are skipped; without a valid row the entry is left as it is |
| `entity.updated` | schemas `class`, `instructor` | scaffold | refreshes cached names; fail open |
| `entity.deleted` | schemas `class`, `instructor` | scaffold | flags the rules that use it, never deletes bookings; fail open |
| `http_handle` | routes of sections 7 and 8 | scaffold | |

## 13. Sections, funcs and CSS hooks

Themes style `.cb-*` only and never name `plugin_class_booking_*`; they call the sections through section-dispatch. Without the plugin a section prints nothing. Section markup follows core's plugin template rules (no `dialog`, `svg`, `template`, scripts).

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `class_schedule` | section: the timetable; on `/schedule` it has no heading (the page titles it), set the block `variant` to `titled` to show it | schedule | |
| `class_today` | section: today's sessions | schedule | |
| `class_pricing` | section: products with price, length, renewal and cancel terms; a plan lists its included days and hours and its member discount | pay, E3 | |
| `class_signin` | section: email sign-in form | book | |
| `class_book` | section: the booking flow | book | |
| `class_account` | section: my bookings and credits; for a plan, the days and hours left, the renewal date, member info and the members' event code (the last two only while the plan is active, never in the export) | book, E3 | |
| `class_register` | section: the instructor register (In, Late, No per person, walk-ins) on `/register`; CSS hook `.cb-register` | register | needs a valid register link token in `t`; otherwise it says the link is not valid and shows no names |
| `class_upcoming` | section: next sessions of `Content.class` (entry id) as text | schedule | cached, no counts |
| `class_teaches` | section: classes of `Content.instructor` (entry id) as text | schedule | cached, no counts |
| `next_sessions` | func; template `plugin_class_booking_next_sessions <class id>` gives text such as "Mon 07:00, Wed 07:00" or "" | schedule | themes use `class_upcoming` |
| `teaches` | func; template `plugin_class_booking_teaches <instructor id>` | schedule | themes use `class_teaches` |
| `day_picker` | section: the desk-day strip on `/day-pass`; no script, native checkboxes and two buttons | E1 | CSS hooks `.cb-days` (the form), `.cb-dayx` (one date, a label around its checkbox), `.cb-summary` (count and total); state classes say the same in words |
| `room_availability` | section: the free starts of every hourly room for a day and a length on `/meeting-rooms`; a GET form (`day`, `length`), free starts as links, past and taken starts as plain text; no script | E2 | CSS hooks `.cb-rooms` (the section), `.cb-room-row` (one room), `.cb-slot` (one start, a link only when free); state classes `is-free`, `is-past`, `is-booked` say the same in words |
| `from_price` | func; template `plugin_class_booking_from_price`, no argument | pay | lowest active drop-in price as text |
| `day_pass_price` | func; template `plugin_class_booking_day_pass_price`, no argument | E1 | plain text such as "EUR 25 a day or 10 days for EUR 210", "" without a day pass on sale; cached with the page, so never a count of desks, arrival text or anything of the visitor |
| `room_from_price` | func; template `plugin_class_booking_room_from_price <space entry id>` | E2 | plain text such as "from EUR 25 an hour", "" when no enabled hourly room is linked to the entry; cached with the page, so a price only, never availability |
| `room_booking` | section: "from EUR 25 an hour" and a link to the hourly rooms page for the space entry in `Content.space` (a section, not a partial); prints nothing without a linked room | E2 | CSS hook `.cb-room-book` |
| CSS hooks | `.cb`, `.cb-schedule`, `.cb-day`, `.cb-row`, `.cb-spaces`, `.cb-full`, `.cb-pricing`, `.cb-product`, `.cb-account`, `.cb-sheet`, `.cb-upcoming`, `.cb-teaches`, `.cb-attendees`, `.cb-notice`, `.cb-days`, `.cb-dayx`, `.cb-summary`, `.cb-arrival`, `.cb-rooms`, `.cb-room-row`, `.cb-slot`, `.cb-room-book`, `.cb-allowance` | schedule, book, pay, attendees, E1, E3 | `.cb-attendees` is the "Who is coming?" fieldset of the confirm and waitlist screens; `.cb-notice` is the line above it that says why a step failed |
| state classes | `is-full`, `is-waitlist`, `is-booked`, `is-cancelled`, `is-free`, `is-shut`, `is-past`, `is-picked` | schedule, book, E1 | the last four mark a date of the desk-day strip: free, shut, past, ticked |

## 14. Tables and migrations per phase

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `001_core.sql` | creates all 16 tables below | scaffold | written by the scaffold lane alone; the whole mvp model |
| `00N_<phase>.sql` | next free number | schedule, book, pay, desk | later lanes only add `ALTER` or new tables, never `CREATE` one of the 16; never edit an applied file |
| `006_desk_product.sql` | adds `cb_bookings.desk_product_id` | desk | the product a pay-at-desk booking owes (nullable, references `cb_products`); the roster price and Paid at desk use it, NULL means the lowest drop-in |
| `007_site_signin.sql` | adds `cb_class_rules`, `cb_customers.access_subject`, `cb_waitlist.included` and the `included` booking source | site sign-in | `cb_class_rules` is one row per class entry id (`booking` open or none, `who` everyone, members or tiers, `tiers`, `included_tiers`; no row means open, everyone, nothing included); `access_subject` is the access provider's per-plugin id (unique when set, cleared on anonymise); `cb_waitlist.included` keeps whether the entry joined with an included tier so a promotion needs no visitor; `cb_bookings.source` accepts `included`, which spends no credit or membership class |
| `008_attendees.sql` | adds `cb_attendees`, `cb_saved_attendees`, `cb_bookings.attendee_count`, `cb_waitlist.attendee_count`, `cb_waitlist.attendees` and `cb_class_rules.min_age`/`max_age` | attendees | `cb_attendees` is one row per named person of a booking (`position` 1..10, `first_name`, `dob`), deleted with the booking and on anonymise; `cb_saved_attendees` is the customer's list for the next booking (at most 20, unique by lower-case name and date of birth); `attendee_count` is the places a booking or waitlist entry holds (1..10, default 1); `cb_waitlist.attendees` is the party a promotion books; `min_age` and `max_age` are the class's age range in whole years on the class date (both nullable) |
| `009_register.sql` | adds `cb_instructor_emails`, `cb_register`, `cb_sessions.register_mailed_to`/`register_mailed_at` and the `register_link` mail kind (queue and template checks widened) | register | the register link: an instructor entry id to the email it goes to; marks and walk-ins taken from the link; the marker that keeps the mail to once per session and instructor |
| `010_days.sql` | adds `cb_rules.kind` (`class` or `day`), `cb_rules.title`, `cb_rules.cancel_hours` (0 to 168, default 14), `cb_sessions.kind`, `cb_rooms.arrival_text` (at most 1000), `cb_bookings.refund_state` (`due`, `done`), `cb_bookings.refund_cents`, the `kind:day` value of `cb_products.applies_to`, the nullable `class_id` of `cb_rules` and `cb_sessions` for `day` rows, a rule length up to 1440 minutes for `day`, and the `booking_failed_refunded` mail kind (queue and template checks widened) | days | desk days: day rules and sessions, the buyer-only arrival text, the per-booking card refund state; append-only once released |
| `011_hourly.sql` | adds `cb_room_hours`, `cb_room_blocks`, `cb_bookings.room_id`, `cb_bookings.price_cents`, makes `cb_bookings.session_id` and `cb_purchases.product_id` nullable and adds the check that a booking has a session or a room | hourly | hourly rooms: per-room rules and prices, owner blocks, room bookings without a session, purchases without a product; append-only once released |
| `012_allowances.sql` | adds `cb_plan_grants`, `cb_grant_runs`, `cb_discounts`, `cb_products.member_info`, `cb_bookings.allowance_used`, `cb_bookings.card_amount`, `cb_purchases.charged_cents`, widens the `cb_credits` kind check to `session`, `day`, `hour` and adds three indexes on `cb_credits` | allowances | what a plan includes each period, once-per-invoice grants, member discounts, member info; one plan spend and one plan give-back per booking (unique indexes); append-only once released |
| `cb_plan_grants` | table | allowances | per membership product and kind (`day`, `hour`): quantity (NULL = unlimited) and rollover cap (NULL = expire at renewal); created by migration 012 |
| `cb_grant_runs` | table | allowances | one row per paid invoice that granted, unique by invoice id; created by migration 012 |
| `cb_discounts` | table | allowances | per membership product and `room` or `day`: percent off 1 to 100; created by migration 012 |
| `cb_products.member_info` | column | allowances | text <= 2000, shown only on My account to an active plan; migration 012 |
| `cb_purchases.charged_cents` | column | allowances | amount_total of the paid Checkout, after any promotion code, NULL for older purchases (refunds then use `amount_cents`); migration 012 |
| `cb_bookings.allowance_used`, `cb_bookings.card_amount` | columns | allowances | plan units spent on the booking and what the card or desk still owes; migration 012 |
| `cb_rooms` | table | scaffold | |
| `cb_rules` | table | scaffold | weekly rules; entry ids of class and instructor |
| `cb_sessions` | table | scaffold | |
| `cb_bookings` | table | scaffold | columns `session_id`, `starts_at`, `ends_at`, `first_class`; first used by book; `desk_product_id` (desk, migration 006): the product a pay-at-desk booking owes, NULL when none is named |
| `cb_waitlist` | table | scaffold | first used by book |
| `cb_customers` | table | scaffold | first used by book |
| `cb_products` | table | scaffold | column `applies_to`: `all`, `category:<class category>` or `room:<room id>` (rooms reserved, not built); kinds `drop-in`, `pack`, `intro`, `membership`; membership allowance `unlimited` or N per `week` or `month`; first used by pay |
| `cb_purchases` | table | scaffold | first used by pay |
| `cb_credits` | table | scaffold | append-only ledger; column `kind`: `session`, `day`, `hour` (E3); first used by pay |
| `cb_memberships` | table | scaffold | first used by pay |
| `cb_signin_tokens` | table | scaffold | hashed; deleted after use or expiry; first used by book |
| `cb_auth_sessions` | table | scaffold | deleted 30 days after last use; first used by book |
| `cb_terms_acceptances` | table | scaffold | version and time; first used by book |
| `cb_mail_queue` | table | scaffold | first used by book |
| `cb_webhook_events` | table | scaffold | event ids kept 90 days; first used by pay |
| `cb_audit` | table | scaffold | first used by desk |
| `cb_class_rules` | table | site sign-in | per class entry id: booking, who may book, tiers, included tiers; created by migration 007 |
| `cb_room_hours` | table | hourly | one row per hourly room: enabled, open hours, step, min and max length, buffer, lead time, horizon, prices (hour, half-day, day), own cancel window, linked space entry id, `hold_seq` (serialises holds of the room); deleted with the room; created by migration 011 |
| `cb_room_blocks` | table | hourly | owner blocks of a room (start, end, note up to 200); deleted 30 days after they end and with the room; created by migration 011 |
| `cb_bookings.room_id`, `cb_bookings.price_cents` | columns | hourly | a room booking has `room_id` and no `session_id` (exactly one of the two); `price_cents` is the price held; migration 011 |
| `cb_purchases.product_id` | nullable | hourly | a room booking's purchase names no product; migration 011 |
| `cb_attendees` | table | attendees | named people of a booking: first name and date of birth; never in mail, calendar files, structured data, the schedule or the audit log; created by migration 008 |
| `cb_saved_attendees` | table | attendees | the customer's saved people (at most 20); the customer deletes them on My account; deleted on anonymise; created by migration 008 |
| `cb_instructor_emails` | table | register | instructor entry id to the email the register link goes to; never on the public `instructor` entry; deleted with the instructor entry; created by migration 009 |
| `cb_register` | table | register | register marks `present`/`late`/`absent` per attendee, per booking without attendees, or a walk-in name; deleted with the booking or attendee and on anonymise; walk-in names deleted after `retention_months`; created by migration 009 |

## 15. Stripe events and metadata

Handling is idempotent through `cb_webhook_events`. Stripe accepts `expires_at` only 30 minutes to 24 hours after creation. `POST /checkout` extends the hold to now + `hold_minutes` + 5 minutes and sets Checkout `expires_at` = now + 31 minutes, so the session always ends before the hold (as in stay-booking). A completion that arrives after the hold lapsed books the class if a space is still free; otherwise the purchase is granted in full (a pack gives all its credits, a drop-in one session credit, a membership starts) and no booking is made; the customer is mailed (`purchase_receipt`). Grants happen only when `payment_status` is `paid`. `cb_*` metadata goes on the session, on `payment_intent_data` and on `subscription_data`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `checkout.session.completed` | grants credits or starts the membership once, only when `payment_status` is `paid` | pay | `unpaid` (delayed method) waits for the async events |
| `checkout.session.async_payment_succeeded` | same grant as a paid completion | pay | |
| `checkout.session.async_payment_failed` | releases the held space, grants nothing | pay | |
| `checkout.session.expired` | releases the held space and returns plan units spent on that hold (E3) | pay | |
| `invoice.paid` | renews the membership period and grants the plan's day and hour units once per invoice (`cb_grant_runs`), E3 | pay | period from the invoice's period, never incremented; keyed by invoice id, so the first invoice and `checkout.session.completed` never grant twice |
| `invoice.payment_failed` | marks the membership past due | pay | sends `membership_failed` |
| `customer.subscription.updated` | syncs the membership state | pay | |
| `customer.subscription.deleted` | ends the membership | pay | |
| `charge.refunded` | a full refund voids unused credits of that purchase; a partial refund is noted only | pay | matched on the payment intent stored with the purchase; the `cb_purchase` metadata is used only when `cb_site` is this install's marker and the purchase has no stored intent; anything else (another site's refund, an unknown intent) is logged and answered 200 without a change |
| `cb_purchase` | metadata key | pay | |
| `cb_booking` | metadata key | pay | |
| `cb_customer` | metadata key | pay | |
| `cb_hold` | metadata key | days | the purchase id of a desk-day hold, set on the Checkout session and its payment intent; the completion is matched to the held bookings by it, with `cb_site` as for `cb_purchase` |
| `tax_id_collection[enabled]` | Checkout parameter | E3 | `true` on every Checkout while `checkout_business_fields` is on |
| `billing_address_collection` | Checkout parameter | E3 | `required` while `checkout_business_fields` is on |
| `customer_update[name]`, `customer_update[address]` | Checkout parameters | E3 | `auto`, sent only when the Checkout names an existing Stripe customer, while `checkout_business_fields` is on |
| `allow_promotion_codes` | Checkout parameter | E3 | `true` while `checkout_promo_codes` is on |
| `cb_hold` (room) | metadata key | hourly | the purchase id of a room hold, same keys (`cb_purchase`, `cb_customer`, `cb_site`); the completion books the held room booking, a late one books again if the slot is free, else it is refunded |

## 16. Mail templates

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `signin_link` | template | book | |
| `booked` | template | book | |
| `cancelled` | template | book | |
| `late_cancel` | template | book | |
| `waitlist_joined` | template | book | |
| `waitlist_promoted` | template | book | |
| `reminder` | template | book | |
| `session_cancelled` | template | pay | |
| `purchase_receipt` | template | pay | |
| `membership_failed` | template | pay | |
| `register_link` | template | register | to the instructor's email, once per session and instructor, `register_link_hours_before` before the start, only while the site has a `/register` page; the link is `/p/class-booking/register/<token>` |
| `booking_failed_refunded` | template | days | to the customer when a paid desk day could not be given (the hold lapsed or the date was taken) and its share was refunded to the card; one mail per booking |
| room lines | in templates | hourly | `booked`, `cancelled`, `late_cancel` and `booking_failed_refunded` print the room and its time for a room booking; the receipt (`purchase_receipt`) names the purchase "Room booking" |

## 17. Kit `studio`

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| kit | `studio` | studio-kit | directory `kits/studio`, title "Fitness studio"; `sdk` `^0.30` |
| schemas | 3 of 16 | studio-kit | `class`, `instructor`, `class-booking-page` |
| pages | 17 of 32 | studio-kit | `home`, `schedule`, `classes`, `pricing`, `new-here`, `team`, `private-sessions`, `signin`, `account`, `book`, `waiver`, `about`, `location`, `faq`, `policies`, `contact`, `privacy` |
| plugins | 7 of 8 | studio-kit | `class-booking` `^0.1` (grant all), `appointments`, `reviews`, `social-feeds`, `popups`, `form-alerts`, `subscriber-sync` |
| theme | `kasumi` `>=0.1.0 <1.0.0` | studio-kit | activate |
| theme sections | `class_cards`, `team_cards`, `intro_offer` | kasumi | the kit change adds `kasumi <section>` lines to `scripts/kit-theme-sections.txt` and `class-booking` to `scripts/kit-anchor-plugins.txt` |
| menus | `header`, `footer` | studio-kit | |
| switches | `homepage: home` | studio-kit | |
| site type | `site-types/studio` | site-type-studio | seeds the same three schemas over `like: post` |

## 18. Used-by (club, cowork)

All four are taken. The theme variants `kasumi-club` and `kasumi-cowork` reuse the `.cb-*` hooks.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| neutral page type | taken | contract | `class-booking-page` |
| ledger kind and `applies_to` | taken | scaffold | `cb_credits.kind` and the product `applies_to` carry later kinds; created by the scaffold, used by pay |
| bookings time columns | taken | scaffold | `starts_at` and `ends_at`; rooms can grow nullable hourly columns later |
| wording and sign-in mode | taken | book | "customer" and "terms acceptance" in code, `label_customer` and `signin_mode` (`own`, `site`) in settings; `site` is built from 0.1.4 |

## 19. Upfront defaults

- Live spaces: the page `/` is in `page_paths`, so the home page shows live spaces.
- Club hooks: all four used-by rows of section 18 are taken.
- Gym JSON-LD: core business type HealthClub; the theme prints no business node.
- Self delete: the route `POST /account/delete` stays, with Download my data at `GET /account/data`.
- Class cancel: when the studio cancels a class, everyone booked gets an email; customers who paid (card, or a spent drop-in, intro or pack credit) get a session credit back, linked to the original purchase with the same `applies_to` (a full Stripe refund of that purchase voids it), unpaid desk bookings are just cancelled, and membership bookings are cancelled with no credit and no longer count against a limited allowance; the owner refunds in Stripe if wanted. `POST /admin/sessions/{id}/cancel` is owned by pay.
- Desk sales: the desk records pack and intro sales paid in person (adds the credits) through `POST /admin/customers/{id}/purchases`; memberships stay online. The desk cancels a booking through `POST /admin/bookings/{id}/cancel`.
- Hold vs Checkout: `POST /checkout` extends the hold to now + `hold_minutes` + 5 minutes; Checkout `expires_at` = now + 31 minutes; a payment that finds no space still grants the full purchase, with no booking (section 15).
- Sign-in mail: at most `signin_links_per_hour` links per address and 100 per hour overall.
- Partial refunds: noted only; a full refund voids the unused credits.
- Waitlist (book lane default): customers with a usable credit or membership may join.
- Attendees: saved per customer, first name and date of birth; at most `max_attendees` per booking; a waitlist promotion books the first entry that fits whole and skips bigger ones.
- Unlimited (book lane default): late cancel and no-show on an unlimited membership are noted only.
- Carry over (E3): plan units expire at the renewal date; an optional cap per plan kind lets that many unused units move to the next period.
- Member price (E3): a percentage per plan, for rooms and day passes, taken off the public price before the plan's units are spent.
- Room refund (E3): a room booking cancelled in time refunds the card part to the card and returns the plan hours; units come back while the period lasts.
- Register link (club kit): the kit adds a `/register` page with the `class_register` section; without that page no register mail is sent.

## 20. Renamed

| Was | Now |
|---|---|
| `studio-page` | `class-booking-page` |
| admin tab "Coaches" (kit word) | the tab is named "Instructors"; kits may label it Coaches |
| `schemas/class.json`, `schemas/instructor.json` | the appendices of this file; no `schemas/` dir, no `entity_schema` |
| ExerciseGym JSON-LD | core business type HealthClub (Settings > Business); no theme business node |
| "short TTL" | `page_paths` (rendered per visit) |
| `customer.subscription.updated/deleted` | `customer.subscription.updated` and `customer.subscription.deleted` |
| `GET /p/class-booking/portal` | `GET /portal` |
| `p.Cookies[sessionCookie]` | cookie `s` |
| `timezone` default `site.info` `time_zone` | `"UTC"` (`site.info` is run-only) |
| `GET /s/{token}` verifies | `GET /s/{token}` forwards, `POST /verify` consumes the token |
| redirect to Stripe Checkout and billing portal | a page with one checked link |
| `hold_minutes` 15 | 30, minimum 30, maximum 120; Checkout `expires_at` now + 31 minutes |
| `date`, `start` (room query) | `day`, `time` |
| `full=1` (desk days) | `e=full` |
| `partials/room_booking.html` | `sections/room_booking.html` |
| hold "15 minutes" (room page text) | `hold_minutes` |
| `mail_from_name` sender name | signature name in the mail body |
| refund route, prices route | none; refunds in Stripe, prices inside `/admin/products` |
| scaffold sends `session_cancelled` | pay owns `POST /admin/sessions/{id}/cancel` |
| tables created by their own lane | all 16 in `001_core.sql` by the scaffold |
| `00N+2_allowances.sql` | `012_allowances.sql` |
| hour units in hours | stored in minutes (`cb_credits.kind` `hour`); shown as hours |

The email `allowance_renewed` is reserved and not shipped in 0.1.11.

Added beyond the briefs: routes `POST /verify`, `POST /admin/customers/{id}/purchases`, `POST /admin/bookings/{id}/cancel`, `POST /admin/customers/{id}/delete`; setting `signin_links_per_hour`; `sdk` `^0.30` for parity with stay-booking (0.27 would cover the surface).

## Appendix: class schema

```json
{
  "slug": "class",
  "name": "Classes",
  "schema": {
    "type": "object",
    "title": "Class",
    "description": "A class on the timetable, linked from sessions.",
    "properties": {
      "summary": {"type": "string", "title": "Summary", "x-hm-field": "plaintext"},
      "duration_minutes": {"type": "integer", "title": "Length (minutes)", "minimum": 5, "maximum": 480, "default": 50},
      "level": {"type": "string", "title": "Level", "enum": ["All levels", "Beginner", "Intermediate", "Advanced"], "default": "All levels"},
      "intensity": {"type": "integer", "title": "Intensity", "description": "1 gentle, 2 moderate, 3 strong.", "minimum": 1, "maximum": 3, "default": 2},
      "category": {"type": "string", "title": "Category", "description": "Products that apply to a category match this text.", "x-hm-field": "plaintext"},
      "what_to_bring": {"type": "array", "title": "What to bring", "items": {"type": "string"}, "x-hm-field": "lines"},
      "gallery": {"type": "array", "title": "Gallery", "items": {"type": "string", "x-hm-field": "image"}, "maxItems": 12}
    },
    "required": ["duration_minutes"],
    "x-hm-order": ["summary", "duration_minutes", "level", "intensity", "category", "what_to_bring", "gallery"]
  },
  "settings": {"url_pattern": "/classes/{slug}", "archive_path": "/classes"}
}
```

## Appendix: instructor schema

```json
{
  "slug": "instructor",
  "name": "Instructors",
  "schema": {
    "type": "object",
    "title": "Instructor",
    "description": "A person who teaches classes.",
    "properties": {
      "photo": {"type": "string", "title": "Photo", "x-hm-field": "image"},
      "role": {"type": "string", "title": "Role", "x-hm-field": "plaintext"},
      "short_bio": {"type": "string", "title": "Short bio", "x-hm-field": "plaintext"},
      "specialties": {"type": "array", "title": "Specialties", "items": {"type": "string"}, "x-hm-field": "lines"},
      "instagram": {"type": "string", "title": "Instagram", "format": "uri", "pattern": "^$|^https://(www\\.)?instagram\\.com/[A-Za-z0-9._]{1,30}/?$"}
    },
    "x-hm-order": ["photo", "role", "short_bio", "specialties", "instagram"]
  },
  "settings": {"url_pattern": "/team/{slug}", "archive_path": "/team"}
}
```

## Appendix: class-booking-page schema

```json
{"slug": "class-booking-page", "name": "Booking pages", "schema": {"type": "object", "properties": {}}, "settings": {"url_pattern": "/{path}"}}
```

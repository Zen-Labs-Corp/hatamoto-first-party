# Coworking contract

Canonical names for the coworking kit: the three `class-booking` extensions (days, hourly, allowances), the `cowork` site type, the `kasumi` theme extension and the `cowork` kit. Later releases may append; never rename or renumber.

The owner column names the part that ships each item: `E1 days` (`class-booking-days`), `E2 hourly` (`class-booking-hourly`), `E3 allowances` (`class-booking-allowances`), `site-type` (`site-types/cowork`), `theme` (`kasumi-cowork`), `kit` (`cowork-kit`).

The base is `plugins/class-booking/CONTRACT.md` (class-booking `0.1.8` on main when this file was written). Rows below add to it or say where they differ. Each E part copies its rows into that file as an "Extensions" section in its own change, while it holds the plugin.

## 1. Scope + studio flags taken (D9)

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `class-booking-days` | part E1 | E1 days | desk days: an all-day session on a desk-area room, capacity = hot desks, one to 14 dates in one hold and one Checkout |
| `class-booking-hourly` | part E2 | E2 hourly | rooms booked by the hour: slot engine, holds, caps, owner block time, `MeetingRoom` and `LocalBusiness` JSON-LD |
| `class-booking-allowances` | part E3 | E3 allowances | plan grants per invoice, member discount, mixed payment, business fields at Checkout, member info |
| `class-booking-release` | part | E1-E3 | releases the plugin with the three extensions, listed (see section 16) |
| `site-type-cowork` | part | site-type | `site-types/cowork` seed (Larchwood Workrooms), merges the section 2 schemas over `like: post` |
| `kasumi-cowork` | part | theme | next `kasumi` minor: `single-space`, `archive-space`, `single-location`, `space_cards`, `location_card`, styles for the new sections |
| `cowork-kit` | part | kit | `kits/cowork` (`kit.json`, `README.md`, `LICENSE`, `CHANGELOG.md`) |
| `cowork-release` | part | kit | releases the kit; re-checks the plugin ranges against the registry |
| SDK | no SDK change; manifest `sdk` unchanged from class-booking's | contract | class-booking declares `^0.32` today; no core change either |
| permissions | no new permission | contract | class-booking keeps `db`, `settings`, `entities.read`, `mail.send`, `log`, `http.fetch`, `access.read`, `access.identity`; an added permission would make every studio and club site confirm on update. `allowed_hosts` stays `api.stripe.com` |
| D9 flag 1: neutral page type | taken | contract | `class-booking-page` exists; the coworking kit reuses it unchanged |
| D9 flag 2: ledger kind and `applies_to` | taken | scaffold | `cb_credits.kind` exists (CHECK `('session')`) and E3 widens it to `day` and `hour`; `cb_products.applies_to` exists with `room:<id>` reserved and E1 adds `kind:day` |
| D9 flag 3: bookings time columns | taken | scaffold | `cb_bookings.starts_at` and `ends_at` exist (NOT NULL); E2 uses them, adds `room_id` and makes `session_id` nullable for hourly bookings |
| D9 flag 4: wording and sign-in mode | taken | book | "customer" and `label_customer`, `signin_mode` (`own`, `site`); `site` is built from `0.1.4`; the coworking kit uses `own` |
| D9 day credits | C1 fallback taken | E1 | E1 sells desk days as `applies_to` `kind:day` on a drop-in or a pack; credits stay `session`, and the `day` and `hour` credit kinds remain E3's |
| source of the flags | `plugins/class-booking/CONTRACT.md` section 18 | contract | "All four are taken"; nothing is added to a part because a flag was missing |
| `cb_bookings.purchase_id` | exists | scaffold | E1 does not add it |
| parts and references | `class-booking-book`, `class-booking-pay`, `new-class-booking-scaffold`, `studio-contract`, `studio-kit`, `site-type-studio`, `club`, `club-kit`, `kasumi-club`, `new-kasumi`, `kasumi-release`, `ext-class-booking-release`, `ext-kasumi-release`, `ext-core-release` | contract | the studio and club parts these rows build on; named so a part can find them |
| prior art | `kits/hotel` (plugin page type `stay-page`, theme sections), `kits/publisher`, `site-types/hotel`, `site-types/publisher`, `themes/yuugen` (`room_cards`), `realty-theme-directory`, `service-booking` (overlap pattern, as code only), `recordEvent` and `eventSeen` in stay-booking | contract | the shape each part copies; no dependency |
| `members` | not installed | kit | next to class-booking it would mean two sign-ins and two subscriptions; README note only |
| not built | teams, guests, recurring rooms, add-ons, half-day passes, pick a desk, location filter, dynamic pricing, invoice billing (`send_invoice`) | contract | the full tier; "reserved, not built" except where a column must exist from day one (section 9) |

## 2. Content types

Kit-owned: the kit and the site type create them from the appendices. The manifest has no `entity_schema`, so the kit schema parity check does not run. Core has no entry-reference field kind, so `space.location` is a plain string holding the `location` entry id. Fields marked `like: page` are not repeated.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `space` | `/spaces/{slug}`, archive `/spaces` | kit, site-type | fields: `summary`, `kind`, `capacity`, `size_m2`, `equipment`, `photos`, `location`; see the space appendix. The archive is served by `archive-space` (section 17); no kit page sits at `/spaces` |
| `space.kind` | enum | kit | `Meeting room`, `Phone booth`, `Event space`, `Private office`, `Desk area` |
| `space.equipment` | array of enum | kit | `Screen`, `Whiteboard`, `Video call kit`, `Speakerphone`, `Flip chart`, `Kitchenette`, `Step-free access` |
| `space.location` | string | kit | the `location` entry id, `x-hm-field` none; photos are `{"type":"string","x-hm-field":"image"}` items |
| `location` | `/locations/{slug}`, no `archive_path` | kit, site-type | fields: `address`, `public_hours`, `member_hours`, `transit`, `parking`, `access_notes`, `map_link`, `phone`, `photos`; see the location appendix. `/locations` is the kit page `locations` (section 3), not an archive (hotel pattern); recorded in section 19 |
| `location.public_hours` | array of `{days, opens, closes}` | kit | `days` enum `Mon-Fri`, `Sat`, `Sun`, `Every day`; `opens` and `closes` as `HH:MM` |
| `location.member_hours` | string | kit | for example "24/7 with your door code"; never the code itself |
| `location.map_link` | string, `x-hm-field` `url` | kit | |
| public entries | never door codes, wifi names or passwords | kit | both types are public; arrival info lives in class-booking (`cb_rooms.arrival_text`, section 9) |
| `schemas[].schema.properties` | the keys of the appendix schemas | site-type | the seeded `space`, `location` and `class-booking-page` carry exactly these keys |
| `class-booking-page` | `/{path}` | kit | class-booking appendix, unchanged: `{"slug":"class-booking-page","name":"Booking pages","schema":{"type":"object","properties":{}},"settings":{"url_pattern":"/{path}"}}` |
| site type | `site-types/cowork` | site-type | seeds `space`, `location` and `class-booking-page` over `like: post` |
| `kind` | `space.kind` and the section 9 column names | contract | the word is also a column on `cb_rules`, `cb_sessions` and `cb_credits`; the `space` field is only a label for visitors |

## 3. Page paths + kit pages

The manifest `page_paths` grow from 8 to 10 (the limit is 16): `/day-pass` (E1) and `/meeting-rooms` (E2). A declared path is served `private, no-store`. A path without a kit page is a plain 404, so the kit carries every required path.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `page_paths` | `/`, `/schedule`, `/book`, `/signin`, `/account`, `/pricing`, `/new-here`, `/register`, `/day-pass`, `/meeting-rooms` | E1, E2 | 8 on main, 10 after both parts; no prefixes |
| required for every kit | `/pricing`, `/book`, `/signin`, `/account` | contract | every kit that installs class-booking carries these four |
| optional | `/schedule`, `/new-here`, `/register`, `/day-pass`, `/meeting-rooms` | contract | listed for `class-booking` in `scripts/kit-optional-paths.txt`; check-kit step 6 does not ask a kit for a page there |
| `/register` | optional | contract | the club instructor register, added after the first contract draft; the coworking kit has no `register` page |
| optional path rule | a kit page on an optional path still needs the plugin section; a plugin section on a path outside `page_paths` still fails | contract | the studio and club kits keep their pages; the coworking kit leaves out `/schedule`, `/new-here` and `/register` |
| `/` | kit page `home`, `page` | kit | content, `space_cards`, `class_pricing`, `location_card`; homepage switch |
| `/pricing` | kit page `pricing`, `class-booking-page` | kit | content, `class_pricing`, content "Extra, every plan", comparison table (core content) |
| `/day-pass` | kit page `day-pass`, `class-booking-page` | E1, kit | content, `day_picker` |
| `/meeting-rooms` | kit page `meeting-rooms`, `class-booking-page` | E2, kit | content, `room_availability` |
| `/private-offices` | kit page `private-offices`, `page` | kit | content, form `office-enquiry`, link to `/tour` |
| `/virtual-office` | kit page `virtual-office`, `page` | kit | text promises an address for mail and registration, no Google listing |
| `/tour` | kit page `tour`, `page` | kit | `appointments` section |
| `/events` | kit page `events`, `page` | kit | `event-calendar` section |
| `/community` | kit page `community`, `page` | kit | content, `reviews` section |
| `/locations` | kit page `locations`, `page` | kit | content, `location_card` |
| `/about` | kit page `about`, `page` | kit | |
| `/faq` | kit page `faq`, `page` | kit | |
| `/house-rules` | kit page `house-rules`, `page` | kit | a plain page; the owner sets the class-booking `terms_path` setting to `/house-rules` (a kit cannot set plugin settings; README step) |
| `/policies` | kit page `policies`, `page` | kit | |
| `/contact` | kit page `contact`, `page` | kit | content, form `office-enquiry` |
| `/privacy` | kit page `privacy`, `page` | kit | |
| `/signin` | kit page `signin`, `class-booking-page` | kit | |
| `/account` | kit page `account`, `class-booking-page` | kit | |
| `/book` | kit page `book`, `class-booking-page` | kit | plugin sections; every step on one path |
| kit pages | 19 | kit | `home`, `pricing`, `day-pass`, `meeting-rooms`, `private-offices`, `virtual-office`, `tour`, `events`, `community`, `locations`, `about`, `faq`, `house-rules`, `policies`, `contact`, `privacy`, `signin`, `account`, `book` |
| `/spaces` | archive of `space` | site-type, theme | no kit page |
| `/spaces/{slug}` | `space` entry | theme | `single-space`, with the `room_booking` partial |
| `/locations/{slug}` | `location` entry | theme | `single-location` |

## 4. `page_query` additions

class-booking reads 11 keys today (its section 6). Five are added: 16, the limit. No further key without dropping one.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `dates` | comma list of `YYYY-MM-DD`, at most 14 | E1 | `/day-pass`, `/book?step=days`; each date is a checkbox in a GET form |
| `date` | `YYYY-MM-DD` | E2 | `/meeting-rooms`, `/book?step=room` |
| `room` | `space` entry slug or room id | E2 | `space_cards` link to `/meeting-rooms?room=<slug>`; the plugin maps the slug through `cb_room_hours.entry_id`; hold forms post the room id as `room_id` |
| `start` | `HH:MM` | E2 | slot start, site time zone |
| `length` | minutes | E2 | `/meeting-rooms?date=2026-12-09&length=120` lists free starts for that length |
| reused | `day`, `step`, `next`, `product` | contract | unchanged meaning; `step` gains values in section 6 |
| `hold` | signed hold token | E1 | `/book?step=details` and `step=booked` of a desk-day hold; with `e` (why the last step went back) and `full` (a ticked day was full) the plugin declares 15 keys in all, so `hold` is the one key E1 adds beyond `dates` that this contract had not listed |

## 5. Sections, partials, funcs, CSS hooks

Without the plugin a section prints nothing. Themes style `.cb-*` only and reach sections through `section-dispatch`; the theme defines no `section-` for a class-booking section.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `day_picker` | section | E1 | date strip: 7 per row on desktop, one column on a phone; "N left", "Full" or "Shut" in words; works with JS off |
| `room_availability` | section | E2 | rooms as rows and hours as columns at 900 px and wider; below that a list of free start times per room; each free cell is a link |
| `room_booking` | partial | E2 | on a `space` entry through `section-dispatch` with `Content.space` set to the entry id; prints nothing when the plugin is absent or the entry is not linked to a room |
| `class_account` | section, gains cards | E1, E3 | E1 the arrival card, E3 allowance balance, renewal date and member info cards |
| `class_pricing` | section, gains lines | E3 | included lines and the member discount line |
| `room_from_price` | func; `plugin_class_booking_room_from_price <space id>` | E2 | text such as "from 25 an hour"; cached with the page, prices only, never availability |
| `day_pass_price` | func; `plugin_class_booking_day_pass_price` | E1 | plain text; cached with the page |
| theme rule | the theme never writes `define "section-` for a class-booking section | theme | its own sections are `space_cards` and `location_card` only |
| `Content.space` | section-dispatch value | E2 | the `space` entry id |
| CSS hooks | `.cb-days`, `.cb-dayx`, `.cb-rooms`, `.cb-room-row`, `.cb-slot`, `.cb-room-book`, `.cb-arrival`, `.cb-allowance`, `.cb-summary` | E1, E2, E3 | `.cb-dayx` is one date of the strip; the existing `.cb-*` hooks stay |
| state classes | `is-full`, `is-shut`, `is-picked`, `is-booked`, `is-free`, `is-past` | E1, E2 | `is-full` and `is-booked` exist; state is also said in words, never by colour alone |
| `.ics` | route, no new name | contract | see section 6 |

## 6. Public routes + `/book` steps

Manifest paths, served at `/p/class-booking<path>`; `public: true`, form token and `Origin` checked on every POST.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `POST /days/hold` | public | E1 | holds up to 14 dates in one statement: all dates or none; 303 to `/book?step=details` |
| `POST /rooms/hold` | public | E2 | holds one room slot (`room_id`, `date`, `start`, `length`); the price is recomputed on the server; 303 to `/book?step=details` |
| `POST /holds/release` | public | E2 | the customer lets go of a hold before it lapses |
| `POST /checkout` | public | pay, E3 | class-booking's route, extended for mixed payment and Checkout options (section 12); metadata `cb_hold` |
| `step=days` | `/book` | E1 | the picked dates (`dates`) |
| `step=room` | `/book` | E2 | `room`, `date`, `start`, `length` |
| `step=details` | `/book` | E1, E2 | email, optional company with the VAT checkbox shown by Checkout, terms tick; then Checkout, or "Book room" when the allowance covers it |
| `step=booked` | `/book` | book | class-booking's existing last step; the "You're booked" screen for classes, days and rooms; the briefs' `step=done` is this step, no new value |
| `GET /ics/{token}` | public | book | now accepts room and day bookings: room name and the linked location address, never arrival info |
| `POST /cancel` | public | book | now accepts room and day bookings; days follow the day rule window, rooms `room_cancel_window_hours` |
| guest booking | `step=details` takes the email | contract | no sign-in first (upfront Q3); the customer row is created at payment from Stripe's email and a sign-in link is mailed |
| the day strip | `POST /days/hold` | E1 | the `/day-pass` strip is a POST form with an **Update** button: the host passes only the first value of a repeated query key, so the ticked dates travel as a comma list in `dates`; a guest gives an email on the strip |

## 7. Admin tabs

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| Timetable | gains the "Desk days" rule kind | E1 | owner and editor |
| Rooms | gains the "Arrival info" panel | E1 | owner and editor; text in `cb_rooms.arrival_text` |
| Rooms | gains the "Hourly booking" panel | E2 | owner and editor; prices owner only |
| Rooms today | new tab | E2 | day grid with rooms as rows, phone booking for a named customer or walk-in, block time, move, cancel; admin JSON routes for the grid |
| Products | gains "Includes each period", "Unused credits", "Member discount", "Member info" | E3 | owner only: money |

## 8. Settings keys

All new keys are in `settings_schema` of the release. Ranges are proposed here; a part may tighten one and records it in its Extensions section. No secret is added.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `day_strip_days` | 14 | E1 | integer 1..60; days the strip shows |
| `arrival_default` | `""` | E1 | text, at most 1000 characters; used when a room has no arrival text |
| `room_cancel_window_hours` | 24 | E2 | integer 0..168; free cancel before the start |
| `room_step_minutes_default` | 30 | E2 | 15, 30 or 60; a room's own step overrides it |
| `rooms_grid_from` | `"08:00"` | E2 | `HH:MM`; first hour of the admin grid |
| `rooms_grid_to` | `"20:00"` | E2 | `HH:MM`; last hour of the admin grid |
| `member_event_code` | `""` | E3 | text; shown only to active members on `/account` |
| `checkout_business_fields` | true | E3 | company and VAT id at Checkout |
| `checkout_promo_codes` | true | E3 | promotion codes at Checkout; the owner creates codes in Stripe |
| reused | `hold_minutes`, `pay_at_desk`, `late_cancel_rule`, `retention_months`, `terms_path`, `timezone` | contract | `hold_minutes` is 30 by default, minimum 30, maximum 120; `timezone` is the slot engine's zone (`site.info` `time_zone` is run-only, so it is no fallback) |

## 9. Tables + migrations per part

Migration numbers are relative: `00N` is the next free number on class-booking main when the part takes the plugin lock. N = 010 at the time of writing (main ends at `009_register.sql`); re-take the next free number then. E1 and E2 keep their numbers whichever merges first; both land before `class-booking-release`. Never edit an applied file.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `00N_days.sql` | E1 | E1 days | adds `cb_rules.kind` (`class` or `day`, default `class`), `cb_rules.title`, `cb_sessions.kind` (same values); `class_id` of `cb_rules` and `cb_sessions` becomes nullable for `day`; adds `cb_rooms.arrival_text`; `cb_products.applies_to` gains `kind:day`. `cb_bookings.purchase_id` already exists |
| `00N+1_hourly.sql` | E2 | E2 hourly | adds `cb_room_hours`, `cb_room_blocks`, `cb_bookings.room_id`, makes `cb_bookings.session_id` nullable for hourly, and an index for overlap checks |
| `00N+2_allowances.sql` | E3 | E3 allowances | adds `cb_plan_grants`, `cb_grant_runs`, `cb_discounts`, `cb_products.member_info`, `cb_bookings.allowance_used` and `cb_bookings.card_amount`; widens the `cb_credits.kind` CHECK to `session`, `day`, `hour` |
| `010_days.sql` | E1 | E1 days | N = 010 was taken by E1. Besides the columns above it adds `cb_rules.cancel_hours`, `cb_bookings.refund_state` and `cb_bookings.refund_cents` (the per-rule cancel window and the card refund of a day) |
| `cb_room_hours` | table | E2 | 1:1 with a room: open hours by weekday as JSON, `step_minutes`, `min_minutes`, `max_minutes`, `buffer_minutes`, `lead_minutes`, `horizon_days`, `hour_price`, `half_day_price`, `day_price`, `cancel_window_hours`, `entry_id` (the `space` entry) |
| `cb_room_blocks` | table | E2 | owner block time with a note; deleted 30 days after it ends |
| `cb_plan_grants` | table | E3 | per product: `kind` (`day`, `hour`), quantity or unlimited, `rollover_cap` |
| `cb_grant_runs` | table | E3 | unique Stripe invoice id, membership, period; one grant per invoice |
| `cb_discounts` | table | E3 | per product: `applies_to` (`room`, `day`), percent |
| `cb_rooms.arrival_text` | column | E1 | owner text; never in a public entry, an `.ics` file or a cached page |
| `cb_products.applies_to` | `applies_to: kind:day` | E1 | `all`, `category:<text>`, `room:<id>` (exists, reserved for E2/E3) and `kind:day` |
| `cb_credits.kind` | `session`, `day`, `hour` | E3 | append-only ledger; corrections are new rows |
| `cb_bookings.room_id` | column | E2 | nullable; the room of an hourly booking |
| `cb_bookings.starts_at`, `ends_at` | exist | scaffold | E2 overlap checks use them with the room buffer |
| `cb_bookings.allowance_used`, `card_amount` | columns | E3 | the split of a mixed payment |
| reserved, not built | half-day pass, per-desk booking, team pool, guest pass, recurring room | contract | no column until the full tier |

## 10. Cron

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `tick` | 1m, existing | E1, E2 | also releases lapsed room and day holds and expires their Checkout session through Stripe's expire endpoint |
| `mail` | 5m, existing | E1 | sends the arrival block with `booked`; no new job |
| `maintain` | 1h, existing | E1 | also generates day sessions for the horizon; deletes `cb_room_blocks` 30 days after they end |
| new cron names | none | contract | |

## 11. Hooks

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `render.page` | adds `/day-pass` and `/meeting-rooms` | E1, E2 | fail open; the part that adds the entry also sets `limits.hook_timeouts_ms` for `render.page` |
| `jsonld.enrich` | `MeetingRoom` on `space` entries linked to a room | E2 | `maximumAttendeeCapacity`, `floorSize`, `amenityFeature` |
| `jsonld.enrich` | `LocalBusiness` on `location` entries | E2 | `openingHoursSpecification` equal to `public_hours`; `parentOrganization` points at the site's business node `@id` |
| `Event` nodes | unchanged | contract | day sessions emit none |

## 12. Stripe events + Checkout options

Events are unchanged: class-booking already handles `checkout.session.expired`, `invoice.paid`, `customer.subscription.updated` and `customer.subscription.deleted`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `invoice.paid` | grants once per invoice id | E3 | period from the invoice; `cb_grant_runs` is unique on the invoice id, so replays and out-of-order delivery grant once |
| `customer.subscription.updated`, `customer.subscription.deleted` | unchanged | E3 | a lapsed or past-due plan stops being spendable; bookings already made stay |
| `checkout.session.expired` | releases the hold | E1, E2, E3 | and returns allowance spent on that hold |
| `tax_id_collection` | Checkout option | E3 | behind `checkout_business_fields` |
| `customer_update` | Checkout option | E3 | name and address |
| `billing_address_collection` | Checkout option | E3 | when business fields are on |
| `allow_promotion_codes` | Checkout option | E3 | behind `checkout_promo_codes` |
| `cb_hold` | metadata key | E1, E2 | the hold a Checkout session pays for; alongside `cb_purchase`, `cb_booking`, `cb_customer` |
| hold length | `hold_minutes` | E1, E2 | default 30, minimum 30 (Stripe's minimum session life), not 15; the page text prints the setting's value |
| late payment | refunded in full | E1, E2 | a completed payment for a slot another customer took is refunded and mails `booking_failed_refunded` |

## 13. Mail templates

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `booked` | template, gains blocks | E1, E2 | the arrival block (while a booking for that room is upcoming or today) and room lines; no arrival info in `.ics` |
| `booking_failed_refunded` | template | E1, E2 | a payment arrived for a taken slot and was refunded in full |
| `allowance_renewed` | template | E3 | off by default |
| `cb_mail_queue.kind` and `cb_mail_templates.kind` | both CHECKs widened, as `009_register.sql` does | E1, E3 | for the two new kinds; the queue CHECK is `cb_mail_queue_kind_chk`, the templates CHECK is `cb_mail_templates_kind_chk`, and a kind missing from either fails at insert |

## 14. Kit form

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `office-enquiry` | form in `kit.json` `forms[]` | kit | `requires: ["kit.forms"]`; the full entry is in the office-enquiry appendix |
| fields | `name`, `email`, `company`, `team_size`, `move_in_month`, `budget`, `message`, `consent` | kit | `budget` is an optional select; `consent` is required and links `/privacy` |
| settings | `no_ip` true, `retention_days` 365 (no redirect: core returns to the same page with the success message) | kit | enquiries email the site's admin address (core); `form-alerts` can also push them to chat |
| used on | `/private-offices`, `/contact` | kit | |
| second apply | prints `already applied: nothing to change` | kit | the kit adds only; a second `kit apply` changes nothing |
| `kit.forms` | core capability | kit | needs the fleet core release (`ext-core-release`) |

## 15. File sets per part

So E1 and E2 run side by side. Shared files take append-only hunks.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| E1 | `days*.go`, `arrival*.go`, `sections/day_picker.html`, `migrations/00N_days.sql`, admin JS under `ui/days*` | E1 days | |
| E2 | `slots/` (package), `hourly*.go`, `rooms_grid*.go`, `jsonld_rooms*.go`, `sections/room_availability.html`, `partials/room_booking.html`, `migrations/00N+1_hourly.sql`, `ui/rooms*` | E2 hourly | |
| E3 | `allowance*.go`, `discount*.go`, `grants*.go`, `migrations/00N+2_allowances.sql` | E3 allowances | |
| shared | `plugin.json`, `CONTRACT.md`, `README.md`, `book*.go`, `checkout*.go` | E1, E2, E3 | append-only hunks |
| theme | `themes/kasumi`: layouts `single-space`, `archive-space`, `single-location`, sections `space_cards`, `location_card`, its own CSS file, a "bright" settings preset, `dev/class-booking-fixture.html` | theme | additive; studio and club sites render as before |
| site type | `site-types/cowork/seed.json`, `media/`, `media/CREDITS.md`, README row | site-type | built-in sections only; seed keys `site`, `people`, `categories`, `schemas`, `pages`, `shots`; kasumi's own `dev/site-type` stays `studio`, the sample site is built with `themes/kasumi/` |
| kit | `kits/cowork/kit.json`, `README.md`, `LICENSE`, `CHANGELOG.md` | kit | adds `kasumi space_cards` and `kasumi location_card` to `scripts/kit-theme-sections.txt` and `class-booking` is already in `scripts/kit-anchor-plugins.txt`; the kit part also lets `CONTRACT.md` pass check-kit step 1 for this kit (the winery precedent) |
| this part | `kits/cowork/CONTRACT.md`, `scripts/kit-optional-paths.txt`, step 6 of `scripts/check-kit.sh` | contract | no plugin file |

## 16. Version decision (class-booking release)

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| version | the next `0.1.x` patch at release time | release | `0.1.9` if nothing ships in between; the three parts release together |
| studio and club ranges | `^0.1` keeps resolving | release | no minor bump |
| kit range | `class-booking` `^0.1` (owner decision; the kit does not refuse an older release) | kit | the README tells the owner to update `class-booking` to `0.1.11` or later first; `cowork-release` re-checks against the registry |
| theme range | `kasumi` `>=0.2.0 <1.0.0` (owner decision); `0.2.4` or later is needed for the space and location sections | kit | a range is checked against the single listed version; the README tells the owner to update first |
| other plugins | `appointments` `^0.2`, `event-calendar` `^0.9`, `event-tickets` `^0.8`, `reviews` `^0.1`, `form-alerts` `^0.1`, `subscriber-sync` `^0.2` | kit | `grant: "all"` for every plugin; care permissions stay the owner's tick: `site.scripts` (`appointments`), `builder.island` and `http.fetch.any` (`event-calendar`), `builder.island` and `client.key` (`event-tickets`), `events.personal` (`subscriber-sync`) |
| tag | `class-booking/v<version>` | release | created by `class-booking-release` |

## 17. Theme section names

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `space_cards` | section | theme | lists `space` entries: photo, name, capacity, `room_from_price`, a Book link to `/meeting-rooms?room=<slug>`; hides the price when the plugin is absent |
| `location_card` | section | theme | one `location` entry: address, hours, access |
| `single-space` | layout | theme | photos, capacity, size, equipment chips, `room_booking`, location |
| `archive-space` | layout | theme | `/spaces` |
| `single-location` | layout | theme | address, public and member hours, transit, parking, step-free access, map link |
| listing | `kasumi space_cards`, `kasumi location_card` | kit | lines in `scripts/kit-theme-sections.txt` |
| book bar | phone only, on home, `space` and `location` pages | theme | two links, no JS |
| "bright" | preset | theme | a value of kasumi's existing colour settings, no new keys |
| no layout for `/locations` | archive | theme | no `archive-location` layout; `/locations` is the kit page |

## 18. Upfront defaults

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| Q1 live pages | optional page paths | contract | the sidecar list in section 3 |
| Q2 versions | next `0.1.x` | release | section 16 |
| Q3 guest book | email at `step=details` | E1, E2 | section 6 |
| C1 | optional paths instead of forcing the studio and club kits to carry `/day-pass` and `/meeting-rooms` | contract | confirmed by the owner |
| C2 | one page `/house-rules` | kit | the kit ships 19 pages, not 20 |
| C3 | hold length is `hold_minutes` | E1, E2 | `tick` releases and expires the Checkout session; late payment refunded |
| C4 | enquiries email the admin address | kit | `form-alerts` optional |
| desk day | an all-day session, capacity = hot desks, no per-desk booking | E1 | cancel window per day rule, default 14 hours before 08:00 |
| pays with, in order | plan allowance of the kind, a pack credit expiring first, then Checkout at the member price | E1, E2, E3 | pay at desk follows `pay_at_desk` |
| caps | price = min(hours x hour price, half-day price when length is 4 hours or less, day price) | E2 | empty cap = none |
| room defaults | buffer 0, lead 60 minutes, horizon 60 days, min 30 minutes, max 8 hours | E2 | per room |
| carry over | unused credits expire at renewal, optional cap | E3 | `rollover_cap` |
| member price | percent off per plan on rooms and day passes | E3 | `cb_discounts` |
| room refund | in-time cancel refunds the card part | E1, E2, E3 | late: no refund, hours used |
| arrival info | `step=booked`, `booked` mail and `/account`, private no-store | E1 | never in an anonymous response, a cached page or `.ics` |
| sold out | "Tell me if a desk frees up" is the waitlist of that day session | E1 | who may join follows class-booking |

## 19. Renamed

| Was | Now |
|---|---|
| hold 15 minutes (brief) | `hold_minutes`, default 30, minimum 30; the page text prints the setting |
| `/waiver` | `/house-rules`, one page; the owner sets `terms_path` |
| `location` `archive_path` `/locations` | dropped; `/locations` is the kit page `locations`; `location` keeps `/locations/{slug}` |
| `new-cowork-theme`, `ikigai` fallback | the `kasumi` extension (`kasumi-cowork`) |
| 20 kit pages | 19 |
| `step=done` | `step=booked`, class-booking's existing step |
| "N = studio's number" for migrations | relative `00N`, N = 010 today |
| `/schedule`, `/new-here`, `/register` required for every kit | optional in `scripts/kit-optional-paths.txt` |
| `space.location` entry reference | a string holding the `location` entry id |
| one `purchase_id` column in E1 | exists on main; not added |
| credit `kind` and booking time columns "if the flags were taken" | taken; E3 widens the CHECK, E2 adds `room_id` |

## Appendix: space schema

```json
{
  "slug": "space",
  "name": "Spaces",
  "schema": {
    "type": "object",
    "title": "Space",
    "description": "A room, booth or area members and visitors can use.",
    "properties": {
      "summary": {"type": "string", "title": "Summary", "x-hm-field": "plaintext"},
      "kind": {"type": "string", "title": "Kind", "enum": ["Meeting room", "Phone booth", "Event space", "Private office", "Desk area"], "default": "Meeting room"},
      "capacity": {"type": "integer", "title": "Capacity", "minimum": 1, "maximum": 500, "default": 4},
      "size_m2": {"type": "number", "title": "Size (m²)", "minimum": 0},
      "equipment": {"type": "array", "title": "Equipment", "items": {"type": "string", "enum": ["Screen", "Whiteboard", "Video call kit", "Speakerphone", "Flip chart", "Kitchenette", "Step-free access"]}},
      "photos": {"type": "array", "title": "Photos", "items": {"type": "string", "x-hm-field": "image"}, "maxItems": 12},
      "location": {"type": "string", "title": "Location", "description": "The id of the location entry this space is in."}
    },
    "required": ["capacity"],
    "x-hm-order": ["summary", "kind", "capacity", "size_m2", "equipment", "photos", "location"]
  },
  "settings": {"url_pattern": "/spaces/{slug}", "archive_path": "/spaces"}
}
```

## Appendix: location schema

```json
{
  "slug": "location",
  "name": "Locations",
  "schema": {
    "type": "object",
    "title": "Location",
    "description": "A building or floor with its own address and opening hours. Public: never put door codes or wifi details here.",
    "properties": {
      "address": {"type": "string", "title": "Address", "x-hm-field": "plaintext"},
      "public_hours": {
        "type": "array",
        "title": "Opening hours (visitors)",
        "items": {
          "type": "object",
          "properties": {
            "days": {"type": "string", "title": "Days", "enum": ["Mon-Fri", "Sat", "Sun", "Every day"]},
            "opens": {"type": "string", "title": "Opens", "pattern": "^([01][0-9]|2[0-3]):[0-5][0-9]$"},
            "closes": {"type": "string", "title": "Closes", "pattern": "^([01][0-9]|2[0-3]):[0-5][0-9]$"}
          },
          "required": ["days", "opens", "closes"]
        },
        "maxItems": 8
      },
      "member_hours": {"type": "string", "title": "Member hours", "description": "For example: 24/7 with your door code. Never the code itself.", "x-hm-field": "plaintext"},
      "transit": {"type": "string", "title": "Getting here", "x-hm-field": "plaintext"},
      "parking": {"type": "string", "title": "Parking", "x-hm-field": "plaintext"},
      "access_notes": {"type": "string", "title": "Access", "description": "Say whether the entrance is step-free.", "x-hm-field": "plaintext"},
      "map_link": {"type": "string", "title": "Map link", "x-hm-field": "url"},
      "photos": {"type": "array", "title": "Photos", "items": {"type": "string", "x-hm-field": "image"}, "maxItems": 12},
      "phone": {"type": "string", "title": "Phone", "maxLength": 40}
    },
    "x-hm-order": ["address", "public_hours", "member_hours", "transit", "parking", "access_notes", "map_link", "photos", "phone"]
  },
  "settings": {"url_pattern": "/locations/{slug}"}
}
```

## Appendix: office-enquiry form

```json
{
  "slug": "office-enquiry",
  "name": "Office enquiry",
  "fields": [
    {"id": "name", "type": "text", "label": "Name", "name": "name", "required": true, "position": 0},
    {"id": "email", "type": "email", "label": "Email", "name": "email", "required": true, "position": 1},
    {"id": "company", "type": "text", "label": "Company", "name": "company", "required": false, "position": 2},
    {"id": "team_size", "type": "number", "label": "Team size", "name": "team_size", "required": false, "validation": {"min": 1}, "position": 3},
    {"id": "move_in_month", "type": "text", "label": "Move-in month", "name": "move_in_month", "required": false, "help_text": "For example: March 2027", "position": 4},
    {"id": "budget", "type": "select", "label": "Budget per month", "name": "budget", "required": false, "options": [
      {"label": "Under 1,000", "value": "Under 1,000"},
      {"label": "1,000 to 2,500", "value": "1,000 to 2,500"},
      {"label": "2,500 to 5,000", "value": "2,500 to 5,000"},
      {"label": "Over 5,000", "value": "Over 5,000"}
    ], "position": 5},
    {"id": "message", "type": "textarea", "label": "Message", "name": "message", "required": false, "position": 6},
    {"id": "consent", "type": "consent", "label": "I agree to the privacy policy", "name": "consent", "required": true, "link": "/privacy", "position": 7}
  ],
  "settings": {
    "submit_button_text": "Send enquiry",
    "success_message": "Thank you. We will reply as soon as we can.",
    "store_submissions": true,
    "notify_subject": "New office enquiry from {{name}}",
    "notify_reply_to": "email",
    "retention_days": 365,
    "no_ip": true
  }
}
```

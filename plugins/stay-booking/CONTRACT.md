# Stay-booking contract

Canonical names for stay-booking, yuugen and the hotel kit. Later releases may append; never rename or renumber.

The owner column names the area that ships each item: `scaffold-inventory`, `booking-flow`, `admin-ical`, `checkin`.

## 1. Plugin

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| name | `stay-booking` | scaffold-inventory | manifest `name` |
| DB schema | `plugin_stay_booking` | scaffold-inventory | one schema per plugin |
| version | `0.1.0` | scaffold-inventory | the plugin's own semver |
| `sdk` | `^0.30` | scaffold-inventory | the contract targets SDK 0.30 (core v1.4.7); this release declares `^0.29` in `plugin.json` and a later release raises it to `^0.30` |

## 2. Permissions

All plain; nothing Handle-with-care.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `entities.read` | permission | scaffold-inventory | rooms, offers |
| `db` | permission | scaffold-inventory | |
| `settings` | permission | scaffold-inventory | |
| `log` | permission | scaffold-inventory | |
| `mail.send` | permission | booking-flow | |
| `http.fetch` | permission | booking-flow | Stripe, iCal import (hosts in section 3) |
| `data.seal` | permission | checkin | seal context format `checkin:<booking_id>:<guest_no>` |

## 3. `allowed_hosts`

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `api.stripe.com` | host | booking-flow | |
| `*.booking.com` | host | admin-ical | iCal import |
| `*.airbnb.com` | host | admin-ical | iCal import |
| `*.expedia.com` | host | admin-ical | iCal import |
| `*.vrbo.com` | host | admin-ical | iCal import |
| `calendar.google.com` | host | admin-ical | not `*.google.com` |

## 4. `request_headers`

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `stripe-signature` | header | booking-flow | Stripe webhook |

## 5. Page paths and kit pages

All six pages use kit schema `stay-page`, url_pattern `/{path}`. Manifest `page_paths` are these six paths.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `/book` | kit slug `book` (root) | booking-flow | search result, rooms and rates |
| `/book/details` | kit slug `details`, parent `book` | booking-flow | guest details |
| `/book/confirmed` | kit slug `confirmed`, parent `book` | booking-flow | |
| `/my-booking` | kit slug `my-booking` (root) | booking-flow | |
| `/check-in` | kit slug `check-in` (root) | checkin | |
| `/check-in/done` | kit slug `done`, parent `check-in` | checkin | |

## 6. `page_query` (9 keys)

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `checkin` | /book | booking-flow | arrival date |
| `checkout` | /book | booking-flow | departure date |
| `adults` | /book | booking-flow | |
| `children` | /book | booking-flow | |
| `room` | /book | booking-flow | room type |
| `rate` | /book | booking-flow | rate plan code |
| `t` | token: /book/details, /book/confirmed, /my-booking, /check-in, /check-in/done | booking-flow, checkin | booking token |
| `step` | /check-in | checkin | |
| `guest` | /check-in | checkin | guest number |

## 7. Public routes

Manifest path; served at `/p/stay-booking<path>`; `public: true`, no roles. Route wildcards are whole segments (PLUGIN_API.md), so no `{token}.png` or `{roomtype}.ics` (renamed, see section 16).

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `POST /book/hold` | public | booking-flow | search result to hold, 303 to `/book/details?t=` |
| `POST /book/details` | public | booking-flow | guest details, terms tick, marketing opt-in |
| `POST /book/pay` | public | booking-flow | start or restart Stripe Checkout for a held booking |
| `POST /stripe/webhook` | public | booking-flow | uses `stripe-signature` |
| `POST /my-booking/cancel` | public | booking-flow | |
| `POST /my-booking/pay-balance` | public | sb-calendar-balance | token `t` in the form; the amount is the booking's balance, never the request; 303 back to `/my-booking` |
| `GET /ics/{token}` | public | booking-flow | guest calendar file |
| `GET /ical/{room_type}` | public, query `token` | admin-ical | iCal export per room type |
| `POST /checkin/step` | public | checkin | |
| `POST /checkin/sign` | public | checkin | |
| `GET /qr/{token}` | public, png | checkin | |

## 8. Admin `ui` and admin routes

`"ui": {"title": "Stay booking", "roles": ["owner","editor"]}`. Admin routes are not public. Role `owner+editor` means `"roles": ["owner","editor"]`; `owner` means the route has no `roles`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `GET /admin/status` | owner+editor | scaffold-inventory | |
| `GET /admin/me` | owner+editor | admin-ical | |
| `GET /admin/today` | owner+editor | admin-ical | |
| `GET /admin/calendar` | owner+editor | admin-ical | |
| `GET /admin/bookings` | owner+editor | admin-ical | |
| `GET /admin/bookings/{id}` | owner+editor | admin-ical | |
| `POST /admin/bookings` | owner+editor | admin-ical | phone/manual booking |
| `POST /admin/bookings/{id}/notes` | owner+editor | admin-ical | |
| `POST /admin/bookings/{id}/arrived` | owner+editor | admin-ical | |
| `POST /admin/bookings/{id}/departed` | owner+editor | admin-ical | |
| `POST /admin/blocks` | owner+editor | admin-ical | |
| `POST /admin/blocks/{id}/delete` | owner+editor | admin-ical | |
| `GET /admin/checkin/{id}` | owner+editor | checkin | registration card |
| `POST /admin/checkin/{id}/reveal` | owner+editor | checkin | |
| `GET /admin/rates` | owner | admin-ical | |
| `POST /admin/rates` | owner | admin-ical | |
| `GET /admin/extras` | owner | admin-ical | |
| `POST /admin/extras` | owner | admin-ical | |
| `GET /admin/channels` | owner | admin-ical | |
| `POST /admin/channels` | owner | admin-ical | |
| `GET /admin/emails` | owner | admin-ical | |
| `POST /admin/emails` | owner | admin-ical | |
| `POST /admin/bookings/{id}/refund` | owner | admin-ical | |
| `GET /admin/exports/bookings.csv` | owner | admin-ical | |
| `GET /admin/exports/checkin.csv` | owner | checkin | (renamed, see section 16) was `/admin/checkin/export.csv` |
| `POST /admin/settings/checkin` | owner | checkin | (renamed, see section 16) was `/admin/checkin/settings` |

## 9. Settings keys (`settings_schema`)

Write-only keys are marked WO.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `hotel_name` | "" | scaffold-inventory | |
| `currency` | "EUR" | scaffold-inventory | |
| `checkin_from` | "15:00" | scaffold-inventory | |
| `checkout_by` | "11:00" | scaffold-inventory | |
| `tax_percent` | 0 | scaffold-inventory | 0-100 |
| `prices_include_tax` | true | scaffold-inventory | |
| `city_tax_cents` | 0 | scaffold-inventory | per person per night |
| `city_tax_max_nights` | 7 | scaffold-inventory | |
| `city_tax_collect` | "hotel" | scaffold-inventory | `hotel` or `online` |
| `child_free_under_age` | 4 | scaffold-inventory | |
| `hold_minutes` | 30 | scaffold-inventory | 5-120 |
| `retention_booking_days` | 1095 | scaffold-inventory | days |
| `allow_pay_at_hotel` | false | scaffold-inventory | |
| `max_unpaid_holds` | 0 | booking-flow | 0 = 3 x active units of the room type, per room type; a number = site-wide; 0-1000 |
| `max_pay_at_hotel_per_email` | 3 | booking-flow | per address and day; 1-50 |
| `max_stay_nights` | 0 | sb-whole-home | 0-90, 0 = per kind: 30 nights for `room`, 90 for `entire_place` |
| `stripe_secret_key` | WO | scaffold-inventory | write-only |
| `stripe_webhook_secret` | WO | scaffold-inventory | write-only |
| `checkin_preset` | "off" | checkin | off/basic/es/it/de/pt |
| `checkin_days_before` | 3 | checkin | 0 = off |
| `retention_id_days` | 30 | checkin | 1-1825 |

Rate-plan columns (not settings): `payment_mode` (`full`/`deposit`/`pay_at_hotel`, default `full`), `deposit_percent`, `child_supplement_cents`.

## 10. Cron

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `mail` | 5m, hook `on_cron_mail` | booking-flow | checkin adds pre-arrival |
| `ical` | 15m, hook `on_cron_ical` | admin-ical | |
| `maintain` | 1h, hook `on_cron_maintain` | scaffold-inventory | flow and checkin add steps |

## 11. Hooks

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `entity.created` | schema `room` only | stay-booking-demo | fail open |
| `entity.published` | schema `room` only | stay-booking-demo | fail open; a draft made live fires only this |
| `entity.updated` | schema `room` only | scaffold-inventory | fail open |
| `entity.deleted` | schema `room` only | scaffold-inventory | fail open |
| `render.page` | the six page paths | booking-flow | checkin extends it for `/check-in*`; `/book`, `/book/details` and `/book/confirmed` also run the throttled room sync (`stay_meta` key `rooms_synced_at`, at most every 10 minutes, every minute while there are no room types) for rooms the CLI or a kit created |
| `jsonld.enrich` | Hotel on home, HotelRoom + Offer on room entries | booking-flow | |

## 12. Section and func

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `booking_search` | section: date + guests GET form to `/book` | booking-flow | theme partial calls it |
| `room_from_price` | section: `<p class="sb sb-from-price">from EUR 139</p>` for `Content.room` (room entry id or room path), nothing when there is no price or no room; a localized path is the translated entry, so it renders nothing unless that entry has prices | stay-from-price | themes call it through section-dispatch (renders nothing when the plugin is absent) |
| `from_price` | func; template `plugin_stay_booking_from_price <room entry id or room path>` gives "from EUR 417" or ""; a path (e.g. `/rooms/garden-double`, ASCII letters, digits, `-`, `_`, `/`, up to 200 characters) is resolved with entities.get and must be a room entry; a locale-prefixed path resolves to the translated entry, which has its own id, so it gives "" unless that entry has prices of its own; lowest nightly price over active plans, base prices and seasons starting within 365 days (the room JSON-LD offer uses the same lowest-price query, so the same window) | booking-flow | themes use the room_from_price section instead |

## 13. Migrations

Per plugin, goose Up only; append, never renumber.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `001_inventory.sql` | `stay_room_types`, `stay_units`, `stay_closed_dates`, `stay_holds`, `stay_nights` | scaffold-inventory | `UNIQUE (unit_id, night)` on `stay_nights` |
| `002_rates.sql` | `stay_rate_plans`, `stay_seasons`, `stay_prices`, `stay_restrictions`, `stay_fees` | scaffold-inventory | |
| `003_bookings.sql` | `stay_bookings`, `stay_extras`, `stay_booking_extras`, `stay_mail_queue` | booking-flow | |
| `004_payments.sql` | `stay_payments`, `stay_webhook_events` | booking-flow | |
| `005_ical.sql` | `stay_ical_feeds`, `stay_ical_events`, `stay_ical_clashes`, `stay_notes` | admin-ical | |
| `006_checkin.sql` | `stay_checkin`, `stay_checkin_guests` | checkin | |
| `007_homes.sql` | `stay_room_types.stay_kind`, `turnover_nights`; `stay_rate_plans.weekly_discount_percent`, `monthly_discount_percent`, `balance_days_before`; `stay_restrictions.arrival_days`, `departure_days`; `stay_units.hold_seq`; `stay_bookings.balance_due`, `balance_paid_at`, `balance_reminded`; `stay_payments.kind`; `stay_ical_feeds.fail_count`, `alerted_at`; widened CHECKs on holds nights, restrictions min stay, ical feed channels and email template kinds | sb-whole-home | all columns of section 22 in one file; `hold_seq` is internal (bumped by every hold of the unit, the optimistic lock of the hold statement) and is not part of the contract above |

## 14. Kit `hotel`

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| schemas | `room` (`/rooms/{slug}`), `offer` (`/offers/{slug}`), `stay-page` (`/{path}`, `{"type":"object"}`) | hotel-kit | 3 of 16; room and offer entries are the JSON in the two appendices below |
| pages | `home` (homepage), `rooms`, `offers`, `book`, `details`, `confirmed`, `my-booking`, `check-in`, `done`, `about`, `dining`, `location`, `gallery`, `faq`, `policies`, `book-direct`, `contact`, `privacy` | hotel-kit | 18 of 32; `details`, `confirmed` under `book`, `done` under `check-in` |
| plugins | `stay-booking` `^0.1` (grant all), `reviews`, `form-alerts`, `subscriber-sync`, `popups` | hotel-kit | 5 of 8 |
| theme | `yuugen`, activate | hotel-kit | 1 of 8; prices through section room_from_price: room single (dot = page root) `{{with .Entity}}{{template "section-dispatch" dict "Type" "room_from_price" "Content" (dict "room" .ID)}}{{end}}`; room card in a range (dot = the list item) `{{template "section-dispatch" dict "Type" "room_from_price" "Content" (dict "room" .URL)}}`; style `.sb-from-price`; never name plugin_stay_booking_* in the theme |
| menus | `header`, `footer` | hotel-kit | theme menu locations `header`, `footer` |
| switches | `homepage: home` | hotel-kit | |
| kit `sdk` | `"sdk": "^0.30"` | hotel-kit | needs core with `pages[].parent` |

## 15. Upfront notables

- Stripe hold 30 minutes; children free under age 4 then a per-child supplement per rate plan; city tax per person per night with max-nights cap, paid at the hotel by default; `booking_search` as a plugin section plus a theme partial calling it; presets basic, ES, IT, DE, PT (FR later); editors: Today, Calendar, Bookings, registration cards, phone bookings, block dates, mark arrivals; owner only: rates, refunds, channels, Stripe, exports.

## 16. Renamed

These names are the ones to use.

| Was | Now |
|---|---|
| `child_free_age` | `child_free_under_age` |
| `keep_bookings_years` | `retention_booking_days` (days) |
| `pay_at_hotel` setting | `allow_pay_at_hotel` (avoids a clash with the `payment_mode` value) |
| kit slugs `book-details`, `book-confirmed`, `check-in-done` | `details`, `confirmed`, `done` under parents |
| `/ical/{roomtype}.ics` | `/ical/{room_type}` |
| `/admin/checkin/export.csv` | `/admin/exports/checkin.csv` |
| `/admin/checkin/settings` | `/admin/settings/checkin` |
| `FnSeal` / `FnOpen`, `SealArgs` etc. | `sdk.FnDataSeal` / `sdk.FnDataOpen` (wire `data.seal` / `data.open`); types `DataSealArgs`, `DataSealResult`, `DataOpenArgs`, `DataOpenResult` |

## 17. SDK 0.30 surface

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| permission | `data.seal` (`sdk.PermDataSeal`) | hotel-contract | plain wording, not a warning |
| `data.seal` | `{plaintext, context}` -> `{sealed}` | hotel-contract | `sdk.FnDataSeal` |
| `data.open` | `{sealed, context}` -> `{plaintext}` | hotel-contract | `sdk.FnDataOpen` |
| limits | `sdk.MaxSealPlaintextBytes` 65536, `sdk.MaxSealContextBytes` 128, `sdk.ValidSealContext` | hotel-contract | |
| errors | until the host provides sealing, calls answer `unknown_function`; once it does, `unavailable` without a key or when a value does not open | hotel-contract | |

## 18. Schema notes

The room and offer schemas (appendices below) are single kit `schemas[]` entries, pasted verbatim. Any change forced by `hatamoto kit check` is recorded here.

- (none yet)

## 19. booking-flow additions

Added by the booking-flow part. Sections 1 to 18 are unchanged.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| setting | `contact_email` (string, email, default empty) | booking-flow | owner notices go here; empty sends none |
| setting | `phone` (string, max 40) | booking-flow | printed in guest mail and pages |
| setting | `address` (string, max 300) | booking-flow | printed in guest mail and the calendar entry |
| setting | `timezone` (IANA name, default `UTC`) | booking-flow | today's date and the cancellation deadline |
| table | `stay_meta` (`key`, `value`) in `003_bookings.sql` | booking-flow | internal; holds the signing key of booking links |
| column | `stay_rate_plans.cancel_days_before` in `003_bookings.sql` | booking-flow | `cancel_days_before` NULL means non-refundable |
| column | `stay_rate_plans.cancellation_key` (002) | scaffold-inventory | not read by booking-flow |
| func | `search_date` (template `plugin_stay_booking_search_date <day offset>`) | booking-flow | hotel-local `YYYY-MM-DD` for search defaults |
| sections | `stay_search`, `stay_results`, `stay_rates`, `stay_details`, `stay_pay`, `stay_confirmed`, `stay_manage`, `stay_notice`, `stay_calendar` | booking-flow, sb-calendar-balance | informative; rendered by `render.page` |
| placeholder block | `fields.anchor` `stay-booking`, or type `stay_booking` | booking-flow | the page hook replaces it; without one it appends a block |
| page gate | the booking pages are open when both Stripe keys are set, or when `allow_pay_at_hotel` is on and an active rate plan has payment mode `pay_at_hotel` | stay-booking-demo | without keys only pay at hotel plans are offered; otherwise the page says online booking opens soon |
| token kinds | `booking`, `ics` | booking-flow | check-in adds `checkin` |
| page_query `step` | also read on `/book`, `/book/details`, `/my-booking` | booking-flow | one flat key list |
| page_query `rate` | the rate plan `code` | booking-flow | offer links use `/book?rate=<rate_code>` |
| field `intent` | `cancel` or `ask` on `POST /my-booking/cancel` | booking-flow | `ask` mails the hotel and changes nothing |
| Go API | `createBooking`, `cancelBooking`, `enqueueMail` | booking-flow | later parts build on them |

## 20. admin-ical additions

Added by the admin-ical part. Sections 1 to 19 are unchanged.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| table | `stay_email_templates` (`kind`, `subject`, `body`) in `005_ical.sql` | admin-ical | kinds `confirmation`, `cancellation`, `pre_arrival` |
| column | `stay_nights.source` (`direct`/`ical`) and `stay_nights.ical_event_id` in `005_ical.sql` | admin-ical | an imported night has no hold or booking and `expires_at` = `infinity` |
| column | `stay_room_types.ical_token_sha256`, `ical_token_created_at` in `005_ical.sql` | admin-ical | export link of `GET /ical/{room_type}`; the token itself is never stored |
| route | `POST /admin/bookings/{id}/move` | admin-ical | owner+editor; move a confirmed booking to another unit of its room type |
| route | `GET /admin/emails`, `POST /admin/emails` | admin-ical | owner; `{kind, op: save\|reset, subject, body}`; placeholders `{guest} {room} {check_in} {check_out} {code} {link}`; a saved text replaces the subject and opening paragraphs of the confirmation and cancellation mails |
| route | `GET /admin/rates`, `POST /admin/rates` | admin-ical | owner; `{kind: unit\|rate_plan\|season\|price\|restriction\|fee, op: save\|delete, row}`; a row that nights, bookings or holds use answers 409 on delete |
| route | `GET /admin/extras`, `POST /admin/extras` | admin-ical | owner; `{op: save\|delete, row}`; an extra a booking carries answers 409 on delete |

## 21. checkin additions

Added by the check-in part. Sections 1 to 20 are unchanged.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| token kind | `checkin` | checkin | signs the booking's secret; a `booking` or `ics` token never opens check-in |
| admin route | `GET /admin/checkin` (owner, editor) | checkin | arrivals of a date (`?date=YYYY-MM-DD`) with their check-in status |
| admin route | `GET /admin/checkin/{id}` (owner, editor) | checkin | masked registration card as JSON; `?format=print` is a standalone page |
| admin route | `POST /admin/checkin/{id}/reveal` (owner, editor) | checkin | full numbers for the screen; logged with booking id and role |
| admin route | `GET /admin/exports/checkin.csv` (owner) | checkin | `?preset=&date=`; 413 when over 10000 rows or 700 KB |
| admin route | `POST /admin/settings/checkin` | checkin | reserved, not served in 0.1.0: a plugin cannot write its own settings, the keys are edited on the Settings tab |
| setting | `arrival_notes` (string, max 1000, default empty) | checkin | plain text shown after check-in, one note per line |
| setting | `de_foreign_only` (boolean, default true) | checkin | German nationals skip the extra Germany fields |
| status | `stay_checkin.status` is `none`, `partial` or `done` | checkin | read through `checkinStatusFor`; no other check-in value is shared |
| mail kind | `checkin_invite` | checkin | the pre-arrival email; carries the link only |

## 22. 0.3 additions (whole homes, calendar, balance, house guide)

Added by the rentals-contract part. Sections 1 to 21 and the two appendices above are unchanged. Every 0.3 item is additive. A room type whose entry has no `stay_kind` is a `room` and behaves exactly as in 0.2 (every hotel site). Each row's notes say what such a site sees. Part names: `sb-whole-home`, `sb-calendar-balance`, `sb-house-guide-ical` (stay-booking), `yuugen-homes` (theme), `rentals-kit`, `hotel-kit-ranges`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| entry field `stay_kind` | `room` \| `entire_place`; missing = `room` | sb-whole-home | read through `entities.read`, synced to `stay_room_types.stay_kind`; hotel: unchanged (no field = room) |
| entry field `bedrooms` | integer 0-50 | sb-whole-home | hotel: unchanged (optional, absent on Rooms) |
| entry field `bathrooms` | number 0-50, step 0.5 | sb-whole-home | halves allowed; hotel: unchanged |
| entry field `beds` | plaintext (existing key) | sb-whole-home | stays text ("1 double, 2 singles"), no type change; hotel: unchanged |
| entry field `pets` | boolean "Pets welcome" | sb-whole-home | hotel: unchanged |
| entry field `pets_note` | plaintext, max 200 | sb-whole-home | shown only when `pets` is true; hotel: unchanged |
| entry field `registration_number` | plaintext, max 64 | sb-whole-home | local licence number; hotel: unchanged |
| entry field `location` | plaintext, max 120 | sb-whole-home | area or village only; the street address is in `stay_info.address`; hotel: unchanged |
| entry field `check_in_from` | `HH:MM` | sb-whole-home | overrides setting `checkin_from` for this type; entry key spelling differs from the setting on purpose (owner-confirmed); hotel: unchanged (empty = setting) |
| entry field `check_out_by` | `HH:MM` | sb-whole-home | overrides setting `checkout_by`; hotel: unchanged |
| entry field `house_rules` | lines | sb-whole-home | hotel: unchanged |
| entry field `house_guide` | rich text | sb-house-guide-ical | public part of `/my-stay`; hotel: unchanged |
| sleeps | `max_adults + max_children` | sb-whole-home | derived, never a field or column; hotel: unchanged |
| existing entry fields | `gallery`, `size_m2`, `max_adults`, `max_children`, `amenities`, `view`, `highlights` | sb-whole-home | kept as in the room appendix; hotel: unchanged |
| schema source | `## Appendix: room schema (Homes)` below | rentals-contract | pasted verbatim into the kit; a stay-booking test compares the kit entry with this appendix (sb-whole-home); no `schemas/` folder, no `entity_schema`; hotel: unchanged (hotel kit keeps the Rooms appendix) |
| setting `max_stay_nights` | integer 0-90, default 0 | sb-whole-home | 0 = per kind: 30 nights for `room`, 90 for `entire_place`; replaces const `maxNights`; hotel: unchanged (30) |
| setting `guide_days_before` | integer 0-30, default 7 | sb-house-guide-ical | 0 = the private guide part opens only on arrival day; window ends checkout + 1 day; hotel: unchanged (no guide without `entire_place`) |
| setting `hotel_name` | key unchanged; title "Name shown to guests" | sb-whole-home | title change only; hotel: same value, new label |
| migration `007_homes.sql` | all column changes below | sb-whole-home | shipped whole by sb-whole-home, every column and CHECK change of this section is in it, including `stay_payments.kind`; later parts never edit it; a change that was missed takes the next free number after 008 (`008_stay_info.sql` stays reserved for `stay_info`); hotel: unchanged (defaults keep 0.2 behaviour) |
| column `stay_room_types.stay_kind` | `text NOT NULL DEFAULT 'room'`, CHECK `room`/`entire_place` | sb-whole-home | hotel: unchanged |
| column `stay_room_types.turnover_nights` | `int NOT NULL DEFAULT 0`, CHECK 0-3 | sb-whole-home | blocked nights after each stay; hotel: unchanged (0) |
| column `stay_rate_plans.weekly_discount_percent` | `int NOT NULL DEFAULT 0`, CHECK 0-90 | sb-whole-home | 7+ nights; hotel: unchanged (0) |
| column `stay_rate_plans.monthly_discount_percent` | `int NOT NULL DEFAULT 0`, CHECK 0-90 | sb-whole-home | 28+ nights, replaces weekly; hotel: unchanged (0) |
| column `stay_rate_plans.balance_days_before` | `int NOT NULL DEFAULT 30`, CHECK 0-365 | sb-calendar-balance (column in 007) | read only for `payment_mode = 'deposit'` on `entire_place` types; hotel: unchanged (deposit rest still paid at the hotel) |
| column `stay_restrictions.arrival_days` | `smallint` bitmask Mon=1 .. Sun=64, CHECK 0-127, NULL = every day | sb-whole-home | 0 allows no day; `closed_arrival` wins over this mask (a closed day stays closed); hotel: unchanged (NULL) |
| column `stay_restrictions.departure_days` | `smallint` bitmask Mon=1 .. Sun=64, CHECK 0-127, NULL = every day | sb-whole-home | 0 allows no day; `closed_departure` wins over this mask; hotel: unchanged (NULL) |
| CHECK `stay_restrictions.min_stay` | widened to 1-90 | sb-whole-home | was 1-30; hotel: unchanged (old values valid) |
| CHECK `stay_holds` nights | unnamed `check_out - check_in <= 30` (Postgres name `stay_holds_check`) widened to `<= 90`: drop it and add a named constraint | sb-whole-home (CHECK in 007) | without it a 31+ night hold fails with a DB error; the other hard-coded 30s follow the per-kind cap: `pricing.go` const `maxNights` and its error text (lines 13, 61), `stepstate.go` `validStay` (line 94) and `maxSearchNights` (line 20), the `page_book.go` text (line 30), the `rates_admin.go` min stay check and message (lines 288-289); hotel: unchanged (old rows valid, cap stays 30) |
| CHECK `stay_ical_feeds.channel` | adds `outlook` and `icloud` | sb-house-guide-ical (CHECK in 007) | `UNIQUE (room_type_id, channel)` kept; hotel: unchanged |
| column `stay_ical_feeds.fail_count` | `int NOT NULL DEFAULT 0` | sb-house-guide-ical (column in 007) | hotel: counted too (generic) |
| column `stay_ical_feeds.alerted_at` | `timestamptz` | sb-house-guide-ical (column in 007) | hotel: see owner feed emails |
| column `stay_payments.kind` | `text NOT NULL DEFAULT 'deposit'`, CHECK `deposit`/`balance` | sb-calendar-balance (column in 007) | `stay_payments` has one row per Checkout session and no kind today; `cancel.go` `paidPayment` refunds only the latest paid session and `payments.go` `payingSessionSQL` calls a second paid session `surplus`, so a balance session needs its own kind; hotel: unchanged (every row `deposit`) |
| column `stay_bookings.balance_due` | `date` | sb-calendar-balance (column in 007) | NULL = no balance step; set when the booking is confirmed (`confirmSQL`) for a whole-home deposit plan; hotel: unchanged (always NULL) |
| column `stay_bookings.balance_paid_at` | `timestamptz` | sb-calendar-balance (column in 007) | set when the balance is paid; hotel: unchanged |
| column `stay_bookings.balance_reminded` | `smallint NOT NULL DEFAULT 0` | sb-calendar-balance (column in 007) | reminders sent (0-2): 1 from 7 days before `balance_due`, 2 from the day before; the counter is claimed in the statement that queues the mail, so each reminder is queued once; none after the balance is paid or the due date has passed; hotel: unchanged |
| CHECK `stay_email_templates.kind` | widened with the 7 template keys below | sb-whole-home (CHECK in 007) | hotel: unchanged (old kinds valid) |
| migration `008_stay_info.sql` | table `stay_info` | sb-house-guide-ical | hotel: unchanged (empty table) |
| table `stay_info` | `room_type_id text PRIMARY KEY REFERENCES stay_room_types`, `address text`, `arrival_window text`, `directions text`, `access_code_sealed text`, `wifi_name text`, `wifi_password_sealed text`, `updated_at timestamptz` | sb-house-guide-ical | private part of `/my-stay`, shown only inside the guide window, only for a booking with status `confirmed` or `arrived`, read with the booking token kind `kindBooking` (the kind `/my-booking` uses, `bookingByToken(tok, kindBooking)`); a cancelled, expired or `attention` booking sees the public part only; hotel: unchanged |
| seal context | `stayinfo:<room_type_id>:<field>`, field `access_code` or `wifi_password` | sb-house-guide-ical | 23 bytes + id, within `sdk.MaxSealContextBytes` 128 for ids up to 105 bytes; hotel: unchanged |
| page path `/my-stay` | kit slug `my-stay` (root), schema `stay-page` | sb-house-guide-ical | manifest `page_paths` becomes 7 paths; `page_query` key `t` (section 6, no new key); sections `stay_guide`, `stay_access`; a kit without the page needs `<kit>) omit_paths="stay-booking:/my-stay"` in `scripts/check-kit.sh` step 6, added for `hotel` by the same PR; hotel: no page, `/my-stay` not linked |
| public route | `POST /my-booking/pay-balance` | sb-calendar-balance | booking token `t` in the form; amount always from the booking, never the request; hotel: unchanged (no balance due) |
| admin route | `GET /admin/stayinfo/{room_type}`, `POST /admin/stayinfo/{room_type}` | sb-house-guide-ical | owner only (no `roles`); hotel: unchanged (not shown without `entire_place`) |
| admin filter | `GET /admin/bookings?balance=due`, also on the bookings CSV | sb-calendar-balance | query on the existing routes, no new path; confirmed or arrived bookings with `balance_due` set and the balance unpaid; the calendar reply carries `balance_due` (count, cents, currency) for the banner above it, only when something is owed; hotel: unchanged (empty, no banner) |
| Stripe metadata `kind` | `balance` on balance Checkout sessions | sb-calendar-balance | besides `booking_id`; absent = deposit or full (0.2 sessions); idempotent by event id (`stay_webhook_events`); the webhook branches on `kind=balance` before the confirm, duplicate or surplus path (`completeStripe`, `settleDuplicate`), so a balance session never goes through `settleDuplicate` and is never auto-refunded as surplus; `stay_payments.kind` records it; cancel and refund cover both the deposit and the balance session (`paidPayment` today reads the latest paid session only); hotel: unchanged |
| cron `mail` | 5m, unchanged name | sb-calendar-balance, sb-house-guide-ical | adds balance email, reminders 7 and 1 days before `balance_due` (`balance_reminded` 1 and 2), guide email `guide_days_before` before arrival, owner feed broken/recovered; hotel: only the feed emails (generic) |
| cron `ical` | 15m, unchanged name | sb-house-guide-ical | adds `fail_count` and the alert (`alerted_at`); fresh read before a hold, `entire_place` types only (5 min stale, at most 2 s over all feeds of one hold through the existing `deadline`, at most 2 fresh reads at once per site (the other holds go on stored data); a feed not reached is skipped and read by the next hold, fail open, so the hold never waits out the 10 s `http_handle` limit); a hold that finds another request reading the home's feeds (claim < 5 s, no good read since) is sent back to the rates page with step `tryagain` (no wait); a newly recorded clash night owned by a booking or live hold queues `owner_channel_clash` once per event; hotel: no fresh read before a hold (unchanged), the `fail_count` counting applies too (generic) |
| cron `maintain` | 1h, unchanged name | sb-calendar-balance | adds owner alert for balance still unpaid after `balance_due` (authoritative, not an alert on arrival day); the once-marker is the `stay_meta` key `bu:<booking id>`, inserted in the queuing statement and pruned when the booking no longer owes (paid, cancelled, deleted); no auto-cancel; hotel: unchanged |
| template `balance_due` | email key (Emails tab) | sb-calendar-balance | hotel: unchanged (never sent) |
| template `balance_reminder` | email key | sb-calendar-balance | hotel: unchanged |
| template `balance_paid` | email key | sb-calendar-balance | hotel: unchanged |
| template `guide_ready` | email key | sb-house-guide-ical | hotel: unchanged |
| template `owner_feed_broken` | email key, to `contact_email` | sb-house-guide-ical | hotel: sent when a feed fails and `contact_email` is set (generic) |
| template `owner_feed_recovered` | email key, to `contact_email` | sb-house-guide-ical | hotel: as `owner_feed_broken` |
| mail `owner_channel_clash` | fixed text (not editable), to `contact_email`, ref_id = ical event id | channel clash guard | hotel: sent too (generic, real overbooking only) |
| template `owner_balance_unpaid` | email key, to `contact_email` | sb-calendar-balance | hotel: unchanged |
| host `outlook.office365.com` | channel `outlook` | sb-house-guide-ical | published calendar `https://outlook.office365.com/owa/calendar/<calendar-id>/<token>/calendar.ics`; a new `allowed_hosts` entry: the 0.3.0 update needs the owner's confirmation and clears the plugin's grants on every site (hotel included), so release notes and README must say re-grant after updating; the host goes in both `plugin.json` `allowed_hosts` and `ical_fetch.go` `icalHosts`; hotel: one confirmation, then re-grant |
| host `*.icloud.com` | channel `icloud` | sb-house-guide-ical | public calendar `webcal://pNN-caldav.icloud.com/published/2/<token>`; the owner pastes it with `https://` (feeds are https only); a new `allowed_hosts` entry: the 0.3.0 update needs the owner's confirmation and clears the plugin's grants on every site (hotel included), so release notes and README must say re-grant after updating; the host goes in both `plugin.json` `allowed_hosts` and `ical_fetch.go` `icalHosts`; hotel: one confirmation, then re-grant |
| JSON-LD room entry | `@type ["VacationRental"]` for `entire_place` | sb-whole-home | `containsPlace {@type Accommodation, additionalType EntirePlace, occupancy {value}, numberOfBedrooms, numberOfBathroomsTotal, bed}`, `identifier` = entry id, `checkinTime`, `checkoutTime`, no `knowsLanguage`, `additionalProperty licenseNum` only when `registration_number` is set; the markup is schema.org `VacationRental`, and Google's rich-result requirements (latitude, longitude, several images) are not claimed because `location` is area-only and the address stays private; hotel: `HotelRoom` byte for byte |
| JSON-LD home | `Hotel`, or `LodgingBusiness` when every active room type is `entire_place` | sb-whole-home | hotel: unchanged (`Hotel`) |
| guest wording | "home" for "room" on `entire_place` types ("Choose your home", "In the home"); "Balance due by <date>" for "To pay at the hotel" when `balance_due` is set | sb-whole-home, sb-calendar-balance | hotel: unchanged wording |
| kit schemas | `room` "Homes" (`/homes/{slug}`, archive page `homes`), `stay-page` (`/{path}`) | rentals-kit | room entry = the Homes appendix verbatim; kit content sets `stay_kind: entire_place` explicitly on every home, `stay_kind` is `required`, because core does not apply a select default on a new entry and a missing key means `room`; hotel: unchanged (hotel kit) |
| kit pages | `home`, `homes`, `book`, `details` (under `book`), `confirmed` (under `book`), `my-booking`, `my-stay`, `check-in`, `done` (under `check-in`), `the-area`, `about` ("Your hosts"), `book-direct`, `faq`, `policies`, `contact`, `privacy` | rentals-kit | hotel: unchanged |
| kit menu `header` | `Homes`, `The area`, `Your hosts`, `FAQ`, `Book` | rentals-kit | hotel: unchanged |
| kit menu `footer` | `Book direct`, `My booking`, `Policies`, `Contact`, `Privacy` | rentals-kit | hotel: unchanged |
| kit range | stay-booking `^0.3`; a site on 0.2.x is refused ("update stay-booking first") | rentals-kit | core behaviour, README says so; hotel: see the next row |
| kit ranges, hotel | stay-booking `>=0.2.1 <0.4` | hotel-kit-ranges | only the stay-booking range changes; the hotel kit's yuugen range stays as it is (`>=0.3.0 <1.0.0` in `kits/hotel/kit.json`, which already admits the next yuugen); hotel: range only, no new fields |
| kit range, theme | yuugen `>=0.4.0 <1.0.0` | rentals-kit | 0.4.0 is the yuugen release that carries the homes classes (the next minor after 0.3.2); hotel: unchanged |
| theme class `.yg-facts--home` | sleeps, bedrooms, bathrooms, pets | yuugen-homes | hotel: unchanged (Rooms keep their facts row) |
| theme class `.yg-reg` | registration line | yuugen-homes | only when `registration_number` is set; hotel: unchanged |
| theme class `.yg-map` | area map link from `location` | yuugen-homes | hotel: unchanged |
| theme class `.yg-cta--dates` | "See dates and prices" to `/book?room=<entry id>` | yuugen-homes | hotel: unchanged |
| calendar | `stay_calendar` section on `/book?room=<home>` without dates | sb-calendar-balance | native radio groups in one GET form, no script and no `site.scripts`; two server steps through the `checkin` query key: with `checkin` and no `checkout` the page lists the valid check-out days; arrow keys move between days in a group (the radio model), not by week; two months are shown, later dates use the date form below it; hotel: unchanged (rooms keep the search form) |
| balance payment | full payment inside the window | sb-calendar-balance | a rate plan with a deposit and `balance_days_before` takes the whole amount when arrival is within that many days; the card says "Pay in full now (arrival within N days)"; hotel: unchanged |
| plugin classes | `.sb-cal`, `.sb-cal__day--free`, `.sb-cal__day--taken`, `.sb-cal__day--noarrive`, `.sb-balance`, `.sb-stay` | sb-calendar-balance, sb-house-guide-ical | styled by the theme; the theme never names `plugin_stay_booking_*`; hotel: unchanged |

Not covered: personal Outlook.com calendars (host `outlook.live.com`), not confirmed as a published-calendar host, so owners of those get "the address is not allowed".

Not added: `*.holidu.com` (no public export URL shape found).

Not added: `*.hipcamp.com` (no public export URL shape found).

## Appendix: room schema

```json
{
  "slug": "room",
  "name": "Rooms",
  "schema": {
    "type": "object",
    "title": "Room",
    "description": "A room type guests can book.",
    "properties": {
      "gallery": {"type": "array", "title": "Gallery", "items": {"type": "string", "x-hm-field": "image"}, "maxItems": 12},
      "size_m2": {"type": "integer", "title": "Size (m²)", "minimum": 0},
      "beds": {"type": "string", "title": "Beds", "x-hm-field": "plaintext"},
      "max_adults": {"type": "integer", "title": "Max adults", "minimum": 1, "default": 2},
      "max_children": {"type": "integer", "title": "Max children", "minimum": 0, "default": 0},
      "amenities": {"type": "array", "title": "Amenities", "items": {"type": "string"}, "x-hm-field": "lines"},
      "view": {"type": "string", "title": "View", "x-hm-field": "plaintext"},
      "highlights": {"type": "array", "title": "Highlights", "items": {"type": "string"}, "x-hm-field": "lines"}
    },
    "required": ["max_adults"],
    "x-hm-order": ["gallery", "size_m2", "beds", "max_adults", "max_children", "amenities", "view", "highlights"]
  },
  "settings": {"url_pattern": "/rooms/{slug}"}
}
```

## Appendix: offer schema

```json
{
  "slug": "offer",
  "name": "Offers",
  "schema": {
    "type": "object",
    "title": "Offer",
    "description": "A package or special offer shown on the offers page.",
    "properties": {
      "image": {"type": "string", "title": "Image", "x-hm-field": "image"},
      "summary": {"type": "string", "title": "Summary", "x-hm-field": "plaintext"},
      "valid_from": {"type": "string", "title": "Valid from", "format": "date"},
      "valid_to": {"type": "string", "title": "Valid to", "format": "date"},
      "rate_code": {"type": "string", "title": "Rate code", "description": "Matches a rate plan code in stay-booking.", "pattern": "^[a-z0-9_-]{1,40}$"}
    },
    "x-hm-order": ["image", "summary", "valid_from", "valid_to", "rate_code"]
  },
  "settings": {"url_pattern": "/offers/{slug}"}
}
```

## Appendix: room schema (Homes)

The rentals kit's `room` entry, pasted verbatim (section 22, "schema source"). It keeps every Rooms field and adds the whole-home fields; `stay_kind` is required, so the admin form refuses a blank "Booked as"; its `default` does not pre-fill a select.

```json
{
  "slug": "room",
  "name": "Homes",
  "schema": {
    "type": "object",
    "title": "Home",
    "description": "A home or cabin guests book as a whole.",
    "properties": {
      "stay_kind": {"type": "string", "title": "Booked as", "enum": ["room", "entire_place"], "default": "entire_place"},
      "gallery": {"type": "array", "title": "Gallery", "items": {"type": "string", "x-hm-field": "image"}, "maxItems": 12},
      "location": {"type": "string", "title": "Area", "description": "Village or area shown on the page and map link. The street address goes in Stay info.", "x-hm-field": "plaintext", "maxLength": 120},
      "size_m2": {"type": "integer", "title": "Size (m²)", "minimum": 0},
      "bedrooms": {"type": "integer", "title": "Bedrooms", "minimum": 0, "maximum": 50, "default": 1},
      "bathrooms": {"type": "number", "title": "Bathrooms", "minimum": 0, "maximum": 50, "multipleOf": 0.5, "default": 1},
      "beds": {"type": "string", "title": "Beds", "x-hm-field": "plaintext"},
      "max_adults": {"type": "integer", "title": "Max adults", "minimum": 1, "default": 2},
      "max_children": {"type": "integer", "title": "Max children", "minimum": 0, "default": 0},
      "pets": {"type": "boolean", "title": "Pets welcome", "default": false},
      "pets_note": {"type": "string", "title": "Pets note", "x-hm-field": "plaintext", "maxLength": 200},
      "amenities": {"type": "array", "title": "Amenities", "items": {"type": "string"}, "x-hm-field": "lines"},
      "view": {"type": "string", "title": "View", "x-hm-field": "plaintext"},
      "highlights": {"type": "array", "title": "Highlights", "items": {"type": "string"}, "x-hm-field": "lines"},
      "check_in_from": {"type": "string", "title": "Check-in from", "description": "HH:MM. Empty uses the site setting.", "pattern": "^([01][0-9]|2[0-3]):[0-5][0-9]$"},
      "check_out_by": {"type": "string", "title": "Check-out by", "description": "HH:MM. Empty uses the site setting.", "pattern": "^([01][0-9]|2[0-3]):[0-5][0-9]$"},
      "house_rules": {"type": "array", "title": "House rules", "items": {"type": "string"}, "x-hm-field": "lines"},
      "registration_number": {"type": "string", "title": "Registration number", "x-hm-field": "plaintext", "maxLength": 64},
      "house_guide": {"type": "string", "title": "House guide", "description": "Shown to booked guests on /my-stay.", "x-hm-field": "richtext"}
    },
    "required": ["max_adults", "stay_kind"],
    "x-hm-order": ["stay_kind", "gallery", "location", "size_m2", "bedrooms", "bathrooms", "beds", "max_adults", "max_children", "pets", "pets_note", "amenities", "view", "highlights", "check_in_from", "check_out_by", "house_rules", "registration_number", "house_guide"]
  },
  "settings": {"url_pattern": "/homes/{slug}"}
}
```

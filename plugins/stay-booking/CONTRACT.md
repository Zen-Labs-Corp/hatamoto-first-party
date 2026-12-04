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
| `max_unpaid_holds` | 0 | booking-flow | 0 = 3 x active units; 0-1000 |
| `max_pay_at_hotel_per_email` | 3 | booking-flow | per address and day; 1-50 |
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
| sections | `stay_search`, `stay_results`, `stay_rates`, `stay_details`, `stay_pay`, `stay_confirmed`, `stay_manage`, `stay_notice` | booking-flow | informative; rendered by `render.page` |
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

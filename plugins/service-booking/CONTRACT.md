# Service-booking contract

Canonical names for service-booking and the themes, site types and kits built on it. Later releases may append; never rename or renumber.

The Phase/owner column names the part that ships each item: `scaffold`, `menu`, `book`, `pay`, `vouchers`, `desk` (this plugin), `site-type`, `theme`, `kit`. Sections 1 to 18 follow the order of the plugin's design items. A later part adds a numbered `<part> additions` section after section 21 and before the appendices; the Journeys table stays last. New columns, settings, routes, mail kinds and schema properties are added there, never by renaming a name below.

## 1. Plugin

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `name` | `service-booking` | scaffold | manifest `name`, folder, route prefix `/p/service-booking/` |
| DB schema | `plugin_service_booking` | scaffold | one schema per plugin |
| version | `0.1.0` | scaffold | the plugin's own semver |
| `sdk` | `^0.30` | scaffold | needs `data.seal` (SDK 0.30) and `page_query` (SDK 0.27); `plugin.json` `sdk` matches the `hatamoto.dev/sdk` version in `go.mod` |
| description | "Appointments with your team: a service menu, staff hours and rooms, online booking with deposits or a card on file, reminders, gift vouchers and a front desk." | scaffold | 158 characters; registry rule 20 to 160, no URL; no `"`, backslash, pipe or `&` |
| funcs | none | scaffold | themes use sections (section 13), never a func |

## 2. Prefix

A site may run stay-booking too, which uses `sb`; `sbk` keeps the two apart.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| tables | `sbk_*` | scaffold | schema `plugin_service_booking` |
| CSS | `.sbk`, `.sbk-*` | theme | section 17 |
| flow section types | `sbk_*` | book | section 13; menu sections keep plain names |
| Stripe metadata, idempotency | `sbk_kind`, `sbk_ref`, `sbk-<kind>-<id>` | pay | section 14 |

## 3. Permissions, `allowed_hosts`, `request_headers`

All plain; nothing Handle-with-care. All declared by the scaffold so the install review does not change between 0.1.0 parts.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `entities.read` | permission | scaffold | service and team-member entries for the menu, team grid and booking |
| `db` | permission | scaffold | own tables, section 9 |
| `settings` | permission | scaffold | section 8 |
| `log` | permission | scaffold | |
| `mail.send` | permission | scaffold | confirmations, reminders, vouchers, owner notices (section 16) |
| `http.fetch` | permission | scaffold | Stripe only |
| `data.seal` | permission | scaffold | client notes and test results, contexts in section 15 |
| `api.stripe.com` | `allowed_hosts` | scaffold | the only host |
| `stripe-signature` | `request_headers` | scaffold | `POST /stripe/webhook` |

Not requested: `client.key`, `site.scripts`, `entities.write.own` (so the manifest declares no `entity_schema`; see section 18). Adding a permission before the first release is free; after it the owner must approve (existing installs re-grant).

## 4. Page paths and kit pages

All six pages use kit schema `service-booking-page`, url_pattern `/{path}`. Manifest `page_paths` are these six paths; none is shared with stay-booking (`/book...`, `/my-booking`) or table-booking (`/reserve...`, `/my-reservation`), so a site may run them together.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `/appointments` | kit slug `appointments` (root) | book | services and person, day and time (`sbk_slots`, `sbk_notice`) |
| `/appointments/details` | kit slug `details`, parent `appointments` | book | contact details, voucher code (`sbk_details`); pay adds the payment step `step=pay` (`sbk_pay`) |
| `/appointments/confirmed` | kit slug `confirmed`, parent `appointments` | book | `sbk_confirmed` |
| `/my-appointment` | kit slug `my-appointment` (root) | book | view, move, cancel by link (`sbk_manage`); without `t` it says to use the link in the email |
| `/gift-vouchers` | kit slug `gift-vouchers` (root) | vouchers | buy form (`sbk_voucher_buy`); the owner edits the intro text |
| `/voucher` | kit slug `voucher` (root) | vouchers | printable voucher by token (`sbk_voucher_view`) |
| placeholder block | content block with `props.anchor` `service-booking` | book | the page hook replaces it; without one it appends; the book part adds `service-booking` to `scripts/kit-anchor-plugins.txt` |

## 5. `page_query` (5 keys)

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `service` | /appointments, /gift-vouchers | book | service entry id or slug; first value only; several services ride in the hold, not the query |
| `staff` | /appointments | book | team-member entry id or slug; absent = anyone |
| `date` | /appointments | book | `YYYY-MM-DD`, site timezone (setting `timezone`) |
| `t` | /appointments/details, /appointments/confirmed, /my-appointment, /gift-vouchers, /voucher | book, vouchers | signed token (section 15); on /gift-vouchers the return from Stripe |
| `step` | /appointments/details, /my-appointment | book, pay | `pay` on details; `move` or `cancel` on my-appointment |

5 of 16 (`MaxPageQueryKeys`); first value only; values over 256 bytes dropped.

## 6. Public routes

Manifest path; served at `/p/service-booking<path>`; `public: true`, no roles. Route wildcards are whole segments. Route names keep `/book` and `/my-booking`: they live under `/p/service-booking/` and cannot collide with page paths.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `POST /book/hold` | public | book | services (repeatable field `service`, at most 4), `staff` or anyone, start; holds cells in one statement; 303 to `/appointments/details?t=` |
| `POST /book/details` | public | book | name, email, mobile, policy tick, marketing opt-in, optional `test_start` (section 10) |
| `POST /book/pay` | public | pay | start or restart Stripe Checkout (`payment` deposit or `setup` card) for a held booking |
| `POST /book/confirm` | public | book | confirm when nothing is due (payment mode `none`, or a voucher covers the deposit); 303 to `/appointments/confirmed?t=` |
| `POST /stripe/webhook` | public | pay | uses `stripe-signature`; events in section 14 |
| `POST /my-booking/move` | public | book | field `t`, new start; keeps the deposit; mail `changed` |
| `POST /my-booking/cancel` | public | book | field `t`; inside `cancel_window_hours` the deposit is kept; mail `cancelled` |
| `GET /ics/{token}` | public | book | calendar file, token kind `ics` |
| `POST /vouchers/buy` | public | vouchers | amount or service, to, from, message, send date; Stripe Checkout `payment` |
| `POST /vouchers/check` | public | vouchers | code balance inside `/appointments/details` (a submit button, no JS); 5 failed checks per hold plus a site-wide throttle |

## 7. Admin `ui` and admin routes

`"ui": {"title": "Bookings", "roles": ["owner","editor"]}`. Tabs: Day, Team, Rooms, Services, Status (scaffold); Desk, Clients (desk); Vouchers (vouchers). Admin routes are not public. Role `owner+editor` means `"roles": ["owner","editor"]`; `owner` means the route has no `roles`. Settings are edited on core's Settings tab; there is no settings route. Write bodies are `{op, row}` with `op` `save` or `delete` unless noted.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `GET /admin/status` | owner+editor | scaffold | |
| `GET /admin/me` | owner+editor | scaffold | the viewer role for the UI |
| `GET /admin/day` | owner+editor | scaffold | `?date=`, columns per person and per resource |
| `GET /admin/staff` | owner+editor | scaffold | |
| `POST /admin/staff` | owner | scaffold | |
| `POST /admin/hours` | owner | scaffold | |
| `GET /admin/time-off` | owner+editor | scaffold | |
| `POST /admin/time-off` | owner+editor | scaffold | |
| `GET /admin/resources` | owner+editor | scaffold | shown as Rooms |
| `POST /admin/resources` | owner | scaffold | |
| `GET /admin/services` | owner+editor | scaffold | |
| `POST /admin/services` | owner | scaffold | service rules, payment rules, per-person overrides, resources |
| `POST /admin/bookings` | owner+editor | scaffold | phone booking |
| `GET /admin/bookings/{id}` | owner+editor | scaffold | |
| `POST /admin/blocks` | owner+editor | scaffold | |
| `POST /admin/blocks/{id}/delete` | owner+editor | scaffold | |
| `GET /admin/desk` | owner+editor | desk | `?date=`, today list |
| `POST /admin/bookings/{id}/move` | owner+editor | desk | |
| `POST /admin/bookings/{id}/arrived` | owner+editor | desk | |
| `POST /admin/bookings/{id}/done` | owner+editor | desk | |
| `POST /admin/bookings/{id}/paid` | owner+editor | desk | paid at desk |
| `POST /admin/bookings/{id}/no-show` | owner+editor | desk | `{charge: true}` charges `noshow_fee_cents` after a confirm, through pay |
| `POST /admin/bookings/{id}/cancel` | owner+editor | desk | |
| `GET /admin/clients` | owner+editor | desk | `?q=` name, email or phone; never inside sealed notes |
| `GET /admin/clients/{id}` | owner+editor | desk | |
| `POST /admin/clients/{id}/notes` | owner+editor | desk | sealed |
| `POST /admin/clients/{id}/tests` | owner+editor | desk | test record, section 10 |
| `GET /admin/exports/clients.csv` | owner | desk | |
| `GET /admin/exports/bookings.csv` | owner | desk | |
| `POST /admin/bookings/{id}/refund` | owner | pay | |
| `GET /admin/vouchers` | owner+editor | vouchers | |
| `POST /admin/vouchers` | owner+editor | vouchers | sell at desk, recorded as paid at desk |
| `POST /admin/vouchers/{id}/redeem` | owner+editor | vouchers | |
| `GET /admin/exports/vouchers.csv` | owner | vouchers | |

Every desk action and refund writes an `sbk_audit` row (actor role, time). 34 admin + 10 public = 44 of 64 (`MaxRoutes`). CSV size caps as stay-booking (413 over 10000 rows or 700 KB).

## 8. Settings keys (`settings_schema`)

All declared by the scaffold. Value is the default; WO = write-only. Notes give the range and the part that reads the key.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `contact_email` | "" | scaffold | owner notices; empty sends none; read by book |
| `phone` | "" | scaffold | max 40; read by book |
| `address` | "" | scaffold | max 300; read by book |
| `timezone` | "UTC" | scaffold | IANA name |
| `currency` | "EUR" | scaffold | ISO 4217 |
| `slot_step_minutes` | 15 | scaffold | 5-60, multiple of 5; read by book |
| `horizon_days` | 90 | scaffold | 7-365; read by book |
| `min_notice_minutes` | 120 | scaffold | >= 0; read by book |
| `hold_minutes` | 10 | scaffold | 5-30; read by book |
| `cancel_window_hours` | 48 | scaffold | 0-336; read by book |
| `reminder_hours` | 24 | scaffold | 2-72; read by book |
| `deposit_percent_default` | 25 | scaffold | 0-100; read by pay |
| `anyone_rule` | "first_free" | scaffold | 0.1.0 knows `first_free` only: first free person by team order `sbk_staff.sort`; later values append; read by book |
| `test_lead_hours` | 48 | scaffold | read by book (section 10) |
| `test_valid_days` | 183 | scaffold | read by book (section 10) |
| `voucher_validity_months` | 60 | scaffold | 1-120; read by vouchers |
| `voucher_amounts` | "25,50,100" | scaffold | whole currency units; read by vouchers |
| `voucher_min` | 10 | scaffold | read by vouchers |
| `voucher_max` | 500 | scaffold | read by vouchers |
| `voucher_prefix` | "" | scaffold | 0-4 letters A-Z; read by vouchers |
| `retention_client_months` | 24 | scaffold | after the last visit; read by desk |
| `retention_test_months` | 24 | scaffold | read by desk |
| `retention_voucher_years` | 6 | scaffold | after expiry; read by desk |
| `stripe_secret_key` | WO | scaffold | read by pay |
| `stripe_webhook_secret` | WO | scaffold | read by pay |

No business-type setting: core prints the business type, `hasOfferCatalog` and `ReserveAction` from Settings > Business; the plugin fills gaps only (section 12).

Service-rule columns (not settings), table `sbk_services`: `payment_mode` (`none`, `deposit`, `card`; default `none`), `deposit_percent` (NULL = `deposit_percent_default`), `deposit_cents` (fixed, wins over percent when set), `noshow_fee_cents`, `buffer_after_minutes` (multiple of 5), `bookable_online` (default true), `requires_service_id`, `requires_lead_hours`, `requires_valid_days` (section 10). Per-person overrides, table `sbk_staff_services`: `duration_minutes`, `price_cents` (NULL = the entry's value). Money in tables is integer minor units (`_cents`); money in settings is whole units.

## 9. Migrations and tables

Per plugin, goose Up only, plugin role, no functions or triggers; append, never renumber. Numbers are fixed per part so parts never collide. Key columns are the ones other parts read; a part may add columns in its own file, never rename these. Durations, buffers and cells are multiples of 5 minutes.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `001_scaffold.sql` | `sbk_meta`, `sbk_staff`, `sbk_hours`, `sbk_time_off`, `sbk_resources`, `sbk_services`, `sbk_staff_services`, `sbk_service_resources`, `sbk_clients`, `sbk_bookings`, `sbk_booking_items`, `sbk_cells`, `sbk_holds`, `sbk_blocks`, `sbk_mail_queue` | scaffold | `UNIQUE (owner_kind, owner_id, cell_start)` on `sbk_cells` |
| `002_menu.sql` | reserved, may be absent | menu | shipped only if the menu part needs a column; if absent at the 0.1.0 release, 002 is never used later |
| `003_book.sql` | `sbk_test_records` | book | |
| `004_pay.sql` | `sbk_payments`, `sbk_webhook_events`; columns `sbk_bookings.stripe_customer_id`, `stripe_payment_method_id` | pay | |
| `005_vouchers.sql` | `sbk_vouchers`, `sbk_voucher_ledger` | vouchers | |
| `006_desk.sql` | `sbk_client_notes`, `sbk_audit` | desk | |
| `sbk_meta` | `key`, `value`; keys `token_key`, `entries_synced_at` | scaffold | |
| `sbk_staff` | `id`, `entry_id` (team-member entry or NULL), `name`, `email`, `active`, `sort` | scaffold | |
| `sbk_hours` | `staff_id`, `weekday` (ISO 1-7), `start_minute`, `end_minute` | scaffold | several rows a day, gaps are breaks |
| `sbk_time_off` | `id`, `staff_id`, `starts_at`, `ends_at`, `note` | scaffold | |
| `sbk_resources` | `id`, `name`, `active`, `sort` | scaffold | shown as Rooms in the UI |
| `sbk_services` | `service_id` (service entry id), plus the rule columns of section 8 | scaffold | |
| `sbk_staff_services` | `staff_id`, `service_id`, `duration_minutes`, `price_cents` | scaffold | |
| `sbk_service_resources` | `service_id`, `resource_id` | scaffold | the visit needs one free resource of the list |
| `sbk_clients` | `id`, `name`, `email`, `phone`, `marketing_opt_in`, `no_show_count`, `last_visit_at` | scaffold | |
| `sbk_bookings` | `id`, `ref`, `client_id`, `staff_id`, `status` (`held`, `confirmed`, `arrived`, `done`, `no_show`, `cancelled`, `expired`), `starts_at`, `ends_at`, `source` (`online`, `phone`, `desk`), `payment_mode`, `deposit_cents`, `paid_cents` | scaffold | |
| `sbk_booking_items` | `booking_id`, `position`, `kind` (`service` or `test`), `service_id`, `staff_id`, `resource_id`, `starts_at`, `ends_at`, `price_cents` | scaffold | |
| `sbk_cells` | `owner_kind` (`staff` or `resource`), `owner_id`, `cell_start`, `hold_id`, `booking_id`, `block_id`, `expires_at` | scaffold | |
| `sbk_holds` | `id`, `token_hash`, `items` (jsonb), `staff_id`, `starts_at`, `expires_at`, `voucher_checks` | scaffold | |
| `sbk_blocks` | `id`, `owner_kind`, `owner_id`, `starts_at`, `ends_at`, `note` | scaffold | |
| `sbk_mail_queue` | `id`, `kind`, `ref`, `to_email`, `send_after`, `sent_at`, `attempts` | scaffold | |
| `sbk_test_records` | `id`, `client_id`, `service_id`, `tested_on`, `product_line`, `result` (`pass` or `fail`), `by_staff_id`, `notes_sealed` | book | |
| `sbk_payments` | `id`, `booking_id`, `voucher_id`, `kind` (= `sbk_kind`), `stripe_session_id`, `stripe_intent_id`, `amount_cents`, `status` | pay | |
| `sbk_webhook_events` | `event_id` (PK), `type`, `received_at` | pay | |
| `sbk_vouchers` | `id`, `code`, `amount_cents`, `service_id`, `buyer_name`, `buyer_email`, `to_name`, `to_email`, `message`, `send_on`, `expires_on`, `status` | vouchers | |
| `sbk_voucher_ledger` | `id`, `voucher_id`, `booking_id`, `delta_cents`, `reason` (`sale`, `redeem`, `refund`, `expire`), `by_role` | vouchers | |
| `sbk_client_notes` | `id`, `client_id`, `body_sealed`, `by_role`, `created_at` | desk | |
| `sbk_audit` | `id`, `actor_role`, `action`, `booking_id`, `client_id`, `created_at` | desk | |

Voucher code: Crockford base32, at least 40 random bits, optional `voucher_prefix` and a dash.

## 10. Prerequisite rule

Generic: service B can be booked only after service A. It serves a test visit before a treatment and a follow-up only after an assessment.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `sbk_services.requires_service_id` | service entry id of A | book | NULL = no rule |
| `sbk_services.requires_lead_hours` | NULL = `test_lead_hours` | book | A must end at least this long before B starts |
| `sbk_services.requires_valid_days` | NULL = `test_valid_days` | book | a record older than this on B's day does not count |
| `sbk_test_records` | the record | book, desk | written by the desk (`POST /admin/clients/{id}/tests`); `result` `pass` counts |
| `test_start` | field of `POST /book/details` | book | books A as its own item (`kind` `test`) in the same hold when no valid record exists |
| `sbk_notice` | section | book | says the rule on the slot step |

## 11. Cron

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `mail` | 5m, hook `on_cron_mail` | book | confirmations, reminders, owner notices; vouchers adds dated delivery |
| `maintain` | 1h, hook `on_cron_maintain` | scaffold | expired holds, entry sync; desk adds retention |

## 12. Hooks

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `entity.created` | schemas `service`, `team-member` | scaffold | fail open; rule and staff rows |
| `entity.published` | same | scaffold | fail open |
| `entity.updated` | same | scaffold | fail open |
| `entity.deleted` | same | scaffold | fail open; rows deactivated, history kept |
| `render.page` | the six page paths | book | vouchers extends it for `/gift-vouchers`, `/voucher`; fail open |
| `jsonld.enrich` | service entries | menu | gap filling only (price, duration) where core prints nothing; never a business type |

## 13. Sections

Plugin `sections/`. Themes call `service_menu`, `team_grid` and `book_button` only through `section-dispatch` (renders nothing when the plugin is absent); never a `plugin/service-booking/...` partial (a missing partial fails the page). Flow sections render inside the plugin's pages through `render.page`; themes only style them.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `service_menu` | Content `category` (one category; empty = all, grouped), `title` | menu | entries in `order`, time and from-price, a Book link |
| `team_grid` | Content `title` | menu | team-member entries in `order` |
| `book_button` | Content `service`, `staff` (entry id or slug), `label` (default "Book") | menu | link to `/appointments?service=&staff=` |
| `sbk_slots` | flow | book | |
| `sbk_details` | flow | book | |
| `sbk_pay` | flow | pay | |
| `sbk_confirmed` | flow | book | |
| `sbk_manage` | flow | book | |
| `sbk_voucher_buy` | flow | vouchers | |
| `sbk_voucher_view` | flow | vouchers | |
| `sbk_notice` | flow | book | notices: prerequisite, no online payment set up ("call to book" with `phone`) |

## 14. Stripe

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| Checkout mode `payment` | deposit, voucher purchase | pay, vouchers | |
| Checkout mode `setup` | card on file | pay | |
| off-session PaymentIntent | no-show fee | pay | SCA needed: mail `payment_link` |
| metadata `sbk_kind` | `deposit`, `card`, `voucher`, `fee` | pay | |
| metadata `sbk_ref` | booking ref or voucher id | pay | |
| events | `checkout.session.completed`, `checkout.session.expired`, `payment_intent.succeeded`, `payment_intent.payment_failed`, `charge.refunded` | pay | one row each is also fine |
| idempotency | by event id in `sbk_webhook_events`; outgoing `Idempotency-Key: sbk-<kind>-<id>` | pay | |

## 15. Tokens and seal contexts

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| token kind `booking` | manage page and its POSTs | book | |
| token kind `ics` | `GET /ics/{token}` | book | |
| token kind `voucher` | `/voucher?t=`, `/gift-vouchers?t=` | vouchers | |
| HMAC key | `sbk_meta` key `token_key` | scaffold | |
| seal context `client:<id>:note` | `sbk_client_notes.body_sealed` | desk | `data.seal`; at most 128 bytes |
| seal context `client:<id>:test` | `sbk_test_records.notes_sealed` | desk | `result` stays plain (the booking rule reads it) |

## 16. Mail kinds

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `confirmation` | booking confirmed | book | |
| `reminder` | before the visit | book | `reminder_hours` before |
| `changed` | booking moved | book | |
| `cancelled` | booking cancelled | book | |
| `owner_notice` | to the owner | book | to `contact_email` |
| `payment_link` | pay the fee | pay | SCA fallback |
| `no_show_fee` | fee charged | pay | |
| `voucher_receipt` | to the buyer | vouchers | |
| `voucher_gift` | to the recipient | vouchers | on `send_on` |

## 17. CSS hooks

The theme styles only these. States use attributes (`aria-current`, `aria-pressed`, `disabled`), no extra classes.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `.sbk` | root | book | root of every plugin output |
| `.sbk-menu` | block | menu | service menu |
| `.sbk-menu__cat` | element | menu | category heading |
| `.sbk-menu__item` | element | menu | one service |
| `.sbk-menu__time` | element | menu | duration |
| `.sbk-menu__price` | element | menu | price |
| `.sbk-book-btn` | block | menu | Book link |
| `.sbk-team` | block | menu | team grid |
| `.sbk-team__card` | element | menu | one person |
| `.sbk-steps` | block | book | step list |
| `.sbk-step` | element | book | one step |
| `.sbk-slots` | block | book | day and time picker |
| `.sbk-slot` | element | book | one time |
| `.sbk-summary` | block | book | booking summary |
| `.sbk-policy` | block | book | cancellation policy and tick |
| `.sbk-notice` | block | book | notices |
| `.sbk-voucher` | block | vouchers | voucher form and view |
| `.sbk-voucher__code` | element | vouchers | the code |

## 18. Entry schemas

The files `schemas/<slug>.json` are bare schemas; a kit or site type pastes each byte for byte as `.schemas[].schema` and compares with `jq -S`. The plugin declares no `entity_schema` (it needs `entities.write.own`), so `check-kit.sh` parity does not run for them; the kit part diffs. Comments stay off on all three: no `settings.comments`, `switches.comments` off.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `service` | `/services/{slug}`, `archive_path` `/services`, file `schemas/service.json` | scaffold | menu reads `category`, `duration_minutes`, `price_from`, `price_to`, `price_note`, `order` |
| `team-member` | `/team/{slug}`, `archive_path` `/team`, file `schemas/team-member.json` | scaffold | a later minor may append fields (credentials) |
| `service-booking-page` | `/{path}`, file `schemas/service-booking-page.json` | scaffold | `{"type":"object","properties":{}}` |

## 19. Kit `salon`

Vertical words are allowed here only.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| schemas | `service`, `team-member`, `service-booking-page` | kit | 3 of 16; the appendices below |
| pages | `home` (homepage), `services`, `team`, `gallery`, `gift-vouchers`, `new-clients`, `visit`, `about`, `careers`, `faq`, `policies`, `contact`, `privacy`, `appointments`, `details`, `confirmed`, `my-appointment`, `voucher` | kit | 18 of 32; `details`, `confirmed` under `appointments`; `services` and `team` are the archive pages |
| plugins | `service-booking` `^0.1` (grant all), `reviews`, `social-feeds`, `popups`, `form-alerts`, `subscriber-sync` | kit | 6 of 8 |
| theme | `ikigai` `>=0.2.0 <1.0.0`, activate | kit, theme | single service: `{{with .Entity}}{{template "section-dispatch" dict "Type" "book_button" "Content" (dict "service" .ID)}}{{end}}`; single team-member: same with `(dict "staff" .ID)`; never name a `plugin_service_booking_*` func or a `plugin/service-booking/` partial |
| menus | `header` (Services, Team, Gallery, Gift vouchers, Visit, Book -> `/appointments`), `footer` (New clients, Policies, FAQ, Careers, Contact, Privacy, Manage my booking -> `/my-appointment`) | kit | |
| switches | `homepage: home` | kit | comments off |
| kit `sdk` | `"sdk": "^0.30"` | kit | |
| vocabulary | the salon's patch test is the prerequisite rule (section 10) with a test service; `product_line` is the colour line; rooms (treatment rooms, beauty and spa rooms) are resources | kit | neutral names elsewhere |

## 20. Renamed

These names are the ones to use.

| Was | Now |
|---|---|
| type `booking-page` | `service-booking-page` |
| pages `/book`, `/book/details`, `/book/confirmed` | `/appointments`, `/appointments/details`, `/appointments/confirmed` |
| page `/my-booking` | `/my-appointment` (routes `/my-booking/move`, `/my-booking/cancel` keep their names) |
| CSS prefix `sb` | `sbk` |
| page schema `{"type":"object"}` | `{"type":"object","properties":{}}` |

## 21. Schema notes

Any change forced by `hatamoto kit check` or core's shape rules is recorded here.

- `service-booking-page` carries `"properties": {}`: core refuses an object schema without `properties`.
- `duration_minutes` is required; a multiple of 5 is checked by the plugin, not the schema.

## Appendix: service schema

```json
{
  "type": "object",
  "title": "Service",
  "description": "A service clients can book, with its time and price.",
  "properties": {
    "image": {
      "type": "string",
      "title": "Image",
      "x-hm-field": "image"
    },
    "summary": {
      "type": "string",
      "title": "Summary",
      "x-hm-field": "plaintext"
    },
    "category": {
      "type": "string",
      "title": "Category",
      "description": "Groups the menu, for example Colour or Treatments."
    },
    "duration_minutes": {
      "type": "integer",
      "title": "Duration (minutes)",
      "description": "A multiple of 5.",
      "minimum": 5,
      "maximum": 600
    },
    "price_from": {
      "type": "number",
      "title": "Price from",
      "minimum": 0
    },
    "price_to": {
      "type": "number",
      "title": "Price to",
      "minimum": 0
    },
    "price_note": {
      "type": "string",
      "title": "Price note",
      "description": "Shown beside the price, for example: by length.",
      "x-hm-field": "plaintext"
    },
    "aftercare": {
      "type": "array",
      "title": "Aftercare",
      "items": {
        "type": "string"
      },
      "x-hm-field": "lines"
    },
    "order": {
      "type": "integer",
      "title": "Order",
      "minimum": 0
    }
  },
  "required": [
    "duration_minutes"
  ],
  "x-hm-order": [
    "image",
    "summary",
    "category",
    "duration_minutes",
    "price_from",
    "price_to",
    "price_note",
    "aftercare",
    "order"
  ]
}
```

## Appendix: team-member schema

```json
{
  "type": "object",
  "title": "Team member",
  "description": "A person clients can book.",
  "properties": {
    "photo": {
      "type": "string",
      "title": "Photo",
      "x-hm-field": "image"
    },
    "role": {
      "type": "string",
      "title": "Role"
    },
    "specialities": {
      "type": "array",
      "title": "Specialities",
      "items": {
        "type": "string"
      },
      "x-hm-field": "lines"
    },
    "days_in": {
      "type": "string",
      "title": "Days in",
      "x-hm-field": "plaintext"
    },
    "order": {
      "type": "integer",
      "title": "Order",
      "minimum": 0
    }
  },
  "x-hm-order": [
    "photo",
    "role",
    "specialities",
    "days_in",
    "order"
  ]
}
```

## Appendix: service-booking-page schema

```json
{
  "type": "object",
  "properties": {}
}
```

## Journeys

Every step of journeys 1 to 5 with its page, route, section and table. Admin steps name the admin tab as page.

| Journey | Step | Page | Route | Section | Table |
|---|---|---|---|---|---|
| 1 Book | Menu | `/services`, `/services/<slug>` | core page (GET) | `service_menu`, `book_button` | `sbk_services` |
| 1 Book | Person and time | `/appointments?service=&staff=&date=` | `POST /book/hold` | `sbk_slots`, `sbk_notice` | `sbk_staff`, `sbk_hours`, `sbk_time_off`, `sbk_staff_services`, `sbk_service_resources`, `sbk_blocks`, `sbk_cells`, `sbk_holds` |
| 1 Book | Add another service | `/appointments` | `POST /book/hold` (repeated `service`) | `sbk_slots` | `sbk_holds` |
| 1 Book | Details | `/appointments/details?t=` | `POST /book/details`, `POST /vouchers/check` | `sbk_details` | `sbk_clients`, `sbk_bookings`, `sbk_booking_items`, `sbk_vouchers` |
| 1 Book | Deposit or card | `/appointments/details?t=&step=pay` | `POST /book/pay`, `POST /book/confirm`, `POST /stripe/webhook` | `sbk_pay` | `sbk_payments`, `sbk_webhook_events`, `sbk_voucher_ledger` |
| 1 Book | Confirmed | `/appointments/confirmed?t=` | `GET /ics/{token}`, cron `mail` | `sbk_confirmed` | `sbk_bookings`, `sbk_mail_queue` |
| 2 Change | My booking | `/my-appointment?t=` | page (GET) | `sbk_manage` | `sbk_bookings`, `sbk_booking_items` |
| 2 Change | Move | `/my-appointment?t=&step=move` | `POST /my-booking/move` | `sbk_manage` | `sbk_cells`, `sbk_bookings`, `sbk_mail_queue` |
| 2 Change | Cancel | `/my-appointment?t=&step=cancel` | `POST /my-booking/cancel` | `sbk_manage` | `sbk_bookings`, `sbk_cells`, `sbk_payments`, `sbk_mail_queue` |
| 3 Gift voucher | Choose | `/gift-vouchers` (`?service=`) | page (GET) | `sbk_voucher_buy` | `sbk_services` |
| 3 Gift voucher | Who it is for, pay | `/gift-vouchers` | `POST /vouchers/buy`, `POST /stripe/webhook` | `sbk_voucher_buy` | `sbk_vouchers`, `sbk_payments`, `sbk_webhook_events` |
| 3 Gift voucher | Delivered on the day | email `voucher_gift`, `/voucher?t=` | cron `mail` | `sbk_voucher_view` | `sbk_vouchers`, `sbk_mail_queue` |
| 3 Gift voucher | Use | `/appointments/details`, admin tab Vouchers | `POST /vouchers/check`, `POST /admin/vouchers/{id}/redeem` | `sbk_details` | `sbk_voucher_ledger` |
| 4 Desk | Day view | admin tab Day | `GET /admin/day`, `POST /admin/bookings`, `POST /admin/blocks` | admin page | `sbk_bookings`, `sbk_cells`, `sbk_blocks`, `sbk_resources` |
| 4 Desk | Today list | admin tab Desk | `GET /admin/desk`, `POST /admin/bookings/{id}/arrived`, `POST /admin/bookings/{id}/done`, `POST /admin/bookings/{id}/paid`, `POST /admin/bookings/{id}/no-show` | admin page | `sbk_bookings`, `sbk_payments`, `sbk_audit` |
| 4 Desk | Client record | admin tab Clients | `GET /admin/clients/{id}`, `POST /admin/clients/{id}/notes`, `POST /admin/vouchers`, `GET /admin/exports/clients.csv` | admin page | `sbk_clients`, `sbk_client_notes`, `sbk_vouchers`, `sbk_audit` |
| 5 Test visit | Notice | `/appointments` | `POST /book/hold` | `sbk_notice` | `sbk_services`, `sbk_test_records` |
| 5 Test visit | Book the test | `/appointments/details?t=` | `POST /book/details` (`test_start`) | `sbk_details` | `sbk_holds`, `sbk_cells`, `sbk_booking_items` |
| 5 Test visit | Listed in the confirmation | `/appointments/confirmed?t=` | cron `mail` (`confirmation`) | `sbk_confirmed` | `sbk_booking_items`, `sbk_mail_queue` |
| 5 Test visit | Recorded at the desk | admin tab Clients | `POST /admin/clients/{id}/tests` | admin page | `sbk_test_records` |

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
| funcs | `price_line`, `bookable`, `staff_line` | scaffold declares, menu implements | template funcs `plugin_service_booking_<func>`, each takes a service entry id and returns plain text: the price line (from-price when `price_to` is empty and per-person overrides differ), `1` or empty when `bookable_online` is on, the who-does-it line. Only the plugin's own sections call them (section 13); themes use sections, never a func. The scaffold declares them in `plugin.json` so the install review does not change |

## 2. Prefix

A site may run stay-booking too, which uses `sb` in its markup (tables `stay_*`); `sbk` keeps the two apart.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| tables | `sbk_*` | scaffold | schema `plugin_service_booking` |
| CSS | `.sbk`, `.sbk-*` | theme | section 17 |
| flow section types | `sbk_*` | book | section 13; menu sections keep plain names |
| Stripe metadata, idempotency | `sbk_kind`, `sbk_ref`, `sbk-<kind>-<id>-<attempt>` | pay | section 14 |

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

All six pages use kit schema `service-booking-page`, url_pattern `/{path}`. The scaffold declares the six `page_paths` and adds the `service-booking` line to `scripts/kit-anchor-plugins.txt` (so `check-kit.sh` step 6 holds from the first kit); the kit's own check runs once the menu sections exist. Manifest `page_paths` are these six paths, exact: a locale-prefixed copy is not covered (as stay-booking). The separate `appointments` plugin (embed) has no page paths; a site that already has a page at `/appointments` must move it; none is shared with stay-booking (`/book...`, `/my-booking`) or table-booking (`/reserve...`, `/my-reservation`), so a site may run them together.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `/appointments` | kit slug `appointments` (root) | book | services and person, day and time (`sbk_slots`, `sbk_notice`) |
| `/appointments/details` | kit slug `details`, parent `appointments` | book | contact details (`sbk_details`); pay adds the payment step `step=pay` (`sbk_pay`); vouchers adds the voucher code form on the pay step |
| `/appointments/confirmed` | kit slug `confirmed`, parent `appointments` | book | `sbk_confirmed` |
| `/my-appointment` | kit slug `my-appointment` (root) | book | view, move, cancel by link (`sbk_manage`); without `t` it says to use the link in the email |
| `/gift-vouchers` | kit slug `gift-vouchers` (root) | vouchers | buy form (`sbk_voucher_buy`); the owner edits the intro text |
| `/voucher` | kit slug `voucher` (root) | vouchers | printable voucher by token (`sbk_voucher_view`) |
| placeholder block | content block with `props.anchor` `service-booking` | book | the page hook replaces it; without one it appends |

## 5. `page_query` (7 keys)

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `service` | /appointments, /gift-vouchers | book | on /appointments a comma-separated list of 1 to 4 service entry ids, in order (4 x 36 + 3 = 147 bytes, under the 256-byte drop); "Add another service" is a GET carrying the longer list; a lone slug is also accepted; /gift-vouchers takes one id or slug |
| `staff` | /appointments | book | team-member entry id or slug, or an `sbk_staff.id` (an integer; told apart by shape, so a person without an entry can be chosen); absent = anyone |
| `date` | /appointments, /my-appointment (`step=move`) | book | `YYYY-MM-DD`, site timezone (setting `timezone`) |
| `t` | /appointments/details, /appointments/confirmed, /my-appointment, /gift-vouchers, /voucher | book, vouchers | signed token (section 15); on /gift-vouchers the return from Stripe |
| `step` | /appointments/details, /my-appointment | book, pay | `pay` on details; `move` or `cancel` on my-appointment |
| `postcode` | /appointments | book | the customer's postcode for a service at the customer's address (cleaned, at most 10 bytes); checked against the published areas before windows are shown; never logged |
| `mode` | /appointments | clinic-ready | `in_person` or `video` (section 28); a service that is only one of them ignores it |

7 of 16 (`MaxPageQueryKeys`); first value only; values over 256 bytes dropped.

## 6. Public routes

Manifest path; served at `/p/service-booking<path>`; `public: true`, no roles. Route wildcards are whole segments. Route names keep `/book` and `/my-booking`: they live under `/p/service-booking/` and cannot collide with page paths.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `POST /book/hold` | public | book | services (repeatable field `service`, at most 4, same list as the `service` query value), `staff` or anyone, start; holds cells in one statement; 303 to `/appointments/details?t=` |
| `POST /book/details` | public | book | name, email, mobile, policy tick, marketing opt-in, optional `test_start` (section 10) |
| `POST /book/pay` | public | pay | start or restart Stripe Checkout (`payment` deposit or `setup` card) for a held booking; extends the hold and its cells to the Checkout `expires_at` (section 9) |
| `POST /book/confirm` | public | book | confirm when nothing is due (payment mode `none`; vouchers adds the case where a voucher covers the deposit); 303 to `/appointments/confirmed?t=` |
| `POST /stripe/webhook` | public | pay | uses `stripe-signature`; events in section 14 |
| `POST /my-booking/move` | public | book | field `t`, new start; keeps the deposit; mail `changed` |
| `POST /my-booking/cancel` | public | book | field `t`; inside `cancel_window_hours` the deposit is kept; mail `cancelled` |
| `GET /ics/{token}` | public | book | calendar file, token kind `ics` |
| `POST /vouchers/buy` | public | vouchers | amount or service, to, from, message, send date; Stripe Checkout `payment` |
| `POST /vouchers/check` | public | vouchers | code balance, its own form on the pay step (`step=pay`) after `POST /book/details` has saved the typed details, so nothing typed is lost (a form cannot nest and `formaction` is refused); 5 failed checks per hold plus a site-wide throttle |

## 7. Admin `ui` and admin routes

`"ui": {"title": "Appointments", "roles": ["owner","editor"]}`. Tabs: Day, Team, Rooms, Services, Status (scaffold); Desk, Clients (desk); Vouchers (vouchers). Admin routes are not public. Role `owner+editor` means `"roles": ["owner","editor"]`; `owner` means the route has no `roles`. Settings are edited on core's Settings tab; there is no settings route. Write bodies are `{op, row}` with `op` `save` or `delete` unless noted.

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
| `POST /admin/bookings/{id}/paid` | owner+editor | desk | paid at desk: `sbk_payments` kind `desk`, `method` `cash`, `card` or `voucher` |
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
| `POST /admin/vouchers` | owner+editor | vouchers | sell at desk, recorded as `sbk_payments` kind `desk` |
| `POST /admin/vouchers/{id}/redeem` | owner+editor | vouchers | |
| `GET /admin/exports/vouchers.csv` | owner | vouchers | |

Every desk action and refund writes an `sbk_audit` row (actor role, time); the table is created by `001_scaffold.sql`, so pay and vouchers can write it. 34 admin + 10 public = 44 of 64 (`MaxRoutes`). CSV size caps as stay-booking (413 over 10000 rows or 700 KB).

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
| `retention_voucher_years` | 6 | scaffold | after expiry; read by vouchers (its `maintain` addition) |
| `stripe_secret_key` | WO | scaffold | read by pay |
| `stripe_webhook_secret` | WO | scaffold | read by pay |
| `area_type` | "service-area" | visits | page type slug of the areas, `^[a-z][a-z0-9-]{0,62}$`; read by book |
| `travel_minutes` | 30 | visits | 0-240, multiple of 5; kept free before and after a visit at the customer's address; read by book |
| `after_visit_email` | false | visits | off by default; read by mail |
| `review_url` | "" | visits | https only, max 500; printed in the after-visit email, so not write-only; read by mail |
| `discreet_messages` | false | clinic-ready | pages, mails and the calendar file say "Appointment with {staff}" (section 28) |
| `ask_birth_date` | "off" | clinic-ready | `off`, `optional` or `required`; read by book |
| `intake_link_key` | WO | clinic-ready | starts `pik1_`; read by mail and book (section 28) |
| `accepting_new` | true | clinic-ready | read by the site graph (section 28) |

No business-type setting: core prints the business type, `hasOfferCatalog` and `ReserveAction` from Settings > Business; the plugin fills gaps only (section 12).

Service-rule columns (not settings), table `sbk_services`: `payment_mode` (`none`, `deposit`, `card`; default `none`), `deposit_percent` (NULL = `deposit_percent_default`), `deposit_cents` (fixed, wins over percent when set), `noshow_fee_cents`, `buffer_after_minutes` (multiple of 5), `bookable_online` (default true), `requires_service_id`, `requires_lead_hours`, `requires_valid_days` (section 10). Per-person overrides, table `sbk_staff_services`: `duration_minutes`, `price_cents` (NULL = the entry's value). Money in tables is integer minor units (`_cents`); money in settings is whole units.

## 9. Migrations and tables

Per plugin, goose Up only, plugin role, no functions or triggers; append, never renumber. Numbers are fixed per part so parts never collide. Key columns are the ones other parts read; a part may add columns in its own file, never rename these. Durations, buffers and cells are multiples of 5 minutes.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `001_scaffold.sql` | `sbk_meta`, `sbk_staff`, `sbk_hours`, `sbk_time_off`, `sbk_resources`, `sbk_services`, `sbk_staff_services`, `sbk_service_resources`, `sbk_clients`, `sbk_bookings`, `sbk_booking_items`, `sbk_cells`, `sbk_holds`, `sbk_blocks`, `sbk_mail_queue`, `sbk_audit` | scaffold | `UNIQUE (owner_kind, owner_id, cell_start)` on `sbk_cells` |
| `002_menu.sql` | reserved, may be absent | menu | shipped only if the menu part needs a column; if absent at the 0.1.0 release, the number stays unused (a choice, not a core rule) |
| `003_book.sql` | `sbk_test_records`; booking and mail queue additions in section 23 | book | |
| `004_pay.sql` | `sbk_payments`, `sbk_webhook_events`; columns `sbk_bookings.stripe_customer_id`, `stripe_payment_method_id` | pay | |
| `005_vouchers.sql` | `sbk_vouchers`, `sbk_voucher_ledger` | vouchers | |
| `006_desk.sql` | `sbk_client_notes` | desk | |
| `007_visits.sql` | columns only: `sbk_services.location`, `arrival_windows`; `sbk_booking_items.travel_minutes`; `sbk_holds.visit`; `sbk_bookings.location`, `address`, `postcode`, `access_notes`, `window_starts_at`, `window_ends_at`, `after_visit_queued_at` | visits | see section 27 |
| `008_mode.sql` | columns only: `sbk_services.mode`, `intake_form`, `requires_mode`; `sbk_staff.video_link`; `sbk_bookings.mode`; `sbk_clients.birth_date` | clinic-ready | see section 28 |
| `sbk_meta` | `key`, `value`; keys `token_key`, `entries_synced_at` | scaffold | |
| `sbk_staff` | `id` (integer), `entry_id` (team-member entry or NULL), `name`, `email`, `active`, `sort` | scaffold | |
| `sbk_hours` | `staff_id`, `weekday` (ISO 1-7), `start_minute`, `end_minute` | scaffold | several rows a day, gaps are breaks |
| `sbk_time_off` | `id`, `staff_id`, `starts_at`, `ends_at`, `note` | scaffold | |
| `sbk_resources` | `id`, `name`, `active`, `sort` | scaffold | shown as Rooms in the UI |
| `sbk_services` | `service_id` (service entry id), plus the rule columns of section 8 | scaffold | |
| `sbk_staff_services` | `staff_id`, `service_id`, `duration_minutes`, `price_cents` | scaffold | |
| `sbk_service_resources` | `service_id`, `resource_id` | scaffold | the visit needs one free resource of the list |
| `sbk_clients` | `id`, `name`, `email`, `phone`, `marketing_opt_in`, `no_show_count`, `last_visit_at` | scaffold | |
| `sbk_bookings` | `id`, `ref`, `client_id`, `staff_id`, `status` (`held`, `confirmed`, `arrived`, `done`, `no_show`, `cancelled`, `expired`), `starts_at`, `ends_at`, `source` (`online`, `phone`, `desk`), `payment_mode`, `deposit_cents`, `paid_cents`, `parent_booking_id` (NULL; a test booking points at its treatment booking, section 10) | scaffold | |
| `sbk_booking_items` | `booking_id`, `position`, `kind` (`service` or `test`), `service_id`, `staff_id`, `resource_id`, `starts_at`, `ends_at`, `price_cents` | scaffold | |
| `sbk_cells` | `owner_kind` (`staff` or `resource`), `owner_id`, `cell_start`, `hold_id`, `booking_id`, `block_id`, `expires_at` | scaffold | |
| `sbk_holds` | `id`, `token_hash`, `items` (jsonb), `staff_id`, `starts_at`, `expires_at`, `voucher_checks` | scaffold | |
| `sbk_blocks` | `id`, `owner_kind`, `owner_id`, `starts_at`, `ends_at`, `note` | scaffold | |
| `sbk_mail_queue` | `id`, `kind`, `ref`, `to_email`, `send_after`, `sent_at`, `attempts` | scaffold | |
| `sbk_test_records` | `id`, `client_id`, `service_id`, `tested_on`, `product_line`, `result` (`pass` or `fail`), `by_staff_id`, `notes_sealed` | book | |
| `sbk_payments` | `id`, `booking_id`, `voucher_id`, `kind` (`deposit`, `card`, `voucher`, `fee`, `desk`; no CHECK on it, so later parts add values without touching the constraint), `method` (NULL; for `desk`: `cash`, `card` or `voucher`), `stripe_session_id`, `stripe_intent_id`, `amount_cents`, `status` | pay | `sbk_kind` in Stripe metadata keeps the four Stripe values; desk and vouchers write `desk` |
| `sbk_webhook_events` | `event_id` (PK), `type`, `received_at` | pay | |
| `sbk_vouchers` | `id`, `code`, `amount_cents`, `balance_cents`, `service_id`, `buyer_name`, `buyer_email`, `to_name`, `to_email`, `message`, `send_on`, `expires_on`, `status` | vouchers | a spend is one statement: `UPDATE sbk_vouchers SET balance_cents = balance_cents - $n WHERE id = $1 AND balance_cents >= $n AND expires_on >= today`, with the ledger row inserted in the same statement (CTE); the ledger stays the history |
| `sbk_voucher_ledger` | `id`, `voucher_id`, `booking_id`, `delta_cents`, `reason` (`sale`, `redeem`, `refund`, `expire`), `by_role` | vouchers | |
| `sbk_voucher_fails` | `bucket` (PK, a 15-minute window), `failures` | vouchers | failed code checks, site-wide; the throttle behind `POST /vouchers/check` |
| `sbk_client_notes` | `id`, `client_id`, `body_sealed`, `by_role`, `created_at` | desk | |
| `sbk_audit` | `id`, `actor_role`, `action`, `booking_id`, `client_id`, `created_at` | scaffold | written by every part that acts for staff; see section 7 |

Cell rule, for every writer (scaffold, book, pay, desk): a cell is free when `booking_id IS NULL AND block_id IS NULL AND expires_at <= now()`, and every insert reclaims such a cell in the same statement (`ON CONFLICT ... DO UPDATE ... WHERE` that condition), so an expired hold never waits for `maintain`. Booking and block cells keep `expires_at` NULL. `POST /book/pay` extends the hold and its cells' `expires_at` to the Checkout `expires_at`, so a client still on Checkout keeps the slot.

Voucher code: Crockford base32, at least 40 random bits, optional `voucher_prefix` and a dash.

## 10. Prerequisite rule

Generic: service B can be booked only after service A. It serves a test visit before a treatment and a follow-up only after an assessment.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `sbk_services.requires_service_id` | service entry id of A | scaffold (column), book (rule) | NULL = no rule |
| `sbk_services.requires_lead_hours` | NULL = `test_lead_hours` | scaffold (column), book (rule) | A must end at least this long before B starts |
| `sbk_services.requires_valid_days` | NULL = `test_valid_days` | scaffold (column), book (rule) | a record older than this on B's day does not count |
| `sbk_test_records` | the record | book, desk | written by the desk (`POST /admin/clients/{id}/tests`); `result` `pass` counts |
| `test_start` | field of `POST /book/details` | book | books A in the same hold when no valid record exists; at confirm A becomes its own `sbk_bookings` row (own cells, items of `kind` `test`, own reminder) with `parent_booking_id` = the treatment booking; a move of the treatment is checked against `requires_lead_hours` from that test booking, and never moves the test |
| `sbk_notice` | section | book | says the rule on the slot step |

## 11. Cron

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `mail` | 5m, hook `on_cron_mail` | book | confirmations, reminders, owner notices; vouchers adds dated delivery |
| `maintain` | 1h, hook `on_cron_maintain` | scaffold | expired holds, entry sync; desk adds client and test retention, vouchers adds voucher retention |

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

Plugin `sections/`. The menu sections read plugin data through the funcs of section 1 and entries through core's `query` func. Themes call `service_menu`, `team_grid` and `book_button` only through `section-dispatch` (renders nothing when the plugin is absent); never a `plugin/service-booking/...` partial (a missing partial fails the page). Flow sections render inside the plugin's pages through `render.page`; themes only style them.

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
| metadata `sbk_kind` | `deposit`, `card`, `voucher`, `fee`; `fee_link` on the intent metadata only (never on a session) | pay | |
| metadata `sbk_ref` | booking ref or voucher id | pay | |
| events | `checkout.session.completed`, `checkout.session.expired`, `payment_intent.succeeded`, `payment_intent.payment_failed`, `charge.refunded` | pay | one row each is also fine |
| idempotency | by event id in `sbk_webhook_events`; outgoing `Idempotency-Key: sbk-<kind>-<id>-<attempt>`, attempt = the count of earlier `sbk_payments` rows for that booking and kind. `POST /book/pay` and `POST /vouchers/buy` insert a row with `status` `pending` and the `stripe_session_id` when they create each Checkout session, so an expired session still advances the counter and a restarted Checkout is a new key. A voucher purchase has no booking: its key is `sbk-voucher-<voucher id>-<attempt>`, counting that voucher's `sbk_payments` rows | pay | |

## 15. Tokens and seal contexts

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| token kind `hold` | `/appointments/details`, `POST /book/details`, `POST /book/pay`, `POST /book/confirm`, `POST /vouchers/check` (vouchers) | book | the hold token; refused on every other page |
| token kind `booking` | `/appointments/confirmed`, manage page and its POSTs | book | `POST /book/confirm` swaps the hold token for a `booking` token; `POST /book/pay` also mints the `booking` token (the `sbk_bookings` row exists since details) and puts it in the Stripe `success_url` to `/appointments/confirmed`, which shows a confirming note until the webhook sets `confirmed` |
| token kind `ics` | `GET /ics/{token}` | book | |
| token kind `voucher` | `/voucher?t=`, `/gift-vouchers?t=` | vouchers | |
| HMAC key | `sbk_meta` key `token_key` | scaffold | |
| seal context `client:<id>:note` | `sbk_client_notes.body_sealed` | desk | `data.seal`; the context at most 128 bytes, the plaintext up to 65536 |
| seal context `client:<id>:test` | `sbk_test_records.notes_sealed` | desk | `result` stays plain (the booking rule reads it) |
| seal context `staff:<id>:video_link` | `sbk_staff.video_link` | clinic-ready | section 28 |
| seal context `client:<id>:birth_date` | `sbk_clients.birth_date` | clinic-ready | section 28 |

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
| `after_visit` | thank-you and review link | visits | 2 hours after the visit ends, once; only when `after_visit_email` is on and `review_url` is set |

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

The files `kit-schemas/<slug>.json` are bare schemas and `kit-schemas/<slug>.settings.json` the settings each kit entry must carry, as in cart (`plugins/cart/CONTRACT.md` section 18). They are not packed: a packed `schemas/` directory would make core install the types itself, without `url_pattern` or `archive_path`, and refuse sites that already have a `service` type. A kit or site type pastes each schema byte for byte as `.schemas[].schema` and compares with `jq -S`; `check-kit.sh` step 4 enforces both files for a kit that lists the plugin. Comments stay off on all three: no `settings.comments`, `switches.comments` off.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `service` | `/services/{slug}`, `archive_path` `/services`, files `kit-schemas/service.json`, `kit-schemas/service.settings.json` | scaffold | menu reads `category`, `duration_minutes`, `price_from`, `price_to`, `price_note`, `order` |
| `team-member` | `/team/{slug}`, `archive_path` `/team`, files `kit-schemas/team-member.json`, `kit-schemas/team-member.settings.json` | scaffold | a later minor may append fields (credentials) |
| `service-booking-page` | `/{path}`, files `kit-schemas/service-booking-page.json`, `kit-schemas/service-booking-page.settings.json` | scaffold | `{"type":"object","properties":{}}` |

## 19. Kit `salon`

Vertical words are allowed here only.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| schemas | `service`, `team-member`, `service-booking-page` | kit | 3 of 16; the appendices below |
| pages | `home` (homepage), `gallery`, `gift-vouchers`, `new-clients`, `visit`, `about`, `careers`, `faq`, `policies`, `contact`, `privacy`, `appointments`, `details`, `confirmed`, `my-appointment`, `voucher` | kit | 16 of 32; `details`, `confirmed` under `appointments`; no `services` or `team` page: `/services` and `/team` are the archive pages (`archive_path`), because `check-kit.sh` step 6 refuses a plugin section on a kit page outside `page_paths` |
| plugins | `service-booking` `^0.1` (grant all), `reviews`, `social-feeds`, `popups`, `form-alerts`, `subscriber-sync` | kit | 6 of 8 |
| theme | `ikigai` `>=0.2.0 <1.0.0`, activate | kit, theme | the published ikigai is 0.1.0 and KITS checks the range against the registry, so the theme release (next minor 0.2.0) lands before the kit PR; layouts `archive-service` and `archive-team-member` call `section-dispatch` for `service_menu` and `team_grid`; single service: `book_button` with `service` prints the override-aware price line (the same `price_line` output, produced inside the plugin section) above the button, so the single page needs no theme func and the entry's own `price_from` field is not printed by the layout; `{{with .Entity}}{{template "section-dispatch" dict "Type" "book_button" "Content" (dict "service" .ID)}}{{end}}`; single team-member: same with `(dict "staff" .ID)`; never name a `plugin_service_booking_*` func or a `plugin/service-booking/` partial |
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
| folder `schemas/` (packed by `build-plugin.sh`) | `kit-schemas/`, plus `<slug>.settings.json` files |
| funcs none | `price_line`, `bookable`, `staff_line` |
| `sbk_audit` in `006_desk.sql` | `001_scaffold.sql` |
| kit pages `services`, `team` (18 pages) | dropped, 16 pages; the archive layouts carry the menus |
| `sbk_payments.kind` = `sbk_kind` | `kind` adds `desk`, new column `method` |
| idempotency key `sbk-<kind>-<id>` | `sbk-<kind>-<id>-<attempt>` |
| admin title "Bookings" | "Appointments" |

## 21. Schema notes

Any change forced by `hatamoto kit check` or core's shape rules is recorded here.

- `service-booking-page` carries `"properties": {}`: core refuses an object schema without `properties`.
- The schema files live in `kit-schemas/` with their settings files; `check-kit.sh` step 4 diffs them against the kit.
- `duration_minutes` is required; a multiple of 5 is checked by the plugin, not the schema.

## 22. Menu additions

Added by the menu part. Earlier sections keep their names; these rows extend them.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| funcs | `menu`, `team` | menu | `plugin_service_booking_menu <category> <selector> <field>` and `plugin_service_booking_team <selector> <field>`: plain text from a snapshot of the published `service` and `team-member` entries and the plugin's rows, rebuilt at most every 15 seconds per instance, so right after an edit another instance can still answer from an older snapshot, and a page rendered then stays cached for up to `HATAMOTO_PAGE_CACHE_TTL`. Selector: a number (position in the ordered list, for `menu` filtered by category) or a string (entry id, slug or the end of its path). Fields of `menu`: `name`, `url`, `price`, `time`, `meta`, `book`, `id`, `group`, `cat`; of `team`: `name`, `url`, `role`, `specs`, `days`, `photo`, `book`, `id`. Unknown or out of range: empty. Only the plugin's own sections call them. Sections render a row from one snapshot: one index call reads the `id`, then every other field is read by that id (`menu "" <id> <field>`, `team <id> <field>`), and a row whose id the answering snapshot lacks is skipped |
| section 13 data note | entries reach the sections through `menu` and `team` | menu | plugin templates cannot call core funcs such as `query`; where section 13 says "through core's `query` func", read these funcs |
| `render.site_graph` | home only (`/`, `/<segment>`) | menu | adds `hasOfferCatalog` (active services, at most 50) and a `ReserveAction` to `/appointments` to the Organization node, each only when no core node prints it; checks before any host call; never a `@type`; returns every node |
| `jsonld.enrich` details | `service` entries | menu | `@type` `Service` only when generic; `offers` with a price or a `PriceSpecification` and the booking `url` when bookable; duration is not printed (no schema.org property) |
| `price_line` second argument | `price_to` in whole units, optional | menu | text: `X to Y` when `price_to` is set and higher, `from L` when per-person prices differ, else `X`; bare amounts, no currency code; the `menu` field `price` uses the same rule |
| currency change | stored prices follow the currency at the last entry sync | menu | service prices from entries are stored in the minor units of the currency set at sync time; after changing `currency`, open the plugin admin once (or wait for the hourly sync) to rewrite them; amounts typed in the admin are kept as typed |
| `staff_line` text | roles, else names | menu | active bookable staff who do the service, staff order, at most 3, `a, b or c`; also the first part of the `menu` field `meta` |
| `bookable` | `1` | menu | the service row exists, is active and `bookable_online`; the `menu` field `book` uses the same rule |
| `service_menu` order | categories by their first service in `order` | menu | computed by the plugin: `order` ascending (missing last), then newest published, then id; services without a category last, no heading; at most 100 services shown |
| `book_button` label | `Book with <name>` when `staff` resolves to a bookable team member, else `Book` | menu | `label` wins; `service` and `staff` resolve by entry id, slug or path end among all published entries; an unresolved or not bookable `staff` is left out of the link |
| `team_grid` Book link | `Book with <name>` to `/appointments?staff=<id>` | menu | only when the person's staff row is active and bookable |
| markup | plain `h2`, `h3`, `ul`, `li`, `a`, `span`, `p`, `img` inside the section 17 hooks | menu | no new class hooks |
| `limits.hook_timeouts_ms` | `func_price_line`, `func_bookable`, `func_staff_line`, `func_menu`, `func_team`, `jsonld.enrich`, `render.site_graph`: 1000 | menu | |

## 23. Book additions

What online booking added. Names above are unchanged; this section records the columns, constraints, refs and rules the part introduced.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `003_book.sql` columns | `sbk_bookings.secret` (32 hex, `sbk_bookings_secret_key`), `hold_id` (`sbk_bookings_hold_key`), `reminder_queued_at`, `moves` (default 0), `policy_accepted_at` | book | index `sbk_bookings_status_starts_idx` on `(status, starts_at)` |
| `sbk_mail_queue_kind_ref_key` | `UNIQUE (kind, ref)` | book | every writer inserts with `ON CONFLICT ON CONSTRAINT sbk_mail_queue_kind_ref_key DO NOTHING`; sent rows keep `sent_at`, so the dedupe holds until the row is pruned |
| token format | `<secret, 32 hex>.<mac, 32 hex>` | book | the mac is HMAC-SHA256 with `sbk_meta.token_key` over `<kind>:<secret>`, cut to 32 hex; the kind is inside the mac, so a token of one kind never opens another; a bad, tampered or other-kind token gets the same answer and no data |
| hold token | `sbk_holds.token_hash` = sha256 hex of the secret | book | the booking made from the hold keeps the same secret in `sbk_bookings.secret`: a repeated post after the confirmation still finds its booking, and the `booking` and `ics` tokens differ from the hold token only by their kind; a test booking has no secret |
| mail ref `confirmation`, `cancelled` | `<booking id>` | book | |
| mail ref `reminder` | `<booking id>:<starts_at unix>` | book | a move gives a new ref; a row whose start is no longer the booking's start is marked done and not sent |
| mail ref `changed` | `<booking id>:<moves>` | book | |
| mail ref `owner_notice` | `<id>:new`, `<id>:moved:<moves>`, `<id>:cancelled` | book | queued only when `contact_email` is set |
| mail rules | composed at send time from the booking as it is then | book | `confirmation`, `changed` and the owner `new` and `moved` notices need status `confirmed`; `reminder` also needs the start in the future; `cancelled` and the owner `cancelled` notice need status `cancelled`; otherwise the row is marked done and nothing is sent. Bodies hold the booking facts, the manage and calendar links (not in `cancelled`) and the address and phone; no offers, no news, no opt-in text |
| mail delivery | cron `mail` every 5 minutes, 8 s budget | book | claim one row with a 2 minute lease, send, set `sent_at`; any error backs the row off (5 minutes doubling, up to 24 hours); a rate limit or unavailable answer stops the run and gives the attempt back; after 10 attempts the row is left alone; rows sent more than 30 days ago, and rows that gave up that long ago, are deleted |
| reminders | `reminder_queued_at` claim and the queue insert are one statement | book | online bookings only (phone bookings get no mail in this part); due when the start is within `reminder_hours` by the plugin's clock; no reminder for a booking made inside that window; a move resets the claim |
| mail links | the site address is the origin of the `/appointments` page url | book | when it is empty, public POSTs answer 503 and mails go out without links |
| calendar file | `GET /ics/{token}`, `text/calendar` | book | one event for the visit and one for each confirmed test visit; UTC times, `SEQUENCE` = `moves`, `STATUS:CANCELLED` for a cancelled booking; no manage link; a bad token, another kind, or a status other than `confirmed`, `arrived`, `done` or `cancelled` answers `404 not found` |
| visit shape | one person does the whole visit, at most 4 services | book | items run back to back; item i+1 starts at the end of item i plus its buffer; each item holds the person's cells until its end plus buffer, and one room's cells when the service has a room list (first free room by `sort, name, id`); the visit ends inside one hours span and never crosses a break |
| Anyone | the first person in team order (`sort, name, id`) who does every chosen service and is free | book | a service with no `sbk_staff_services` rows can be done by anyone; duration and price use the per-person value when set |
| hold and confirm | `POST /book/hold` writes the hold and its cells in one statement; `POST /book/details` saves the client and a `held` booking, then confirms | book | a confirm re-takes every cell and fails cleanly when another booking holds one (`sbk_bookings_all_cells`); a confirm after the hold lapsed still succeeds when nobody took the time; a repeated confirm changes nothing and queues nothing |
| live-hold cap | 30 live holds on the site, or 6 per active bookable person if more | book | a hold past the cap answers `step=busy` |
| bot friction | form field `website` (honeypot) and the signed form time token `ft`, fresh from 3 seconds to 1 hour, and good for one hold (the hold keeps its hash, unique) | book | no new permission; a filled honeypot gets the same redirect as a lost time (`step=taken`), a missing or stale `ft` gets `step=expired`, an already used one `step=used` |
| test visit | rule and records as section 10 | book | a record is found by `lower(email)`; a valid record skips the test even when a time was picked; the test is its own booking with `parent_booking_id`, and cancelling the treatment cancels its test in the same statement |
| move | `POST /my-booking/move` | book | offered only outside `cancel_window_hours`; keeps the person, `ref`, `secret` and payment fields; one statement takes the new cells, deletes the others, re-times the items, adds 1 to `moves`, resets `reminder_queued_at` and queues `changed` and `owner_notice`; a move to the current start changes nothing; the time must also leave `requires_lead_hours` after the test visit |
| cancel | `POST /my-booking/cancel` | book | allowed until the visit starts (after that `step=past`, nothing changes); inside the window the page first states the policy; one statement cancels the booking and its test, frees the cells and queues `cancelled` and `owner_notice`; a repeat changes nothing |
| call to book | a chosen service with `payment_mode` other than `none` or `bookable_online` false gets no times | book | `/appointments` shows the `sbk_notice` with the `phone` setting; `POST /book/hold` answers `step=call`; the payment part narrows this to "no Stripe keys" |
| page steps | `step` values `taken`, `expired`, `used`, `call`, `busy`, `gone`, `fix`, `test`, `past` (redirect notices), `moved`, `cancelled`, `move`, `cancel` (manage page) | book | |
| hook timeouts | `render.page` 5000, `on_cron_mail` 10000 | book | merged with the other parts' keys |

## 24. Pay additions

What online payment added. Names above are unchanged; this section records the columns, constraints, refs and rules the part introduced.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `004_pay.sql` extra columns | `sbk_payments.stripe_refund_id`, `refund_attempts`, `refund_next_at`, `refund_error`, `checkout_url`, `session_expires_at`, `refunded_cents` (default 0), `currency`, `created_at`, `updated_at`; `sbk_webhook_events.booking_id`, `outcome`; `sbk_bookings.noshow_fee_cents` (default 0), `fee_agreed_at` | pay | Stripe ids are checked by regex (`cs_`, `pi_`, `re_`, `cus_`, `pm_`); `sbk_payments_session_key` is `UNIQUE (stripe_session_id)`; no card data, name or email is stored |
| `sbk_payments_fee_once` | partial unique index on `sbk_payments (booking_id) WHERE kind = 'fee' AND status IN ('pending', 'paid', 'requires_action')` | pay | one live no-show fee per booking: a second charge, or a second desk at the same moment, loses this race; a lapsed row is closed first (see `chargeNoShow`) |
| `sbk_payments.status` values | `pending`, `paid`, `saved`, `requires_action`, `unsettled`, `failed`, `expired`, `refund_due`, `refund_failed`, `refunded` | pay | no CHECK on the value, only on its length, so later parts add values without a migration |
| payment plan | computed on the server from the held lines and the services' rules, never read from a form | pay | a deposit line is `deposit_cents` (capped at the price) or the half-up percent of its price (the service's `deposit_percent`, else `deposit_percent_default`); any deposit line makes the plan a deposit of their sum and the card rule of the other lines is not applied; else a card line with a fee above 0 makes a card plan with the largest fee; a card rule without a fee counts as `none`; test visits never count; a deposit of 0 is `none`; `POST /admin/services` refuses `card` without a fee above 0 |
| plan on the booking | `POST /book/details` stores `payment_mode`, `deposit_cents` and `noshow_fee_cents` on the held booking | pay | a plan of `none` confirms as before; a paid plan redirects to `/appointments/details?t=<hold token>`, the pay step |
| pay step | `/appointments/details?t=` shows `sbk_pay` for a held paid booking | pay | titled "Secure your booking" (`3 of 3`; the paid steps are Book, Your details, Secure your booking); states the policy text and has one required tick, `I agree to the cancellation policy` (deposit) or `I agree` (card on file), which the details form omits on a paid plan; the page never calls Stripe |
| `POST /book/pay` | reads only `t` and `agree` | pay | amount, mode, service and ref come from the booking; sets `policy_accepted_at` (and `fee_agreed_at` for a card); inserts a `pending` row and opens one Checkout session (`payment` for a deposit, `setup` with a Stripe Customer for a card) that lasts 31 minutes; an open session with more than 5 minutes left is reused; the client is sent back to the pay step, which links to the stored `checkout.stripe.com` URL; no keys: `step=call` |
| hold slack | the hold and its cells are kept 2 minutes past the session's `expires_at` | pay | so a payment made in the last minute still finds its time |
| idempotency key kinds | `deposit`, `card`, `fee`, `feelink` with `<booking id>` and the attempt; `customer` (`sbk-customer-<booking id>-0`) and `refund` (`sbk-refund-<payment id>-0`) | pay | the two last kinds are additions to section 14 |
| Stripe data | metadata carries `sbk_kind` and `sbk_ref` only; customers are created with metadata only | pay | no name or email is sent; Stripe receipts follow the Stripe account's own settings |
| webhook | `POST /stripe/webhook`: signature (`stripe-signature`, 300 s tolerance), then event id, then a row of ours matched by session id, kind and ref | pay | answers `{"status": <word>}` only; a bad, stale or missing signature, or no keys: 400 and nothing written; a database error: 503 so Stripe retries; an event type outside section 14, an unmatched row or a mismatched kind: 200 `ignored`; a replayed event id: 200 `duplicate`; handled events are recorded in `sbk_webhook_events` with the outcome and pruned after 30 days by `maintain` |
| webhook outcomes | `confirmed`, `refund_due`, `lost`, `expired`, `closed`, `fee_paid`, `fee_failed`, `reconciled`, `ignored`, `duplicate` | pay | `completed` deposit: amount and currency must equal the row, then the booking confirms (`confirmed`); `completed` setup: the setup intent is read from Stripe and must have succeeded for the booking's own customer, then `pm_` is kept on the booking and it confirms; `expired`: the row closes, and the booking, its hold and its cells free at once unless another pending session is still open; `payment_intent.succeeded` and `.payment_failed` settle a fee row by its intent (a row waiting for its link stays open); a success whose intent was never stored (metadata `sbk_kind` `fee`) falls back to the booking ref, only for a row that is `unsettled` or pending for over 10 minutes; the fee link's intent carries `sbk_kind` `fee_link` and never takes that fallback; `charge.refunded` raises `refunded_cents` |
| late or mismatched payment | refunded in full | pay | a paid session whose booking cannot confirm (the time was taken, the booking was cancelled) or whose amount or currency differs from the row goes to `refund_due`, the booking ends `expired` and the owner gets `owner_notice` `<id>:refunded`; a payment after the cron expired the booking first tries to re-take its cells; a saved card whose time was taken just ends the booking (`lost`) |
| refund by window | a cancel outside `cancel_window_hours` sets the paid deposit row to `refund_due` in the cancel statement | pay | the refund is then asked of Stripe at once and retried by `maintain` every hour with the same key until it is `refunded`; a cancel inside the window keeps the deposit and the manage page and the `cancelled` mail say so; a card booking has nothing to refund |
| refused refund | a refund Stripe refuses (HTTP 4xx) counts an attempt on its row, waits 1, 2, 4 ... hours (`refund_next_at`) and does not stop the rows behind it; after 5 attempts the row is `refund_failed` | pay | `GET /admin/status` then warns the owner to refund it in the Stripe dashboard; Stripe or the database not answering, or Stripe rejecting the keys (HTTP 401/403, no attempt counted), ends the run |
| pay start limits | `POST /book/pay` opens at most 3 sessions of the booking's kind, and none once the hold began more than 60 minutes ago; an open session is still reused | pay | otherwise repeating the request would keep a slot blocked and fill Stripe with sessions without paying; the client sees the "gone" step and starts again |
| `POST /admin/bookings/{id}/refund` | owner only, body `{}` | pay | gives back, in full, what is left on the booking's paid deposit and fee rows (a `refund_failed` row is queued again with its attempts reset), writes an `sbk_audit` row (`refund`) and answers `{ok, refund_due, refunded}`; 404 for an unknown booking, 409 `nothing to refund`; the button belongs to desk |
| `chargeNoShow` | Go function `chargeNoShow(bookingID, role) (noShowResult, error)`; no route | pay | the desk route `POST /admin/bookings/{id}/no-show {charge: true}` calls it after it set `no_show`; charges `noshow_fee_cents` of the booking (never an input or the service's current fee), off session, only for status `no_show`, mode `card`, a saved customer and card, `fee_agreed_at` set and the role `owner` or `editor`; writes `sbk_audit` `no_show_fee` |
| `chargeNoShow` outcomes | `charged`, `link_sent`, `declined`, `already`, `not_allowed`, `not_configured`, `unavailable` | pay | `charged`: the row is `paid` and mail `no_show_fee` is queued; `link_sent`: Stripe answered `authentication_required` (HTTP 402, or 200 `requires_action`), the row is `requires_action`, a Checkout `payment` session for the fee on the saved customer lasts 23 hours and mail `payment_link` carries its `checkout.stripe.com` URL; `declined`: the row is `failed`; `already`: a fee row exists that is not failed, expired or unsettled (live, paid or refunded); `unavailable`: Stripe or the database did not answer and the row stays `pending` |
| fee row clean-up | before a charge, a `pending` fee row older than 10 minutes becomes `unsettled` (the charge may have gone through; the next charge reuses its idempotency key, and a late intent event with `sbk_kind`/`sbk_ref` settles the row even when no intent was stored), and a `requires_action` row whose link lapsed (or never got a link) becomes `expired` | pay | so `sbk_payments_fee_once` never blocks a later charge; a failed-payment event leaves a `requires_action` row alone, as Stripe sends it for the authentication wait too |
| mail ref `payment_link`, `no_show_fee` | `<booking id>:<payment id>` | pay | composed at send time and without manage links; `payment_link` needs status `no_show`, a `requires_action` row whose link has not lapsed and a `checkout.stripe.com` URL; `no_show_fee` needs a `paid` row; otherwise the row is marked done and nothing is sent; only the amount is named, never card details |
| mail ref `owner_notice` | `<booking id>:refunded` | pay | queued only when `contact_email` is set; needs status `expired` |
| manage page | a deposit booking says what happens to the deposit; a `no_show` booking shows a fixed notice that a payment link may be in the email | pay | the confirmed page of a held, paid booking whose payment is under way shows a "confirming" note and a refresh link; the webhook is the only confirmer |
| call to book | a service whose `payment_mode` is not `none` is bookable online only when both Stripe keys are set | pay | otherwise `/appointments` offers no times for it and leaves it out of the chooser, and `POST /book/hold` answers `step=call`; `GET /admin/status` carries `payments` (`stripe_ready`, `test_mode`, `services_need_payment`, booleans and a count, never a key) and `warnings`, which the Status tab shows |
| optional live test | `stripe_live_test.go` | pay | runs only with `SBK_STRIPE_TEST_KEY` (an `sk_test_` key) and `SBK_TEST_DATABASE_URL`; charges Stripe's test cards in test mode |

## 25. Vouchers additions

What gift vouchers added. Names above are unchanged; this section records the columns, constraints, refs and rules the part introduced.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `005_vouchers.sql` extra columns | `sbk_vouchers.secret` (32 hex, the view token's secret), `currency`, `status` (`pending`, `active`, `void`), `form_token_hash` (unique), `service_name`, `sold_by`, `created_at`, `updated_at`, `activated_at`; `sbk_bookings.voucher_id`, `voucher_cents` (default 0); `sbk_audit.voucher_id` | vouchers | `sbk_audit.voucher_id` has no foreign key, as the rest of that table: the history outlives the rows; `sbk_payments_voucher_fk` is `sbk_payments.voucher_id` to `sbk_vouchers` with `ON DELETE SET NULL`; `sbk_vouchers.service_id` is the text id of `sbk_services` |
| `sbk_voucher_fails` | `bucket` (a 15-minute window from the Go clock), `failures` | vouchers | the site-wide throttle behind `POST /vouchers/check` |
| voucher code | Crockford base32 from `crypto/rand`, 8 characters (40 bits), printed `XXXX-XXXX`, with `<voucher_prefix>-` in front when the prefix is set (example `GV-9D3F-W7HA`) | vouchers | typed input is normalised: case, spaces and dashes dropped, `O` read as 0, `I` and `L` as 1, `U` refused; a code collision is retried up to 5 times |
| ledger invariant | `SUM(sbk_voucher_ledger.delta_cents) = sbk_vouchers.balance_cents` for every voucher | vouchers | `sale` and `refund` rows are above 0, `redeem` and `expire` below 0 (a CHECK); the ledger is append-only, no code updates or deletes a row (a test greps for it) and rows go only when their voucher is deleted; `void` changes the status only; a voucher has at most one `refund` row per booking (`sbk_voucher_ledger_refund_once`) |
| spend | one conditional statement: the `UPDATE` carries the status, balance, expiry (site-local day) and currency checks, and the ledger row and the audit row come from its result | vouchers | `redeemVoucher(redeemIn) (redeemOut, error)` is the one Go function staff spend through: by voucher id or by code, any role; a refusal is an answer (`unknown`, `void`, `expired`, `currency`, `short`, `amount`), not an error; staff spends write `sbk_audit` `voucher_redeem`, client spends are audited by the booking |
| voucher check | `POST /vouchers/check` reads `t` (the hold token) and `code`; it never changes a voucher or the ledger | vouchers | it stores `sbk_bookings.voucher_id` and `voucher_cents` on the held booking; an empty code clears them; unknown, void and foreign-currency codes get the same answer |
| check steps | `voucher_ok`, `voucher_bad`, `voucher_expired` (with `date`, the last day of the voucher), `voucher_blocked`, `voucher_paying`, `voucher_nodeposit`, `voucher_changed` | vouchers | `voucher_paying`: a deposit session is open, so its amount cannot change; `voucher_nodeposit`: the booking has no deposit (card on file, or 0); `voucher_changed`: the voucher could not pay when the client booked with it |
| check throttle | 5 failed checks per hold (`sbk_holds.voucher_checks`) and 30 per 15-minute window on the site | vouchers | unknown, void, foreign-currency and expired codes count; a good code does not; a blocked check does no lookup and counts nothing |
| covered amount | `LEAST(balance, deposit)`, lowered so that a card remainder is never under Stripe's minimum (`stripeMinMinor`: 50 minor units, 500 for three decimals) | vouchers | when no such amount is above 0 the code is refused like an unknown one |
| spend at confirm | `confirmSQL` spends `LEAST(voucher_cents, deposit_cents - paid_cents)` of the booking's voucher in the statement that confirms it | vouchers | nothing is confirmed unless the spend happened, and a cell conflict rolls the spend back with the rest; the outcome `voucher` means the voucher could not pay and nothing changed; a deposit the card paid in full leaves nothing to spend |
| full cover | the pay step shows "Book with your voucher", a form posting `t` and the policy tick `agree` to `POST /book/confirm`; `POST /book/pay` opens no session for a fully covered deposit | vouchers | the confirm route handles this case before pay's rule that a held paid booking is confirmed by its payment only, which stays as it was for every other case; on `voucher` the voucher is taken off the booking and the client is sent back with `voucher_changed`; `policy_accepted_at` is set in the confirm statement |
| part cover | `POST /book/pay` charges `deposit_cents - voucher_cents`; the paid event confirms and spends the voucher part | vouchers | when the voucher can no longer pay, the confirm fails and the card row follows pay's lost path to `refund_due` |
| cancel credit | a cancel outside `cancel_window_hours` adds what the booking redeemed back to the voucher, as a `refund` ledger row, in the cancel statement | vouchers | inside the window nothing goes back; the credit is never cash; a credit onto an expired voucher is written but cannot be used, and the next `maintain` run writes `expire` for it; the manage page and the `cancelled` mail name the card part and the voucher part |
| buy | `POST /vouchers/buy` writes a `pending` voucher and one Checkout `payment` session; `/gift-vouchers?t=` links to Stripe's page | vouchers | caps: 20 unpaid online vouchers started in the last hour on the site (a paid, void or desk-sold one does not count; step `busy`), 3 per recipient address per site-local day (step `recipient`); one form token makes one voucher; no keys: `step=call` and nothing is written; the amount is one of `voucher_amounts`, a custom one within `voucher_min` and `voucher_max`, or the from-price of a service; steps `amount` and `payfail` |
| `sbk_payments` usage | online purchase: `kind` `voucher`, `method` `card`, `booking_id` NULL; sold at the desk: `kind` `desk`, `method` `cash` or `card`, status `paid` | vouchers | `method` `voucher` is desk's "paid with voucher": `POST /admin/bookings/{id}/paid` spends the voucher through `redeemVoucher` first (one `redeem` ledger row tied to the booking), and a voucher sale never writes it |
| idempotency key kind | `voucher`: `sbk-voucher-<voucher id>-<attempt>`, attempt = earlier `kind` `voucher` rows of that voucher | vouchers | an addition to section 14 |
| webhook outcomes | `voucher_active`, `voucher_void`, `refund_due` for a voucher row | vouchers | `completed` with `sbk_kind` `voucher`: amount and currency must equal the row, then one statement marks the row paid, activates the voucher with its full balance, writes the `sale` row and queues the two mails; a mismatch sets the row `refund_due` and voids the voucher; `expired` voids a pending voucher; `charge.refunded` on a purchase voids an unspent voucher and only reconciles the row of a part-spent one; a replay changes nothing |
| mail refs `voucher_receipt`, `voucher_gift` | `<voucher id>` | vouchers | composed at send time from the voucher as it is then; nothing is sent for a voucher that is not `active`; the receipt goes to the buyer at once, the gift mail to the recipient with `send_after` at 08:00 site-local on `send_on` (at once when that is past); only given addresses are queued; the link is `/voucher?t=` |
| admin | `GET /admin/vouchers?q=&id=` lists up to 200 (the ledger of `id`), `POST /admin/vouchers` with `{"op":"sell"}` sells at the desk, `POST /admin/vouchers/{id}/redeem` with `{"op":"redeem","row":{"cents","booking_id"}}` spends, `GET /admin/exports/vouchers.csv` is owner only | vouchers | a desk sale makes an `active` voucher with a `sale` row, a `desk` payment row and an `sbk_audit` row `voucher_sell`; redeem answers 404 for an unknown voucher and 409 with the refusal word otherwise; the CSV never holds `secret` or `message` and is capped as stay-booking's; the `secret` leaves the plugin only inside a `/voucher?t=` link |
| retention | `maintain` expires active vouchers past `expires_on` (a `expire` row zeroes the balance), voids vouchers still `pending` after a day, and deletes vouchers `retention_voucher_years` after `expires_on` | vouchers | in batches of 500 and within the cron budget; deleting a voucher deletes its ledger and leaves payment and booking rows with a NULL `voucher_id`; `sbk_audit.voucher_id` keeps the number |
| pages | `/gift-vouchers` is the buy form (and, with `t`, the state of a purchase), `/voucher?t=` the printable voucher | vouchers | the code is shown only on `/voucher` for an `active` voucher; a bad token shows a generic notice; the link from a voucher to the booking page carries no code |

## 26. Desk additions

What the front desk added. Names above are unchanged; this section records the schema, rules, words and limits the part introduced. Roles: owner and editor use every desk route; the two exports are owner only (no `roles` key, and the handler checks again).

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `006_desk.sql` | `sbk_client_notes (id, client_id, body_sealed, by_role, created_at)` with `client_id` `REFERENCES sbk_clients (id) ON DELETE CASCADE`; indexes `sbk_client_notes_client_idx (client_id, created_at)`, `sbk_test_records_created_idx (created_at)`, `sbk_clients_last_seen_idx (COALESCE(last_visit_at, created_at))` | desk | the indexes serve the record view and retention; nothing earlier is altered |
| audit words | `arrived`, `done`, `no_show`, `paid_desk`, `move`, `cancel`, `note_add`, `test_add`, `client_open`, `export_clients`, `export_bookings` | desk | fixed words in `sbk_audit.action`; pay writes `no_show_fee` and `refund`; a row carries the actor role and, where they apply, the booking and client ids, never a name, a note or an amount |
| `GET /admin/desk` | `?date=` (site-local, today when empty), at most 300 visits | desk | treatments and test visits that are not held, cancelled or expired, with the client name, services, person, what was paid, `refundable`, the latest test record's service, date and result (never its notes), and `fee`; never calls `data.open` |
| desk `fee` | the booking's `noshow_fee_cents` only when `payment_mode` is `card`, a customer and a payment method are saved, `fee_agreed_at` is set and the fee is above 0; else null | desk | the same five conditions as `chargeNoShow`; `fee_state` is the status of the newest `kind` `fee` row, and `fee_chargeable` says whether a charge may be offered: false while that row is `paid`, `refund_due`, `refund_failed`, `refunded`, or `pending` / `requires_action` and still live; a `pending` row older than 10 minutes and a `requires_action` row whose link lapsed (or never existed) count as chargeable, as in `chargeNoShow`; the list makes no Stripe call |
| desk `refundable` | a row of kind `deposit` or `fee` with status `paid` or `refund_failed` and a Stripe intent | desk | the condition of `POST /admin/bookings/{id}/refund`; the owner's Refund button shows when it is true |
| marks | `arrived`: from `confirmed`, a start before the end of the site-local day; `done` and `no_show`: from `confirmed` or `arrived`, a start at or before now | desk | one statement changes the status, the client's counters (`last_visit_at` to the later of its value and the start for `done`; `no_show_count` plus 1 for `no_show`) and writes the audit row; a repeat answers 200 and changes nothing; 404 for no such booking; 409 when the mark does not apply; no route undoes a mark |
| `POST /admin/bookings/{id}/paid` | body `{method, amount_cents, seen_paid_cents}` with `method` `cash`, `card` or `voucher` and 1 to 100000000 minor units | desk | for a `confirmed`, `arrived` or `done` booking whose `paid_cents` still equals `seen_paid_cents`: adds the amount to `paid_cents`, inserts `sbk_payments` (`kind` `desk`, the method, the booking's currency, `status` `paid`) and the `paid_desk` audit row in one statement; a stale value answers 409 `already recorded`, which also stops a double click; nothing moves money, except that `voucher` also takes `amount_cents` off the voucher named by `voucher_code` (as typed) or `voucher_id` in the same single statement (the voucher update, its `redeem` ledger row and `voucher_redeem` audit row, the payment and the `paid_cents` change all happen or none do), with the booking id and the actor's role; the amount may not exceed what the visit still owes (409 `the amount is more than the visit still owes`) and the voucher must be in the booking's currency; a refused spend (404 `voucher not found`, 409 `voucher is not active`, `voucher has expired`, `voucher is in another currency`, `voucher balance is too low`) records nothing, and a visit that cannot take the payment spends nothing |
| `POST /admin/bookings/{id}/no-show` | body `{charge: bool}`; an empty body or `{}` means no charge; unknown keys are refused | desk | the mark is stored first, in its own statement; only `charge: true` then calls `chargeNoShow`, whose outcome comes back as `fee` (`{outcome, amount_cents, currency}`, `null` without a charge); a charge that fails to run answers `unavailable` and keeps the mark, but when pay reports its own outcome (for example `charged` or `declined`) together with an error, that outcome is what comes back; a repeat with `charge: true` calls it again and pay answers `already` while a fee is live, paid or refunded |
| `POST /admin/bookings/{id}/move` | body `{date, start}`, site-local, `start` a multiple of 5 minutes | desk | the same person at another time of a `confirmed` visit that has not started; `serveMove` without the client's cancel window and move count; the new time must be a time the slot engine offers, and respect the test visit; `moveBooking` queues the client's `changed` mail; a move to the current start changes nothing; the `move` audit row follows a change only; 409 when the time is taken |
| `POST /admin/bookings/{id}/cancel` | body ignored | desk | calls `cancelBooking` with the client's policy: the paid deposit becomes `refund_due` outside `cancel_window_hours` and is kept inside it, then the refund is asked of Stripe once; a repeat answers 200 and writes no second `cancel` audit row; 409 for a visit that is not confirmed or has started |
| `GET /admin/clients` | `?q=`, 1 to 100 characters, valid UTF-8, no control character | desk | matches `name`, `email` or `phone` with `ILIKE` and an escaped pattern, never notes; at most 50 clients, newest visit first, and `more` is true when there are others; no cursor |
| `GET /admin/clients/{id}` | the client, `visits` (done treatments) and `no_show_count`, the last 50 visits, the last 50 notes and the last 50 test records | desk | `valid_until` of a test is its date plus the shortest `requires_valid_days` among the services that require it (else `test_valid_days`); the only route that calls `data.open`, once per note and per test note, each with its own `client:<id>:note` or `client:<id>:test`; a value that does not open shows `unavailable: true` on its row; the sealed text never leaves the plugin; each view writes a `client_open` audit row |
| `POST /admin/clients/{id}/notes` | body `{body}`, 1 to 2000 characters | desk | sealed with `client:<id>:note` before the insert (503 when sealing fails, nothing stored); writes `note_add` |
| `POST /admin/clients/{id}/tests` | body `{service_id, tested_on, product_line, result, by_staff_id, notes}` | desk | `tested_on` from two years back up to today, `result` `pass` or `fail` and plain (the booking rule reads it), `notes` 0 to 2000 characters sealed with `client:<id>:test`; an empty value is stored as an empty string with no host call; unknown service or person: 400; writes `test_add` |
| exports | `GET /admin/exports/clients.csv`, `GET /admin/exports/bookings.csv?from=&to=` | desk | owner only; written to `sbk_audit` (`export_clients`, `export_bookings`) before the file is built, and a failed audit answers 503; no sealed field; text cells start with a quote when they begin with `=`, `+`, `-`, `@`, a tab or a line break; money has the currency's decimals; keyset batches of 500; more than 10000 rows or 700 KB answers 413 and never a cut file |
| retention | `maintain` after its other steps: clients, test records, audit rows | desk | a failed settings read skips the step; the cut-offs come from the plugin clock; a client whose last visit (else creation) is older than `retention_client_months`, with no booking starting on or after the cut (whatever its status: a past visit never marked done does not keep the client), is deleted with its notes and test records, and its bookings are kept with no client, name, manage secret, Stripe customer or card, visit address, postcode or access notes, so times, status, window and money stay (payment rows keep their Stripe payment ids); test records older than `retention_test_months` (by `created_at`) and audit rows older than `retention_client_months` are deleted; each statement works in batches of 200, five at most per run, and a second run changes nothing; voucher retention is not here |

## 27. Visits additions

Visits at the customer's address: arrival windows, coverage by postcode, travel time and an after-visit mail. The names follow the quotes plugin's contract, section 16, which says what a service area and a visit address are called; this part implements the booking side. Names above are unchanged except as listed here.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| service rule `location` | `at_business` (default) or `at_customer`, in `sbk_services.location`, set by `POST /admin/services` (owner) | visits | one at-customer service per visit (a basket with another service is refused); a room list is refused on an at-customer service |
| service rule `arrival_windows` | `sbk_services.arrival_windows` jsonb, 1 to 6 `{label, start, end}` (label 1 to 40 characters, times on 5 minutes, in order, no overlap); NULL = the defaults 08:00-12:00 "8am to 12pm" and 12:00-16:00 "12pm to 4pm" | visits | the defaults live in code, so changing them needs no migration; a stored list that does not validate reads as the defaults |
| settings | `area_type`, `travel_minutes`, `after_visit_email`, `review_url` | visits | section 8; 29 settings in all |
| page_query `postcode` | `/appointments` | visits | section 5 |
| hold form fields | `window` (index into the service's windows), `postcode` (checked against the areas again on the server), `address` (required, 5 to 300 characters, one line), `access_notes` (optional, at most 500) | visits | posted with `POST /book/hold`; an invalid value sends the client back to the step with a notice; none of them is put in a redirect URL |
| `007_visits.sql` columns | `sbk_services.location`, `arrival_windows`; `sbk_booking_items.travel_minutes`; `sbk_holds.visit` jsonb `{postcode, address, access_notes, window_start, window_end}`; `sbk_bookings.location`, `address`, `postcode`, `access_notes`, `window_starts_at`, `window_ends_at`, `after_visit_queued_at` | visits | alters only; the window is stored as instants on the booking, so a later edit of the service never changes what the client was promised; a hold's `visit` goes with the hold |
| window rule | a window offers room when the slot engine has a start inside it; the hold takes the earliest free start (and person) in the window and tries the next pair when another client wins the race | visits | the client sees the window label, never the assigned start; the owner sees both |
| travel rule | the person's cells are kept free from `starts_at - travel` to `ends_at + buffer + travel`; rooms are not widened; travel may lie outside working hours | visits | one rule in Go (`slots.Owners`) and in every SQL that re-derives cells from the booking items (`bi.travel_minutes`); two visits in a row are twice `travel_minutes` apart |
| coverage rule | the postcode must match a `postcode_prefixes` entry of a published page of type `area_type`, by the prefix rule of the quotes plugin; needs `entities.read` (already granted) | visits | no pages, an unknown type or a host error means no check (fail open, the failure is not cached) and Status shows a warning; an out-of-area postcode gets a notice with phone and email instead of windows |
| shown to the client | the window and the address on the confirmed page, the manage page, the mails and the calendar file | visits | the calendar file has the window as start and end and the booking address as `LOCATION` |
| shown to the owner | `GET /admin/day` items carry `window`, `postcode`, `travel_minutes`; `GET /admin/bookings/{id}` adds `location`, `address`, `postcode`, `access_notes`, `window` | visits | the address and access notes are in the detail only, never in the day list or a CSV export |
| mail kind `after_visit` | ref = booking id; queued by the cron `mail` for a `confirmed`, `arrived` or `done` booking of a client with an email that ended between 2 and 72 hours ago, once (`after_visit_queued_at`) | visits | only when `after_visit_email` is on and `review_url` is set; composed at send time and dropped when the status or either setting changed; a test visit is never mailed; one link, `review_url` |
| retention | the statement that anonymises a deleted client's bookings also sets `address`, `postcode` and `access_notes` to `''` | visits | times, status, window and money stay; a lapsed hold is deleted with its `visit` |
| logs | no postcode, address, access note, email or name is logged | visits | codes only |

## 28. Clinic additions

Added by the clinic-ready part (Phase/owner clinic-ready). It adds video appointments, an intake form link, discreet messages, a birth date and credential fields for the team. Names above are unchanged except as listed here.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| settings | `discreet_messages` (boolean, default false), `ask_birth_date` (`off`, `optional` or `required`, default `off`), `intake_link_key` (string, `writeOnly`; the value starts `pik1_`), `accepting_new` (boolean, default true) | clinic-ready | section 8; 33 settings in all |
| `008_mode.sql` columns | `sbk_services.mode` (`in_person`, `video` or `either`, default `in_person`), `sbk_services.intake_form` (form slug, empty = none), `sbk_services.requires_mode` (`offer` or `only_after`, default `offer`), `sbk_staff.video_link` (sealed), `sbk_bookings.mode` (`in_person` or `video`), `sbk_clients.birth_date` (sealed) | clinic-ready | or the next free number at build time; `007_visits.sql` is the last file today |
| seal contexts | `staff:<id>:video_link`, `client:<id>:birth_date` | clinic-ready | section 15 lists the others |
| page_query `mode` | `/appointments` | clinic-ready | 7 of 16 with the six keys of section 5; `in_person` or `video`; first value only |
| `mode` and `location` | a service with `location` `at_customer` cannot have `mode` `video` or `either`; `POST /admin/services` refuses it | clinic-ready | a `video` booking takes no room: the resource list is skipped |
| prerequisite `requires_mode` | `only_after`: the dependent service is bookable only with a valid prerequisite; the flow offers the prerequisite service instead of combining both | clinic-ready | `offer` keeps the rule of section 10 |
| prerequisite record | a booking of the prerequisite service with status `arrived` or `done` that started within `requires_valid_days` counts as a record | clinic-ready | next to the desk-entered `sbk_test_records` |
| `sdk` | `^0.36` for this section: the mails below are sent with `mail.send` `private: true` (SDK 0.36); `plugin.json` `sdk` and the `go.mod` sdk move together | clinic-ready | the first core release that reports SDK 0.36.0 serves it; an older host refuses the plugin visibly; section 1 keeps the earlier value |
| private mails | for a service with `intake_form` set or `mode` `video` or `either` the mail kinds `confirmation`, `changed` and `reminder` carry a link, a name or a video link and are sent with `private: true`; the subject holds no client name | clinic-ready | the email log keeps no body and masks the recipients |
| intake link key hand-off | after the owner rotates the key in patient-intake, the new value goes into `intake_link_key` within 7 days; patient-intake keeps the previous key until the next rotate or 7 days after it | clinic-ready | links mailed earlier with an older key stop opening; the `reminder` carries a link built with the current key |
| sealed values | an empty `video_link` or `birth_date` is stored as NULL and never sealed; a value over 65536 bytes is refused with a friendly error | clinic-ready | `data.seal` takes 1 to 65536 bytes |
| intake link | built as in `plugins/patient-intake/CONTRACT.md`, appendix "Link format", only for a service with `intake_form` set and only when `intake_link_key` is set; expiry is `starts_at` + 7 days | clinic-ready | shown on the confirmed page, in the mails `confirmation`, `changed` and `reminder` and on the manage page; never in the calendar file; the code is copied, not imported |
| `discreet_messages` rule | with the setting on, the confirmed page, every mail, the calendar file and the manage page say "Appointment with {staff}" and never the service name | clinic-ready | |
| video link places | the confirmed page, the mails `confirmation` and `reminder` and the manage page | clinic-ready | never the calendar file or `owner_notice` |
| birth date | never in a mail or the calendar file | clinic-ready | asked in `sbk_details` as `ask_birth_date` says, form field `birth_date`; the staff admin field for the video link is `video_link` |
| team-member fields | `profession`, `regulator`, `registration_number` (plaintext), `register_url` (`"format":"uri"`), `languages` (lines), `offers_video` (boolean), appended to `kit-schemas/team-member.json` | clinic-ready | `x-hm-order` lists them before `order` (it stays last); the JSON is below |
| kits | the clinic-ready PR also updates `kits/salon/kit.json` and `kits/trades/kit.json` | clinic-ready | check-kit step 4 compares the pasted schema with the plugin's file byte for byte |
| `jsonld.enrich` on `team-member` | `jobTitle` (profession), `knowsLanguage`, `hasCredential` (`EducationalOccupationalCredential` with `credentialCategory` "license", `recognizedBy`, `identifier`, `url`) | clinic-ready | an entry node; gap filling only |
| `render.site_graph` | adds `isAcceptingNewPatients` from `accepting_new` | clinic-ready | only when the core business node's `@type` is one of the schema.org medical types core offers; never sets `@type` |

The six property objects added to `kit-schemas/team-member.json`:

```json
{
  "profession": {
    "type": "string",
    "title": "Profession",
    "x-hm-field": "plaintext"
  },
  "regulator": {
    "type": "string",
    "title": "Regulator",
    "x-hm-field": "plaintext"
  },
  "registration_number": {
    "type": "string",
    "title": "Registration number",
    "x-hm-field": "plaintext"
  },
  "register_url": {
    "type": "string",
    "title": "Register link",
    "format": "uri"
  },
  "languages": {
    "type": "array",
    "title": "Languages",
    "items": {
      "type": "string"
    },
    "x-hm-field": "lines"
  },
  "offers_video": {
    "type": "boolean",
    "title": "Offers video appointments"
  }
}
```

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
      "description": "Groups the menu, for example Basics or Extras."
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
    "profession": {
      "type": "string",
      "title": "Profession",
      "x-hm-field": "plaintext"
    },
    "regulator": {
      "type": "string",
      "title": "Regulator",
      "x-hm-field": "plaintext"
    },
    "registration_number": {
      "type": "string",
      "title": "Registration number",
      "x-hm-field": "plaintext"
    },
    "register_url": {
      "type": "string",
      "title": "Register link",
      "format": "uri"
    },
    "languages": {
      "type": "array",
      "title": "Languages",
      "items": {
        "type": "string"
      },
      "x-hm-field": "lines"
    },
    "offers_video": {
      "type": "boolean",
      "title": "Offers video appointments"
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
    "profession",
    "regulator",
    "registration_number",
    "register_url",
    "languages",
    "offers_video",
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
| 1 Book | Menu | `/services`, `/services/<slug>` (archive layouts) | core page (GET) | `service_menu`, `book_button` | `sbk_services`, `sbk_staff_services` |
| 1 Book | Person and time | `/appointments?service=&staff=&date=` | `POST /book/hold` | `sbk_slots`, `sbk_notice` | `sbk_staff`, `sbk_hours`, `sbk_time_off`, `sbk_staff_services`, `sbk_service_resources`, `sbk_blocks`, `sbk_cells`, `sbk_holds` |
| 1 Book | Add another service | `/appointments?service=<id>,<id>` | page (GET) | `sbk_slots` | `sbk_services`, `sbk_staff_services` |
| 1 Book | Details | `/appointments/details?t=` | `POST /book/details` | `sbk_details` | `sbk_clients`, `sbk_bookings`, `sbk_booking_items` |
| 1 Book | Deposit or card | `/appointments/details?t=&step=pay` | `POST /book/pay`, `POST /book/confirm`, `POST /stripe/webhook` | `sbk_pay` | `sbk_payments`, `sbk_webhook_events` |
| 1 Book | Voucher code (vouchers adds) | `/appointments/details?t=&step=pay` | `POST /vouchers/check` | `sbk_pay` | `sbk_vouchers`, `sbk_voucher_ledger` |
| 1 Book | Confirmed | `/appointments/confirmed?t=` | `GET /ics/{token}`, cron `mail` | `sbk_confirmed` | `sbk_bookings`, `sbk_mail_queue` |
| 2 Change | My booking | `/my-appointment?t=` | page (GET) | `sbk_manage` | `sbk_bookings`, `sbk_booking_items` |
| 2 Change | Move | `/my-appointment?t=&step=move` | `POST /my-booking/move` | `sbk_manage` | `sbk_cells`, `sbk_bookings`, `sbk_mail_queue` |
| 2 Change | Cancel | `/my-appointment?t=&step=cancel` | `POST /my-booking/cancel` | `sbk_manage` | `sbk_bookings`, `sbk_cells`, `sbk_payments`, `sbk_mail_queue` |
| 3 Gift voucher | Choose | `/gift-vouchers` (`?service=`) | page (GET) | `sbk_voucher_buy` | `sbk_services` |
| 3 Gift voucher | Who it is for, pay | `/gift-vouchers` | `POST /vouchers/buy`, `POST /stripe/webhook` | `sbk_voucher_buy` | `sbk_vouchers`, `sbk_payments`, `sbk_webhook_events` |
| 3 Gift voucher | Delivered on the day | email `voucher_gift`, `/voucher?t=` | cron `mail` | `sbk_voucher_view` | `sbk_vouchers`, `sbk_mail_queue` |
| 3 Gift voucher | Use | `/appointments/details?t=&step=pay`, admin tab Vouchers | `POST /vouchers/check`, `POST /admin/vouchers/{id}/redeem` | `sbk_pay` | `sbk_voucher_ledger` |
| 3 Gift voucher | Sell at the desk | admin tab Vouchers | `GET /admin/vouchers`, `POST /admin/vouchers` | admin page | `sbk_vouchers`, `sbk_voucher_ledger`, `sbk_payments`, `sbk_audit` |
| 4 Desk | Day view | admin tab Day | `GET /admin/day`, `POST /admin/bookings`, `POST /admin/blocks` | admin page | `sbk_bookings`, `sbk_cells`, `sbk_blocks`, `sbk_resources` |
| 4 Desk | Today list | admin tab Desk | `GET /admin/desk`, `POST /admin/bookings/{id}/arrived`, `POST /admin/bookings/{id}/done`, `POST /admin/bookings/{id}/paid`, `POST /admin/bookings/{id}/no-show` | admin page | `sbk_bookings`, `sbk_payments`, `sbk_audit` |
| 4 Desk | Client record | admin tab Clients | `GET /admin/clients/{id}`, `POST /admin/clients/{id}/notes`, `GET /admin/exports/clients.csv` | admin page | `sbk_clients`, `sbk_client_notes`, `sbk_audit` |
| 5 Test visit | Notice | `/appointments` | `POST /book/hold` | `sbk_notice` | `sbk_services`, `sbk_test_records` |
| 5 Test visit | Book the test | `/appointments/details?t=` | `POST /book/details` (`test_start`) | `sbk_details` | `sbk_holds`, `sbk_cells`, `sbk_bookings`, `sbk_booking_items` |
| 5 Test visit | Listed in the confirmation | `/appointments/confirmed?t=` | cron `mail` (`confirmation`) | `sbk_confirmed` | `sbk_booking_items`, `sbk_mail_queue` |
| 5 Test visit | Recorded at the desk | admin tab Clients | `POST /admin/clients/{id}/tests` | admin page | `sbk_test_records` |

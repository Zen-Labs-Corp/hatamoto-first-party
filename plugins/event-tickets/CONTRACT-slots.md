# Event-tickets timed slots contract

Canonical names for the timed-slots release of event-tickets (schedules, times, booking a time, guest self-service) and for the kit, site type and theme that use them first. Later releases may append; never rename or renumber. A part that adds a shared name adds it here in the same pull request.

Every name here is generic: the plugin sells "times" of any entry (a walk, a museum visit, a workshop). The Phase/owner column names the part that ships each item: `contract`, `event-tickets-slots` (tables, schedules, slot making), `event-tickets-slots-booking` (picker, booking, builder sources), `event-tickets-slots-admin` (schedule editor, slot list, alerts), `event-tickets-manage` (manage link, cancel, move, guest mails), `event-tickets-release`, `site-type-tours`, `yuugen-tours`, `tours-kit`.

## 1. Plugin and version

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `name` | `event-tickets` | contract | unchanged; no new plugin |
| `version` | `0.7.0` | event-tickets-release | origin/main is 0.6.0 on 2026-12-22. The other planned change to this plugin, the conference kit's `event-tickets-sales`, has not shipped and holds no lock, so this release takes the next minor. Lock order: this release first (0.7.0), `event-tickets-sales` after it (0.8.0, next free migration). If another change ships in plugins/event-tickets before `event-tickets-slots` starts, that part takes the next minor and the next free migration number and amends this row and `migration`. |
| `migration` | `007_slots.sql` | event-tickets-slots | next free number after 001-006; ALL new tables and columns of this release in this one file; append-only once released |
| `permissions` | unchanged | contract | no new permission: `entities.list` is part of `entities.read`; `builder.island` and `builder.data` are already granted |
| `cron` | unchanged | contract | slot top-up and the minimum alert run in the existing `maintain` cron (1h); no new cron name |
| `hold time` | 15 minutes | contract | unchanged `holdWindow` (holds.go:15); applies to slot bookings |

## 2. Existing names (reserved)

Names event-tickets 0.6.0 already uses. A new name never reuses one of them.

### Tables

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `meta` | table | 0.6.0 |  |
| `events` | table | 0.6.0 |  |
| `ticket_types` | table | 0.6.0 | `event_id` keeps its name and holds a scheduled entry's id too; `capacity`/`taken` stay the pool of plain events |
| `fields` | table | 0.6.0 |  |
| `orders` | table | 0.6.0 |  |
| `attendees` | table | 0.6.0 |  |
| `waitlist` | table | 0.6.0 |  |
| `mail_queue` | table | 0.6.0 |  |
| `coupons` | table | 0.6.0 |  |
| `bundle_rules` | table | 0.6.0 |  |
| `payment_events` | table | 0.6.0 |  |
| `split_rules` | table | 0.6.0 |  |
| `payouts` | table | 0.6.0 |  |
| `event_changes` | table | 0.6.0 |  |
| `campaigns` | table | 0.6.0 |  |
| `campaign_links` | table | 0.6.0 |  |
| `email_sends` | table | 0.6.0 |  |
| `unsubscribes` | table | 0.6.0 |  |
| `seat_maps` | table | 0.6.0 |  |
| `map_sections` | table | 0.6.0 |  |
| `seats` | table | 0.6.0 | seating maps; unrelated to `ticket_types.seats_each` |
| `seat_holds` | table | 0.6.0 |  |

### Public routes

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `GET /token` | public route | 0.6.0 |  |
| `POST /rsvp` | public route | 0.6.0 |  |
| `GET /waitlist/{token}/claim` | public route | 0.6.0 |  |
| `GET /waitlist/{token}/leave` | public route | 0.6.0 |  |
| `GET /ticket/{token}` | public route | 0.6.0 |  |
| `GET /ticket/{token}/qr.png` | public route | 0.6.0 |  |
| `POST /quote` | public route | 0.6.0 |  |
| `POST /checkout` | public route | 0.6.0 |  |
| `POST /stripe/webhook` | public route | 0.6.0 |  |
| `POST /paypal/webhook` | public route | 0.6.0 |  |
| `GET /return/{token}` | public route | 0.6.0 |  |
| `GET /cancel/{token}` | public route | 0.6.0 | payment cancel return, not a booking cancel |
| `GET /o/{token}` | public route | 0.6.0 |  |
| `GET /c/{token}` | public route | 0.6.0 |  |
| `GET /u/{token}` | public route | 0.6.0 |  |
| `GET /seats/{event}` | public route | 0.6.0 |  |
| `POST /seats/hold` | public route | 0.6.0 |  |
| `DELETE /seats/hold/{token}` | public route | 0.6.0 |  |
| `/admin/` | 37 owner/editor routes | 0.6.0 | new admin routes are added here by event-tickets-slots-admin and never reuse a 0.6.0 path |

### Builder source and widgets

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `ext.event-tickets.tickets` | items: Tickets of this event | 0.6.0 |  |
| `widgets/tickets` | widget: Tickets | 0.6.0 |  |
| `widgets/ticket-type` | widget: Ticket type | 0.6.0 |  |
| `widgets/seat-picker` | widget: Seat picker | 0.6.0 |  |

### Mail kinds and tokens

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `mail_queue.kind` | `confirm, waitlist_joined, waitlist_offer, refund` | 0.6.0 | stored kinds use underscores |
| `email_sends.kind` | `changed, reminder, thanks, campaign` | 0.6.0 |  |
| `token kinds` | `ticket, wait, order, unsub, open, hold, click.N` | 0.6.0 | signed tokens `<32 hex>.<32 hex>` |

### Settings

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `currency` | setting | 0.6.0 |  |
| `sender_name` | setting | 0.6.0 |  |
| `confirmation_text` | setting | 0.6.0 |  |
| `default_capacity` | setting | 0.6.0 |  |
| `retention_months` | setting | 0.6.0 |  |
| `site_url` | setting | 0.6.0 |  |
| `schema_slug` | setting | 0.6.0 |  |
| `stripe_secret_key` | setting | 0.6.0 |  |
| `stripe_webhook_secret` | setting | 0.6.0 |  |
| `paypal_client_id` | setting | 0.6.0 |  |
| `paypal_secret` | setting | 0.6.0 |  |
| `paypal_webhook_id` | setting | 0.6.0 |  |
| `paypal_sandbox` | setting | 0.6.0 |  |
| `fee_fixed_cents` | setting | 0.6.0 |  |
| `fee_percent_bp` | setting | 0.6.0 |  |
| `fee_per` | setting | 0.6.0 |  |
| `fee_payer` | setting | 0.6.0 |  |

### Crons

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `mail` | cron, every 5m | 0.6.0 |  |
| `maintain` | cron, every 1h | 0.6.0 |  |
| `emails` | cron, every 5m | 0.6.0 |  |

### Entry attributes read today

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `attrs.start_at` | entry attribute | 0.6.0 |  |
| `attrs.end_at` | entry attribute | 0.6.0 |  |
| `attrs.time_zone` | entry attribute | 0.6.0 | also the zone fallback of an entry with no schedule (section 5) |
| `attrs.all_day` | entry attribute | 0.6.0 |  |
| `attrs.event_status` | entry attribute | 0.6.0 |  |
| `attrs.attendance_mode` | entry attribute | 0.6.0 |  |
| `attrs.online_url` | entry attribute | 0.6.0 |  |
| `attrs.join_link_public` | entry attribute | 0.6.0 |  |
| `attrs.sold_out` | entry attribute | 0.6.0 |  |
| `attrs.waitlist` | entry attribute | 0.6.0 |  |
| `attrs.venue` | entry attribute | 0.6.0 |  |
| `attrs.venue_name` | entry attribute | 0.6.0 |  |
| `attrs.venue_address` | entry attribute | 0.6.0 |  |
| `attrs.venue_city` | entry attribute | 0.6.0 |  |

## 3. Tables

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `schedules` | weekly pattern of times of one entry | event-tickets-slots |  |
| `slots` | one bookable time; also one-off times with `schedule_id` null | event-tickets-slots |  |
| `slot_types` | which of the entry's ticket types a slot sells; no rows means all types | event-tickets-slots |  |

## 4. Columns

Value is the SQL type and constraint. All of it ships in `007_slots.sql`.

### 4.1 schedules

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `schedules.id` | bigserial PRIMARY KEY | event-tickets-slots |  |
| `schedules.entity_id` | text NOT NULL | event-tickets-slots | the scheduled entry, any content type, for example a `page` |
| `schedules.starts_on` | date NOT NULL | event-tickets-slots |  |
| `schedules.ends_on` | date NULL | event-tickets-slots | null is open-ended; slots are made up to `slot_window_days` ahead |
| `schedules.weekdays` | smallint[] | event-tickets-slots | ISO 1-7, Monday is 1 |
| `schedules.times` | jsonb array of objects with `at` as HH:MM and an optional `weekdays` list | event-tickets-slots | `weekdays` narrows that one time (a Saturday-only extra time); at most 48 times a day |
| `schedules.duration_minutes` | int, 1 to 1440 | event-tickets-slots |  |
| `schedules.capacity` | int, 1 to 100000 | event-tickets-slots | places per time |
| `schedules.closed_dates` | date[] | event-tickets-slots | no times on these days |
| `schedules.time_zone` | text, IANA name | event-tickets-slots | the editor prefills it from the browser |
| `schedules.notice_hours` | int >= 0, default 0 | event-tickets-slots | booking closes this long before the start |
| `schedules.min_party` | int >= 1, default 1 | event-tickets-slots |  |
| `schedules.max_party` | int NULL | event-tickets-slots | null means the plugin's per-booking cap of 10 tickets |
| `schedules.min_guests` | int NULL | event-tickets-slots | null means no minimum |
| `schedules.decide_hours` | int NULL | event-tickets-slots | when the minimum is judged, in hours before the start |

### 4.2 slots

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `slots.id` | bigserial PRIMARY KEY | event-tickets-slots |  |
| `slots.entity_id` | text NOT NULL | event-tickets-slots |  |
| `slots.schedule_id` | bigint NULL REFERENCES schedules | event-tickets-slots | null is a one-off time |
| `slots.starts_at` | timestamptz NOT NULL | event-tickets-slots | UNIQUE (`entity_id`, `starts_at`) |
| `slots.ends_at` | timestamptz NOT NULL | event-tickets-slots |  |
| `slots.capacity` | int | event-tickets-slots | places in this time |
| `slots.taken` | int >= 0, `taken <= capacity` | event-tickets-slots |  |
| `slots.status` | text: open, closed or cancelled | event-tickets-slots |  |
| `slots.cancel_reason` | text NULL | event-tickets-slots | owner-typed, shown in the `slot-cancelled` mail; no personal data |
| `slots.alerted_at` | timestamptz NULL | event-tickets-slots | the minimum alert went out; once per slot |

### 4.3 slot_types

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `slot_types.slot_id` | bigint REFERENCES slots ON DELETE CASCADE | event-tickets-slots | PRIMARY KEY (`slot_id`, `type_id`), nothing else |
| `slot_types.type_id` | bigint REFERENCES ticket_types | event-tickets-slots |  |

### 4.4 Changed 0.6.0 tables

All are ALTER TABLE ADD COLUMN.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `ticket_types.seats_each` | int NOT NULL default 1, 1 to 100 | event-tickets-slots | places one ticket takes, for example a family ticket of 4; not seating |
| `ticket_types.whole_slot` | boolean NOT NULL default false | event-tickets-slots | one ticket books the whole time at its fixed price; only sold while `slots.taken` is 0 and takes all of `slots.capacity` |
| `orders.slot_id` | bigint NULL REFERENCES slots | event-tickets-slots |  |
| `attendees.slot_id` | bigint NULL REFERENCES slots | event-tickets-slots |  |
| `orders.manage_hash` | hex SHA-256 of the manage token, text NULL UNIQUE | event-tickets-manage | token: 32 random bytes as 64 lowercase hex (`^[0-9a-f]{64}$`), unlike the signed `<32 hex>.<32 hex>` tokens so neither parses as the other; same rate limits as `GET /ticket/{token}`; null until a link was issued |

## 5. Rules

Name is a short rule label, Value is the rule.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `scheduled entry` | any published entity with a `schedules` row or a one-off `slots` row; it skips the `schema_slug` content-type filter and has an `events` row with `starts_at` null | event-tickets-slots | `settings.accepts` (plugin.go:87) and `readEvent` (events.go:73) are bypassed |
| `slot open rule` | a time sells when `slots.status` is open, the entry is published, now is before `starts_at` minus `notice_hours`, `starts_at` is within `slot_window_days` of now, and `taken` plus places fits `capacity`; party size within `min_party` to `max_party` | event-tickets-slots | replaces the start check of `event.open` (events.go:195) for scheduled entries only |
| `slot pool` | places are the sum of quantity times `seats_each`; taken with one conditional UPDATE on the `slots` row; type `capacity` and `taken` are not consulted for slot sales | event-tickets-slots |  |
| `plain events` | rows with `slot_id` null keep the 0.6.0 per-type pool and behaviour unchanged | event-tickets-slots |  |
| `time zone` | a schedule's times are in `schedules.time_zone`; a one-off time uses the entry's first schedule (lowest `schedules.id`); an entry with no schedule uses `attrs.time_zone`, else UTC; mails, ticket and picker show times in that zone with its city | event-tickets-slots | for example "times in Lisbon time" |
| `schedule edits` | editing a schedule never moves or deletes a slot that has bookings; such slots are listed for the owner | event-tickets-slots-admin |  |
| `minimum` | at `starts_at` minus `decide_hours`, if `taken` is below `min_guests`, one `min-guests` alert goes to the owner and sets `alerted_at`; it never cancels by itself | event-tickets-slots |  |
| `move price` | all times of an entry share its ticket types and prices, so a move never changes the price | event-tickets-slots |  |
| `seating` | seating maps are not used on scheduled entries; `ticket_types.section_id` stays null there | event-tickets-slots |  |
| `retention` | slot and schedule rows hold no personal data; attendee data keeps `retention_months`; card data never reaches the site | event-tickets-slots |  |

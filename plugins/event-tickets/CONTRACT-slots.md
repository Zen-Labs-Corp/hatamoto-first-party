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
| `GET /waitlist/{token}/{action}` | public route | 0.6.0 | `action` is `claim` or `leave` |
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
| `GET /manage/{token}` | public route | event-tickets-manage | the guest's booking; see section 6 |
| `/admin/` | 37 owner/editor routes | 0.6.0 | new admin routes are added here by event-tickets-slots-admin and never reuse a 0.6.0 path |

### Builder source and widgets

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `ext.event-tickets.tickets` | items: Tickets of this event | 0.6.0 | writes the item attrs `sold_out` and `waitlist` (builder.go:74-80); they are item attrs, not entry attributes |
| `widgets/tickets` | widget: Tickets | 0.6.0 |  |
| `widgets/ticket-type` | widget: Ticket type | 0.6.0 |  |
| `widgets/seat-picker` | widget: Seat picker | 0.6.0 |  |

### Mail kinds and tokens

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `mail_queue.kind` | `confirm, waitlist_joined, waitlist_offer, refund` | 0.6.0 | stored kinds use underscores |
| `email_sends.kind` | `changed, reminder, thanks, campaign` | 0.6.0 |  |
| `token kinds` | `ticket, wait, order, unsub, unsub.yes, unsub.again, open, hold, click.N` | 0.6.0 | signed tokens `<32 hex>.<32 hex>` |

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
| `schedules.weekdays` | smallint[] NOT NULL | event-tickets-slots | ISO 1-7, Monday is 1 |
| `schedules.times` | NOT NULL jsonb array of objects with `at` as HH:MM and an optional `weekdays` list | event-tickets-slots | `weekdays` narrows that one time (a Saturday-only extra time); at most 48 times a day |
| `schedules.duration_minutes` | int NOT NULL, 1 to 1440 | event-tickets-slots |  |
| `schedules.capacity` | int NOT NULL, 1 to 100000 | event-tickets-slots | places per time |
| `schedules.closed_dates` | date[] NOT NULL default empty | event-tickets-slots | no times on these days |
| `schedules.time_zone` | text NOT NULL, IANA name | event-tickets-slots | the editor prefills it from the browser |
| `schedules.notice_hours` | int NOT NULL >= 0, default 0 | event-tickets-slots | booking closes this long before the start |
| `schedules.min_party` | int NOT NULL >= 1, default 1 | event-tickets-slots | counts tickets, not places |
| `schedules.max_party` | int NULL | event-tickets-slots | counts tickets, not places; null means the plugin's per-booking cap of 10 tickets (maxTicketsPerOrder, rsvp.go:22); CHECK null or 1 to 100 and at least `min_party`; a larger value than 10 raises that cap for slot sales only; plain events keep 10 |
| `schedules.min_guests` | int NULL | event-tickets-slots | null means no minimum |
| `schedules.decide_hours` | int NULL | event-tickets-slots | when the minimum is judged, in hours before the start |
| `schedules.filled_until` | date NULL | event-tickets-slots | materialiser bookkeeping: times exist up to this local date; null means fill again; not shown anywhere |

### 4.2 slots

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `slots.id` | bigserial PRIMARY KEY | event-tickets-slots |  |
| `slots.entity_id` | text NOT NULL | event-tickets-slots |  |
| `slots.schedule_id` | bigint NULL REFERENCES schedules | event-tickets-slots | null is a one-off time |
| `slots.starts_at` | timestamptz NOT NULL | event-tickets-slots | UNIQUE (`entity_id`, `starts_at`) |
| `slots.ends_at` | timestamptz NOT NULL | event-tickets-slots |  |
| `slots.capacity` | int NOT NULL, >= 1 | event-tickets-slots | places in this time |
| `slots.taken` | int NOT NULL default 0, CHECK `taken >= 0 AND taken <= capacity` | event-tickets-slots |  |
| `slots.status` | text NOT NULL default `open`, CHECK in (open, closed, cancelled) | event-tickets-slots |  |
| `slots.cancel_reason` | text NULL | event-tickets-slots | owner-typed, shown in the `slot_cancelled` mail; no personal data |
| `slots.alerted_at` | timestamptz NULL | event-tickets-slots | the minimum was judged (alert sent, or none because `alert_email` is empty); once per slot |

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
| `orders.manage_hash` | hex SHA-256 of the manage token, text NULL UNIQUE | event-tickets-manage | token: 32 random bytes as 64 lowercase hex (`^[0-9a-f]{64}$`), unlike the signed `<32 hex>.<32 hex>` tokens so neither parses as the other; null until a link was issued; the ticket page never links to it; the route is limited by core's public-route limits, the plugin adds none; issue rule in section 5 (`manage token`) |
| `attendees.places` | int NOT NULL default 1, 1 to 100000 | event-tickets-slots | places this ticket took at booking time (`seats_each`, or the slot capacity for `whole_slot`); give-back, cancel and move use it, never a re-read of `seats_each` |

## 5. Rules

Name is a short rule label, Value is the rule.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `scheduled entry` | any published entity with a `schedules` row or a `slots` row, whatever its content type; it skips the `schema_slug` content-type filter and has an `events` row whose `starts_at` and `ends_at` stay null, even when the entry type has its own start date | event-tickets-slots | `settings.accepts` (plugin.go:87) and `readEvent` (events.go:73) are bypassed, and so are the same checks in `onEntityDeleted` and `onEntity` (events.go:253, :273), which must treat a scheduled entry as accepted (deleting it sets its types `on_sale` false); `event.open` is replaced by the slot open rule |
| `slot sale` | a request for a scheduled entry without `slot` is refused with 409 `slot_required`; the per-type pool and the waitlist are not used there | event-tickets-slots-booking | stops a plain checkout from selling a booking with no time |
| `slot open rule` | a time sells when `slots.status` is open, the entry is published, now is before `starts_at` minus `notice_hours`, `starts_at` is within `slot_window_days` of now, and `taken` plus places fits `capacity`; party size, counted in tickets, within `min_party` to `max_party` | event-tickets-slots | replaces the start check of `event.open` (events.go:195) for scheduled entries only |
| `slot pool` | places are the sum of quantity times `seats_each`; taken with one conditional UPDATE on the `slots` row; type `capacity` and `taken` are not consulted for slot sales | event-tickets-slots |  |
| `plain events` | rows with `slot_id` null keep the 0.6.0 per-type pool and behaviour unchanged | event-tickets-slots |  |
| `time zone` | a schedule's times are in `schedules.time_zone`; a one-off time uses the zone of the entry's first schedule (lowest `schedules.id`), which is also the zone for `GET /slots/{entry}` dates; an entry with no schedule uses `attrs.time_zone`, else UTC; mails, ticket and picker show times in that zone with its city | event-tickets-slots | for example "times in Lisbon time" |
| `schedule edits` | editing a schedule never moves or deletes a slot that has bookings; such slots are listed for the owner | event-tickets-slots-admin |  |
| `minimum` | at `starts_at` minus `decide_hours`, if `taken` is below `min_guests`, one `min_guests` mail goes to `alert_email` (none when it is empty) and `alerted_at` is set either way; it never cancels by itself | event-tickets-slots |  |
| `move price` | all times of an entry share its ticket types and prices, so a move never changes the price | event-tickets-slots |  |
| `seating` | seating maps are not used on scheduled entries; `ticket_types.section_id` stays null there | event-tickets-slots |  |
| `retention` | slot and schedule rows hold no personal data; attendee data keeps `retention_months`, counted from `slots.ends_at` for slot orders (waitlist and other paths follow the same clock); card data never reaches the site | event-tickets-slots | `anonymise` (maintain.go:166-181) uses `coalesce(slots.ends_at, e.ends_at, e.starts_at, o.created_at)` |
| `slot mails` | for slot bookings `reminder` and `thanks` are timed from `slots.starts_at` and `slots.ends_at`, and `email_sends.ref_id` holds `slots.id` (plain events keep 0) | event-tickets-slots | the unique key (`kind`, `ref_id`, `event_id`, `email_hash`) then lets one guest have a mail per booked time. 0.6.0 SQL that reads `events.starts_at`/`ends_at` and must branch on slots: the reminder and thanks selects (automations.go:101, :110), `eventOpenSQL` and `eventOverSQL` (waitlist.go:24-35, mail.go:350) and `anonymise` |
| `manage token` | issued only while `cancel_hours` is set, once, in the `confirm` mail only; later mails and the ticket page carry no manage link; the ticket page shows the cancel and move text only when the guest arrives from the confirm mail link; the admin resend (`/admin/attendees/{id}/resend`) re-issues the token, which invalidates the old link | event-tickets-manage | the clear token exists only in the mail that issued it, because only `orders.manage_hash` is stored |
| `move scope` | `GET /manage/{token}` shows Change date only for slot bookings | event-tickets-manage | a plain event booking has nothing to move to |

## 6. Public routes

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `GET /slots/{entry}` | query `from=YYYY-MM-DD` and `to=YYYY-MM-DD`, dates in the zone of the time zone rule | event-tickets-slots-booking | open times of one entry with places left; JSON for the picker island. Span at most 62 days; optional `day=YYYY-MM-DD` selects the day whose times are listed; reply keys per day `date, places_left, status (open\|few\|full)` and per time `id, time, starts_at, minutes, places_left, status (open\|full), whole_ok, min_party, max_party, types, notice_hours`; `Cache-Control: public, max-age=30` |
| `GET /ticket/{token}/event.ics` | calendar file of a slot ticket (signed ticket token) | event-tickets-slots-booking | `text/calendar`, no-store private; DTSTART/DTEND UTC, LOCATION = meeting point address |
| `GET /manage/{token}` | the booking and the contact line | event-tickets-manage | Cancel and Change date show only when `cancel_hours` is set and the start is further away than it |
| `GET /manage/{token}?cancel=<signed>` | frees the places | event-tickets-manage | refund per `cancel_refund` |
| `GET /manage/{token}?move=<slot>&t=<signed>` | the target slot id, same entry, open, with room for the party | event-tickets-manage | never changes the price |

Plugin pages are served with a sandbox CSP that blocks forms, so writes are signed confirm links (as unsubscribe); one route, 64-route core limit.

The existing `POST /rsvp`, `POST /quote` and `POST /checkout` bodies get one new member, `slot` (a slot id), required for a scheduled entry (section 5, `slot sale`) and unknown to plain events. Their bodies reject unknown members, so a later part adding a member must not reuse `slot`.

## 7. Builder sources

Manifest `builder_sources` entries; core prefixes `ext.event-tickets.`. With `tickets` that makes 4 of core's 8 sources.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `ext.event-tickets.next` | `next`, items | event-tickets-slots-booking | upcoming times of the page's entry, or of every scheduled entry when the page has none (a home band of next times). Item: `title` is the entry title, `url` the entry url, attrs `starts_at` (ISO 8601 with offset), `date` (local YYYY-MM-DD), `time` (local HH:MM), `left` (places left), `entry_id` (the entry's id, for the Book a time island), `full` ("1" when no place is left, else empty); horizon 14 days, or the single next later time when those are empty |
| `ext.event-tickets.times` | `times`, value, class text | event-tickets-slots-booking | the weekly line of the page's entry, for example "Daily 18:00, Sat also 10:00" |
| `ext.event-tickets.entries` | `entries`, items, param `type` (text, a content type slug) | event-tickets-slots-booking | published entries with a schedule; item `title`, `url`, `image`, `excerpt`, attrs `next` (next time text), `times` (weekly text), `price_from` (lowest ticket price as a formatted number), `currency`. No paging, at most 48 items (the builder cap). List cards and the home band loop over it |

## 8. Widgets

Folders under `plugins/event-tickets/widgets/`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `widgets/book-time` | label **Book a time**, island (`island.js`) | event-tickets-slots-booking | date strip and times from `GET /slots/{entry}`, party size, then the existing checkout |
| `widgets/weekly-times` | label **Weekly times** | event-tickets-slots-booking | prints `ext.event-tickets.times` |
| `widgets/slot-time` | label **Time** | event-tickets-slots-booking | one time of the no-JS list inside Book a time |

## 9. Settings

New `settings_schema` keys. Kits cannot set plugin settings, so there is no kit-specific default.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `review_url` | string, empty or an https:// address, maxLength 300, default empty | event-tickets-manage | review link in the thank-you mail; empty means no link; read in Go by the thank-you mail since event-tickets-slots-booking; the schema key ships with its owner |
| `cancel_hours` | string, 0 to 3 digits, default empty | event-tickets-manage | empty means guests cannot cancel or move online; a number allows it until that many hours before the start, for every booking (slot or plain event) |
| `cancel_refund` | enum `full` or `none`, default `full` | event-tickets-manage | `full` refunds the order total including the plugin's own fee through its provider; `none` frees the places without money back. One site-wide window |
| `slot_window_days` | integer 1 to 366, default 180 | event-tickets-slots | how far ahead times are made and sold |
| `alert_email` | string, empty or an email address, maxLength 254, default empty | event-tickets-slots-admin | where the `min_guests` mail goes; empty means no alert mail, and the slot list still flags the time |
| `contact_line` | string, at most 200 characters, default empty | event-tickets-manage | shown on the manage page |

## 10. Mails

New kinds. The migration extends the kind CHECK of the table named in each row with these names as written. They use the underscore style of the 0.6.0 stored kinds (`waitlist_joined`), so a kind is never written with a hyphen.

`ref_id` is the row the mail is about. `anonymise` deletes `mail_queue` rows by kind and `ref_id`; its kind filter must keep `booking_cancelled` and `booking_moved` beside `confirm` and `refund`, so a queued retry is not removed as an orphan.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `slot_cancelled` | to every guest of a cancelled time: `slots.cancel_reason` and a rebook link | event-tickets-slots-admin | `email_sends`, `ref_id` = `slots.id` |
| `min_guests` | owner alert to `alert_email`, once per slot (`slots.alerted_at`) | event-tickets-slots-admin | `email_sends`, `ref_id` = `slots.id`; `email_hash` is the hash of `alert_email` |
| `booking_cancelled` | guest, after a self-service cancel | event-tickets-manage | `mail_queue`, `ref_id` = `orders.id` |
| `booking_moved` | guest, after a move | event-tickets-manage | `mail_queue`, `ref_id` = `orders.id` |

The existing `confirm`, `reminder` and `thanks` mails (section 2) are sent per slot booking, with the time in the slot's zone (section 5, `slot mails`).

## 11. Entry attributes read

Read through `entities.read`, on any entry; absent means no meeting block.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `attrs.meeting_point` | object | event-tickets-slots-booking | museum: the entrance |
| `attrs.meeting_point.name` | string | event-tickets-slots-booking |  |
| `attrs.meeting_point.address` | string | event-tickets-slots-booking |  |
| `attrs.meeting_point.directions` | string | event-tickets-slots-booking |  |
| `attrs.meeting_point.map_query` | string | event-tickets-slots-booking | map search text, used to build a map link |

## 12. UI words

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `Times` | the word for bookable times in every screen, mail and admin tab; never a kit-specific word | contract | widget labels are in section 8 and the zone line in section 5 |

Widget labels and "times in <city> time" are in sections 8 and 5; they are not separate rows.

## 13. Other uses

Prose only: these paragraphs check that the names above cover two other kinds of site.

### Museum

A museum sells timed entry on one `page` entry, for example its Visit page. One `schedules` row covers the season: `schedules.weekdays` 1 to 7 and `schedules.times` every 15 minutes from 09:00 to 20:45, which is 48 times a day, the maximum. It sets `schedules.capacity` per time, `schedules.closed_dates` for holidays and its own `schedules.time_zone`. Free entry types are ticket types with price 0; `slot_types` limits them to the times that sell them (for example the first Sunday morning of the month), and a time with no `slot_types` rows sells every type. A family ticket uses `ticket_types.seats_each`. The entrance is `attrs.meeting_point`, and a `page` entry carries it (and `attrs.time_zone`) only when its content type defines those fields; the owner adds them to the page type. The page carries `widgets/book-time` and `widgets/weekly-times`. No museum-specific name is needed.

### Conference

A conference sells seats in workshop sessions. Each session entry has one-off times: `slots` rows with `slots.schedule_id` null and their own `slots.capacity`. There is no weekly schedule, so the time zone is the entry's `attrs.time_zone`, else UTC (the time zone rule in section 5). The workshop's ticket types and `GET /slots/{entry}` work as for any entry, and `slot_cancelled` tells attendees when a session is dropped. A session entry may be any content type; it is a scheduled entry and its start date in the `events` row stays null. Ticket sales for the main event stay plain events (`orders.slot_id` null). No conference-specific name is needed.

## 14. Kit-owned names

Not event-tickets names. The tours kit (and its site type and theme) owns these content types; event-tickets never reads them except `attrs.meeting_point` (section 11). The schema files are `kits/tours/contract/tour.json` and `kits/tours/contract/guide.json`; the kit copies them unchanged into its `kit.json`. These paths stay: other parts depend on them. The `tours-kit` part adds a `tours)` allow case for the `contract/` files in rule 1 of `scripts/check-kit.sh` and a `check-contract.sh` equality check like the dealer, directory and jobs kits, and `kit pack` leaves the `contract/` directory out of the kit archive.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `tour` | content type "Tours", url `/tours/{slug}`, archive `/tours` | tours-kit | `TouristTrip`, `provider` from the site organisation, never `Event`; fields `summary`, `body`, `gallery`, `highlights`, `itinerary` (an `ItemList` of `Place` `stops`), `meeting_point`, `price_from`, `languages`, `tourist_type`, `included`, `not_included`, `what_to_bring`, `accessibility`, `guides` |
| `guide` | content type "Guides", url `/guides/{slug}`, archive `/guides` | tours-kit | `Person`; fields `photo`, `role`, `short_bio`, `body`, `languages`, `specialties` |
| `price_from` | object: `price` (number), `price_currency` | tours-kit | an `Offer` object so JSON-LD prints `offers` (a bare number cannot); typed by the owner, and `price_from.price` is the attr to read, not a number attr; the entry field `price_from` is the owner-typed `Offer` object, while the `ext.event-tickets.entries` item attr `price_from` is the formatted lowest-price number; they are two things told apart by place, and this contract is the authority for both |
| `schedule entry` | a `tour` entry gets its `schedules` in the event-tickets admin | tours-kit | |

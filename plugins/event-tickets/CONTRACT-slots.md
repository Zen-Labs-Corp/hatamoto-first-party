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

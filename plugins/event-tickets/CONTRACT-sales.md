# Event-tickets sales contract

Canonical names for the sales release of event-tickets: a sale window per ticket type and company
details on orders with an invoice from Stripe. Later releases may append; never rename or renumber.
A part that adds a shared name adds it here in the same pull request.

Every name here is generic: a sale window and company details serve any event. The Phase/owner
column names the part that ships each item: `contract`, `event-tickets-sales`,
`event-tickets-sales-release`, `conference-kit`.

## 1. Plugin and version

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `name` | `event-tickets` | contract | unchanged; no new plugin |
| `version` | `0.8.0` | event-tickets-sales-release | main is 0.7.4 on 2026-12-25: the timed-slots release took 0.7.x (CONTRACT-slots.md), so this release takes the next minor. If another change ships in plugins/event-tickets before event-tickets-sales starts, that part takes the next minor and the next free migration number and amends this row and `migration`. |
| `migration` | `009_sales.sql` | event-tickets-sales | next free number after 001-008; all columns of this release in this one file; append-only once released |
| `permissions` | unchanged | contract | no new permission (Stripe and PayPal hosts already allowed) |
| `cron` | unchanged | contract | no new cron |

## 2. Existing names (reserved)

Names event-tickets 0.7.4 already uses. A new name never reuses one of them. Section 2 of
CONTRACT-slots.md lists the 0.6.0 names; this table adds what 0.7.x added.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `schedules` | table | 0.7.x |  |
| `slots` | table | 0.7.x |  |
| `slot_types` | table | 0.7.x |  |
| `hold_clients` | table | 0.7.x |  |
| `orders.slot_id` | column | 0.7.x |  |
| `attendees.slot_id` | column | 0.7.x |  |
| `ticket_types.seats_each` | column | 0.7.x |  |
| `GET /slots/{entry}` | public route | 0.7.x |  |
| `GET /ticket/{token}/event.ics` | public route | 0.7.x |  |
| `GET /manage/{token}` | public route | 0.7.x |  |
| `alert_email` | setting | 0.7.x |  |
| `cancel_hours` | setting | 0.7.x |  |
| `cancel_refund` | setting | 0.7.x |  |
| `client_hold_places` | setting | 0.7.x |  |
| `client_holds` | setting | 0.7.x |  |
| `contact_line` | setting | 0.7.x |  |
| `hold_minutes` | setting | 0.7.x |  |
| `network_hold_places` | setting | 0.7.x |  |
| `network_holds` | setting | 0.7.x |  |
| `review_url` | setting | 0.7.x |  |
| `site_holds` | setting | 0.7.x |  |
| `slot_holds` | setting | 0.7.x |  |
| `slot_window_days` | setting | 0.7.x |  |

## 3. Columns

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `ticket_types.sale_starts_at` | timestamptz, null | event-tickets-sales | null = on sale from the start; before it the type shows "On sale from <date>" and cannot be held. Existing types (both window columns null) behave unchanged. |
| `ticket_types.sale_ends_at` | timestamptz, null | event-tickets-sales | null = no end; CHECK `sale_ends_at > sale_starts_at` when both are set |
| `orders.company` | text, null, at most 120 chars | event-tickets-sales | asked only when `invoice_details` is on |
| `orders.company_address` | text, null, at most 300 chars | event-tickets-sales | free text, one or more lines |
| `orders.tax_id` | text, null, at most 40 chars | event-tickets-sales | VAT or other tax number as typed; no format check |

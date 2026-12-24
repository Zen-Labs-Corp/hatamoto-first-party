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

Names event-tickets 0.7.4 already uses. A new name never reuses one of them. CONTRACT-slots.md
sections 2-11 list every name up to 0.7.0; this table adds the names that 0.7.1-0.7.4 and 0.6 added or that sales touches.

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

## 4. Rules

- A type is on sale when `on_sale` is true and now is within [`sale_starts_at`, `sale_ends_at`).
  Every check that reads `on_sale` today (holds, slot holds, free waitlist claims, seat states)
  adds the window in the same SQL condition. Both null = today's behaviour.
- The window is shown in the event's time zone and stored as timestamptz.
- Company details are optional for the buyer even when asked; all three empty = a private order.
- Company details are kept and erased with the order (`retention_months`).

## 5. Setting

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `invoice_details` | boolean, default false, title "Ask for company details" | event-tickets-sales | on: checkout shows company, address and tax ID fields; Stripe makes an invoice |

## 6. Checkout fields

Bare field names, distinct from the column names because columns are qualified.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `company` | `POST /checkout` and `POST /quote` body field | event-tickets-sales | stored as `orders.company` |
| `company_address` | body field of the same two routes | event-tickets-sales | stored as `orders.company_address` |
| `tax_id` | body field of the same two routes | event-tickets-sales | stored as `orders.tax_id` |

## 7. Payments

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `invoice_creation[enabled]` | `true` on the Stripe Checkout session when `invoice_details` is on | event-tickets-sales | mode is `payment` already |
| `customer` | Stripe Customer created with `name` = company, `email`, `address[line1]` = company address; passed instead of `customer_email` when a company is given | event-tickets-sales | |
| `invoice_creation[invoice_data][custom_fields][0]` | name `Tax ID`, value `orders.tax_id` | event-tickets-sales | decision D3: not `tax_id_data`, which needs a tax ID type the form cannot know; Stripe length limits are checked in test mode by event-tickets-sales, which amends this row if a parameter differs |
| `confirmation_company_line` | company, address and tax ID printed on the confirmation mail (all orders with a company; the only record for PayPal orders) | event-tickets-sales | PayPal makes no invoice |

## 8. Builder source item attrs

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `sale_starts_at` | item attr of `ext.event-tickets.tickets`, ISO 8601 with offset, absent when null | event-tickets-sales | |
| `sale_ends_at` | same format as `sale_starts_at` | event-tickets-sales | |
| `sale_state` | `soon`, `on` or `ended` | event-tickets-sales | lets a theme print "On sale from" |

## 9. Range for kits

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `range` | `>=0.8.0 <1.0.0` | conference-kit | decision D1: 0.7.x is the timed-slots release and has no sale window or company columns |

## 10. Decisions

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `D0` | version 0.8.0, migration 009 | contract | main is 0.7.4 with migrations 001-008; replaces the 0.7.0 / 007 alternative |
| `D1` | range `>=0.8.0 <1.0.0` | contract | replaces `>=0.7.0 <1.0.0` |
| `D3` | tax ID as an invoice custom field | contract | company name and address go on a Customer instead |

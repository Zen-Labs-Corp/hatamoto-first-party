# service-booking

Appointments with your team: a service menu, staff hours and rooms, online booking with deposits or a card on file, reminders, gift vouchers and a front desk.

This version (0.1.0) is the setup and the day book: your team, rooms and services, and a day view where you enter phone bookings, block time and add time off. Online booking, payments, gift vouchers, reminders and the front desk come in later versions.

## Use

1. Install the plugin from Admin > Settings > Plugins and grant the permissions it asks for.
2. Open its **Settings** tab and set your time zone and currency.
3. Open **Plugins > Appointments**.

Your team and your services come from pages: a `team-member` page for each person and a `service` page for each service (name, length and from-price live on the page). They appear here when you save the page, once an hour, and when the admin page opens. A person without a page can be added on the Team tab.

- **Team**: set each person's working hours (a break is two spans), add time off, and see what they do. A person can be marked not bookable.
- **Rooms**: the rooms or stations a service can need. A room is booked together with the person.
- **Services**: for each service, which rooms it can use, who does it (with their own length or price if different), the buffer after it, the payment rule (none, deposit, card on file), a no-show fee, whether it can be booked online, and whether it needs a test visit first.
- **Day**: one column per person and per room for one day. Add a phone booking, block time or add time off. Click a booking to see the client and the reference. Click a block or time off to remove it and free the time. A time that is taken is refused, with what is in the way.
- **Status**: counts, and the people and services the plugin knows.

The owner and editor roles can use Day (phone bookings, blocks, time off), Status, and read Team, Rooms and Services. Only the owner can change people, hours, rooms and service rules.

The six booking page paths `/appointments`, `/appointments/details`, `/appointments/confirmed`, `/my-appointment`, `/gift-vouchers` and `/voucher` are reserved now and render nothing until online booking ships, so a site that already has its own page at one of them must move it.

### Menu, team and Book buttons

A theme shows your menu through three sections, called with `section-dispatch` (without the plugin they print only an HTML comment):

- `service_menu` lists the services, grouped by category. Content: `category` (only that category) and `title`.
- `team_grid` lists the team, with photo, role, specialities and days in. Content: `title`.
- `book_button` prints a price and a Book link for one service or person. Content: `service` and `staff` (an entry id or slug) and `label`.

Categories follow their first service in **Order** (lowest first, then the newest published page); services without a category come last, under no heading. A price shows as `68` for one price, `52 to 64` when the page sets a higher `price_to`, and `from 52` when the people who do the service are priced differently; there is no currency code, the theme can add a symbol. Each line also shows the length (`1 h 30`), who does it (their roles, else their names) and the page's price note.

A service that can be booked online has a Book link to `/appointments?service=<id>`. A team member who takes bookings has `Book with <name>` to `/appointments?staff=<id>`; with both, `book_button` links to `/appointments?service=<id>&staff=<id>`. The link opens the appointments page; the booking itself comes in a later version.

Search engines: a service page gets `Service` structured data with an offer, and the home page gets your list of services and a Book action, each only when the site does not print one already. The plugin never sets what kind of business you are.

## Settings

- `stripe_secret_key`: write-only; not used in 0.1.0 (online payments).
- `stripe_webhook_secret`: write-only; not used in 0.1.0 (online payments).
- `contact_email`: used by online booking (booking notices).
- `phone`: used by online booking (client emails and booking pages).
- `address`: used by online booking (client emails).
- `timezone`: the business's time zone; opening hours, the day view and every appointment time use it.
- `currency`: the currency of prices and bookings.
- `slot_step_minutes`: used by online booking (start times offered).
- `horizon_days`: used by online booking (how far ahead).
- `min_notice_minutes`: used by online booking.
- `hold_minutes`: used by online booking (how long a chosen time is kept).
- `cancel_window_hours`: used by online booking and the front desk.
- `reminder_hours`: used by reminders (a later version).
- `deposit_percent_default`: the deposit shown on a service that takes one and sets no amount; applied by online payments.
- `anyone_rule`: used by online booking; `first_free` is the only rule.
- `test_lead_hours`: shown as the default on each service; applied by online booking.
- `test_valid_days`: shown as the default on each service; applied by online booking.
- `voucher_validity_months`: used by gift vouchers.
- `voucher_amounts`: used by gift vouchers.
- `voucher_min`: used by gift vouchers.
- `voucher_max`: used by gift vouchers.
- `voucher_prefix`: used by gift vouchers.
- `retention_client_months`: used by the retention job (a later version).
- `retention_test_months`: used by the retention job (a later version).
- `retention_voucher_years`: used by the retention job (a later version).

## Permissions

- `entities.read`: reads your `service` and `team-member` pages to build the menu and the team.
- `db`: keeps bookings, staff hours, time off, rooms, service rules and clients in the plugin's own tables.
- `settings`: reads its own settings.
- `log`: writes errors to the host log, with page ids only, never names or contact details.
- `mail.send`: booking and voucher emails and owner notices. Not used in 0.1.0.
- `http.fetch`: reaches `api.stripe.com` only, for deposits, saved cards and vouchers. Not used in 0.1.0.
- `data.seal`: keeps client notes and test results encrypted at rest. Not used in 0.1.0.

It also reads the `stripe-signature` request header, for the payment webhook of a later version. Nothing else: no other host, no other header, no site scripts.

## Data kept

Bookings keep the contact details the person at the desk types in. Staff names, hours and services come from your own pages and are not client data.

| Field | Why | Kept |
|---|---|---|
| Client name | to know who is coming | `retention_client_months` (24) after the last visit |
| Client email | to confirm and remind, and to find a returning client | same as the client name |
| Client phone | to call back about a booking | same as the client name |
| Marketing opt-in | stored, off by default; set by online booking in a later version | same as the client name |
| Booking history | to show past visits and prevent double booking | same as the client name |
| No-show count | to tell the desk about repeated no-shows | same as the client name |
| Notes and test records | sealed; a later version | while the client is active, then `retention_test_months` (24) |
| Staff email | entered by the owner for owner notices | while the person is on the team |
| Audit rows of desk actions | actor role and action only, no names; written by later versions | `retention_client_months` after the booking |
| Voucher buyer and recipient names, emails, message | later version | `retention_voucher_years` (6) after expiry, for accounting |
| Stripe ids | later version; never card data | as the booking |

The retention job ships in a later version; until then nothing is deleted automatically.

## Limits

- The grid is 5 minutes. Lengths and buffers are multiples of 5.
- A block lies within one day; time off is whole days, up to 31 per entry. To change time off, delete it and add it again.
- Time off or a block is refused when a booking, block or time off is in the way: delete the block first.
- Phone bookings outside working hours are allowed; the day view shows the hours.
- A phone booking cannot be moved or cancelled yet; that comes with the front desk in a later version.
- "Anyone" assignment will pick the first free person in team order (`anyone_rule` `first_free`).
- The day view shows one day at a time; there is no week view and no dragging.
- The Status tab lists up to 200 people and 200 services.
- The admin page runs in a frame that cannot download or print.
- The menu and the team grid list up to 100 services and 100 people; the home page's service list has up to 50.
- The menu and the grid read your published pages and are refreshed at most every 15 seconds, then kept with the page (5 minutes by default). A page you just saved shows its Book link after the plugin has copied it (within a minute, or when the admin page opens). Changes made only in Appointments (per-person prices, who does what, online booking on or off) reach a cached page after the page cache time.
- Pages of every language are listed, so a site with translated service pages shows each service once per language.
- The menu shows no next free time.

## Build

From the repository root: `scripts/build-plugin.sh plugins/service-booking`.

The tests that use a real database are skipped unless `SBK_TEST_DATABASE_URL` is set. Point it at a throwaway PostgreSQL with a role that is neither superuser nor allowed to create roles and may create schemas, for example `host=/tmp/pg port=5432 user=sbk_t dbname=postgres`. Each test creates its own schema and drops it afterwards; the role is refused if it is a superuser. Run them from `plugins/service-booking` with `go test -count=1 -v -run 'Race|PG' .`.

## License

Apache-2.0.

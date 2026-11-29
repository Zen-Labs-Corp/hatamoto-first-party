# stay-booking

Direct booking for small hotels: availability, rate plans, extras, Stripe payments, manage-booking links, iCal sync and online check-in with a registration card.

This release has the data and API layer (rooms, units, rates, availability, prices and short holds) and the guest booking flow on top of it: search, rooms and rates, guest details, payment on Stripe, confirmation emails, a calendar file, and a page where the guest cancels or asks the hotel. Calendar sync and online check-in arrive in later releases. The shared names those parts agree on are in [CONTRACT.md](CONTRACT.md).

## Use

1. Install the plugin from Admin > Settings > Plugins and grant the permissions it asks for.
2. Rooms come from your `room` entries (for example *Casa Albero double*): the plugin copies each published entry's name, maximum adults, maximum children and size into its own room types, when the entry changes and once an hour. A new or newly published room appears within the hour. An entry that is unpublished or deleted stops being offered; its history is kept.
3. Units (the real rooms behind a room type), rate plans, seasons, prices, restrictions and fees are stored in the plugin's database. Editing them from the admin comes in a later release; the admin page only shows counts.
4. Open the plugin's **Settings** tab to set the currency, taxes and hold time, and paste your Stripe keys (below).
5. **Guest journey.** The booking pages are `stay-page` pages of your site: `/book` (search, then rooms and rates), `/book/details` and `/book/confirmed` (child pages under `book`) and `/my-booking`. The plugin fills the block that carries the `stay-booking` anchor on each of them. The guest searches, picks a room and a rate, enters name, email and arrival time, and pays on Stripe's own page (or chooses to pay at the hotel when you allow it). The room is held while the guest pays. After payment the guest sees a confirmation, gets an email with a link to a calendar file and to the manage page, and can cancel there.
6. **Offers.** A button that links to `/book?rate=<rate_code>` opens the booking page with that rate plan preselected and the offer shown.
7. **Stripe setup.** Create a webhook endpoint in your Stripe dashboard with the URL `https://<your site>/p/stay-booking/stripe/webhook` and these events: `checkout.session.completed`, `checkout.session.expired`, `checkout.session.async_payment_succeeded` and `checkout.session.async_payment_failed`. Paste the signing secret (`whsec_`) and a secret or restricted key (`sk_` or `rk_`) into the plugin's settings. Until both are set the booking pages show that online booking opens soon. The site address must be set so the plugin knows where to send guests back from Stripe.
8. **Template helpers.** `plugin_stay_booking_from_price <room entry id>` prints "from EUR 139", the lowest nightly price with tax. `plugin_stay_booking_search_date <days>` prints today plus that many days for a search form. The plugin also adds hotel and room structured data (JSON-LD) to the home page and the room entries.

## Settings

- **Hotel name**: shown on booking confirmations. Empty uses the site name. Up to 120 characters.
- **Currency**: three-letter code, default `EUR`.
- **Check-in from** and **Check-out by**: 24-hour times, default `15:00` and `11:00`.
- **Room tax (percent)**: whole percent, 0 to 100, default 0 (no tax line).
- **Prices include tax**: default on. Off means the tax is added on top of the prices you enter.
- **City tax per person and night (cents)**: default 0 (none), up to 100000.
- **City tax: maximum nights**: default 7, 1 to 365.
- **City tax is collected**: `hotel` (default, the guest pays on arrival) or `online` (charged with the stay).
- **Children are free under age**: default 4, 0 to 17.
- **Hold time (minutes)**: how long a room stays reserved while a guest completes the booking, default 30, 5 to 120.
- **Keep bookings for (days)**: default 1095, 365 to 3650.
- **Allow pay at hotel**: default off. Lets a rate plan use the pay at hotel payment mode.
- **Most unpaid held bookings** (`max_unpaid_holds`): how many online bookings may hold a room without being paid or confirmed, all guests together. Default 0, which means three times the number of active units; up to 1000. Past the limit a guest is told to try again later. This stops a script from holding every room.
- **Pay at hotel bookings per email and day** (`max_pay_at_hotel_per_email`): default 3, 1 to 50. Pay at hotel confirms a booking and sends a mail to the address typed, with no payment to prove it, so one address can confirm only this many in 24 hours.
- **Stripe secret key** and **Stripe webhook signing secret**: write-only, stored and never shown. Both are needed for online booking.
- **Contact email**: receives booking notices and is printed in guest emails. Empty sends no notices.
- **Phone** and **Address**: printed in guest emails and on the booking pages.
- **Time zone**: IANA name such as `Europe/Rome`, default `UTC`. It sets today's date and the cancellation deadline.

A value out of range falls back to its default.

The form on the rates page carries a single-use token: a booking form can be sent once, and the used tokens are kept in the plugin's own table until they would have expired anyway (one hour).

## Permissions

- `entities.read`: reads your `room` entries (name, maximum adults, maximum children, size) to build the room types.
- `db`: keeps room types, units, closed dates, rates, seasons, prices, restrictions, fees, holds, nights, bookings, payments and the mail queue in the plugin's own database schema.
- `settings`: reads the settings above. The Stripe keys are used only to call Stripe and are never logged.
- `http.fetch`: talks to Stripe (`api.stripe.com`, the only outside host) to open Checkout sessions, read their state and send refunds. The Stripe key goes only in the request header; Stripe's answers are never logged.
- `mail.send`: sends the booking confirmation, cancellation and refund emails to guests and the booking notices to your contact email. Each message goes to one address; a failed send is retried later and never sent twice.
- `log`: writes a short warning when a room copy or the hourly upkeep fails (the step and the error code, or a room entry id); it never logs a guest's personal data.

Nothing else: no other outside hosts, no scripts added to your pages.

## Data kept

All of it lives in the plugin's own database:

- **Room types**, copied from your room entries (id, name, capacity, size, whether it is offered).
- **Units, closed dates, rate plans, seasons, prices, restrictions and fees** that you define.
- **Holds**: a random 10-character code, the unit, the dates, the number of adults, the children's ages, the price quoted and when the hold ends. A hold has no name, email address or other personal data. Holds and their nights are deleted once they lapse: the hourly upkeep removes them, and a new hold on the same dates takes over a lapsed one at once.
- **Nights**: one row per held or sold unit and night.
- **Bookings**: the booking code and a private link secret; the stay (room type, unit, rate plan, dates, adults, children); the guest's **name, email address, phone number and arrival time**; whether the guest agreed to marketing mail (opt-in) and when the terms were accepted; the price lines, total, amount paid, amount refunded and the cancellation deadline; the site address at the time of booking; notes and the status. A held booking has no guest data until the guest submits the details form.
- **Payments**: per Stripe Checkout session, only Stripe's ids (`cs_`, `pi_`, `re_`), the Checkout page address, the amount and currency and the status. **No card data** is ever received, stored or logged: the guest pays on Stripe's page.
- **Webhook events**: the Stripe event ids already handled, with the outcome, so a repeated delivery changes nothing.
- **Mail queue**: the kind of each message and the booking it belongs to, until it is sent. The text of a guest's "Ask us" message is kept there until it is sent.
- **Retention**: a booking and its guest, payment and mail rows are deleted **Keep bookings for (days)** after check-out (`retention_booking_days`, 1095 days, three years, by default; 365 to 3650). A held booking that is not paid in time is ended and its room released by the upkeep; its record is erased with the others, on the same date rule. The hourly upkeep does the erasing, in small batches.

## Limits

- A stay is at most 30 nights.
- The database pool is 2 connections, and a hold is one statement: when several guests ask for the last room at the same moment, exactly one gets it and the others are told it is sold out. A hold never keeps part of a stay.
- A hold ends after the hold time. A lapsed hold never blocks another guest.
- **Season rule**: a night is priced by the season that covers it and belongs to the rate plan (or to every plan). Covering seasons are tried in order: the highest priority, then the narrowest date range, then the lowest id. The first one with a price for the room type and number of adults is used. A night that no covering season can price uses the base price.
- **Extra adult rule**: the price for exactly the number of adults is used. If there is none, the price for the nearest lower number of adults is taken, plus the rate plan's extra adult amount for each missing adult. No price at all means the stay cannot be sold.
- Children under the free age pay no supplement and no city tax. Older children pay the rate plan's child supplement per night and count for city tax.
- **Tax rounding rule**: half up per line, then summed. The lines are the room subtotal (nights and child supplements) and each taxable fee. With tax added on top, tax = (net x percent + 50) / 100; with tax included in the price, tax = (gross x percent + (100 + percent) / 2) / (100 + percent), in whole cents. City tax is never taxed.
- City tax is charged per paying person and night, for at most **City tax: maximum nights** nights.
- Amounts are whole cents; there are no fractions of a cent anywhere. One currency per site.
- Fees are per stay, per night or per person and night; persons are adults plus children.
- A stay cannot be sold when: the dates are not valid, the party is over the room's capacity, a closed date overlaps, the arrival or departure day is closed, the minimum stay is not met, no unit is free or there is no price.
- **Translated rooms**: each language row of a room entry is copied as its own room type. This is a known limit; a site with several languages should keep its room entries in one language for now.
- A stay cannot start more than one day in the past or more than two years ahead.
- At most 60 free units of a room type are considered for one stay.
- **One extra click to Stripe**: after the guest submits the details the pay step shows a link to Stripe's page.
- **No reply-to**: the platform's mail has no reply-to, so guest emails print the hotel's contact address and ask the guest to write to it.
- **English only**: the booking pages and emails are in English. Pages keep the paths the contract names (`/book`, `/book/details`, `/book/confirmed`, `/my-booking`), also on sites with other languages.
- **Page cache**: the from price, the search form's default dates and the structured data come from pages the site may cache, so they can be stale for a while. Availability on the booking pages is read for each guest.
- **Child ages**: a search asks for a number of children, not their ages; every child counts as at the free age for pricing, and the real ages are not asked.
- Cancellation: a refundable booking cancels with a refund up to and including its deadline day (hotel time zone); after that the guest can only ask the hotel. A non-refundable booking cancels until the check-in day with no refund. A booking paid at the hotel cancels with no payment movement.

## Build

From the repository root: `scripts/build-plugin.sh plugins/stay-booking`.

The tests that use a real database are skipped unless `STAY_TEST_DATABASE_URL` is set. Point it at a throwaway PostgreSQL with a role that is neither superuser nor allowed to create roles and may create schemas, for example `host=/tmp/pg port=5432 user=stay_t dbname=postgres`. Each test creates its own schema and drops it afterwards; the role is refused if it is a superuser. Run them from `plugins/stay-booking` with `go test -count=1 -v -run 'Race|PG' .`.

## License

Apache-2.0.

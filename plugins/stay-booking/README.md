# stay-booking

Direct booking for small hotels: availability, rate plans, extras, Stripe payments, manage-booking links, iCal sync and online check-in with a registration card.

This first release is the data and API layer: rooms, units, rates, availability, prices and short holds that keep a room while a guest decides. Booking pages, payments, emails, calendar sync and check-in arrive in later releases. The shared names those parts agree on are in [CONTRACT.md](CONTRACT.md).

## Use

1. Install the plugin from Admin > Settings > Plugins and grant the permissions it asks for.
2. Rooms come from your `room` entries (for example *Casa Albero double*): the plugin copies each published entry's name, maximum adults, maximum children and size into its own room types, when the entry changes and once an hour. A new or newly published room appears within the hour. An entry that is unpublished or deleted stops being offered; its history is kept.
3. Units (the real rooms behind a room type), rate plans, seasons, prices, restrictions and fees are stored in the plugin's database. Editing them from the admin comes in a later release; this release has no guest pages and the admin page only shows counts.
4. Open the plugin's **Settings** tab to set the currency, taxes and hold time.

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
- **Stripe secret key** and **Stripe webhook signing secret**: write-only, stored and never shown. They are used from a later release.

- **Contact email**: receives booking notices and is printed in guest emails. Empty sends no notices.
- **Phone** and **Address**: printed in guest emails and on the booking pages.
- **Time zone**: IANA name such as `Europe/Rome`, default `UTC`. It sets today's date and the cancellation deadline.

A value out of range falls back to its default.

## Permissions

- `entities.read`: reads your `room` entries (name, maximum adults, maximum children, size) to build the room types.
- `db`: keeps room types, units, closed dates, rates, seasons, prices, restrictions, fees, holds and nights in the plugin's own database schema.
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

This release stores no guest personal data. When bookings arrive in a later release, guest details are kept for **Keep bookings for (days)** (1095 days, three years, by default) and then erased.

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

## Build

From the repository root: `scripts/build-plugin.sh plugins/stay-booking`.

The tests that use a real database are skipped unless `STAY_TEST_DATABASE_URL` is set. Point it at a throwaway PostgreSQL with a role that is neither superuser nor allowed to create roles and may create schemas, for example `host=/tmp/pg port=5432 user=stay_t dbname=postgres`. Each test creates its own schema and drops it afterwards; the role is refused if it is a superuser. Run them from `plugins/stay-booking` with `go test -count=1 -v -run 'Race|PG' .`.

## License

Apache-2.0.

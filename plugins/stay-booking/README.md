# stay-booking

Direct booking for small hotels and holiday homes: availability, rate plans, extras, Stripe payments, manage-booking links, iCal sync and online check-in with a registration card.

This release has the data and API layer (rooms, units, rates, availability, prices and short holds) and the guest booking flow on top of it: search, rooms and rates, guest details, payment on Stripe, confirmation emails, a calendar file, and a page where the guest cancels or asks the hotel. The admin page and the calendar sync (iCal) are in this release too. Online check-in with a registration card is part of it too. The shared names those parts agree on are in [CONTRACT.md](CONTRACT.md).

## Updating to 0.3.0

Updating to 0.3.0 asks for your confirmation and clears the plugin's grants on every site, because it reads two new calendar hosts; re-grant the plugin after updating. Hotel sites get the calendar feed alert emails (a feed that keeps failing, and the feed working again) and a filter that ignores our own export when a channel reads it back; on rooms the filter goes by UID only, so a channel booking is never dropped for having the same dates as one of ours. The echo filter never removes or changes an event already stored; events leave only when the channel drops them from its calendar. Everything else behaves as before.

## Use

1. Install the plugin from Admin > Settings > Plugins and grant the permissions it asks for.
2. Rooms come from your `room` entries (for example *Casa Albero double*): the plugin copies each published entry's name, maximum adults, maximum children and size into its own room types, when the entry is created, published or changed and once an hour. A room created or published in the admin or through the API appears at once; a room created with the CLI or a kit appears on the next booking page view (checked at most every 10 minutes), and at the latest within the hour. An entry that is unpublished or deleted stops being offered; its history is kept.
3. Units (the real rooms behind a room type), rate plans, seasons, prices, restrictions and fees are stored in the plugin's database. You edit them on the admin page (step 4). Room types and their descriptions stay in Content > Rooms.
4. **Admin page.** Open Plugins > Stay booking. It has one page with tabs:
   - **Today**: arrivals, departures and guests in house, with *Mark arrived* and *Mark departed*, the day's occupancy, a warning row when a channel booking clashes with another booking, and **+ Phone booking**. An arrival from a channel shows the channel's name and "at OTA", never a guest.
   - **Calendar**: 14 days at a time, one row per room, with earlier, today and later buttons. Blue bars are direct and phone bookings, purple bars come from a channel, hatched bars are blocked nights, a faded bar is a room held while a guest pays and **!** marks a clash. Click a bar to open the booking, or click or press Enter on an empty night to start a phone booking or block dates. Esc closes a form. A **Block dates** button opens the block form without picking a night.
   - **Bookings**: search by reference, name or email, filter by status, source and arrival dates, open a booking to read it, add staff notes, move it to another room of the same type, cancel it or refund it. **Print registration card** opens the card on the Check-in tab (see step 11).
   - **Phone booking** and **Block dates** (from Today or the Calendar): a phone booking takes the room the same way the website does, so it can never double-book; you pick *Paid at the desk* or *Pay at hotel*. Blocking a room, a room type or the whole hotel is refused, with the bookings in the way listed, when guests already hold nights in the range.
   - **Rooms and rates** (owner only): the units behind each room type (room numbers are unique across the hotel), rate plans (payment mode, deposit percent, child supplement, extra adult, free cancellation days or non-refundable), seasons, prices by number of adults, restrictions (minimum stay, no arrival, no departure) and fees. Each row has Save and Delete; a row that nights, bookings or holds still use is not deleted.
   - **Extras** (owner only): breakfast, parking and the like, priced per stay, per night, per guest or per guest per night, with an optional cap per night.
   - **Channels** (owner only) and **Emails** (owner only): see below.
   - **Check-in**: the arrivals of a day with their check-in status, the registration card, and for owners the register export (steps 10 and 11).

   **Roles.** The owner sees every tab. An editor (front desk) sees Today, Calendar, Bookings and Check-in, can take phone bookings, block dates, add notes, move rooms and mark arrivals and departures. Rooms and rates, Extras, Channels, Emails, refunds, cancelling a booking and the bookings CSV are owner only: the tabs are hidden for editors and the routes refuse them.
   - **Refunds** follow the booking's rate plan: *Refund* cancels and returns the money when the free cancellation period allows it, and says so when it does not; *Cancel booking* cancels without a refund (a booking paid at the desk is refunded there). Both ask for a second click.
   - **Emails** (confirmation, cancellation, pre-arrival): the subject and the opening lines can be changed, with the placeholders `{guest} {room} {check_in} {check_out} {code} {link}`. The booking details, prices and links are always added. *Reset to default* goes back to the shipped text. The pre-arrival text is sent by online check-in; in it `{link}` is the online check-in link (in the other two it is the manage link).
5. Open the plugin's **Settings** tab to set the currency, taxes and hold time, and paste your Stripe keys (below).
6. **Guest journey.** The booking pages are `stay-page` pages of your site: `/book` (search, then rooms and rates), `/book/details` and `/book/confirmed` (child pages under `book`) and `/my-booking`. The plugin fills the block that carries the `stay-booking` anchor on each of them. The guest searches, picks a room and a rate, enters name, email and arrival time, and pays on Stripe's own page (or chooses to pay at the hotel when you allow it). The room is held while the guest pays. After payment the guest sees a confirmation, gets an email with a link to a calendar file and to the manage page, and can cancel there.
   **Whole homes.** A home's `/book?room=<home>` page shows a two-month calendar. The guest picks the arrival day, then the departure day; days that are taken, closed or that cannot start a stay are marked and cannot be chosen. It is plain HTML with no script: each month is a radio group, and the arrow keys move between days in the order of the group (not by week). Only two months are shown, so a guest who books further ahead uses the date form below the calendar. With a deposit plan the guest pays the deposit now and the balance later: the confirmation says "Balance due by <date>", and the manage page has a **Pay balance** button that opens Stripe. An arrival inside the plan's balance window is paid in full at once ("Pay in full now (arrival within N days)"). The amounts come from the booking, never from the page.
   **Balance emails.** The guest gets a balance email when the booking is confirmed, reminders 7 days and 1 day before the due date (none once it is paid), and a receipt when the balance arrives. You get one email when a balance is still unpaid after its due date. Nothing is cancelled for you. All of them can be reworded on the Emails tab.
   **Balance due.** The Calendar tab shows "Balance due: 3 bookings, EUR 1,240.00" above the grid when something is owed; it opens the Bookings tab filtered by **Balance due** (confirmed or arrived bookings with an unpaid balance). The CSV export follows the same filter.
7. **Offers.** A button that links to `/book?rate=<rate_code>` opens the booking page with that rate plan preselected and the offer shown.
8. **Stripe setup.** Create a webhook endpoint in your Stripe dashboard with the URL `https://<your site>/p/stay-booking/stripe/webhook` and these events: `checkout.session.completed`, `checkout.session.expired`, `checkout.session.async_payment_succeeded` and `checkout.session.async_payment_failed`. Paste the signing secret (`whsec_`) and a secret or restricted key (`sk_` or `rk_`) into the plugin's settings. Without both keys the booking pages take pay at hotel bookings only: they offer the rate plans whose payment mode is pay at hotel when **Allow pay at hotel** is on, hide card plans, and show that online booking opens soon only when no plan can be booked. The site address must be set so the plugin knows where to send guests back from Stripe.
9. **Template helpers.** Themes show a room's price with the `room_from_price` section: `{{template "section-dispatch" dict "Type" "room_from_price" "Content" (dict "room" <room entry id or room path>)}}` prints "from EUR 139", the lowest nightly price with tax over the next 365 days (the room structured data offer uses the same window), and nothing when there is none or the plugin is not installed. The same value is the func `plugin_stay_booking_from_price <room entry id or room path>`. `plugin_stay_booking_search_date <days>` prints today plus that many days for a search form. The plugin also adds hotel and room structured data (JSON-LD) to the home page and the room entries.
10. **Check-in.** Create two more `stay-page` pages for it: `/check-in` and `/check-in/done` (a child page under `check-in`), each with the `stay-booking` anchor, like the booking pages. When a registration form is chosen, the guest gets an email a few days before arrival with a link to the check-in page; the guest reaches check-in through that email link, which is also on the booking confirmation and manage pages. Step by step the guest gives arrival time, car number plate and requests, then each guest's details, then signs by typing their name. Afterwards the guest sees a page with a QR code and your arrival notes. Document numbers and addresses are encrypted when they are saved (`data.seal`) and the plugin keeps no readable copy. The country presets list the fields a local guest register usually asks for; check local rules, they change and differ by municipality.
11. **At the desk.** The admin page lists the arrivals of a day with their check-in status, and the arrivals and the booking details have **Copy check-in link** and **Open** for the guest's online check-in link (**Open** shows the link to paste into a new browser tab, because the sandboxed admin page cannot open one). It opens a **registration card** per booking. Document numbers are masked on the card (`•••••4821`); **Show full numbers** reads the booking's details once for the screen and is logged with the booking id and your role, never the values. Owners and editors can open the card. **Printable card** shows the card in a print layout on the admin page. The sandboxed admin page cannot open a print dialog, so print it from the browser menu (Ctrl+P or ⌘P); the admin menu around the card prints too. Owners can also export a day's arrivals for a country's register: **Show register** puts the CSV in a box to copy into a spreadsheet or a `.csv` file, because the sandboxed admin page cannot download a file or open a new tab.  Each export is logged with the preset, the date and the number of bookings, never the values. A phone number that starts with `+` is exported as `'+34...` so a spreadsheet does not read it as a formula.

### House guide (whole homes)

- **Stay info tab.** Each whole home has a **Stay info** tab with the address, the arrival window, directions, the door code and the wifi name and password. The door code and the wifi password are sealed when saved and never shown again.
- **Guest page.** The stay link opens `/my-stay`. The private details show from **Arrival details shown (days before)** (`guide_days_before`, default 7) before check-in until the day after check-out; outside that window the page says when they will appear.
- **One email.** A confirmed booking of a home gets one pre-arrival email that has the stay link and, when online check-in is on, the check-in link. The check-in email is not sent a second time.

### Channels (iCal)

Each room type can read the calendars of Booking.com, Airbnb, Expedia, Vrbo, Google, Outlook and iCloud and offers one calendar of its own.

- **Import.** On the Channels tab, paste a channel's calendar address under the room type and press Save. The plugin reads it every 15 minutes (or press *Sync now*), and the nights it shows are taken from your availability. An address is never shown again after you save it: you see the host and the last four characters. When a read fails the tab says why and the last good data stays.
- **Clashes.** The sync is not instant, so a guest can book a night on the website while a channel books it too. Today then shows a warning row naming both bookings; the Calendar marks them with **!**. Nothing is cancelled for you. When a channel stay lands on nights booked or held here, you get one email naming the room, the nights and the booking codes (needs the contact email).
- **Export.** Each room type has a calendar address you paste into a channel's "import calendar" setting. It lists the nights taken by your own bookings, holds and blocked nights, never imported channel events (so channels do not feed each other), and no guest names. A night is listed only when **every** active unit of the room type is taken, so the channel never closes a room type that still has a free room. *New link* makes a new address and the old one stops working at once; the new address is shown once.
- **Echoes.** A channel event with the same dates as a run of nights in your own export is treated as our calendar coming back and is ignored.
- **Fresh read.** Before a hold on a home, feeds older than 5 minutes are read again. A feed that fails keeps its stored data. While another visitor's request is reading a home's calendars (a few seconds), a hold on that home asks the guest to try again in a moment instead of holding on the stored nights.
- **Broken feed.** The contact email gets one message when a feed fails 3 reads in a row and one when it works again.
- **Not a channel manager.** The plugin does not send prices or availability to a channel. The export link needs your site address (the page that carries the booking form), which the Channels tab reads from the `/book` page.

## Settings

- **Arrival details shown (days before)** (`guide_days_before`): default 7, 0 to 30. From this many days before check-in a whole-home guest sees the address, door code and wifi on the stay page.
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
- **Most unpaid held bookings** (`max_unpaid_holds`): how many online bookings may hold a room without being paid or confirmed. Default 0, which means three times the active units of each room type or home, counted for that room type only; a number is the limit for all guests together; up to 1000. Past the limit a guest is told to try again later. This stops a script from holding every room, and a script holding one home does not stop bookings of another.
- **Pay at hotel bookings per email and day** (`max_pay_at_hotel_per_email`): default 3, 1 to 50. Pay at hotel confirms a booking and sends a mail to the address typed, with no payment to prove it, so one address can confirm only this many in 24 hours. Without Stripe keys this cap is the only abuse control on the booking pages, so keep it low.
- **Stripe secret key** and **Stripe webhook signing secret**: write-only, stored and never shown. Both are needed for online booking.
- **Contact email**: receives booking notices and is printed in guest emails. Empty sends no notices.
- **Phone** and **Address**: printed in guest emails and on the booking pages.
- **Time zone**: IANA name such as `Europe/Rome`, default `UTC`. It sets today's date and the cancellation deadline.

- **Registration form** (`checkin_preset`): `off` (default, no check-in and no email), `basic` (name, nationality, birth date), `es`, `it`, `pt` or `de` (the fields the local guest register asks for).
- **Send the check-in link (days before arrival)** (`checkin_days_before`): default 3, 0 to 30. The email is sent only when a registration form other than `off` is chosen; 0 sends no email.
- **Keep ID details for (days)** (`retention_id_days`): default 30, 1 to 1825, counted from check-out.
- **Arrival notes** (`arrival_notes`): plain text shown after check-in (door code instructions, parking), one note per line, up to 1000 characters.
- **Germany: foreign guests only** (`de_foreign_only`): default on. German nationals skip the extra fields.

A value out of range falls back to its default.

The form on the rates page carries a single-use token: a booking form can be sent once, and the used tokens are kept in the plugin's own table until they would have expired anyway (one hour).

## Permissions

- `entities.read`: reads your `room` entries (name, maximum adults, maximum children, size) to build the room types.
- `db`: keeps room types, units, closed dates, rates, seasons, prices, restrictions, fees, holds, nights, bookings, payments and the mail queue in the plugin's own database schema.
- `settings`: reads the settings above. The Stripe keys are used only to call Stripe and are never logged.
- `http.fetch`: talks to Stripe (`api.stripe.com`) to open Checkout sessions, read their state and send refunds, and reads the calendar addresses you paste on the Channels tab, only on these hosts: `*.booking.com`, `*.airbnb.com`, `*.expedia.com`, `*.vrbo.com`, `calendar.google.com`, `outlook.office365.com` and `*.icloud.com`. The Stripe key goes only in the request header; Stripe's and the channels' answers are never logged.
- `mail.send`: sends the booking confirmation, cancellation and refund emails to guests and the booking notices to your contact email. Each message goes to one address; a failed send is retried later and never sent twice.
- `log`: writes a short warning when a room copy or the hourly upkeep fails (the step and the error code, or a room entry id); it never logs a guest's personal data.
- `data.seal`: encrypts guests' ID details with the site's secret key, so only this plugin can read them back.

Nothing else: no other outside hosts (a calendar address on another host is refused), no scripts added to your pages.

## Data kept

All of it lives in the plugin's own database:

- **Room types**, copied from your room entries (id, name, capacity, size, whether it is offered).
- **Units, closed dates, rate plans, seasons, prices, restrictions and fees** that you define.
- **Holds**: a random 10-character code, the unit, the dates, the number of adults, the children's ages, the price quoted and when the hold ends. A hold has no name, email address or other personal data. Holds and their nights are deleted once they lapse: the hourly upkeep removes them, and a new hold on the same dates takes over a lapsed one at once.
- **Nights**: one row per held or sold unit and night.
- **Bookings**: the booking code and a private link secret; the stay (room type, unit, rate plan, dates, adults, children); the guest's **name, email address, phone number and arrival time**; whether the guest agreed to marketing mail (opt-in) and when the terms were accepted; the price lines, total, amount paid, amount refunded and the cancellation deadline; the site address at the time of booking; notes and the status. A held booking has no guest data until the guest submits the details form.
- **Payments**: per Stripe Checkout session, only Stripe's ids (`cs_`, `pi_`, `re_`), the Checkout page address, the amount and currency and the status. **No card data** is ever received, stored or logged: the guest pays on Stripe's page.
- **Webhook events**: the Stripe event ids already handled, with the outcome, so a repeated delivery changes nothing.
- **Calendar feeds**: the address of each channel calendar you paste. It is a secret: it is never shown again and no route returns it; the Channels tab shows only the host and the last four characters. Removing a feed deletes it.
- **Export links**: for each room type, a SHA-256 fingerprint of the current export link and when it was made. The link itself is not kept, so it is shown once.
- **Imported events and their nights** from the channel calendars (dates and the channel only, no guest data), until the event leaves the calendar, and the **clashes** found between them and your own bookings, until the clash ends.
- **Stay info**: per whole home the address, arrival window, directions and notes, and the sealed door code and wifi password. They are kept until you clear them or the room type goes.
- **Staff notes** on a booking (the note, the user who wrote it and when). They are erased with the booking.
- **Email texts**: the subject and opening text you save for the confirmation, cancellation and pre-arrival emails.
- **Check-in**: per booking the status, arrival time, car number plate, requests, the typed signature and its time; per guest the name, nationality and birth date, and the encrypted document and address details with a masked hint (the last characters). Nothing else.
- **Mail queue**: the kind of each message and the booking it belongs to, until it is sent. The text of a guest's "Ask us" message is kept there until it is sent.
- **ID retention**: **Keep ID details for (days)** after check-out the upkeep clears each guest's details and the signature; the check-in status stays. Details of a booking that no longer exists are deleted too.
- **Retention**: a booking and its guest, payment and mail rows are deleted **Keep bookings for (days)** after check-out (`retention_booking_days`, 1095 days, three years, by default; 365 to 3650). A held booking that is not paid in time is ended and its room released by the upkeep; its record is erased with the others, on the same date rule. The hourly upkeep does the erasing, in small batches.

## Limits

- **Feed reads**: at most 2 seconds per hold, and at most two holds read feeds at the same time; the others use the stored calendar. Holidu and Hipcamp are not supported, because they give no public calendar export address.
- A stay is at most 30 nights for rooms and 90 for whole homes (setting **Longest stay**).
- **Turnover and changeover** (whole homes): a home's **Turnover nights** keep that many nights free between two stays, and arrival and departure weekdays on a restriction limit which days a stay can start and end. Stays imported from a channel calendar count for turnover but are never refused, and moving a booking in the admin is not checked against these rules. A phone booking may override them after a warning.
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
- **Export rule**: a night is in the export only when every active unit of the room type is taken by a booking, a hold or a block of your own, from yesterday up to a year ahead.
- **Clash window**: the sync runs every 15 minutes, so a night can be sold twice inside that window. Today warns about clashes from today on.
- **Calendar**: at most 62 days at a time (the page asks for 14); many rooms are shown in pages, with *More rooms*.
- **Bookings CSV**: at most 10000 rows and 700 KiB; narrow the dates or the status when it is refused.
- **Check-in languages and scans**: the check-in pages are in English; no document photo is taken or stored. The document number is required; only when the encrypted storage is unavailable is it left out, and the guest is told to show it at the desk.
- **No filing**: we do not file with authorities. The owner files, using the card or the CSV export.
- **Check-in QR**: the QR code on the done page is an image served by `/qr/<token>`; it opens the guest's done page.
- **France** is not in the presets yet.
- **Print is masked**: the printable card shows document numbers masked.
- **Export size**: one day's export is limited to 10000 guests and about 700 KB; a larger one is refused rather than cut short.
- Cancellation: a refundable booking cancels with a refund up to and including its deadline day (hotel time zone); after that the guest can only ask the hotel. A non-refundable booking cancels until the check-in day with no refund. A booking paid at the hotel cancels with no payment movement.

## Build

From the repository root: `scripts/build-plugin.sh plugins/stay-booking`.

The tests that use a real database are skipped unless `STAY_TEST_DATABASE_URL` is set. Point it at a throwaway PostgreSQL with a role that is neither superuser nor allowed to create roles and may create schemas, for example `host=/tmp/pg port=5432 user=stay_t dbname=postgres`. Each test creates its own schema and drops it afterwards; the role is refused if it is a superuser. Run them from `plugins/stay-booking` with `go test -count=1 -v -run 'Race|PG' .`.

## License

Apache-2.0.

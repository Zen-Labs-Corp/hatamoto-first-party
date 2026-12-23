# service-booking

Appointments with your team: a service menu, staff hours and rooms, online booking with deposits or a card on file, reminders, gift vouchers and a front desk.

This version (0.3.0) is the setup, the day book, online booking, online payment and the front desk: your team, rooms and services, a day view where you enter phone bookings, block time and add time off, booking pages where clients choose a time, pay a deposit or leave a card, and move or cancel by a link in their email, Stripe payments with refunds and a no-show fee, and a front desk with the day's visits, client records with sealed notes, CSV exports retention and gift vouchers.

## Use

1. Install the plugin from Admin > Settings > Plugins and grant the permissions it asks for.
2. Open its **Settings** tab and set your time zone and currency.
3. Open **Plugins > Appointments**.

Your team and your services come from pages: a `team-member` page for each person and a `service` page for each service (name, length and from-price live on the page). They appear here when you save the page, once an hour, and when the admin page opens. A person without a page can be added on the Team tab.

- **Team**: set each person's working hours (a break is two spans), add time off, and see what they do. A person can be marked not bookable.
- **Rooms**: the rooms or stations a service can need. A room is booked together with the person.
- **Services**: for each service, which rooms it can use, who does it (with their own length or price if different), the buffer after it, the payment rule (none, deposit, card on file), a no-show fee, whether it can be booked online, and whether it needs a test visit first.
- **Desk**: the day's visits in time order, with the client, the services, the person, what has been paid and the status. Per visit: Arrived, Done, Paid (cash, card or voucher, entered by hand: nothing moves money), No-show (with the agreed fee charged to the card on file when there is one), Move and Cancel (a cancel follows the same refund rule as the client's). The owner also gets Refund. A mark cannot be undone.
- **Clients**: search by name, email or phone (notes are not searched), then open a record: visits, no-show count, sealed notes, test records (patch tests) and the form to add one of each. Opening a record is written to the audit log. The owner can export the clients and a day's bookings as CSV; the frame cannot download, so the page shows an address to copy into a new tab.
- **Day**: one column per person and per room for one day. Add a phone booking, block time or add time off. Click a booking to see the client and the reference. Click a block or time off to remove it and free the time. A time that is taken is refused, with what is in the way.
- **Status**: counts, the people and services the plugin knows, whether online payment is set up (and in test or live mode), and a warning while services that take a payment cannot be booked online.
- **Vouchers**: list, sell and redeem gift vouchers (see Gift vouchers below).

The owner and editor roles can use Desk, Clients, Day (phone bookings, blocks, time off), Vouchers (except the CSV, which is owner only), Status, and read Team, Rooms and Services. Only the owner can change people, hours, rooms and service rules, refund, and export CSV files.

### Online booking

The four booking pages are `/appointments`, `/appointments/details`, `/appointments/confirmed` and `/my-appointment`. The plugin fills the block of each page (the one with the anchor `service-booking`, or a new block at the end), so a site that already has its own page at one of these paths must move it. `/gift-vouchers` and `/voucher` are the gift voucher pages (see Gift vouchers below).

The pages work without JavaScript. A client books in three steps (a visit that takes a payment has its own third step, below):

1. On `/appointments` they choose one to four services, a person or Anyone, a day and a time. The time is held for `hold_minutes`.
2. On `/appointments/details` they enter name, email and mobile, tick the cancellation policy and confirm. When nothing is due, confirming books the visit.
3. `/appointments/confirmed` shows the booking, with a link to move or cancel it and a calendar file (`.ics`).

Clients get these emails: a confirmation, a reminder `reminder_hours` before an online booking and before its test visit, a mail when the booking is moved or cancelled, and the two no-show fee mails described under Payments. When `contact_email` is set it gets a notice for each new, moved and cancelled booking. The emails hold the booking facts, the manage and calendar links, and your address and phone, and nothing else.

The link in the mails opens `/my-appointment`. There a client can move the visit to another time with the same person, only while it starts more than `cancel_window_hours` from now, or cancel it until it starts. Inside the window the page states the cancellation policy before it cancels.

A service that needs a test visit first asks the client to pick a test time too, at least `test_lead_hours` before the treatment, unless a passing test record for the same email is newer than `test_valid_days`. Records are matched by email, so the desk still checks at the visit.

A service that is not bookable online shows a "Call to book" notice with your `phone` instead of times. So does a service with a payment rule (deposit or card on file) while the two Stripe keys are not both set.

Online booking needs the site address: set it in core so the `/appointments` page has a URL. Without it the booking pages show a closed notice, the booking forms refuse posts, and emails go out without links.

### Payments

Each service has a payment rule on the Services tab: no payment, a deposit, or a card on file with a no-show fee. Payments go through Stripe Checkout, so card details never reach your site or this plugin.

- **Deposit.** A deposit is the fixed amount set on the service, or a percent of its price (the service's own percent, else `deposit_percent_default`). Online payment needs the Stripe keys. A visit with several services takes the sum of their deposits. If one of the services is a card-on-file service, the card rule is not applied to that visit.
- **Card on file.** The client saves a card with Stripe and nothing is charged. The fee they agreed to is on the booking, and the desk can charge it if they do not come.
- **The pay step.** After the details, the client sees "Secure your booking": the amount, the policy in words ("You can move or cancel free until Mon 2 Jan, 15:04. After that the deposit is kept." for a deposit, the fee text for a card), a required tick, and a button. The button opens Stripe's own page through a link. The time stays held while the client pays. A booking is confirmed only when Stripe's signed message says the payment went through, so the confirmed page may say for a moment that the payment is being confirmed.
- **Refunds.** A cancel outside `cancel_window_hours` gives the deposit back to the card. A cancel inside the window keeps it, and the manage page and the cancellation email say which. If Stripe cannot be reached, the refund is retried every hour. A payment that arrives for a time that was taken in the meantime, or for another amount than the booking's, is refunded in full and the owner gets a notice. The owner can also refund what a booking has paid with `POST /admin/bookings/{id}/refund`; the Desk tab has the button.
- **No-show fee.** The plugin can charge the fee of a card-on-file booking after the visit was marked as missed, only for that booking's saved card and agreed fee, and only once. The Desk tab calls it from No-show. If the bank asks the client to confirm, the client gets an email with a Stripe payment link, valid for 23 hours; when the fee is charged, they get an email that says so. Both mails name the amount and nothing about the card.
- **Stripe setup.** In the Stripe dashboard create a webhook endpoint with the URL `https://<your site>/p/service-booking/stripe/webhook` and these events: `checkout.session.completed`, `checkout.session.expired`, `payment_intent.succeeded`, `payment_intent.payment_failed` and `charge.refunded`. Paste the signing secret (`whsec_`) and a secret or restricted key (`sk_` or `rk_`) into the plugin's settings. Try it first with test keys (`sk_test_`). Both keys must be set before a payment service can be booked online. The site address must be set so Stripe can send clients back.
- **Receipts.** The plugin sends Stripe no name or email, so Stripe's own receipts and emails follow the settings of your Stripe account.

### Gift vouchers

Gift vouchers are bought on `/gift-vouchers` and paid on Stripe's page, so they need the same two Stripe keys as deposits. Without them the page asks the client to call or write instead.

- **Buy**: the buyer picks one of the amounts in `voucher_amounts`, an amount between `voucher_min` and `voucher_max`, or a treatment (its from-price), and enters who it is for, who it is from, a short message and the day to send it. The page links to Stripe's secure page; the voucher is made active by Stripe's signed message, never by the page. A voucher that was never paid is voided after a day.
- **Deliver**: the buyer gets a receipt at once. The recipient gets the voucher by email at 08:00 (site time) on the chosen day, or at once when that day is past. The email links to `/voucher?t=...`, a page with the amount, the code, the message and the last day it can be used, laid out to print.
- **Codes**: eight letters and digits from `crypto/rand`, printed `XXXX-XXXX`, with `voucher_prefix` in front when it is set. A typed code is read without case, spaces or dashes, and without the prefix. Wrong codes are limited: 5 per booking attempt and 30 per 15 minutes on the whole site.
- **Redeem online**: on the pay step a client types the code. The deposit is reduced by what the voucher covers (all of it, or all but what Stripe needs for the card). A deposit the voucher covers in full is booked with a tick on the cancellation policy and no card. A part-covered deposit is paid by card for the rest. The voucher is spent when the booking is confirmed, in the same step; if the voucher cannot pay by then, the client is told and nothing is booked or charged. Cancelling outside the cancellation window puts the value back on the voucher, never as cash; cancelling inside it keeps the value spent.
- **Redeem at the desk**: the Vouchers tab lists vouchers (search by code, name or email, newest first) with their history, and redeems an amount from one. Owner and editor can sell a voucher there too (cash or card, no Stripe needed).
- **CSV**: the owner can copy the address of the vouchers export from the Vouchers tab. It holds codes, amounts, balances and the buyer and recipient, never the message.
- **Expiry**: a voucher is valid for `voucher_validity_months` (60 by default) and can be used through its last day. After that the balance is written off in the history and nothing more can be spent. A cancel credit added to a voucher that has already expired cannot be used; sell a new voucher at the desk if you want to honour it.

### Menu, team and Book buttons

A theme shows your menu through three sections, called with `section-dispatch` (without the plugin they print only an HTML comment):

- `service_menu` lists the services, grouped by category. Content: `category` (only that category) and `title`.
- `team_grid` lists the team, with photo, role, specialities and days in. Content: `title`.
- `book_button` prints a price and a Book link for one service or person. Content: `service` and `staff` (an entry id or slug) and `label`.

Categories follow their first service in **Order** (lowest first, then the newest published page); services without a category come last, under no heading. A price shows as `68` for one price, `52 to 64` when the page sets a higher `price_to`, and `from 52` when the people who do the service are priced differently; there is no currency code, the theme can add a symbol. Each line also shows the length (`1 h 30`), who does it (their roles, else their names) and the page's price note.

A service that can be booked online has a Book link to `/appointments?service=<id>`. A team member who takes bookings has `Book with <name>` to `/appointments?staff=<id>`; with both, `book_button` links to `/appointments?service=<id>&staff=<id>`. The link opens the appointments page with the service or person already chosen.

Search engines: a service page gets `Service` structured data with an offer, and the home page gets your list of services and a Book action, each only when the site does not print one already. The plugin never sets what kind of business you are.

### Visits at the customer's address

A service can be done at the customer's address instead of at your place. On the Services tab set **Where** to "At the customer's address" and edit its **Arrival windows** (up to 6; the defaults are 8am to 12pm and 12pm to 4pm).

- **Areas.** Publish your areas as pages of the type named by `area_type` (`service-area`), each listing the postcode prefixes it covers. The booking page asks for the postcode first. Inside an area it shows "We cover KF1 (Kelford)." and the day's windows; outside, it says so and offers your phone and email. With no area pages, or when they cannot be read, the postcode is not checked and the Status tab says so.
- **Windows.** The customer picks a window, never a start time. The plugin books the earliest free start inside it, so mornings fill from the front, and the owner sees the start, the window and the postcode on the Day tab. The customer types the address (required) and, if they like, access notes; the owner sees both in the booking detail only.
- **Travel.** `travel_minutes` is kept free for the person before and after each visit. Two visits in a row are therefore twice that apart: set it to about half the drive to get a single gap. Travel may fall outside working hours; the visit itself may not.
- **What the customer sees.** The window and the address on the confirmed page, the manage page, the emails and the calendar file (the window is the event's time). Moving a visit offers windows again.
- **Survey visits.** Make the survey an ordinary free at-customer service and link to it with `/appointments?service=survey`.

### Video appointments, discreet messages and forms

All of this is off by default; a service or a setting you do not touch behaves as before.

- **Where.** A service has a `mode`: `in_person`, `video` or `either`. A video appointment takes no room. With "Either" the client picks on the times page. A service at the customer's address stays in person.
- **Video link.** On the Team tab each person can have a video link (`video_link`). It is write-only and stored sealed; the admin pages only show whether one is set. A person is offered for video when a link is set and their team page has "Offers video appointments" ticked. The link shows on the confirmed page, in the confirmation and reminder emails and on that booking's manage page, and nowhere else: never in the calendar file, the owner notice, a list or an export.
- **Discreet messages.** With `discreet_messages` on, the pages, every email and the calendar file say "Appointment with {person}" and never the service name.
- **Form link.** Give a service a form slug (`intake_form`, typed; there is no list of forms) and set `intake_link_key` from the forms plugin: the confirmed page, the manage page and the confirmation, changed and reminder emails then carry a link to that form. The link works until 7 days after the start. After the key is rotated in the forms plugin, paste the new one within 7 days; links sent earlier with the old key stop opening, and the reminder always uses the current key. Emails for a service with a form or a video mode are sent as private mail, and their subject holds no client name.
- **Date of birth.** `ask_birth_date` adds a field to the details step. The value is stored sealed with the client, set once, carried only inside the form link and never printed in an email or calendar file.
- **Follow-ups.** A service that needs a first service can set `requires_mode` to `only_after`: the client can book it only when they have a record of the first one, either a record from the Clients tab or an arrived or done booking of it within the valid days. Otherwise they are offered the first service instead. With `offer` (the default) the first service is added as a test visit as before, and attended bookings do not count.
- **Team credentials.** Team pages gain profession, regulator, registration number, register link, languages and "Offers video appointments". On the team member's page they become search data: `jobTitle`, `knowsLanguage` and a `hasCredential` (when regulator and number are both set); keys your theme already prints are left alone.
- **Accepting new clients.** `accepting_new` adds `isAcceptingNewPatients` to the home page's search data, only when the business type set in Settings > Business is a schema.org medical business type (`Dentist`, `MedicalBusiness`, `MedicalClinic`, `Optician`, `Physician`, `Physiotherapy`, `VeterinaryCare`). The type itself is never changed.

### After-visit email

Off by default. Turn on `after_visit_email` and set `review_url`; both are needed. Two hours after a visit ends the client gets one thank-you email with a link to that page, only for visits that ended in the last 3 days (so switching it on does not mail old clients) and only for confirmed, arrived or done visits. It applies to every service.

## Settings

- `stripe_secret_key`: write-only; the Stripe secret or restricted key, used to open Checkout sessions, charge a no-show fee and refund.
- `stripe_webhook_secret`: write-only; the signing secret of the Stripe webhook. Without it, or without the secret key, services that take a payment show Call to book.
- `contact_email`: receives a notice for each new, moved and cancelled online booking. Leave it empty to send none.
- `phone`: printed in client emails, and shown on the Call to book notice.
- `address`: printed in client emails and set as the location of the calendar file.
- `timezone`: the business's time zone; opening hours, the day view and every appointment time use it.
- `currency`: the currency of prices and bookings.
- `slot_step_minutes`: used by online booking (start times offered).
- `horizon_days`: used by online booking (how far ahead).
- `min_notice_minutes`: used by online booking.
- `hold_minutes`: used by online booking (how long a chosen time is kept).
- `cancel_window_hours`: online booking offers a move only outside this window, and states the policy when a cancel falls inside it. A cancel outside it refunds the deposit; a cancel inside it keeps the deposit.
- `reminder_hours`: the reminder email goes out this many hours before an online booking. A booking made inside the window gets none.
- `deposit_percent_default`: the deposit percent of a service that takes a deposit and sets no amount.
- `anyone_rule`: used by online booking; `first_free` is the only rule.
- `test_lead_hours`: shown as the default on each service; applied by online booking.
- `test_valid_days`: shown as the default on each service; applied by online booking.
- `voucher_validity_months`: how many months a gift voucher is valid (60).
- `voucher_amounts`: the amounts offered on the buy page, in whole currency units, separated by commas (25,50,100).
- `voucher_min`, `voucher_max`: the range of an amount the buyer types.
- `voucher_prefix`: up to four capital letters before every new code.
- `retention_client_months`: a client with no visit for this many months is deleted with its notes and test records; its bookings stay without the client. Audit rows older than this are deleted too. 6 to 120, default 24.
- `retention_test_months`: test records older than this are deleted. 6 to 120, default 24.
- `retention_voucher_years`: how long a voucher is kept after its last day (6).
- `area_type`: the page type whose pages list the postcode prefixes of the areas you visit (`service-area`).
- `travel_minutes`: minutes kept free before and after each visit at a customer's address. 0 to 240, a multiple of 5, default 30.
- `after_visit_email`: send the client an email two hours after a visit ends, with a link to leave a review. Off by default; needs `review_url`.
- `review_url`: the https page where clients leave a review, printed in the after-visit email.
- `discreet_messages`: pages, emails and calendar files say "Appointment with" the team member and never the service. Off by default.
- `ask_birth_date`: `off`, `optional` or `required`; asks for a date of birth when booking. Stored sealed, never in an email or calendar file.
- `intake_link_key`: write-only; the key from the forms plugin (starts `pik1_`), used to build the form link.
- `accepting_new`: tells search engines the business takes new clients. On by default.

## Permissions

- `entities.read`: reads your `service` and `team-member` pages to build the menu and the team.
- `db`: keeps bookings, staff hours, time off, rooms, service rules and clients in the plugin's own tables.
- `settings`: reads its own settings.
- `log`: writes errors to the host log, with page ids only, never names or contact details.
- `mail.send`: confirmation, reminder, change and cancellation emails to clients, notices to the owner, and the gift voucher receipt and delivery emails.
- `http.fetch`: reaches `api.stripe.com` only, for deposits, saved cards, refunds, the no-show fee and gift voucher purchases.
- `data.seal`: keeps client notes and the notes of test records encrypted at rest. A note is opened only when a client record is shown.

It also reads the `stripe-signature` request header, to check that a webhook message comes from Stripe. Nothing else: no other host, no other header, no site scripts.

## Data kept

Bookings keep the contact details the person at the desk types in. Staff names, hours and services come from your own pages and are not client data.

| Field | Why | Kept |
|---|---|---|
| Client name | to know who is coming; each online booking also keeps the name typed on it, and the pages and mails use that one | `retention_client_months` (24) after the last visit (the day the client was added, if there was none), unless a booking of theirs starts within that time or later |
| Client email | to confirm and remind, and to find a returning client | same as the client name |
| Client phone | to call back about a booking | same as the client name |
| Marketing opt-in | stored, off by default; set by the tick on the details step for a new client only; a booking with the email of a stored client never changes that client, since the email is not checked | same as the client name |
| Booking history | to show past visits and prevent double booking | the booking row stays for the accounts, but loses the client, name, manage secret and Stripe customer and card when the client is deleted |
| No-show count | to tell the desk about repeated no-shows | same as the client name |
| Test records (`sbk_test_records`) | read by online booking to skip a test visit; the Clients tab writes them | `retention_test_months` (24) after they were recorded, whether or not the client is still active; also deleted with the client |
| Notes (`sbk_client_notes`) and the notes of test records | sealed with `data.seal`; shown only on the client record, which is audited | with the client |
| Visit address, postcode and access notes | to reach the customer at the visit; the access notes are shown only in the booking detail on the admin page | same as the client name: cleared with the client, the booking row stays without them |
| Video link (`sbk_staff.video_link`) and date of birth (`sbk_clients.birth_date`) | to show the link to the client and to carry the date in the form link; both sealed with `data.seal`, never logged, mailed (the date) or listed | the link until it is cleared or the person is removed; the date with the client |
| Mail queue | the address, the kind of mail and the booking it is about; the text is made when it is sent | 30 days after it is sent |
| Booking links | a random secret per online booking, behind the manage and calendar links | as the booking |
| Staff email | entered by the owner for owner notices | while the person is on the team |
| Audit rows of desk actions | actor role and action only, no names, notes or amounts | `retention_client_months` after the row was written |
| Voucher buyer and recipient names, emails, message | to deliver and print the voucher and to answer questions about it | `retention_voucher_years` (6) after expiry, then the voucher and its history are deleted; a voucher that was never paid is deleted 30 days after it was started |
| Payments (`sbk_payments`) | to confirm and refund a payment and to charge the agreed no-show fee; only Stripe ids (session, payment, refund, customer and card ids), the amount, the currency and the status; never card data, a name or an email | as the booking |
| Webhook events (`sbk_webhook_events`) | to ignore a message Stripe sends twice; the event id, its type and what was done | 30 days |

The retention job runs hourly with the other upkeep: clients whose last visit is older than `retention_client_months` and who have no booking starting within that time or later are deleted (a past visit never marked done does not keep a client), their bookings kept without client, name, manage secret or Stripe customer and card (so times, status and money stay; the payment rows keep their Stripe payment ids), test records recorded more than `retention_test_months` ago are deleted, and so are audit rows written more than `retention_client_months` ago. Vouchers are deleted `retention_voucher_years` after they expire, with their history. CSV exports leave the site through the owner's browser: they hold names and contact details, so keep them as carefully as the clients. Sent mail rows are deleted after 30 days, and the hold of a time that was never confirmed is released after `hold_minutes`.

The postcode is part of the `/appointments` address while a visit at the customer's address is booked, since the page works without JavaScript; the plugin never logs it, but your host's access log may.

## Limits

- The grid is 5 minutes. Lengths and buffers are multiples of 5.
- A block lies within one day; time off is whole days, up to 31 per entry. To change time off, delete it and add it again.
- Time off or a block is refused when a booking, block or time off is in the way: delete the block first.
- Phone bookings outside working hours are allowed; the day view shows the hours.
- The desk moves a visit only to another time with the same person, before it starts. There is no undo for Arrived, Done or No-show.
- Paid entries are notes of what the desk took. The plugin does not charge cash, card terminals or vouchers, and a voucher entry does not reduce a voucher balance.
- A client search shows up to 50 matches; refine it to find others. A record shows the last 50 visits, notes and test records. An export is refused above 10000 rows.
- "Anyone" picks the first free person in team order (`anyone_rule` `first_free`).
- A visit at the customer's address holds that one service only (no other service in the same basket), takes up to 6 arrival windows, and cannot use a room.
- One person does a whole online visit, with at most 4 services. A visit is not split between people, and it never crosses a break in the hours.
- When the clocks change, a start time that does not exist is not offered and the repeated hour in autumn is offered once. Lengths count elapsed minutes.
- A test record is matched by email. Someone who knows a client's email can skip the test step, so the desk still checks at the visit.
- Reminders go to online bookings only. Phone bookings get no email in this version.
- A client can move a visit only outside the cancellation window, and only to a time with the same person. A visit with a test visit cannot move closer than `test_lead_hours` to it.
- At most 30 times are held on the site at once, or 6 for each active bookable person if that is more; beyond that clients are asked to try again in a minute. Each page view allows one hold. Without a per-client limit (the host gives the plugin no client address), a script that loads a page for every hold can still keep the site at its cap; the owner can grant a client limit in a later version.
- The calendar file of a cancelled booking marks the visit as cancelled; its test visit drops out of the file.
- Emails are in English and queued: a failed send is retried with growing pauses, and gives up after 10 tries.
- Payments are a deposit or a card on file. There are no part payments beyond the deposit, no Stripe Connect and no card terminal. Gift vouchers cover a deposit or are spent at the desk; there are no physical cards, no PDF and no cash refund of a balance.
- A visit with a deposit service and a card service takes the deposit only; the card service's no-show fee is not agreed for it.
- Online payment has been run against Stripe's test mode only; no live keys were tried in this version.
- The no-show fee is charged from the Desk tab, once, and only with a saved card and an agreed fee.
- The day view shows one day at a time; there is no week view and no dragging.
- The Status tab lists up to 200 people and 200 services.
- The admin page runs in a frame that cannot download or print.
- The menu and the team grid list up to 100 services and 100 people; the home page's service list has up to 50.
- The menu and the grid read your published pages and are refreshed at most every 15 seconds, then kept with the page (5 minutes by default). A page you just saved shows its Book link after the plugin has copied it (within a minute, or when the admin page opens). Changes made only in Appointments (per-person prices, who does what, online booking on or off) reach a cached page after the page cache time.
- Pages of every language are listed, so a site with translated service pages shows each service once per language.
- The menu shows no next free time.
- One video link per person, and the form is named by a typed slug. Video appointments and the form link need a host that reports SDK 0.36 or later.
- A follow-up that is `only_after` is checked by email on the details step and when it is moved; the times page only shows a note.

## Build

From the repository root: `scripts/build-plugin.sh plugins/service-booking`.

The tests that use a real database are skipped unless `SBK_TEST_DATABASE_URL` is set. Point it at a throwaway PostgreSQL with a role that is neither superuser nor allowed to create roles and may create schemas, for example `host=/tmp/pg port=5432 user=sbk_t dbname=postgres`. Each test creates its own schema and drops it afterwards; the role is refused if it is a superuser. Run them from `plugins/service-booking` with `go test -count=1 -v -run 'Race|PG' .`.

## License

Apache-2.0.

# event-tickets

Free and paid tickets (Stripe, PayPal), seating maps, RSVP, coupons, attendees and event emails for the event-calendar plugin.

Tickets are free or paid. Paid tickets are taken with Stripe and PayPal, with coupons, bundle discounts, fees and refunds. Each event has ticket types with a capacity, a booking form on the event page, a confirmation email with one QR code per ticket, a waitlist for sold-out free types and an admin page with the attendee list. Door check-in works from a phone by scanning the ticket QR code. The plugin also mails attendees when an event changes, before it starts and after it, and sends segmented campaigns with open, click and buy counts. Seating maps with grid sections and GA zones let buyers pick their seats, which are held for 10 minutes.

## Use

1. Install the **event-calendar** plugin first: events are its calendar events. Then install this plugin from Admin > Settings > Plugins and grant the permissions it asks for.
2. Open the plugin's admin page and its **Events** tab. Press **Tickets** on an event, then **Add ticket type**: give it a name, a number of tickets, a price (0 is free) and say whether it has a waitlist and whether it is on sale. A type that already has bookings is closed for sale instead of deleted. Under **Questions for the buyer** you can add up to 10 extra fields (text, choice or checkbox) that are asked once per booking.
3. In the page builder, drop the **Tickets** widget under **Event details** on the event page (or the layout events use). It lists the ticket types of the page's own event with how many are left, and shows the booking form. Without JavaScript a visitor sees the list; the booking form needs JavaScript.
4. A visitor picks how many tickets (at most 10 per booking), gives a name and an email address, answers the extra questions and presses reserve. The confirmation shows at once and an email follows with one QR code per ticket and a link to the ticket page. If a type is sold out and has a waitlist, the visitor can join the waitlist instead.
5. When a seat frees up (a cancelled ticket, or an offer that ran out), the person who has waited longest gets an email with an offer and 48 hours to claim the seat. An offer that is not claimed passes to the next person. Anyone can leave the waitlist from the link in their email.
6. The **Attendees** tab lists the tickets of an event (name, email, ticket type, status, booking date) and its waitlist; for an entry with times, pick a time to list only its guests. **Resend** mails the confirmation again (at most 5 times per order and not twice within 10 minutes). **Cancel** frees the seat after you confirm, and offers it to the waitlist; the attendee is not emailed.
7. **Paid tickets**: set a price on a ticket type, in the smallest unit of the site currency (1250 is 12.50 USD). The buyer sees the total with any coupon, bundle discount and fee, then pays on the provider's page. The tickets are held for a few minutes while the buyer pays (**Hold time**, default 5) and are confirmed by email once the payment arrives. A priced type has no waitlist. In the **Orders** tab you can refund or cancel an order and manage coupons. Bundle discounts are set per event.
8. **Stripe setup**: put a secret or restricted key in the settings. In Stripe add a webhook endpoint `<your site>/p/event-tickets/stripe/webhook` for the events `checkout.session.completed`, `checkout.session.async_payment_succeeded`, `checkout.session.async_payment_failed` and `checkout.session.expired`, and put its signing secret in the settings.
9. **PayPal setup**: create a REST app, put its client ID and secret in the settings, and add a webhook `<your site>/p/event-tickets/paypal/webhook` for `CHECKOUT.ORDER.APPROVED` and `PAYMENT.CAPTURE.COMPLETED`. Put the webhook ID in the settings. Turn on **PayPal test mode** while you try it with sandbox accounts.
10. **Export CSV**: the admin page cannot start a download, so it shows the path `/api/v1/p/event-tickets/admin/events/<id>/attendees.csv` (add `?slot=<time id>` for one time; the CSV has a `time` column after `seat`). Copy it, put your site address in front and open it in the browser while you are signed in to the admin.
11. **Check-in**: open the **Check-in** tab at the door and pick the event. The line at the top shows how many tickets are checked in. **Scan QR (camera)** opens the camera dialog: take one photo of the ticket's QR code (on a phone screen or on paper) and the ticket is checked in; one photo per tap, and if no code is found you tap again. The result is listed as **OK**, **ALREADY CHECKED IN** (with the time of the first check-in) or **REFUSED** (not a valid ticket, a ticket for another event, or a ticket that is cancelled, refunded, expired or not paid). **Undo** next to an OK result takes the check-in back after you confirm. To check someone in by hand, search by name or by the start of the ticket code and press **Check in**. The owner must grant the camera on the plugin's Permissions tab first; without it, search still works.
12. **Weak signal**: a scan that cannot reach the server is kept in an offline queue shown under the list and sent in order when the connection is back (the page retries every 15 seconds). A queued scan that turns out to be already checked in or refused is reported in the list like any other.
13. **Payouts** (owner only): under **Tickets** on an event, **Payout splits** lists who is owed a share of its ticket money: a name, a payout email and either a percent (for example 80 or 12.5) or a fixed amount per ticket. The **Payouts** tab shows, for a calendar month, what each payee is owed, with gross, refunds, fees, share and the amount owed. After you have paid someone by hand, **Mark paid** records the date and a reference; **Undo** removes the record. For a spreadsheet, the tab shows the path `/api/v1/p/event-tickets/admin/payouts.csv?period=YYYY-MM`: copy it, put your site address in front and open it in the browser while you are signed in to the admin. It is a report only: the plugin sends no money.
14. **Emails** (owner only): the **Emails** tab has the automatic mails and the campaigns. Ticket confirmation is always sent. **Event changed** mails the people with a ticket when the date, the place or the status (cancelled, postponed) of an event changes; **Reminder** mails them the chosen number of hours before it starts (24 by default); **Thank-you** mails them after it ended. Changed and reminder are on by default, thank-you is off. Each person gets one mail per event, however many tickets they hold. **New campaign** writes a mail (text, or a small set of HTML tags) to a segment: an event, a ticket type, checked in or not, bought before a date, RSVP only, or people who bought another event but not this one. **Count recipients** shows how many people that is. Send it now or at a time. The table shows sent, opens, clicks and buys (people who bought within 7 days of a click). Every mail has an unsubscribe link. Mails are paced to leave room for ticket confirmations: up to three quarters of the site's recipients-per-hour quota, spread over 5-minute runs, which is 22 mails every 5 minutes at the default 360 per hour, so a campaign to 300 people takes about an hour. Set the **Site address** setting first: links in the mails need it.

15. **Seating** (paid tickets): open the **Seating** tab and add a map, for example *Main Hall*. **Add section** makes a grid: a name, rows (`A-J`, or `K,L,M`), seats per row and a price tier such as *Std*. **Add GA zone** makes a standing area with a capacity. **Block seat** switches the grid to blocking mode: click a seat to take it out of sale (a pillar, a camera position) and click it again to give it back; seats that are held or sold cannot be blocked. A section whose seats have been sold can only change its name and tier. Then open **Tickets** on an event and, on each ticket type, pick the section it sells under **Seats** (a section goes to one type per event, and all types of an event use one map); **Add types for map** adds one unsaved type per section of a map, named after its tier, for you to price and save. A seated type must have a price, and its number of tickets follows the seats of the section. In the page builder, place the **Seat picker** widget above the **Tickets** widget in the Tickets section of the event page.
16. **Buying with seats**: the buyer sees the stage and the rows, taps free seats (at most 10) and each seat is held for them for **10 minutes**, counted from the first seat; adding seats does not extend it. A countdown shows the time left and **Continue to payment** takes them to the booking form, where the seats are already in the cart. Paying then follows the normal checkout, and the order gets its own 15-minute payment window. A buyer who does not pick gets the best available seats in the tier they chose with the ticket stepper: the same row side by side, front rows first, from the centre out. Tickets, emails, the check-in list, the attendee list, orders and the CSV show the seat next to the ticket type, for example *Std, Stalls A-12*; the CSV has a separate `seat` column.

17. **Times**: an entry of any content type (a walk, a museum visit, a workshop) can have times with their own places. Give it a meeting point by adding an object `meeting_point` with `name`, `address`, `directions` and `map_query` to its content type; without it the mails and pages show no meeting block. In the page builder, drop the **Book a time** widget on the entry's page: the visitor picks a day, then a time with places left, says who is coming, and pays on the normal checkout. Without JavaScript the same area lists the next 14 days with their times and places left (booking itself needs JavaScript). A time that is full shows as full and cannot be held, even by a crafted request. Where the page itself should print the weekly pattern, use the **Weekly times** widget ("Daily 18:00, Sat also 10:00").
18. **Lists and bands of times**: three sources for the page builder. `ext.event-tickets.next` (items) lists the upcoming times of the page's entry, or of every entry with times when the page has none; each item has `title`, `url` and the attributes `starts_at`, `date`, `time`, `left` (places left), `entry_id` and `full` (`1` when no place is left). `ext.event-tickets.times` (value) is the weekly line of the page's entry. `ext.event-tickets.entries` (items, parameter `type`: a content type slug) lists the published entries with times, each with `title`, `url`, `image`, `excerpt` and the attributes `next` (next time), `times` (weekly line), `price_from` (lowest ticket price) and `currency`; it has no paging and at most 48 items.
19. **Times tab**: the **Times** tab, between Events and Seating, is where you run entries that are booked by time. The board shows a week: a row per entry (up to 50), a button per time with its booked places and size ("18:00 9/14") and a note under it: *below min*, *full*, *closed* or *cancelled*. Use the arrows and **Today** to move between weeks and the entry list to look at one entry. Press a time to see its detail: how many are booked, the minimum and the decision time, and **Guest list**, **Close sales** (and **Open sales**), **Change size** and **Cancel this time**. A time cannot be made smaller than the places already booked. **Make an entry bookable** finds a published entry by content type and name and opens its schedule; **Edit schedule** changes the schedule of the chosen entry (season, days, start times such as `18:00, Sat 10:00`, length, places, minimum and decision time, booking notice, party size, closed dates and time zone, which starts as the zone of your browser). **Prices and questions** takes you to the ticket types of the entry, where each type also has the places it takes and whether it books the whole time. Saving a schedule makes its times without bookings again; a time that has bookings is never moved or removed, and when the new schedule no longer makes it, it is listed under the schedule for you to handle. **Add one-off time** adds a single time outside any schedule. **Cancel this time** is for the owner only: you give a reason that guests read; new bookings stop at once, every guest is mailed the reason and a link to pick another time, and every paid Stripe or PayPal order is refunded in full (free orders are just cancelled). The refunds run in the 5-minute mail job and the board shows how many orders are left; a refund the provider refuses stays on the list for 30 days after the time and can be done by hand from **Orders**. The **Check-in** tab can be filtered to one time and shows "13 of 14 booked · 9 checked in · minimum 4 reached".
20. **Sale window**: a ticket type can have **Sale starts** and **Sale ends** on its row in the ticket editor, as times in the event's time zone (shown under the fields); empty means no limit. Outside the window the type cannot be bought, reserved or joined on the waitlist, and a seat of it cannot be picked, even by a direct request. The form shows "On sale from 1 February", "Ends 31 January" or "Sale ended". A hold placed inside the window can still be paid until it expires. Ticket list items in the page builder carry `sale_state` (`soon`, `on`, `ended`) and `sale_starts_at` / `sale_ends_at` (RFC 3339, UTC) when set.
21. **Invoice details**: turn on **Ask for company details** in the settings and the booking form of paid tickets offers "I need an invoice for my company" with company, address and VAT / tax ID, all optional. With Stripe the buyer gets a Stripe invoice with the company, address and tax ID. This needs a Stripe key that may write Customers (a restricted key needs the Customers write permission); without it the buyer still pays, but the invoice does not carry the company name and address. The confirmation mail prints the details, the attendee CSV has `company`, `company_address` and `tax_id` columns after `time`, and the Orders tab shows the company.

## Settings

- **Currency**: three-letter code such as `USD` or `EUR`, default `USD`. One currency per site. Currencies with three decimals (BHD, JOD, KWD, OMR, TND) cannot be used for payments.
- **Sender name**: signs the emails sent to attendees. Empty uses the site name.
- **Confirmation message**: extra text added to every confirmation email, for example how to find the entrance. Empty adds nothing.
- **Days ahead times are made** (`slot_window_days`): how far ahead schedules make bookable times and sell them, 1 to 366, default 180. The Times tab has no field for it.
- **Below-minimum alert address** (`alert_email`): gets one mail per time when fewer places than the schedule's minimum are taken at its decision time. Empty sends none.
- **Review link** (`review_url`): an `https` address added to the thank-you mail of a booked time as a **Leave a review** link. Empty adds none.
- **Online change window** (`cancel_hours`): a whole number of hours, 0 to 999. Empty means guests cannot change a booking online. Set it with `hatamoto plugin settings set event-tickets cancel_hours=24` or in the form.
- **Refund when a guest cancels** (`cancel_refund`): `full` (default) or `none`.
- **Contact line** (`contact_line`): one line, up to 200 characters, on the guest's booking page.
- **Hold time** (`hold_minutes`): how many minutes places stay held while a guest pays, 1 to 30, default 5. A value outside that range uses 5. The Stripe page stays open longer (see Limits).
- **Open bookings per visitor** (`client_holds`): how many unpaid bookings one visitor's connection may have open at once (times and plain-event checkouts), 1 to 20, default 2.
- **Held places per visitor** (`client_hold_places`): how many places one visitor's connection may hold in unpaid bookings, 1 to 1000, default 8. A first booking is never refused for its size.
- **Open bookings per network** (`network_holds`): the same count for all visitors of one network together (times only), 1 to 100, default 6.
- **Held places per network** (`network_hold_places`): the same places limit for a network, 1 to 10000, default 24.
- **Open bookings per time without visitor keys** (`slot_holds`): how many unpaid bookings one time may have open at once, all visitors together, 1 to 50, default 2. Used only while `client.key` is not granted.
- **Open bookings on the site without visitor keys** (`site_holds`): the same count for all times together, 1 to 1000, default 12. Used only while `client.key` is not granted.
- **Ask for company details** (`invoice_details`): off by default. On: paid checkout asks for company, address and tax ID, and Stripe makes an invoice (see Use).
- **Default number of tickets**: pre-filled when you add a ticket type, default 50.
- **Keep attendee details for (months)**: names and email addresses are erased this many months after the event ended, default 24 (1 to 120). Ticket counts stay.
- **Site address**: address of the site (`https://example.com`), used for QR images in emails when the event's own address is a path only. Empty is fine when the event address is absolute.
- **Event content type**: empty uses **Calendar event** and any older `event` type. Or name one content type.
- **Stripe secret key**: a secret or restricted key. Stored and never shown.
- **Stripe webhook signing secret**: the `whsec_` secret of your webhook endpoint. Stored and never shown.
- **PayPal client ID**: of your REST app. Empty means PayPal is not offered.
- **PayPal secret**: stored and never shown.
- **PayPal webhook ID**: the ID of your PayPal webhook. Without it a payment is still completed when the buyer returns to your site.
- **PayPal test mode**: use the PayPal sandbox instead of the live service.
- **Fixed fee**: in the smallest currency unit, default 0.
- **Percentage fee**: in hundredths of a percent (250 is 2.5 %), default 0.
- **Fixed fee applies per**: once per order or once per paid ticket.
- **Who pays the fee**: the buyer (added on top) or you (the buyer pays the ticket prices only).

The **Settings** tab of the admin page shows the current values; change them in the plugin settings form.

## Permissions

- `entities.read`: reads the event's name, dates, status, address and join link.
- `db`: keeps ticket types, fields, orders, attendees, the waitlist, the mail queue and the signing key in the plugin's own database.
- `settings`: reads the settings above (defaults, sender name, retention).
- `mail.send`: sends the confirmation with one QR code per ticket, the waitlist mails and the event-changed, reminder, thank-you and campaign mails. It respects the site's recipients-per-hour quota: mail over the quota is queued and retried. The plugin reads the quota from the host (360 per hour when it is not reported) and sends bulk mail at up to three quarters of it, so a quarter stays free for confirmations.
- `http.fetch`: talks to the payment providers you configure, and only to `api.stripe.com`, `api-m.paypal.com` and `api-m.sandbox.paypal.com`: it opens checkout sessions and PayPal orders, captures PayPal payments, checks that a PayPal webhook is genuine and makes refunds. A site that installed an earlier version has to grant it again.
- `builder.data`: feeds the **Tickets** list on event pages (ticket types, with how many are left).
- `builder.island`: runs the booking form and the seat picker on the event page; a widget cannot hold a form on its own.
- `client.key`: reads the keyed visitor and network identifiers of a booking request, only to cap the open unpaid bookings of times per connection and per network, and of plain-event checkouts per connection. Only keyed hashes are stored, never an address. A site that installed an earlier version must confirm the update and tick its permissions again.
- `ui.allow camera`: lets the admin page take a photo to read ticket QR codes. The owner grants it on the plugin's Permissions tab. The photo is decoded in the page and is never stored or sent.

Payouts need only `db`, and move no money.

Nothing else: no other hosts, no scripts added to your pages.

## Join links

An event can carry a join link for online events. If the event's `join_link_public` is absent or true, the link is public as it is today. If it is false, it is shown only on the ticket page and in the confirmation email. This plugin never shows the join link on the public page.

## Data kept

All of it lives in the plugin's own database:

- **Ticket types and fields** of each event, with how many tickets are taken.
- **Seating maps** you draw (`seat_maps`, `map_sections`, `seats`) and **seat holds** (`seat_holds`): a random hold code, the seat and when the hold ends. A hold carries no name, email address or other personal data; expired holds are removed hourly. A ticket keeps the seat it was sold (`attendees.seat_label`, for example *Stalls A-12*) as text, so it stays readable if the map changes later.
- **Free booking counters** (`free_clients`): a keyed hash of the form token, and with `client.key` of the visitor and network keys (never an address), with a count of free bookings in the current hour. Removed by the hourly upkeep once the hour is over.
- **Connection holds** (`hold_clients`): a keyed hash of the visitor and network keys (never an address), with the pay codes, places and end times of that connection's open bookings. Without `client.key` it also holds counters keyed by time and for the site (no visitor data). Removed an hour after last use.
- **Orders**: the buyer's name, email address and answers, the company, address and tax ID when the buyer gave them (only while **Ask for company details** is on), when the confirmation was sent, and for paid orders the amounts, currency, provider ids and status. A hash of the manage link (not the link), cleared when the order is anonymised. Card data never reaches this plugin.
- **Schedules and times** (`schedules`, `slots`, `slot_types`): the weekly pattern of an entry and the bookable times made from it, with their capacity and how many places are taken. No personal data. Past times without bookings are removed a week after they end; times with bookings are kept with their counts. A cancelled time keeps the reason you gave (`cancel_reason`); the cancellation mails are logged in the send log like the other mails.
- **Coupons and bundle rules** you define.
- **Split rules**: for each event, the payee's name, payout email and share. Removed some months after the event ends, like orders (see below).
- **Payout records**: the month, payee name and email, currency, the amount owed when you marked it paid, the date, your reference and the id of the admin user who marked it. Removed after the same number of months, counted from the paid date.
- **Payment events**: the ids of processed provider events, kept 90 days so a repeated event is ignored. Each guest cancel or move adds a row there (what was done and the first 8 characters of the link hash), kept the same 90 days.
- **PayPal access token**: cached in the plugin database for a short time.
- **Attendees**: one row per ticket, with its status and a random ticket code. The code is part of the ticket link. A checked-in ticket also keeps the check-in time and the id of the admin user who checked it in.
- **Waitlist**: name, email address and status of everyone who joined.
- **Campaigns**: the subject, body and segment you wrote, and the links in them, kept 13 months.
- **Send log** of the automatic and campaign mails: the order id, a SHA-256 hash of the lowercased email address (not the address), the status, the first open and first click times and their counts. Opens are counted per send, only when the mail app loads the image, and only by the send's own token: no IP address, user agent or other header is stored for opens or clicks. Kept 13 months.
- **Change markers**: which event changed (date, place or status), kept 13 months.
- **Unsubscribe list**: the same email hash, kept until the person subscribes again. A hash is pseudonymous, not anonymous: it can be matched against an address someone already knows.
- **Mail queue**: ids of the mails still to be sent, never the text or the address.
- **Event dates**, copied from the event so the retention job knows when it ended.
- **Signing key**: the key that signs the booking form's token is generated on first use and kept in the plugin database. It is never a setting and is never shown.

Orders are anonymised the number of months set in **Keep attendee details for** after the event ends: name, email, answers and the company, address and tax ID are cleared. Bookings of a time are anonymised the same number of months after that time ends. The waitlist rows of that event are removed then, and queued mails that point at nothing are dropped. The ticket rows stay, since counts and codes are not personal. Split rules are deleted at the same time, and payout records the same number of months after their paid date, but never while a split rule for that payee still exists, so a paid month does not come back as owed. Checkouts that were started but never paid are deleted after 7 days. Everything is removed when you remove the plugin's data.

## Mails for times

For entries with schedules, the reminder and the thank-you go once per booked time, not once per entry: a guest with two booked times gets two mails. They are timed from that time and show it in the zone of the schedule, with the city (for example "All times are in Lisbon time."). The owner gets one "below minimum" mail per time, at the address in the `alert_email` setting, when fewer places than the schedule's minimum are taken at its decide time. It names no guest, it is not sent when the setting is empty, and the plugin never cancels a time by itself.

For a booked time, the confirmation, the ticket page, the reminder and the return page after paying show the time in the schedule's zone and the entry's meeting point, with an **Open in maps** link and an **Add to calendar** link (the ticket's `.ics` file). The thank-you mail carries a **Leave a review** link when the `review_url` setting is set.

The cancellation mail names the reason you gave and a link to the entry so the guest can pick another time. It says any payment is refunded in full. It has no unsubscribe link, because it is about a booking the guest made, and it is sent even to an address that unsubscribed from other mails.

## Guest changes

A guest can cancel or move a booking from the link in the confirmation mail.

- **Window**: the `cancel_hours` setting, a number of hours before the start. Empty means guests cannot change a booking online, and the link is only in confirmations sent while the setting is set.
- **Cancel**: `cancel_refund` is `full` (the whole order is refunded through Stripe or PayPal) or `none` (the places are freed, no money goes back).
- **Contact line**: `contact_line` is shown on the page, for guests who are too late to change online.
- **Change date**: only for times with room and the same entry. A private (whole time) booking can cancel only.
- **Links act on a click**: cancel and change date only run when the guest clicks the link on the booking page (the browser sends `Sec-Fetch-User`). A mail scanner or link preview that opens the link sees the confirm page and changes nothing. A browser that does not send that header (an old one) shows the confirm page every time; such a guest can use the contact line.
- Each change is mailed to the guest, and an audit row is kept for 90 days.

These are normal settings (see Settings above), offered in the form and to `hatamoto plugin settings set`.

## Routes

- Public, guests: `GET /manage/{token}` (the booking from the confirmation link; cancel and change date are confirm links on the page, because plugin pages cannot hold forms, and they act only when the browser says a user navigated (`Sec-Fetch-User: ?1`); core limits public routes per address).
- Public, times: `GET /slots/{entry}` (open days and times of one entry with the places left; never names, emails or order ids; shared for 30 seconds; at most 62 days per request, `day` picks the day whose times are listed) and `GET /ticket/{token}/event.ics` (the calendar file of a booked time, opened with the ticket's own token). `POST /quote`, `POST /checkout` and `POST /rsvp` take one more member, `slot` (the time's id), required for an entry with times. `POST /checkout` also answers 429 with `error` `holds` and a message when one email address has too many unpaid bookings open. `POST /checkout` and `POST /rsvp` answer 429 with `error` `busy` and a message when the event already took its hourly limit of orders. They answer 409 with `slot_required` (no time given), `slot_full` (not enough places left), `slot_closed` (the time is closed, cancelled or past its booking notice) or `party` (the party is smaller or larger than the schedule allows).
- Public: `GET /seats/{event}` (the seat map of an event, shared for 5 seconds, no buyer data), `POST /seats/hold` (hold one seat) and `DELETE /seats/hold/{token}` (let seats go).
- Admin (owner and editor): `GET /admin/maps`, `GET /admin/maps/{id}`, `POST /admin/maps`, `POST /admin/maps/{id}/delete`, `POST /admin/maps/{id}/sections`, `POST /admin/sections/{id}/delete` and `POST /admin/sections/{id}/seats`.

- Admin, times (owner and editor): `GET /admin/times` (the week board, `from` and `entry`), `GET /admin/times/{id}`, `POST /admin/times` (a one-off time), `POST /admin/times/{id}` (a body with `status` or `capacity`, one of the two), `GET /admin/schedules` (`entry` for its schedules, or `type` and `q` for the entry picker) and `POST /admin/schedules`. The refund total and providers in the detail are for the owner only.
- Admin, owner only: `POST /admin/times/{id}/cancel` with a `reason`.
- `GET /admin/events/{id}/attendees`, `GET /admin/events/{id}/checkin` and `GET /admin/events/{id}/attendees.csv` take an optional `slot` (a time id).

The other routes are listed in the plugin manifest.

## Limits

- The counts on a cached page can be up to 5 minutes old. They are checked again when someone books, so a page is never oversold.
- There is one ticket pool per event: the dates of a recurring event share it.
- An entry with schedules sells places per time, and all its ticket types share the capacity of that time.
- The plugin asks for 512 memory pages, so the first ticket QR image of a fresh instance has room.
- The board shows up to 50 entries and seven days at a time.
- Saving a schedule makes its unbooked times again; times with bookings stay as they are.
- Check-in scans are checked per entry, not per time: a ticket for another time of the same entry is accepted. The list and the counts can be filtered by time.
- Seated ticket types are not sold on times.
- The waitlist is not offered on times.
- Downgrade: migration 007 is forward only. Version 0.6 ignores the slot columns and tables, so bookings of times made after the upgrade are not sold or counted correctly by 0.6.
- Tickets are held for the **Hold time** (5 minutes by default, up to 30) while a buyer pays. A Stripe session stays open up to 30 minutes, also after the hold ended (it is closed only when the order is more than 15 minutes old); a payment that arrives after the hold ended re-takes the tickets if they are still free, and is refunded otherwise. Each re-take refund can cost you the provider's fee.
- Seats are held 10 minutes while the buyer chooses; after the buyer starts paying, the Hold time above applies. A buyer can hold at most 10 seats at once. While 200 hold codes have a live seat hold, an event starts no new ones from the seat picker: one client can fill that ceiling (up to about 2,000 seats for 10 minutes at a time) and keep new pickers out for as long as it keeps re-holding, and a hold that lapses frees its place after 10 minutes. Checkout's automatic best seats are not limited by it. If another buyer takes a seat in the instant a checkout converts the hold, that second checkout is answered with a try-again-later message; nobody is sold the same seat twice.
- A seating map has at most 20 sections, 60 rows of up to 100 seats and 5,000 seats; a site has at most 50 maps. A row label is 1 to 4 letters or digits. Seated tickets are sold only through paid checkout (a seated type needs a price), and picking seats needs JavaScript on the page like the rest of the booking form.
- One currency per site. Taxes are not calculated, and the plugin makes no invoice of its own: the invoice is Stripe's.
- PayPal makes no invoice: for a PayPal order the company, address and tax ID appear on the confirmation mail and the attendee CSV only.
- The timed-slot checkout has no company form and stores no company details; Stripe still makes its plain invoice there when **Ask for company details** is on.
- A sale window is checked with the database clock; the times on the form come from the event's time zone (UTC when the event has none).
- Downgrade: migration 009 is forward only. Version 0.7.4 ignores the sale window and the company columns, so a type that was closed by its window sells again.
- At most 2 unpaid holds per email address at a time; a buyer over the limit is asked to try again later. A cart that would push a type over its hold share (below) is answered as sold out for that type. The 200 orders per hour an event takes count paid orders and the buyer's own open holds, not other people's unpaid holds or lapsed and cancelled ones; at the limit the buyer is told the event is busy.
- Free bookings (RSVPs and free times) are capped per hour: 4 per form token, and with `client.key` 20 per connection and 60 per network. A guest over a cap is told to try again later. A booking that is refused does not count. A guest also needs an address with a real domain. The page of a time list may be cached by the site for a few minutes, so a time that just sold out can still show as open until the guest picks it; booking checks the live count. Booking confirmations go out as they are booked and, when sending failed or the site's mail quota was reached, from the queue: the mail job runs every minute.
- Holds are unauthenticated: anyone can start a checkout. Other people's unpaid holds of a time or a ticket type can take at most max(1, half of the capacity) places, also for small capacities: a buyer who would push others' holds past that share is told it is full, and a cart with no other holds on the type is never refused by the share (a lone cart is at most 10 tickets). That is a share of the capacity, not of the places left. Unpaid bookings of times are limited per visitor connection and per network (the four settings above, 2 bookings and 8 places per visitor and 6 and 24 per network by default). Plain-event checkouts are limited per visitor connection only (the two visitor settings). A connection or network with no open booking is never refused for the size of its first one, so a large party can still book. A guest over a limit is told so and no payment page is opened; a paid, cancelled or expired booking stops counting. The per-visitor limit needs the `client.key` permission. Without it a coarse limit applies instead: open bookings per time and on the whole site, for all visitors together (`slot_holds` and `site_holds`, 2 and 12 by default). Someone who keeps the site limit full makes every guest wait until the holds lapse (at most the hold time); grant `client.key` to limit per visitor instead. The Times tab warns while it is not granted. Plain-event checkouts have no network limit and no site-wide limit, and without `client.key` no limit at all (the per-share rule above still applies), so the ticket sale cannot be locked by unpaid checkouts. A visitor who uses many networks is not stopped by it. For times, a shared network such as an office or hotel counts as one, so raise the network settings for a venue where many guests book from the same place.
- A form token is valid for 10 minutes and the widgets renew it by themselves. An owner refund repeated at the same refunded amount with a different amount is answered 409 and not sent to the provider: repeat the first amount or use the provider's dashboard.
- At most 10 tickets per booking for plain events, 10 extra questions per event. For times the limit is the schedule's maximum party, up to 100 tickets.
- QR images in emails need an absolute site address: the event's address, or the **Site address** setting.
- The offline queue is kept in this page only: the admin page runs in a sandbox that has no browser storage, so scans waiting to be sent are lost if you reload or close the page. The tab warns you while the queue has items.
- The check-in time is the time the server received the scan, so a scan that waited in the queue is stamped when it syncs.
- One photo per scan: the camera dialog takes a still picture, not a video stream, and a QR code that is blurred or cut off needs a new photo.
- Check-in is for the owner and editor accounts of the admin; there is no separate door-staff role yet.
- Payouts are a report. The plugin sends no money and does not connect to Stripe Connect or PayPal payouts.
- Owed is the share of (paid total - refunds - this plugin's fee) per order, never below 0. Stripe or PayPal fees are not known to the plugin and are not deducted.
- A period is a calendar month in UTC by payment date. A refund counts in the month the order was paid.
- The report uses today's split rules. **Mark paid** keeps the amount owed at that time, and the report flags it when the amount later changes. Mark a month paid before you edit the rules.
- One row per payee and currency. A payee is identified by payout email, whatever the name.
- A fixed per-ticket amount counts tickets that were not refunded and whose type has a price today. Each rule is capped at the event's base on its own, so several rules together can go above it. Percent rules of one event cannot add up to more than 100.
- Events without split rules do not appear. Orders with a payment problem are left out and counted above the table.
- Payouts and split rules are for owners only: editors do not see them.
- Emails are for owners only too: editors do not see the tab.
- Unsubscribing is a link and a confirm page, not a one-click button, and the mails carry no List-Unsubscribe header, until the core allows forms on plugin pages.
- A link to another site opens a small page with a plain link instead of redirecting; only links to this site redirect.
- When a venue entity changes, the mail says the place changed and points to the event page; it does not name the venue.
- Reminder and thank-you go to orders with an active ticket, never to the waitlist. Campaigns never go to the waitlist either.
- Automatic and campaign mails stop for a person who unsubscribed; ticket confirmations, refunds and waitlist mails still arrive.
- Buys disappear from a campaign's count when the order is anonymised, since the match is by email.

## Build

From the repository root: `scripts/build-plugin.sh plugins/event-tickets`.

## License

Apache-2.0. QR codes are encoded with [github.com/boombuler/barcode](https://github.com/boombuler/barcode) (MIT licence, copyright Florian Sundermann). QR codes are decoded in the page with jsQR 1.4.0 (Apache-2.0, `ui/jsqr.LICENSE`).

# Changelog

## 0.8.2
- A checkout of a plain event (no times) is now capped per visitor connection: by default 2 open bookings and 8 places (the `client_holds` and `client_hold_places` settings). Over the limit the guest is told "Too many open bookings from your connection. Finish or wait a few minutes." and no payment page is opened. Plain-event checkouts have no network limit and no site-wide limit, so a shared office or carrier network and a flood of unpaid checkouts cannot stop the main ticket sale. Without the `client.key` permission nothing changes for plain events: they have no connection limit, as in 0.8.1.
- Tickets widget: each plus and minus button is named for its ticket type ("Fewer Early bird"), the count is announced when it changes, and the connection limit message is shown instead of "Try again later."

## 0.8.1
- Fix: only the first free booking of a time could ever be made, the next ones answered 503 (a free order was stored with an empty pay code, which must be unique). Free orders now have no pay code; migration 010 repairs the existing row.
- Free bookings are capped per visitor: a form token may book 4 times, a connection 20 and a network 60 per hour (connection and network need the `client.key` permission). Over the cap the guest is told "Too many bookings from your connection. Try again later." (429, `free_cap`). New table `free_clients` holds only keyed hashes and a count, deleted by the hourly upkeep once the hour is over.
- Booking addresses need a real domain: `a@b`, `a@localhost` and `a@[127.0.0.1]` are refused.
- Booking mails: the mail job runs every minute instead of every five and sends every queued mail it can reach in its time budget, so a busy day no longer queues confirmations for half an hour.
- Book a time widget: a "+" or "-" that reaches its limit keeps keyboard focus (it is marked unavailable instead of switched off); the total, places left and problems are announced by screen readers; row prices and the total show the same currency.
- The page of a time list may be cached by the site for a few minutes (the counts in it are then old); booking always checks the live numbers and answers "sold out" when a time is gone. An event takes at most 200 bookings an hour; beyond that guests are told it is busy.

## 0.8.0
- Sale window: a ticket type can have a start and an end of its sale (two date-time fields on the type form, read in the event's time zone). Outside the window the type cannot be held, bought, reserved, taken from the waitlist or picked as a seat; the window is checked in the same statement as the capacity, so a direct request is refused too. A hold placed inside the window may still be paid until it expires. The form shows "On sale from ...", "Ends ..." or "Sale ended" and gives no ticket stepper outside the window. Ticket list items carry `sale_state` (`soon`, `on` or `ended`) and, when set, `sale_starts_at` and `sale_ends_at`. A type without a window behaves as before.
- New setting `invoice_details` ("Ask for company details", off by default). When on, the booking form offers "I need an invoice for my company" with company, address and VAT / tax ID. With Stripe the plugin creates a customer with the company name, email and address and turns on invoice creation; the tax ID is printed on the invoice as a custom field "Tax ID". The details are also printed on the confirmation mail, and added as columns `company`, `company_address` and `tax_id` to `attendees.csv` and shown in the Orders tab. PayPal makes no invoice: the company appears on the mail and the CSV only. They are erased with the buyer's name and email after **Keep attendee details for** months.
- Migration 009 adds the sale window columns to ticket types and the company columns to orders. No new permission.
- Upgrading changes nothing for existing sites: the switch is off and no type has a window.

## 0.7.4
- Without the `client.key` permission, unpaid holds of times now have a coarse limit for all visitors together: by default 2 open bookings per time and 12 on the whole site (new settings `slot_holds`, `site_holds`). A guest over it is told "This event is taking many bookings right now. Try again in a few minutes." and no payment page is opened. With `client.key` the per-visitor limit of 0.7.3 applies as before.
- The Times tab warns while `client.key` is not granted.

## 0.7.3
- Unpaid holds of times are limited per visitor and per network: by default a visitor's connection may have 2 open bookings holding 8 places together, and one network 6 bookings and 24 places (new settings `client_holds`, `client_hold_places`, `network_holds`, `network_hold_places`). A first booking is never refused for its size. A guest over the limit is told "Too many open bookings from your connection. Finish or wait a few minutes." and no payment page is opened.
- New permission `client.key` (pseudonymous visitor keys) and migration 008 (`hold_clients`). Updating asks the owner to confirm and to tick the permissions again; until `client.key` is granted the limit is off.
- With `client.key` the host no longer lets browsers cache the plugin's public answers, so the times list and seat map are fetched fresh each time.

## 0.7.2
- Unpaid holds: places are held 5 minutes while a guest pays (new setting `hold_minutes`, 1 to 30). The Stripe page stays open; a payment after the hold takes the places again if they are free, otherwise it is refunded.
- Other people's unpaid holds may take at most half of a time or ticket type (at least 1 place), also for small capacities; the hourly order limit of an event no longer counts other people's unpaid holds, and when it is reached the guest is told the event is busy. There is no per-client limit yet.
- A booking form is valid for 10 minutes; the widgets renew it on their own.
- An owner refund without a list of tickets is recorded correctly, and repeating a refund with a different amount is refused instead of refunding twice.
- Cancel and move links on the guest's booking page only act when the guest clicks them (the browser must send `Sec-Fetch-User`, so the plugin now declares that header); a mail scanner or link preview opening the link sees the confirm page and changes nothing.
- Book a time: refusals, loading and the new total are announced to screen readers, the places-left line no longer stays on the details step, day buttons no longer overlap on narrow phones, name and email fields offer autofill, and each invalid field says what is wrong. The ticket form offers autofill and the busy message too.

## 0.7.1
- The settings form and `hatamoto plugin settings set` now offer `cancel_hours`, `cancel_refund`, `contact_line`, `review_url`, `alert_email` and `slot_window_days`. `cancel_hours` works as a number; a site that stored it as text should set it once more (`settings set event-tickets cancel_hours=24`, or save the form once).
- The plugin asks for 512 memory pages instead of 256, so the first ticket QR image of a fresh instance can no longer fail for lack of memory.
- A guest with too many unpaid bookings for one email is told "Too many open bookings for this email. Finish or wait a few minutes." instead of a generic error.

## 0.7.0
- Guests manage their booking: the confirmation carries a link (when you set an online cancel window) to cancel, refunded in full through Stripe or PayPal or not refunded as you choose, or to move to another time of the same entry with room; each change is mailed to the guest and kept in a log.
- Times tab: schedules per entry (season, days, start times, places, minimum and decision time, booking notice, party size, closed dates, time zone), a week board of every time (booked of places, closed, full, below minimum), one-off times, close and reopen, change the size (never below what is booked), cancel a time (owner only) with a reason: new bookings stop at once, every paid order is refunded through Stripe or PayPal and every guest mailed with a link to pick another time, within minutes; attendees, check-in and the CSV (new `time` column) per time.
- Times: schedules make bookable times with their own capacity, booked per time, with reminder and thank-you mails per time (shown in the schedule's zone) and a below-minimum alert to the owner.
- Book a time: a picker for any entry with times (days with places, times, party, private booking), a no-JavaScript list of the next 14 days, Weekly times and Next times sources, entries list source, and confirmation, ticket page, calendar file, reminder and thank-you per time with the meeting point.

## 0.6.0
- Seating: maps with grid sections (rows, seats per row, price tier, blocked seats) and GA zones in a new Seating tab, bound to ticket types per event. A Seat picker widget lets buyers choose seats, held for 10 minutes with a countdown, and checkout turns the hold into the order; without picking, buyers get the best available seats in their tier. Tickets, mails, check-in, attendees, orders and the CSV show the seat (`seat` column in the CSV).

## 0.5.0
- Emails tab (owner only): automatic event-changed, reminder (24 hours before by default) and thank-you mails, and campaigns sent now or later to a segment (event, ticket type, checked in, bought before, RSVP only, not bought). Campaigns show sent, open, click and 7-day buy counts. Every mail except the ticket confirmation has an unsubscribe link with a confirm page. Bulk mail is paced to about three quarters of the site's mail quota. Event-changed and reminder mails are on by default; the reminder only goes to events that have not started yet.

## 0.4.0
- Payouts: per-event split rules (percent or fixed per ticket), a monthly payouts report per payee and currency, CSV export, mark as paid with date and reference. A report only; no money moves.

## 0.3.0
- Check-in tab with camera QR scan, search, undo and offline queue.

## 0.2.0
- Paid tickets (Stripe, PayPal), orders, refunds, coupons, bundle discounts and fees.

## 0.1.0
- RSVP and free tickets, attendees, waitlist, QR tickets.

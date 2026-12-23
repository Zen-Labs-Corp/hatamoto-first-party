# Changelog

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

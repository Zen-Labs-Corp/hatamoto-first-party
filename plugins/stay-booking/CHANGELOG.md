# Changelog

## Unreleased: admin page and calendar sync

- Admin page with Today, Calendar, Bookings, Rooms and rates, Extras, Channels, Check-in and Emails tabs. Owners see all of them; front desk (editor) sees Today, Calendar, Bookings and Check-in.
- Phone bookings that take a room like the website does, block dates, staff notes, moving a booking to another room, mark arrived and departed, refund or cancel, bookings CSV.
- Edit units, rate plans, seasons, prices, restrictions, fees, extras and the confirmation, cancellation and pre-arrival email texts.
- iCal sync per room type: import from Booking.com, Airbnb, Expedia, Vrbo and Google every 15 minutes, a clash warning on Today, and an export link of your own bookings and blocks.

## Unreleased: guest booking flow

The plugin's first release; its version stays 0.1.0 until it is released.

- Booking pages: search, rooms and rates, guest details, payment hand-off, confirmation and the manage page (`/book`, `/book/details`, `/book/confirmed`, `/my-booking`).
- Payment on Stripe Checkout with a signed webhook; the guest can also pay at the hotel when the owner allows it. Card data never touches the site.
- A room is held while the guest pays; a payment that arrives after the hold ran out takes the room again when it is free, else it is refunded in full.
- Cancellation under the rate plan's rule: a refund up to the deadline, no refund for a non-refundable rate, "Ask us" after the deadline. One refund per booking, however often the button is pressed.
- Emails to the guest (confirmation, cancellation, late-payment refund) and to the hotel (new booking, cancellation, questions, bookings that need attention), from a retrying queue.
- Calendar file (`.ics`) per booking.
- Template helper `from_price` and section `room_from_price` (a room's lowest nightly price for room pages and room cards), hotel and room structured data (JSON-LD).
- Hourly upkeep ends unpaid holds and erases bookings after the retention period.
- The Stripe return address comes only from the site address, never from the request.

# Changelog

## 0.2.1

- When a room has only one rate on offer, the booking page selects it, so **Continue** works at once.
- Pressing **Continue** without a usable rate shows "Choose a rate to continue." above the rates instead of reloading the page silently; the dates and the room are kept.

## 0.2.0

- The confirmation and manage pages show the guest's online check-in link when a registration form is chosen. The desk's Today arrivals and booking details have **Copy check-in link** and **Open** (the admin page cannot open a new tab, so Open shows the link to paste into one).
- Without Stripe keys the booking pages take pay at hotel bookings: rate plans with payment mode pay at hotel are offered when **Allow pay at hotel** is on, and card plans are hidden. "Online booking opens soon" shows only when no plan can be booked. With keys nothing changes. Sites without keys that already have **Allow pay at hotel** on and an active pay at hotel rate plan start taking bookings after this update. The confirmation and manage pages of existing bookings keep working without keys, whatever the setting, and guests can still cancel a booking with nothing to refund or ask the hotel; a cancel that needs a refund is refused until the Stripe keys are set again, so keep the keys while refundable paid bookings are open.
- A room created or published in the admin or through the API appears as a room type at once. A room created with the CLI or a kit appears on the next booking page view (checked at most every 10 minutes).

## 0.1.1

- Shorter plugin description (at most 160 characters) so the plugin can be listed in the directory. 0.1.0 was tagged with a 161-character description and is not listed.

## Unreleased: admin page and calendar sync

- Admin page with Today, Calendar, Bookings, Rooms and rates, Extras, Channels, Check-in and Emails tabs. Owners see all of them; front desk (editor) sees Today, Calendar, Bookings and Check-in.
- Phone bookings that take a room like the website does, block dates, staff notes, moving a booking to another room, mark arrived and departed, refund or cancel, bookings CSV.
- Edit units, rate plans, seasons, prices, restrictions, fees, extras and the confirmation, cancellation and pre-arrival email texts.
- iCal sync per room type: import from Booking.com, Airbnb, Expedia, Vrbo and Google every 15 minutes, a clash warning on Today, and an export link of your own bookings and blocks.

## Unreleased: guest booking flow and check-in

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
- Online check-in: a pre-arrival email, a step-by-step check-in page (arrival, guests, signature), and a page with a QR code and arrival notes after check-in. Registration presets for Spain, Italy, Portugal, Germany and a basic one.
- Document numbers and addresses are sealed with `data.seal` (new permission, SDK 0.30) and opened only for the desk's card, "Show full numbers" and the owner's export.
- Desk: arrivals of a day, a masked registration card with a print view, and an owner-only CSV export per country.
- ID details and signatures are cleared a set number of days after check-out (default 30).

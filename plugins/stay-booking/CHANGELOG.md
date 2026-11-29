# Changelog

## Unreleased: guest booking flow

The plugin's first release; its version stays 0.1.0 until it is released.

- Booking pages: search, rooms and rates, guest details, payment hand-off, confirmation and the manage page (`/book`, `/book/details`, `/book/confirmed`, `/my-booking`).
- Payment on Stripe Checkout with a signed webhook; the guest can also pay at the hotel when the owner allows it. Card data never touches the site.
- A room is held while the guest pays; a payment that arrives after the hold ran out takes the room again when it is free, else it is refunded in full.
- Cancellation under the rate plan's rule: a refund up to the deadline, no refund for a non-refundable rate, "Ask us" after the deadline. One refund per booking, however often the button is pressed.
- Emails to the guest (confirmation, cancellation, late-payment refund) and to the hotel (new booking, cancellation, questions, bookings that need attention), from a retrying queue.
- Calendar file (`.ics`) per booking.
- Template helper `from_price`, hotel and room structured data (JSON-LD).
- Hourly upkeep ends unpaid holds and erases bookings after the retention period.
- The Stripe return address comes only from the site address, never from the request.

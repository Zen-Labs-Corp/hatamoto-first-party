# Changelog

## 0.3.2

Patch release: wording and speed on holiday-home sites.

- The search form says "Find a home" when every active room type is a whole home (it still says "Find a room" on a hotel).
- On a whole home the rate step lists the price lines of each rate (nights, fees, tax included) under its name, as the booking details step does. Hotel rooms keep totals only.
- /my-stay opened without a booking link says to use the link in the booking email, instead of "This link does not work". The house guide still shows only with a valid link.
- The guest calendar of a home is cheaper to build: a day now needs one possible check-out date to count as bookable, not the whole list for every rate. Same grid, about four times less work in the test benchmark.

## 0.3.1

Fix release: load and hold budget, double-booking guard and admin keyboard access.

- A hold reads stale channel feeds for at most 2 seconds in total, and at most two holds per site do so at the same time; the others use the stored calendar.
- The automatic limit of unpaid held bookings now counts per room type or home (three times its active units), so holds on one home no longer stop bookings of another. A number set in the setting still counts all guests together.
- A hold on a home whose channel calendars another request is reading at that moment asks the guest to try again in a moment, instead of holding on the stored nights.
- You get one email when a channel stay lands on nights already booked or held here (needs the contact email).
- The plugin may use up to 32 MiB of memory per instance (was 16 MiB), after a rare failure when starting a card payment.
- Admin Calendar works by keyboard: nights and bars are buttons, the grid scrolls by keyboard, a Block dates button, Esc closes the phone booking and block forms. The Bookings filters have names for screen readers.

## 0.3.0

**Updating asks for your confirmation and clears this plugin's grants: re-grant it after updating.** This release reads two more calendar hosts (outlook.office365.com and *.icloud.com). Hotel sites get two things: the calendar feed alert emails (a feed that keeps failing, and the feed working again) and a filter for our own export read back from a feed, which on room types works by UID only (events carrying our own UID are not stored). The echo filter never removes or changes an event already stored; events leave only when the channel drops them from its calendar. Every other new setting and column defaults to the 0.2.1 behaviour.

- Whole homes: a room entry whose stay kind is "entire place" is sold as one unit. The room sync keeps exactly one unit for it, so a home can never be booked twice for the same nights.
- Arrival and departure weekdays on restrictions (for example Saturday to Saturday), and minimum stays up to 90 nights.
- Turnover nights per room type: nights kept free between two stays, for cleaning.
- A longest stay setting: 30 nights for rooms and 90 for whole homes by default, up to 90 nights when you set it.
- Weekly and monthly discounts on rate plans, applied to stays of 7 and 28 nights or more.
- Guest pages and emails say "home" and "on arrival" for whole homes, and confirmations show the registration number. A home's own check-in and check-out times replace the site times.
- Home pages get VacationRental structured data (type, sleeps, bedrooms, bathrooms, check-in and check-out times, area, registration number as licence number); a site that sells only whole homes marks its home page as a lodging business instead of a hotel.
- Phone bookings can override a changeover day or turnover night rule, with a warning.
- Calendar and balance: a home's booking page shows a two-month calendar (arrival day, then departure day) made of plain radio groups, no script. Only two months are shown; later dates use the date form. Keyboard: arrow keys move through the days of a group.
- Balance payment: a deposit plan takes the rest later. The guest pays it from the manage page, or pays in full at once when arrival is inside the plan's balance window. A paid balance is refunded with the deposit when the booking is cancelled.
- Balance emails: balance due, reminders 7 and 1 days before the due date, balance received, and one owner email when the balance is still unpaid after the due date. Nothing is cancelled automatically.
- Calendar banner and a **Balance due** filter on Bookings and the CSV.
- The migration for this release (007) also adds the columns for the balance payment (due date, paid time, reminders) and the house guide.
- House guide: each whole home has a **Stay info** tab (address, arrival window, directions, door code, wifi). The door code and the wifi password are sealed and write-only. Guests open `/my-stay` from their stay link; the private part shows from **Arrival details shown (days before)** until the day after check-out.
- One pre-arrival email for homes carries the stay link, and the check-in link when online check-in is on.
- iCal: Outlook and iCloud published calendars can be imported. Our own export coming back from a channel is ignored. A home's feeds older than 5 minutes are read again before a hold (2 seconds per feed, the stored data when a read fails).
- Feed alerts: the owner gets one email when a feed fails 3 times in a row and one when it works again (needs the contact email).
- Migration 008 adds the `stay_info` table.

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

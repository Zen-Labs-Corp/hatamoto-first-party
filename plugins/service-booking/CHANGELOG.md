# Changelog

## 0.3.0

- Video appointments: a service can be in person, video or either; each person can have a sealed video link, shown on the confirmed page, the manage page and the confirmation and reminder emails only. A video appointment takes no room.
- `discreet_messages`: pages, emails and the calendar file say "Appointment with {person}" instead of the service name.
- A form link (`intake_form` on a service, `intake_link_key` setting) on the confirmed and manage pages and in the confirmation, changed and reminder emails, which are sent as private mail.
- `ask_birth_date`: an optional or required date of birth, stored sealed and never mailed.
- Follow-up services (`only_after`): bookable only after an arrived or done booking, or a desk record, of the first service.
- Team pages gain profession, regulator, registration number, register link, languages and offers-video fields, printed as search data; `accepting_new` adds `isAcceptingNewPatients` for medical business types.
- Needs SDK 0.36 (a core release reporting SDK 0.36.0 or later). All of it is off by default.

## 0.2.0

- Visits at the customer's address: a service can be set to "At the customer's address" with up to 6 arrival windows. The customer gives a postcode, sees whether you cover it, picks a window and types the address and access notes.
- Areas come from your `service-area` pages (postcode prefixes); an out-of-area postcode gets a notice with your phone and email. The new `area_type` setting names the page type.
- The new `travel_minutes` setting keeps time free for the person before and after each visit at an address.
- The window and the address show on the confirmed and manage pages, in the emails and in the calendar file; moving a visit offers windows.
- The Day tab shows the window, postcode and travel of each visit, and the booking detail shows the address and access notes.
- The first step lists services as radios with their summary, length and price, and asks for the postcode beside them when a service is at the customer's address. The arrival legend uses the day label, the outside-area notice has a call-back button, and the booked page shows the price and, for visits, the free-cancel line.
- After-visit email (off by default): `after_visit_email` and `review_url` send one thank-you with a review link two hours after a visit ends.
- The address, postcode and access notes are cleared with the client by the retention job.

## 0.1.1

- Status warns when the site address is not set: the booking pages say "Online booking is not open" until it is.
- The admin page fits a phone: Desk buttons wrap and wide tables (Vouchers) scroll inside the page.

## 0.1.0

- First version: installs with its tables, permissions and settings.
- Your `team-member` and `service` pages become the team and the service menu, kept in step when a page is saved, hourly, and when the admin page opens.
- Team hours and time off, rooms, and per-service rules (who does it, rooms, buffer, payment rule, test visit) are set from the admin page.
- A day view with one column per person and room: phone bookings, blocks and time off take the person's (and room's) time and refuse a clash.
- The Appointments admin page with the Desk, Clients, Day, Team, Rooms, Services and Status tabs.
- The `service_menu`, `team_grid` and `book_button` sections: the menu by category with prices, lengths and Book links, the team grid, and a Book button for a service or a person.
- Price, bookable and who-does-it lines for every service, and `menu` and `team` template functions for the plugin's own sections.
- `Service` and offer structured data on service pages, and a service list and Book action on the home page where the site prints none.
- Online booking on `/appointments`: choose one to four services, a person or Anyone, and a free time. The time is held while the client enters their details, and nobody is booked twice.
- The test visit rule: a service that needs a test first asks for a test time, unless the client has a passing test record that is recent enough.
- Confirmation, reminder, change and cancellation emails, and a notice to the owner for each new, moved or cancelled booking.
- A calendar file for each booking.
- Move or cancel from the link in the email, on `/my-appointment`.
- Deposits through Stripe Checkout: the client ticks the cancellation policy on a "Secure your booking" step and pays on Stripe's page, and the booking is confirmed by Stripe's signed webhook.
- Card on file: Stripe saves the card, nothing is charged, and the client agrees to the no-show fee.
- Refunds by window: a cancel outside `cancel_window_hours` gives the deposit back, retried every hour if Stripe is down; a cancel inside it keeps the deposit, and the manage page and the email say so. The owner can refund a booking from `POST /admin/bookings/{id}/refund`.
- A payment that cannot be turned into a booking (the time was taken, or the amount differs) is refunded in full.
- The no-show fee: a function the front desk calls to charge the agreed fee off session, once, with a payment link by email when the bank asks the client to confirm.
- Emails for the no-show fee payment link and the fee charged.
- The Status tab warns while services that take a payment cannot be booked online, and shows whether Stripe is in test or live mode.
- A service with a payment rule shows "Call to book" while the Stripe keys are not both set.
- The Desk tab: the day's visits with Arrived, Done, Paid (cash, card or voucher by hand), No-show with the agreed fee, Move, Cancel and, for the owner, Refund.
- The Clients tab: search by name, email or phone, and a client record with visits, sealed notes and test records. Opening a record is audited.
- Owner-only CSV exports of clients and a day's bookings, audited, with spreadsheet formula text neutralised.
- Retention: clients, their notes and test records, and audit rows are deleted after `retention_client_months` and `retention_test_months`; bookings stay without personal data.
- Gift vouchers: buy an amount or a treatment through Stripe Checkout, send it by email on a chosen day with a printable page, and spend it on the deposit when booking online, or for any amount at the desk. Codes are checked with a limit on wrong tries, every spend is one conditional step with a ledger, and a cancel outside the window puts the value back on the voucher.
- A Vouchers tab to list, sell at the desk and redeem vouchers, and an owner-only CSV export.
- Vouchers expire at the end of their last day, never-paid ones are voided, and old ones are deleted after `retention_voucher_years`.

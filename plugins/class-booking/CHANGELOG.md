# Changelog

## 0.1.12

- Front desk: the desk days of the chosen day are listed next to the classes (time, room, booked of capacity, waitlist), so a space that sells day passes and has no classes still shows who is coming. Opening one shows the roster, check-in and no-show as for a class. The empty line reads "Nothing on this day." No setting, permission or migration changes.
- My account: the line "Room hours left in December" (4 of 12) no longer grows with every cancel. Hours put back by a cancel are not counted as a bigger grant, so the "of" stays the size of the plan's grant.
- The receipt of a card payment that was cancelled in time still names the room (it came with an empty subject and body). The booked mail of a desk day says "Booking:" instead of "Class:".
- Timetable and class rules tabs on a site with no class content type (a coworking kit) show empty lists, not a red "could not be read" notice.

## 0.1.11

- Plans include desk days and room hours: a membership product can grant a number of desk days and room hours (or unlimited) for each paid period. The units are granted once per paid invoice and expire at the renewal date, or carry over up to a cap you set.
- A booking spends the plan first. What the plan does not cover is paid by card at the member price in the same Checkout, and a booking the plan covers in full is booked at once, with no payment step.
- Member discount: each plan can take a percentage off rooms and day passes.
- Units come back when a Checkout lapses or expires, and on a cancel made in time while the period lasts. A room booking cancelled in time also refunds its card part.
- My account shows what is left of the plan's days and hours, the renewal date, the plan's member info (door code, wifi, after-hours entry) and the members' event code. Member info and the code are shown only while the plan is active, never on a public page, in an email or in the data export.
- Checkout asks for the billing address and offers a company name and VAT id, and accepts promotion codes made in Stripe. Both are on by default for every Checkout, classes and memberships included. Switch them off with `checkout_business_fields` (the billing address requirement, company name and VAT id) and `checkout_promo_codes`.
- Migration `012_allowances.sql`. New settings `member_event_code`, `checkout_business_fields`, `checkout_promo_codes`. No new permission.
- The `allowance_renewed` email is not part of this release.

## 0.1.10

- Hourly rooms: each room can be opened for booking by the hour (Rooms tab, **Hourly booking**): open hours per weekday, the start step, shortest and longest booking, a gap after each booking, how far ahead and how late a booking may be made, and a price per hour. A half-day price and a day price are caps: the cheaper price applies. The site's time zone setting rules the open hours and clock changes. A room is never booked twice, gap included; a hold and a block are made in one database statement.
- The `/meeting-rooms` page (a page of the site kit, its path is optional) lists the free starts per room and date, and `/book?step=room` holds a slot for `hold_minutes` and pays it in one Stripe Checkout, or leaves it to the desk when the site allows it. A hold that lapses frees the slot; a payment that arrives after the slot was taken is refunded to the card.
- Cancel window: `room_cancel_window_hours` (a room can set its own) is the free-cancel time. A room booking paid by card and cancelled in time is refunded to the card in full; a late cancel refunds nothing unless the owner refunds it.
- Rooms today tab (owner and editor): one day of every hourly room as a grid, with phone booking (pay at the desk or send a payment link), **Block time**, move, cancel and mark paid. Only the owner changes prices, reprices a move or refunds a late cancel.
- Template func `room_from_price` and the section `room_booking`; the account page, the booked, cancelled and receipt emails and the data export list room bookings; each room booking has a calendar file (`.ics`).
- Structured data: a linked space entry prints as a `MeetingRoom` with capacity, size and equipment, and a location entry with public hours as a `LocalBusiness` with opening hours.
- `page_query` has 16 keys now (the host's maximum): `room` and `length` are new, `day` and `time` also carry a room date and start, and the desk-day message `full=1` is now `e=full`.
- Migration `011_hourly.sql`. New settings `room_cancel_window_hours`, `room_step_minutes_default`, `rooms_grid_from`, `rooms_grid_to`. No new permission.

## 0.1.9

- Desk days: a day rule (Timetable tab, **+ Desk days**) opens a room's desks by weekday, hours and number of desks. The new `/day-pass` page shows a strip of the coming days, `day_strip_days` of them, with the desks left; a visitor ticks 1 to 14 dates and holds them together, then pays once in one Checkout. A visitor who is not signed in gives an email on the strip and gets a sign-in link that returns to it; nothing is held for an unproven address.
- Day products: a drop-in or a pack with `applies_to` `kind:day` (Products tab, **Desk days**) pays for desk days only; credits stay session credits and a day pack's credits are spent on dates only. `day_pass_price` is a new template function for the price of one day.
- Cancel window per rule: each day rule has its own free-cancel window (`cancel_hours`, 14 by default). A day paid by card and cancelled in time is refunded to the card for its own share of the purchase, with the state kept on the booking so the hourly upkeep retries a refund Stripe did not take. A studio or desk cancel of a card-paid day returns a day credit instead.
- Late payment: a payment that arrives after its hold lapsed, or for a date that was taken meanwhile, is refunded to the card for that date's share and the customer gets the new email `booking_failed_refunded` (editable on the Emails tab).
- Arrival info: each room has an arrival text (Rooms tab), and the `arrival_default` setting fills in for a room without one. Only the buyer sees it: on the booked screen, in My account and in the booked email. It is never on a public page, in the calendar file or in the data export.
- The booked email for desk days lists the dates; the account page shows an arrival card for upcoming days.
- Migration `010_days.sql`. New settings `day_strip_days`, `arrival_default`. No new permission.

## 0.1.8

- An included booking holds one person. A booking for several people on a class included for the visitor's tier is refused with a note; the waitlist does the same, and an existing included waitlist entry for several people stays listed but is not booked. (The site's access provider reports tiers, not the people a plan covers.)
- A booking that loses a race to the same customer's own booking answers "already booked" from the booking state, not from the database error text.
- Register: "Save register" comes first, so Enter saves the register.
- No migration, no new setting, no new permission.

## 0.1.7

- Public pages use neutral wording: "Please contact us." replaces "Ask the studio.", "Buy in person." and "Or pay in person." replace the studio desk notes, the terms box reads "I accept the waiver and terms", the booked screen says "Please arrive 10 minutes early for your first visit.", and the schedule says "Nothing scheduled", "Nothing matches these filters." and "Show all". The register link error says "Please ask us for a new one."
- The default class-cancelled email reads "Cancelled: {class}, {when}" and "We're sorry: this class had to be cancelled." An email text you edited keeps your wording.
- The `studio_name` setting is titled "Business name" (same key).
- No migration, no new setting, no new permission.

## 0.1.6

- Instructors tab (owner and editor): the email each instructor's register link goes to. It is kept only in the plugin and never shown on the site.
- Register link: before each class its instructor gets an email with a link to the register. The register page lists the booked people as first name and last initial, records In, Late or No, adds walk-ins, works on a phone without JavaScript and stops working at the end of the class's day. Sites need a page at `/register` (the club kit has one); without it no register mail is sent.
- New mail kind `register_link`, editable on the Emails tab.
- The Front desk roster shows each person's register mark and the walk-ins from the register. Desk check-in is unchanged.
- New setting `register_link_hours_before` (default 2, 1 to 24): how many hours before a class its instructor gets the register link by email.
- Privacy: register marks are deleted with the booking and when a customer is anonymised; walk-in names are deleted `retention_months` after the class; an instructor's email is deleted with the instructor entry.
- Migration 009 adds `cb_instructor_emails`, `cb_register`, the register mail marker on sessions and the `register_link` mail kind. Nothing earlier changes.

## 0.1.5

- A booking can hold several named people, each taking a place, at most `max_attendees` per booking (new setting, default 4; set 1 to keep one place per booking with no "Who is coming?" block). All places are taken at once or none. Nothing ticked books one place for the customer, as before.
- Each person uses one credit (one pack must cover all) or one membership class; included covers everyone; at the desk the drop-in price per person. Card checkout still holds one place.
- Class rules may set a youngest and oldest age, checked on the class date from the date of birth.
- People entered are kept for the next booking and can be deleted under My bookings; they are deleted with the customer (retention, account delete). Names show on the front desk register as first name and last initial, never on public pages, mails or calendar files.
- The waitlist keeps a party together: a promotion books the first entry that fits whole and skips bigger ones.
- Migration 008 adds `cb_attendees`, `cb_saved_attendees`, `attendee_count` on bookings and waitlist entries, waitlist attendees, and age columns on class rules. Nothing earlier changes.

## 0.1.4

- New setting `signin_mode: site` (default `own`, nothing changes until the owner switches it). The plugin then identifies its customer through the site's access provider instead of its own emailed link: a customer is found by the provider's id for this plugin, and a new id with the same verified email takes over the existing customer once. Sign-in and account pages are the provider's; the plugin keeps its My bookings card on `/account` and shows a "Sign in to book" link that returns to the class. The own sign-in routes answer 404 in this mode. A provider error, a missing grant or a timeout shows the visitor as signed out, and pages and answers that carry an identity are private and never cached. The provider must share identity; the members plugin in this repository does not do so yet.
- Booking rules for each class (Timetable tab): bookable online or not (a class with no booking lists its time, place and coach with no Book link, and still shows on the front desk register and takes a walk-in), who may book (everyone, signed-in members or chosen tiers) and the tiers it is included for. An included booking costs nothing: it uses no membership class and no credit, and a cancel returns nothing. The rules are checked in the database for booking, the waitlist and checkout; a form cannot choose or change them. The front desk walk-in ignores them.
- New permissions `access.read` (the visitor's level and tiers) and `access.identity` (a warning permission: the provider's per-plugin customer id and verified email, used only in site mode). Existing installs are asked to confirm them when they update, so the owner must approve the new access before 0.1.4 runs.
- The manifest asks for core SDK `^0.32` (was `^0.30`); a host outside that range refuses the plugin.
- Migration 007 adds the booking rules table, the provider id on customers, an included flag on waitlist entries and the `included` booking source.

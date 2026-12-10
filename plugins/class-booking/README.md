# class-booking

Class timetable, online booking with waitlists, class packs and memberships through Stripe, and a front desk for yoga, pilates and fitness studios.

This release has the timetable (rooms, weekly repeating classes, one-off sessions, a cover instructor and a change of time or room), the live public schedule, and online booking: sign-in by emailed link, booking, cancelling, waitlists, emails and a My account page. The shared names (tables, settings, routes, hooks) are in [CONTRACT.md](CONTRACT.md).

## Use

1. Install the plugin from Admin > Settings > Plugins and grant the permissions it asks for.
2. Open its **Settings** tab and set **Time zone** first, for example `Europe/Berlin`. The plugin cannot read the site's zone outside a page run, so until you set one it reads class times in UTC. The Timetable names the zone it uses and warns while it is the default.
3. Open **Class booking** in the admin menu. Your classes and instructors are content entries (types `class` and `instructor`); the plugin only reads them.
4. **Rooms**: add each room with its number of spaces. A room that a class or session uses cannot be deleted; deactivate it instead.
5. **Timetable**: **+ Repeating class** picks a class, an instructor (optional), a room, a weekday, a start time and a length. Saving it creates the classes for the next weeks at once, and the hourly upkeep keeps the window filled (the booking window plus a week). A class at 07:00 stays at 07:00 local time across a clock change.
6. Editing or stopping a repeating class replaces its future classes that nobody has booked. A class that has bookings, or that you moved or covered by hand, keeps its time and is listed so you can deal with it.
7. **+ One-off session** adds a single class on one day. Open any class on the grid to **change its time or room** (its bookings move with it) or to name a **cover instructor**. A room too small for the bookings is refused.

8. **Emails** (owner only): change the subject and the opening text of each email the plugin sends. Leave a field empty for the default. The class details and the links are always added by the plugin. You can use `{name}`, `{class}`, `{when}`, `{studio}` and `{minutes}`.

What customers do:

- **Sign in**: a customer asks for a link by email on `/signin` (or on the booking page) and gets a one-time link that works once and for `signin_link_minutes`. Opening the link shows a Continue button; the button signs the customer in for 30 days on that browser. The answer to the form is the same for every address, so it never says who has an account. There is no password. Each address gets at most `signin_links_per_hour` links an hour, and the plugin sends at most 100 an hour in all; the Class booking page says when that limit is reached.
- **Book**: `/book?session=<id>` (the schedule links there) walks through sign-in, accepting the current terms once per `terms_version` (with an optional name), and one confirm screen that says what the booking uses: an active membership with classes left, else the credit that expires first, else "pay at the desk" when that is on. A class is never booked twice for one customer and never over its capacity, however many people book at once. A customer with nothing to pay with is told to ask the studio: online payment comes in a later release.
- **Cancel**: from My account. The screen says first whether the cancel is free or late. Before `cancel_window_hours` the booking is cancelled and a credit comes back. After it, `late_cancel_rule` decides: `forfeit` keeps the class (a limited membership counts it, an unlimited one only notes it), `free` cancels with the credit back.
- **Waitlist**: a full class has a waitlist for customers with a usable membership or credit (not for pay-at-desk only), up to `waitlist_max` people. When a place opens, right after a cancel or at the next minute's run, the first customer on the list is booked and emailed, until `waitlist_cutoff_minutes` before the class.
- **Emails and calendar**: a booking, a cancel, a late cancel, joining the waitlist and a promotion each send one email, plain text. A booked class gets one reminder at 18:00 studio time the day before (at the next mail run when it was booked later). Each booking has an Add to calendar link (an .ics file).
- **My account** (`/account`): membership and credits, upcoming and past classes with a Cancel link, waitlist places, **Download my data** (a JSON file) and **Delete my account**, which blanks the name, address and phone and cancels future bookings, and keeps the finance rows.

Online payment, memberships bought on the site and the front desk come in later releases.

## Public pages

The schedule is live: it is read from the timetable on every view and never cached. Locale-prefixed addresses such as `/fr/schedule` are cached by the host and are not live.

- `/schedule` shows the week as one list per day, with a tab per day, filters for class, instructor and time of day, and previous and next week (as far ahead as the last scheduled class, and at least the booking window, up to 13 weeks). Spaces are words: "N left", "Full", "Cancelled". A full class links to the waitlist; a class further ahead than the booking window says when booking opens.
- `/` shows the classes still to come today, when the home page has a `class_today` block.
- `/book`, `/signin` and `/account` are the booking pages. The host serves them private and never cached, and the plugin sets one cookie (`s`, the sign-in) on them. Query keys `session`, `step`, `t` and `next` are checked; a value that is not valid is ignored. Kit pages carry the sections `class_book`, `class_signin` and `class_account`; a block with the anchor `class-booking` shows the section of its page, and a page without a block gets it at the end.
- Query keys (`day`, `week`, `class`, `instructor`, `time`) are checked; a value that is not valid is ignored.
- Kit pages carry the blocks: the `schedule` page a `class_schedule` block, the home page a `class_today` block. A block with the anchor `class-booking` shows the schedule too. If `/schedule` has no such block, the schedule is added at the end of the page. The home page never gets a block it did not ask for.
- Sections: `class_schedule`, `class_today`, `class_upcoming`, `class_teaches`, `class_signin`, `class_book` and `class_account`. On a class page a theme prints the next sessions with `{{template "section-dispatch" dict "Type" "class_upcoming" "Content" (dict "class" .ID)}}` and on an instructor page `class_teaches` with `(dict "instructor" .ID)`. They take the entry id; a translated entry has its own id and shows nothing.
- Template funcs `plugin_class_booking_next_sessions <class id>` ("Mon 07:00, Wed 07:00") and `plugin_class_booking_teaches <instructor id>`: plain text for the next seven days, cached with the page, never a count of spaces. An unknown id prints nothing.
- Event structured data: on `/schedule` every listed class (up to 50) is an `Event` under `subjectOf`, with its start and end, place (studio name and room), organizer, status and availability. A class page lists its next seven days with name, start and place only. Set the studio name and the time zone in Settings. The plugin has no address to print.

## Settings

Online booking uses most of these; the payments release uses the rest.

- `studio_name`: printed in emails and on the timetable.
- `currency`: three-letter code (default EUR).
- `timezone`: IANA name, default UTC; empty or unknown means UTC. Set it first.
- `booking_opens_days`: how far ahead classes are generated and bookable (default 14).
- `cancel_window_hours`: free cancellation up to this long before a class (default 12).
- `late_cancel_rule`: `forfeit` keeps the credit, `free` gives it back.
- `waitlist_cutoff_minutes`: the waitlist stops promoting this long before a class (default 120).
- `waitlist_max`: most people on one waitlist (default 10).
- `hold_minutes`: how long a space is held while a customer pays, 30 to 120 (default 30).
- `signin_link_minutes`: life of an emailed sign-in link (default 30).
- `pay_at_desk`: allow booking now and paying in person (default on).
- `terms_path`: local path of your terms or waiver page (default `/waiver`).
- `terms_version`: raise it after a change to the terms so customers accept again.
- `retention_months`: months after the last visit before a customer is anonymised (default 24).
- `signin_mode`: `own`, an emailed link.
- `label_customer`: the word for a customer, for example Client or Member.
- `mail_from_name`: signature name in the mail body; falls back to the studio name.
- `signin_links_per_hour`: sign-in links per address per hour, 1 to 10 (default 3).
- `stripe_secret_key`: write-only, never shown again; used by the payments release.
- `stripe_webhook_secret`: write-only, never shown again; used by the payments release.

## Permissions

- `db`: the plugin's own tables (rooms, repeating classes, sessions and the rest of the data model).
- `settings`: reads its own settings.
- `entities.read`: reads the names of your class and instructor entries; it never writes them.
- `mail.send`: sends the sign-in links and the booking, cancel, waitlist and reminder emails, one recipient per message. The site's mail quota applies (360 recipients an hour by default).
- `log`: writes warnings that name a step and an error code, never a name or an address.

## Data kept

Everything lives in the plugin's own database. This release creates the whole data model. Customers, bookings, credits and the sign-in data are stored from the first sign-in; purchases and memberships are written by the payments release. What each table holds, why, and for how long:

- **Rooms, repeating classes and sessions**: what you enter (room name and spaces, class, instructor, time). They hold no personal data and are kept until you delete them.
- **Customers**: name, email address and an optional phone number, to sign a customer in and to email them about their bookings. Kept while the customer is active; anonymised `retention_months` (24 by default) after the last visit, or at once when the customer uses **Delete my account**. Someone who asked for a link but never signed in, and has nothing else stored, is deleted after 48 hours.
- **Terms acceptances**: the version of your terms a customer accepted and when, to show consent. Kept with the customer.
- **Bookings and attendance**: which customer booked which class, whether they attended or did not show, and how it was paid. Kept with the customer, then anonymised on the same date rule.
- **Credits ledger**: every session credit added or used, append-only, so a balance can be explained. Kept, anonymised with the customer.
- **Purchases**: product, amount, currency, status and method (stripe, cash or card). Finance rows are kept anonymised after the retention period, for tax and accounting.
- **Memberships**: the Stripe customer and subscription ids and the status only. The plugin never receives, stores or logs card data: customers pay on Stripe's pages.
- **Sign-in tokens**: stored hashed, deleted after use or expiry.
- **Auth sessions**: stored hashed, deleted 30 days after last use.
- **Webhook events**: the Stripe event ids already handled, kept 90 days so a repeated delivery changes nothing.
- **Mail queue**: the kind of a message and the booking it belongs to, until it is sent. A sign-in link is sent at once and never queued.
- **Rate counters**: how many sign-in links an address or the whole site asked for in an hour. The address is stored only as a keyed hash. Kept 2 hours.
- **Mail templates**: the subject and opening text you changed on the Emails tab. Kept until you restore the default.
- **Signing key**: one random key the plugin makes for its form tokens and calendar links. It is never shown.
- **Audit log**: the staff user id and role, the action and the row it touched; it never holds customer data.
- **Retention**: **Delete my account** anonymises one customer at once: name, address and phone go, future bookings are cancelled, the waitlist, sign-in links and sessions are dropped, and the credits, purchases, memberships, terms acceptances and past bookings stay for your records. The job that anonymises customers `retention_months` after the last visit still ships in a later release.

## Limits

- Up to 500 repeating classes generate sessions; the hourly upkeep works in batches within a few seconds and resumes where it stopped.
- The Timetable shows one week at a time, at most 500 classes in it, and up to 1000 class and instructor entries in the pickers.
- A moved or covered class is not changed by a later edit of its repeating class.
- The `/book` page must exist: its address gives the plugin the site's origin, for the links in emails and to check where a form comes from. Without it no sign-in email goes out; the Class booking page warns about it.
- Locale-prefixed addresses such as `/fr/book` are not covered by the page paths, so they show no booking screens.
- Emails are plain text. The sign-in email is sent at once and not retried; the other emails are queued and retried for a while.
- The public schedule pages as far ahead as the last scheduled class (and at least the booking window, up to 13 weeks) and shows at most 500 classes in a week; the Event data holds at most 50 classes.

## Build

From the repository root: `scripts/build-plugin.sh plugins/class-booking`.

The tests that need a real database run when `CLASS_TEST_DATABASE_URL` is set to a database where the role is not a superuser and can create a schema; without it they are skipped.

## License

Apache-2.0.

# class-booking

Class timetable, online booking with waitlists, class packs and memberships through Stripe, and a front desk for yoga, pilates and fitness studios.

This release has the front desk and customer list, the timetable (rooms, weekly repeating classes, one-off sessions, a cover instructor and a change of time or room), the live public schedule, online booking (sign-in by emailed link, booking, cancelling, waitlists, emails and a My account page) and online payment through Stripe: products, class packs, an intro offer and memberships. The shared names (tables, settings, routes, hooks) are in [CONTRACT.md](CONTRACT.md).

## Use

1. Install the plugin from Admin > Settings > Plugins and grant the permissions it asks for.
2. Open its **Settings** tab and set **Time zone** first, for example `Europe/Berlin`. The plugin cannot read the site's zone outside a page run, so until you set one it reads class times in UTC. The Timetable names the zone it uses and warns while it is the default.
3. Open **Class booking** in the admin menu. Your classes and instructors are content entries (types `class` and `instructor`); the plugin only reads them.
4. **Rooms**: add each room with its number of spaces. A room that a class or session uses cannot be deleted; deactivate it instead.
5. **Timetable**: **+ Repeating class** picks a class, an instructor (optional), a room, a weekday, a start time and a length. Saving it creates the classes for the next weeks at once, and the hourly upkeep keeps the window filled (the booking window plus a week). A class at 07:00 stays at 07:00 local time across a clock change.
6. Editing or stopping a repeating class replaces its future classes that nobody has booked. A class that has bookings, or that you moved or covered by hand, keeps its time and is listed so you can deal with it.
7. **+ One-off session** adds a single class on one day. Open any class on the grid to **change its time or room** (its bookings move with it) or to name a **cover instructor**. A room too small for the bookings is refused.

8. **Emails** (owner only): change the subject and the opening text of each email the plugin sends, including the receipt, the cancelled class and the failed membership payment. Leave a field empty for the default. The class details and the links are always added by the plugin. You can use `{name}`, `{class}`, `{when}`, `{studio}`, `{minutes}` and `{product}`.
9. **Products** (owner only): add what you sell. A **drop-in** is one class, a **pack** has several classes and a validity, an **intro offer** is a pack a customer can buy once, a **membership** renews every month with a number of classes per week or month (or unlimited). Each product applies to all classes or to one class category. The price is in the `currency` setting. Saving a product creates its Product and Price in Stripe; the Stripe column says Synced, Pending (the hourly upkeep retries) or Off (no keys). **Archive** stops selling a product; past purchases keep it. The `/pricing` and `/new-here` pages show the products (add the `class_pricing` section, or use `plugin_class_booking_from_price`).
10. **Stripe** (owner only): shows whether the keys are saved, test or live mode, when a webhook was last seen, the webhook address and the events to select. See Stripe setup below.
11. **Cancel session**: open a class on the grid and cancel it. Every booking is cancelled and every customer who was booked is emailed. A booking paid by card, or made with a drop-in, intro or pack credit, gets the class back as a credit on the same purchase; an unpaid pay-at-desk or a membership booking gets no credit (a limited membership no longer counts it).
12. **Refunds** are made in Stripe. A full refund voids the unused credits of that purchase; a partial refund is noted and changes nothing.
13. **Front desk**: lists the classes of a day (today by default, with arrows to move). Open one for its roster: each client, what the booking pays with (a membership, a pack with its classes left, a card payment, or "Pay at desk" with the price) and a tag on a first class. **Check in** marks a client as attended; a no-show can be turned into a check-in. **No-show** is offered once the class has started and follows the late-cancel rule: a limited membership counts the class, an unlimited one only notes it. **+ Walk-in** finds a customer by name or email, or adds a new one, and books them with the same booking rule as online, so a full class is refused; the owner (not an editor) can choose **Add anyway** to go over the spaces, and that is recorded. **Paid at desk** records cash or card for a pay-at-desk booking, at the product the customer picked when they booked (the intro offer or a drop-in, with its credits) and its price; **+ Walk-in** also picks the product the client pays at the desk with (a drop-in, the intro offer for a first visit, or a pack); without a choice (the picker left as it is) it is the lowest drop-in, else the intro offer for a first visit, else the cheapest pack. A client with credits or a membership still books from those. **Paid at desk** records that product, with its credits, at its price. The roster shows that price on each pay-at-desk row. **Cancel booking** cancels one client, with an option to waive a late cancel. **Cancel session** and **Cover instructor** work as on the Timetable.
14. **Customers**: a searchable list (50 a page, **More** loads the next) with last visit, credits and membership. **+ Customer** adds a customer without sending a sign-in email. Open a customer to see credits, recent classes and purchases, and to sell a pack or the intro offer paid in person (cash or card; a repeated click records one sale; memberships are sold online only). A sale also pays the customer's open pay-at-desk bookings (checked in, or not yet over), earliest first, up to the credits sold and within their validity; a pack for one category only pays a booking that named it. The owner can **Delete customer**, which anonymises them at once as Delete my account does, and **Export CSV** (owner only): the page cannot download, so it shows an address to copy and open in a new tab. The file holds up to 10,000 customers and 700 KiB; a larger list is refused. Text cells that a spreadsheet could run as a formula are prefixed with a quote.

15. **Booking rules** (Timetable tab, below the repeating classes): one row per class, saved on its own. **Booking**: Bookable, or No booking, which lists the class with its time, place and coach and no Book link (the front desk still sees it and can add a walk-in). **Who may book**: everyone, signed-in members, or chosen tiers (a list of tier names). **Included for tiers**: a customer who holds one of these tiers books at no charge: the booking uses no membership class and no credit, shows as Included on the roster, and a cancel returns nothing. An included booking holds one person (the access provider reports tiers, not the people a plan covers); a booking or waitlist entry for several people on an included class is refused. A class with no row, or a row that says Bookable, everyone and no included tiers, behaves as before. The rules read the visitor's level and tiers from the site's access provider, so members-only, chosen-tier and included rules need **Sign-in mode: site**; with the emailed link every visitor counts as not a member, so a members-only class is bookable only from the front desk. The front desk's walk-in ignores every rule.
16. **Site sign-in** (`signin_mode` set to `site`, off by default): the plugin identifies the customer through the site's access provider (an access plugin that shares identity, for example a members plugin with identity sharing) instead of its own emailed link. Sign-in and account pages come from the provider; the plugin adds only its My bookings card to `/account` and shows a "Sign in to book" link that returns to the class. `POST /signin`, the emailed link, `POST /verify` and `POST /signout` answer 404 in this mode. A customer is found by the provider's id for this plugin; a new id with the same verified email takes over the existing customer once, so bookings and credits are kept. Anything that goes wrong reading the provider (no provider, no grant, an error or a timeout) shows the visitor as signed out, and a page with a customer in it is never cached. Switching the mode back to `own` keeps every customer.
17. **Instructors** (owner and editor): lists each instructor entry with an email field. That email is where the register link goes. It is kept only in the plugin, never shown on the site, and removed with the instructor entry or by clearing the field. The link needs a page at `/register` on the site.
18. **Register link**: when an instructor has an email (Instructors tab) and the site has a page at `/register` (the club kit has one), the instructor gets an email `register_link_hours_before` hours before each class with a link to that class's register. The register lists the booked people as first name and last initial, marks each In, Late or No, and adds walk-ins. It works on a phone without JavaScript and stops working at the end of the class's day, or when the class gets another instructor, who then gets a new link. The Front desk roster shows the marks and the walk-ins; desk check-in stays separate and is not changed by the register.

19. **Desk days** (Timetable tab, below the repeating classes, owner and editor): **+ Desk days** opens a room's desks. Pick a title, the days of the week, the hours, the number of desks (empty uses the room's spaces), the room and how many hours before the start a cancel is still free. Saving makes one rule per ticked day and generates the coming days like a repeating class; unticking a day stops it. A product with **Applies to: Desk days** (a drop-in or a pack) sells them. Each room on the Rooms tab has **Arrival info (shown to buyers only)**, up to 1000 characters; the `arrival_default` setting is used for a room with none.
20. **Hourly rooms** (Rooms tab, **Hourly booking** under each room): tick **Open for hourly booking**, add the open hours of each weekday, the start step, the shortest and longest booking, the gap after a booking, the price per hour (owner only) and, if you like, a half-day and a day price: the cheaper price applies. The **Time zone** setting rules the open hours and clock changes. The **Rooms today** tab shows the day as a grid; use **Phone booking** (pay at the desk or send a payment link), **Block time**, **Move**, **Cancel booking** and **Mark paid**. Only the owner changes prices or refunds a late cancel.

What customers do:

- **Sign in**: a customer asks for a link by email on `/signin` (or on the booking page) and gets a one-time link that works once and for `signin_link_minutes`. Opening the link shows a Continue button; the button signs the customer in for 30 days on that browser. The answer to the form is the same for every address, so it never says who has an account. There is no password. Each address gets at most `signin_links_per_hour` links an hour, and the plugin sends at most 100 an hour in all; the Class booking page says when that limit is reached.
- **Book**: `/book?session=<id>` (the schedule links there) walks through sign-in, accepting the current terms once per `terms_version` (with an optional name), and one confirm screen that says what the booking uses: an active membership with classes left, else the credit that expires first, else "pay at the desk" when that is on and a product fits it. A class is never booked twice for one customer and never over its capacity, however many people book at once. A customer with nothing to pay with, when Stripe is set up, picks a product on a pay step (a pack, the intro offer, a drop-in or a membership) and pays on Stripe's page; the place is held for `hold_minutes` while they pay, and "Choose another way" releases it. Pay at the desk is offered online only when a drop-in, or an intro offer the customer may still have, exists: the booking remembers that product and the booked screen says "You pay EUR X at the desk." When nothing fits the desk and nothing is for sale online, the customer is told to contact you, and a hand-made request for a desk booking is refused. Without Stripe keys the customer is told to contact you (or pays at the desk when that is on and a product fits).
- **Who is coming**: when `max_attendees` is above 1, or the class has an age range, the booking screen asks "Who is coming?". A customer ticks people saved earlier or adds a first name and date of birth; each person takes one place, and nothing ticked books one place for the customer. A booking for several people uses one credit or one membership class for each person, and a full class's waitlist keeps the party together. My account lists the saved people with a **Delete** button.
- **Cancel**: from My account. The screen says first whether the cancel is free or late. Before `cancel_window_hours` the booking is cancelled and a credit comes back. After it, `late_cancel_rule` decides: `forfeit` keeps the class (a limited membership counts it, an unlimited one only notes it), `free` cancels with the credit back.
- **Waitlist**: a full class has a waitlist for customers with a usable membership or credit (not for pay-at-desk only), up to `waitlist_max` people. When a place opens, right after a cancel or at the next minute's run, the first customer on the list is booked and emailed, until `waitlist_cutoff_minutes` before the class.
- **Emails and calendar**: a booking, a cancel, a late cancel, joining the waitlist and a promotion each send one email, plain text. A booked class gets one reminder at 18:00 studio time the day before (at the next mail run when it was booked later). Each booking has an Add to calendar link (an .ics file).
- **My account** (`/account`): membership (with a **Manage membership** link to Stripe's billing page for the card, invoices and cancelling) and credits, receipts, upcoming and past classes with a Cancel link, waitlist places, **Download my data** (a JSON file) and **Delete my account**, which blanks the name, address and phone and cancels future bookings, keeps the finance rows, and lands on the sign-in page with "Your account was deleted."
- **Desk days**: `/day-pass` shows a strip of the coming days (`day_strip_days`, 14 by default) with the desks left. A visitor ticks 1 to 14 dates and presses **Update** to see the total, then holds them (a visitor who is not signed in gives an email and gets a sign-in link that brings them back to the strip), accepts the house rules and pays once in one Checkout, or uses day credits, or pays at the desk. The hold lasts `hold_minutes`. Cancelling is free until the rule's window; a day paid by card and cancelled in time goes back to the card. The arrival text appears only to the buyer: on the booked screen, in My account and in the booked email.

Reports come in later releases.

## Stripe setup

1. In Stripe, use **test keys** first. Save the secret key (`sk_test_` or `rk_test_`) in this plugin's settings as `stripe_secret_key`. A restricted key needs write access to Checkout Sessions, Products, Prices, Customers, the customer portal and **Subscriptions** (Delete my account cancels the member's subscription; without it the subscription is kept and retried every hour).
2. Add a webhook endpoint in Stripe at `<your site>/p/class-booking/stripe/webhook` and select these 9 events: `checkout.session.completed`, `checkout.session.async_payment_succeeded`, `checkout.session.async_payment_failed`, `checkout.session.expired`, `invoice.paid`, `invoice.payment_failed`, `customer.subscription.updated`, `customer.subscription.deleted` and `charge.refunded`. Save its signing secret (`whsec_`) as `stripe_webhook_secret`. Both keys must be saved before anything is sold; the Stripe tab says when they are.
3. Save the customer portal settings once in Stripe (in test mode too), so **Manage membership** can open.
4. Switch on Stripe's emails for renewal receipts.
5. Buy a pack and a membership with a Stripe test card, then check the Stripe tab shows a webhook seen. Only then switch to live keys.
6. When you switch between test and live keys, also replace the webhook signing secret with the one of the live endpoint (add the same endpoint in live mode). The plugin notices the new mode on the next Stripe, Products or checkout page view (or the hourly upkeep), forgets the Stripe product and price ids made in the other mode and creates them again in the new one, and ignores a member's Stripe customer id of the other mode (it is kept until that member buys in the new mode, which replaces it with the id made in the new mode); the Products tab shows each product as pending until then. Memberships bought in test mode stay in Stripe's test mode and are not billed live.

Without both keys the plugin behaves as before: the pricing pages list the products without selling them, and a booking is made with a membership, a credit or at the desk.

## Public pages

The schedule is live: it is read from the timetable on every view and never cached. Locale-prefixed addresses such as `/fr/schedule` are cached by the host and are not live.

- `/schedule` shows the week as one list per day, with a tab per day, filters for class, instructor and time of day, and previous and next week (as far ahead as the last scheduled class, and at least the booking window, up to 13 weeks). Spaces are words: "N left", "Full", "Cancelled". A full class links to the waitlist; a class further ahead than the booking window says when booking opens.
- `/` shows the classes still to come today, when the home page has a `class_today` block.
- `/pricing` and `/new-here` list the products you sell, with a price, what it includes, and for a membership how it renews. A signed-in customer buys from there; the `class_pricing` section shows them. After paying on Stripe the customer returns to `/pricing` and sees a thanks line (the purchase shows in My account once Stripe confirms it). Query keys `product` and `step` are checked.
- `/register` is the instructor's register page. The host serves it private and never cached. It reads the query keys `t` (the link token) and `step` (`saved`); a link that is not valid, expired or for another class shows "This register link has expired or is not valid." and no names. The emailed link is `/p/class-booking/register/<token>`, which answers 403 when the token is not valid and otherwise moves to `/register`.
- `/meeting-rooms` is the hourly rooms page of the site kit (the path is optional and comes from the kit's page); `/book?step=room` is where a held slot is paid. Both are private and never cached. Query keys `room`, `length`, `day` and `time` are checked.
- `/book`, `/signin` and `/account` are the booking pages. The host serves them private and never cached, and the plugin sets one cookie (`s`, the sign-in) on them. Query keys `session`, `step`, `t`, `next` and `owing` are checked; a value that is not valid is ignored. Kit pages carry the sections `class_book`, `class_signin` and `class_account`; a block with the anchor `class-booking` shows the section of its page, and a page without a block gets it at the end.
- Query keys (`day`, `week`, `class`, `instructor`, `time`) are checked; a value that is not valid is ignored.
- Kit pages carry the blocks: the `schedule` page a `class_schedule` block, the home page a `class_today` block. A block with the anchor `class-booking` shows the schedule too. If `/schedule` has no such block, the schedule is added at the end of the page. The home page never gets a block it did not ask for.
- Sections: `class_pricing`, `class_schedule`, `class_today`, `class_upcoming`, `class_teaches`, `class_signin`, `class_book`, `class_account` and `class_register`. On a class page a theme prints the next sessions with `{{template "section-dispatch" dict "Type" "class_upcoming" "Content" (dict "class" .ID)}}` and on an instructor page `class_teaches` with `(dict "instructor" .ID)`. They take the entry id; a translated entry has its own id and shows nothing.
- Template funcs `plugin_class_booking_next_sessions <class id>` ("Mon 07:00, Wed 07:00") and `plugin_class_booking_teaches <instructor id>`: plain text for the next seven days, cached with the page, never a count of spaces. An unknown id prints nothing. `plugin_class_booking_from_price` prints the lowest price you sell, for example "from EUR 22".
- Event structured data: on `/schedule` every listed class (up to 50) is an `Event` under `subjectOf`, with its start and end, place (studio name and room), organizer, status and availability. A class page lists its next seven days with name, start and place only. Set the studio name and the time zone in Settings. The plugin has no address to print.

## Settings

Booking and payment use these.

- `studio_name`: shown as "Business name"; printed in emails and on the timetable.
- `currency`: three-letter code (default EUR).
- `timezone`: IANA name, default UTC; empty or unknown means UTC. Set it first.
- `booking_opens_days`: how far ahead classes are generated and bookable (default 14).
- `cancel_window_hours`: free cancellation up to this long before a class (default 12).
- `late_cancel_rule`: `forfeit` keeps the credit, `free` gives it back.
- `waitlist_cutoff_minutes`: the waitlist stops promoting this long before a class (default 120).
- `waitlist_max`: most people on one waitlist (default 10).
- `max_attendees`: most attendees one booking holds, 1 to 10 (default 4); 1 keeps one place per booking.
- `register_link_hours_before`: hours before a class its instructor gets the register link by email, 1 to 24 (default 2).
- `hold_minutes`: how long a space is held while a customer pays, 30 to 120 (default 30).
- `day_strip_days`: how many days the desk-day strip shows, 1 to 60 (default 14).
- `arrival_default`: arrival info for buyers of a desk day when the room has none, up to 1000 characters; never shown on public pages.
- `room_cancel_window_hours`: hours before an hourly room booking that cancelling is free and refunded, 0 to 168 (default 24); a room can set its own.
- `room_step_minutes_default`: start step of an hourly room, 15, 30 or 60 minutes (default 30); a room can set its own.
- `rooms_grid_from`: first hour of the Rooms today grid, `HH:MM` (default 08:00).
- `rooms_grid_to`: last hour of the grid, `HH:MM`, after the start (default 20:00).
- `member_event_code`: a code shown only to customers with an active plan, on My account, up to 64 characters.
- `checkout_business_fields`: Checkout asks for the billing address and offers a company name and VAT id (default on).
- `checkout_promo_codes`: Checkout accepts promotion codes made in Stripe (default on).
- `signin_link_minutes`: life of an emailed sign-in link (default 30).
- `pay_at_desk`: allow booking now and paying in person (default on).
- `terms_path`: local path of your terms or waiver page (default `/waiver`).
- `terms_version`: raise it after a change to the terms so customers accept again.
- `retention_months`: months after the last visit before a customer is anonymised (default 24).
- `signin_mode`: `own`, an emailed link, or `site`, the site's own sign-in (needs an access provider that shares identity).
- `label_customer`: the word for a customer, for example Client or Member.
- `mail_from_name`: signature name in the mail body; falls back to the studio name.
- `signin_links_per_hour`: sign-in links per address per hour, 1 to 10 (default 3).
- `stripe_secret_key`: write-only, never shown again; the Stripe API key (see Stripe setup).
- `stripe_webhook_secret`: write-only, never shown again; the signing secret of the webhook endpoint.

## Permissions

- `db`: the plugin's own tables (rooms, repeating classes, sessions and the rest of the data model).
- `settings`: reads its own settings.
- `entities.read`: reads the names of your class and instructor entries; it never writes them.
- `mail.send`: sends the sign-in links and the booking, cancel, waitlist and reminder emails, one recipient per message. The site's mail quota applies (360 recipients an hour by default).
- `log`: writes warnings that name a step and an error code, never a name or an address.
- `http.fetch`: calls the Stripe API (api.stripe.com only) to create products, prices, Checkout and billing portal sessions. Customers are sent to Stripe's own pages, which the plugin only links to. The webhook reads the `stripe-signature` header to check that an event comes from Stripe.
- `access.read`: reads the visitor's level and tiers from the site's access provider. Updating an installed copy asks the owner to confirm this new access.
- `access.identity`: Handle with care. Reads the provider's per-plugin customer id and verified email, only when Sign-in mode is `site`. Updating an installed copy asks the owner to confirm this new access.

## Data kept

Everything lives in the plugin's own database. This release creates the whole data model. Customers, bookings, credits and the sign-in data are stored from the first sign-in; purchases and memberships are written when a customer pays. What each table holds, why, and for how long:

- **Rooms, repeating classes and sessions**: what you enter (room name and spaces, class, instructor, time). They hold no personal data and are kept until you delete them.
- **Customers**: name, email address and an optional phone number, to sign a customer in and to email them about their bookings. Kept while the customer is active; anonymised `retention_months` (24 by default) after the last activity, or at once when the customer uses **Delete my account** or the owner deletes the customer. Last activity is the latest of sign-in, booking, class, purchase and creation. A customer is kept while a membership is active or past due, credits are unused or a booking is ahead. Customers added at the front desk are kept the same way. A keyed one-way hash of the address (lower case, without a `+tag`, without dots for Gmail; the key is a secret of this install) is also stored, and kept after **Delete my account** for a customer who used the intro offer or came to a class, so the offer stays one per person. Someone who asked for a link but never signed in, and has nothing else stored, is deleted after 48 hours.
- **Site sign-in id**: in `site` mode a customer row also holds the access provider's per-plugin id (a keyed hash, not reversible and different in every plugin) and the verified email the provider reported. The id is cleared when the customer is anonymised. Kept with the customer.
- **Booking rules**: per class, whether it is bookable online, who may book and the tiers it is included for. No personal data; kept until you change or reset a rule.
- **Desk days and arrival text**: a day rule (title, weekday, hours, desks, cancel window) and the arrival text of a room are what you enter. A desk-day booking is stored like a class booking. The arrival text is owner content on the room, kept until you change it; it is shown only to the customer who booked and is not part of the customer export.
- **Attendees**: for a booking with named people, each person's first name and date of birth, to count the places and to check a class's age range. Kept with the booking until the customer is anonymised (`retention_months` after the last activity; a customer with an active membership or unused credits is kept longer, as above). The people a customer saved for the next booking are kept until the customer deletes them under My account or is anonymised. A waitlist entry holds its party until it is booked or removed. Names show only on the front desk register (first name and the customer's last initial) and in the customer's own download and booking pages, never on a public page, in an email, a calendar file or the audit log.
- **Register**: for a class with an instructor link, the mark (In, Late or No) of each booked person or booking, and the name (first name and last initial) of anyone the instructor adds as a walk-in, to keep the class register. A mark is deleted with its booking and when the customer is anonymised; a walk-in name is deleted `retention_months` after the class. Walk-ins have no account and no email.
- **Instructor emails**: the address an instructor's register link goes to, kept only for that mail. It is never shown on the site and is deleted with the instructor entry or when you clear it on the Instructors tab.
- **Room bookings and blocks**: a room booking is stored like a class booking, with the room, the time and the price held; it is kept and anonymised with the customer (`retention_months`). A block you add on the Rooms today tab (room, time, note) holds no personal data and is deleted 30 days after it ends.
- **Terms acceptances**: the version of your terms a customer accepted and when, to show consent. Kept with the customer.
- **Bookings and attendance**: which customer booked which class, whether they attended or did not show, and how it was paid. Kept with the customer, then anonymised on the same date rule.
- **Credits ledger**: every session credit added, used, returned, refunded or expired, append-only, so a balance can be explained. Kept, anonymised with the customer.
- **Purchases**: product, amount, currency, status and method (stripe, cash or card; a desk sale and a desk payment are cash or card, with the staff user in the audit log), and for a Stripe payment the Stripe checkout, payment intent and invoice ids, kept for accounting. Finance rows are kept anonymised after the retention period, for tax and accounting.
- **Memberships**: the Stripe customer and subscription ids, the status and the period end only. The plugin never receives, stores or logs card data: customers pay on Stripe's pages.
- **Sign-in tokens**: stored hashed, deleted after use or expiry.
- **Auth sessions**: stored hashed, deleted 30 days after last use.
- **Webhook events**: the Stripe event id and type already handled, kept 90 days so a repeated delivery changes nothing.
- **Mail queue**: the kind of a message and the booking it belongs to, until it is sent. A sign-in link is sent at once and never queued.
- **Rate counters**: how many sign-in links an address or the whole site asked for in an hour. The address is stored only as a keyed hash. Kept 2 hours.
- **Mail templates**: the subject and opening text you changed on the Emails tab. Kept until you restore the default.
- **Signing key**: one random key the plugin makes for its form tokens and calendar links. It is never shown.
- **Audit log**: the staff user id and role, the action and the row it touched; it never holds customer data. Actions: walk-in, check-in, no-show, desk payment, booking cancel, customer added, desk sale and customer anonymised (by the owner, or by the retention job as the system). A line holds the row id and a short detail such as the method, and never a name or an address.
- **Customer export**: the owner's CSV (name, email, phone, dates, credits, membership). The plugin builds it when asked and does not store it; what you do with the file is up to you.
- **Retention**: **Delete my account** anonymises one customer at once: name, address, phone and the names and dates of birth of attendees go, future bookings are cancelled, the waitlist, sign-in links and sessions are dropped, and the credits, purchases, memberships, terms acceptances and past bookings stay for your records. It clears the Stripe customer id and cancels the customer's Stripe subscriptions; if Stripe cannot be reached the account is still deleted and the hourly upkeep retries the cancellation. The retention job runs in the hourly upkeep, anonymises customers `retention_months` after their last activity in batches, and does the same as **Delete my account**; purchases and credit amounts stay without a name or address.

## Limits

- A booking holds at most 10 people (`max_attendees` sets the limit, 4 by default) and a customer saves at most 20. Card checkout holds one place.
- The customer list shows 50 a page. The CSV export holds at most 10,000 customers and 700 KiB.
- Up to 500 repeating classes generate sessions; the hourly upkeep works in batches within a few seconds and resumes where it stopped.
- The Timetable shows one week at a time, at most 500 classes in it, and up to 1000 class and instructor entries in the pickers.
- A moved or covered class is not changed by a later edit of its repeating class.
- The `/book` page must exist: its address gives the plugin the site's origin, for the links in emails and to check where a form comes from. Without it no sign-in email goes out; the Class booking page warns about it.
- Locale-prefixed addresses such as `/fr/book` are not covered by the page paths, so they show no booking screens.
- Emails are plain text. The sign-in email is sent at once and not retried; the other emails are queued and retried for a while.
- The public schedule pages as far ahead as the last scheduled class (and at least the booking window, up to 13 weeks) and shows at most 500 classes in a week; the Event data holds at most 50 classes.
- Hourly rooms: one indexed query per date; the page reads at most 16 query keys (the host's maximum). A room booking has no waitlist.
- Desk days: the public `/day-pass` strip shows one desk room, the first day rule's. A locale-prefixed `/day-pass` such as `/fr/day-pass` is not live. A studio or desk cancel of a card-paid day returns a day credit, not money to the card. The front desk does not list day sessions. Checkout takes the email and the house rules only; promo codes and business fields are not part of this release.

- **Consumer rules**: the renewal terms of a membership (price, that it renews every month, and how to cancel) are shown before payment and again on the receipt, but you check the rules that apply where you sell (for example the EU and UK, or the US ROSCA). Taxes are Stripe's own. There are no coupons, gift cards or membership freeze. A customer cancels a membership from My account, in Stripe's billing page. A receipt email is sent for each payment.

## Build

From the repository root: `scripts/build-plugin.sh plugins/class-booking`.

The tests that need a real database run when `CLASS_TEST_DATABASE_URL` is set to a database where the role is not a superuser and can create a schema; without it they are skipped.

## License

Apache-2.0.

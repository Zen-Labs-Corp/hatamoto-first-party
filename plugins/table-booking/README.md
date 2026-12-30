# table-booking

Table and experience booking with deposits or card guarantees, private-space enquiries, gift cards and menus with diet tags, paid through your own Stripe.

Status: guests can book a table and pay for it. This version sets up the venue (services, areas, tables, combinations and closed dates), shows menus (the menu board with a diet filter and allergens, menu structured data and QR code posters) and takes bookings: guests pick a time, give their details and get a confirmation email, and can change or cancel until the cut-off. Deposits, card guarantees and prepaid experiences are taken through your own Stripe account. Guests can also ask about private spaces and large parties through an enquiry form, and you answer, ask for a deposit and hold the date from the admin page. Guests can also buy gift cards, which arrive by email on a date they choose and can be redeemed at the desk or against a booking deposit. The shared names (content types, sections, page paths, routes, settings, data model) are fixed in [CONTRACT.md](CONTRACT.md).

## Use

1. Install the plugin from Admin > Settings > Plugins.
2. Grant the permissions it asks for. Database is needed for Setup.
3. Open the Settings tab and fill in the venue, currency, time zone, booking window, cut-off, online party limit, hold time and default walk-in share.
4. Open the Setup tab and add, in this order:
   - Services: the days, first and last seating, how long a table is kept for parties of 1-2, 3-4, 5-6 and 7+, how many covers are seated per 15 minutes, the mode and the share held for walk-ins (leave it empty to use the default walk-in share from Settings). In tables mode guests get tables; in covers mode only guests are counted, against a cap per 15 minutes.
   - Areas: a name, a short code, and whether guests can pick it online.
   - Tables: a label, an area, the fewest and most seats, and whether it can be booked online.
   - Combinations: tables that can be pushed together, with the party sizes they take.
   - Closed dates: a first and last day, for the whole day or for one service, with a reason.

5. Menus: add `menu` entries under Content. Each has items with a section, name, description, price, diets, allergens, an optional photo and a sold out tick, plus an optional "Valid on" date. In Settings choose the allergen list, write your allergen notice and set the date you last checked the allergen information.
6. Place the `menu_board` section on `/menu` (and on the home page if you like). Place it again with `show` set to `allergens` on `/allergens` to print the allergen key.
7. Open the Menus tab to show a QR code poster for all menus, for one menu, or for a table label, and print it with your browser (Ctrl+P or Cmd+P) or right-click the code to save it.

8. Booking: the plugin adds the pages `/reserve`, `/reserve/details`, `/reserve/confirmed` and `/my-reservation` as soon as they exist on your site (they come with the restaurant kit; a page you create with one of these paths works too). Put a block with the anchor `table-booking` where the booking should appear, or leave it out and the plugin adds one. Put `booking_widget` or `tb_book_button` on the home page to send guests there.

How a booking goes:

- The guest picks a date, a party size and, if you have several areas, an area, then a time. A party above the online limit is sent to `/enquire`.
- Choosing a time holds a table for the hold time (10 minutes by default). Another guest cannot take it meanwhile. Two guests who pick the last table at the same moment: one gets it, the other is told to choose again.
- The guest gives a name and email (phone, occasion and a note are optional), ticks the line you set on the service and the line of the experience, if there are any, and confirms. The booking is confirmed once, however often the button is pressed.
- The guest gets an email with the details, a calendar link and a link to change or cancel. The same link is on the confirmation page. A reminder email goes out the set number of hours before the visit, once.
- Until the cut-off the guest can change the time or party size, or cancel. After it the page asks them to contact you.
- You can also get an email about each booking at the contact address in Settings.

Tables are allocated by the plugin: the smallest single table that fits the party, in the area the guest chose, else the smallest combination of tables you set up. A booking keeps its tables for the time set for its party size. In tables mode the walk-in share keeps that share of the seats free of online bookings. In covers mode the cap counts guests present in each 15 minutes. The pacing number on a service limits the guests who arrive in one 15 minute slot.

## Private dining enquiries

Guests who want a private space or a party above the online limit send an enquiry instead of booking a table.

- The form is the page `/enquire` and needs no JavaScript. It is prefilled from `/reserve` for a party above `party_max_online`, and from the "Ask about a date" button of a space. Guests give a date, the number of guests, optional time, occasion and budget, a name, an email and optional phone and notes.
- The owner gets an email at the contact address with every field. The guest gets an email that says "We reply within one working day. Nothing is booked or charged yet." and repeats no free text.
- Admin > Private dining shows the pipeline: New, Replied, Deposit asked, Booked and Lost. Owner and editor can reply (the reply is mailed to the guest and kept on the card), request a deposit, mark an enquiry booked or mark it lost. Only the owner can give the deposit back when marking an enquiry lost.
- Deposit: you type the amount, the plugin opens a Stripe Checkout payment for exactly that amount and emails the guest the link, which works for 23 hours. Asking again replaces the earlier link. Stripe keys are needed (see Payments); promotion codes are not offered on a deposit.
- Hold: when the deposit is paid, or when you mark the enquiry booked, the whole date is held. A space with an area holds that area; a space marked `exclusive` holds every area; you can pick the area yourself for an enquiry without a space. A hold on one area does not limit a covers-only service; an exclusive hold closes those too. Bookings that already exist are kept. Marking the enquiry lost releases the hold, and holds of past dates are deleted.
- A payment that arrives for a link you replaced, or for another amount than asked, is refunded automatically.
- Retention: `retention_enquiry_months` (24 by default). After that time, once the date has passed, names, emails, phones, notes, occasions, budgets and replies are erased. Dates, guests, the space, the status and the money stay.

## Sections

The booking pages use these sections, filled by the plugin on the pages above. Their classes start with `tb-`, they need no JavaScript, and a theme can restyle them with `--tb-*` custom properties.

- `tb_slots`: the search and the times. With online experiences it lists them first ("Choose an experience"). When every service has an online experience, `/reserve` shows only that list and the experience flow, with no table search; add a service without an experience to keep table bookings.
- `tb_details`: the form for name, email and the optional fields; for an experience with price options, a number of guests per price.
- `tb_confirmed`: the confirmation with a calendar link and a link to change or cancel.
- `tb_manage`: the booking, the change search and the cancel button.
- `tb_notice`: a short message with a link back, for a booking that is not found, an ended hold or a booking too close to its time.
- `booking_widget`: a date and party search you can place on any page; it opens `/p/table-booking/slots`.
- `space_cards`: a listing of the published `space` entries, each with an "Ask about a date" button to `/enquire`.
- `experience_cards`: a listing of the published `experience` entries, each with the lowest price ("From €65 per guest"), the party size, the length, the first photo and a "Book this" button to `/reserve?exp=<code>`. An entry is listed only if `/reserve` can sell it: a valid `code`, a valid `price_per_person` or, without one, valid price options (the first option is then the base price), and a valid label and price on every price option. Guests and length are clamped as `/reserve` does; an inverted guest range shows no party size. It reads entries only, so a page that carries it stays cached.
- `tb_enquire_button`: a button to `/enquire` (the `label` prop sets its text; the `space` prop, the slug of a space entry, prefills that space).
- `tb_gift_buy`, `tb_gift_thanks`, `tb_gift_balance`, `tb_gift_card`: the gift card pages (buy, thanks, balance check and the printable card).
- `giftcard_cta`: a banner with a "Buy a gift card" button to `/gift-cards` (the `title`, `text` and `label` props set its words); it needs no host calls, so any page can carry it.
- `tb_book_button`: a button to `/reserve` (the `label` prop sets its text; the `exp` prop, an experience code, sends guests to that experience instead).

`menu_board` prints the published menus as tabs, one panel per menu, with sections, item names, descriptions, prices in the plugin currency, the word "Sold out", the diets and the allergens as words.

- `show`: `menus` (the default) prints the board; `allergens` prints the allergen key of the chosen list with your notice and the date you last checked.
- `key_url`: where the "Allergen guide" link points (default `/allergens`); `-` hides the link.

The classes start with `tb-`, so a theme can restyle it, and the colours and sizes can be set with `--tb-*` custom properties. It works without JavaScript: the menu tabs are links and the diet chips (Vegan, Vegetarian, Gluten-free) are radio buttons filtered by CSS. Dairy-free is printed as a word but is not a chip. A browser without `:has()` shows every menu and no chips. A vegan item also matches the Vegetarian chip.

Menus also add Menu, MenuSection, MenuItem and Offer structured data to each menu entry, and list the shown menus on the `/menu` page. The page builder gets a "Menu items" source.

## Settings

- Venue: name, contact email, phone and address.
- Money and time: currency and time zone.
- Mail: how many hours before a visit the reminder goes (0 turns it off), and how long dietary notes are kept after the visit.
- Enquiries: how many months enquiry details are kept (`retention_enquiry_months`).
- Booking rules: booking window in days, cut-off in minutes, largest online party, hold time in minutes, default walk-in share.
- Allergens: the list to use (EU 14 or US 9), a notice and the date it was last checked. The plugin prints your notice and your date as written and makes no claim that your menu meets any legal requirement.

Payments: the Stripe secret key and webhook signing secret (both stored write-only), the free cancellation hours (`cancel_window_hours`) and the promotion code tick. The gift card settings are described under Gift cards.

## Payments

Payments are off until you add a payment rule or an experience. With neither, a booking is free, the guest never sees Stripe and the plugin makes no call to Stripe.

- Rules (Setup > Payment rules, owner only): each rule matches a party size range, a service, weekdays and a date range, and asks for either a deposit per guest or a card guarantee per guest. The rule with the lowest priority number that matches wins. A rule can set its own cancellation hours; otherwise the `cancel_window_hours` setting applies.
- Deposit: the guest pays party size times the amount on Stripe Checkout, and the booking is confirmed when Stripe reports the payment. The guest sees the deposit on the booking; take it off the bill at the desk (the plugin does not touch the bill).
- Card guarantee: the guest ticks the no-show fee and saves a card on Checkout. Nothing is charged now. The fee is the per-guest amount times the party size, fixed when the table is held.
- Experiences (Setup > Experiences, plus an `experience` entry with the same code): the plugin row sets the service, the days and the start times; the entry sets the price per person or price options (without a price per person the first option is the base price, so list the main price first; a price per person that is set must be valid), the guest limits and the length. The guest pays in full on Checkout. Link to one with the `exp` prop of `tb_book_button`. With price options the guest splits the party over the prices on the details step (the numbers must add up to the party; the price per person shows as "Standard" unless an option has the same price, and an entry with options only has no "Standard" row), sees each line and the total on the pay step, and Checkout shows one line per price, for example 2 adults at 25 and 1 child at 10 = 60. The entry's `confirm_text` is a second box the guest must tick, next to the service's.
- Cancellation window: a guest who cancels until the cancel-by time (the visit time minus the hours) gets a deposit or prepaid payment refunded, and a guarantee is released. After that time, and before the booking cut-off, the deposit is kept and the fee can be charged. Guests cannot cancel after the cut-off at all; they are asked to call.
- Bookings tab: one day at a time with each booking's money row. Mark a booking as a no-show once its time has come; the owner or an editor can then charge the no-show fee. The charge is made once, from the saved card, off session. If the bank asks the guest to confirm, the guest gets an email with a payment link that works for 23 hours (3-D Secure fallback). Refunds are for the owner only and give back the whole payment.
- Promotion codes: turn on the `allow_promotion_codes` setting to show the Stripe promotion code field on deposit and experience payments (never on a guarantee or a fee link).

Stripe setup:

1. In Stripe, use test mode first. Copy the secret key (starts with `sk_test_`) and paste it into the plugin settings (stored write-only).
2. Add a webhook endpoint in Stripe at `https://<your site>/p/table-booking/stripe/webhook` for exactly these events: `checkout.session.completed`, `checkout.session.expired`, `payment_intent.succeeded`, `payment_intent.payment_failed` and `charge.refunded`.
3. Paste the endpoint's signing secret into the plugin settings. Requests without a valid, recent signature are refused. Each Stripe event is handled once.
4. Book a test table with the card 4242 4242 4242 4242, then try 4000 0027 6000 3184 on a guarantee to see the 3-D Secure payment link. Switch to live keys when you are happy.

If a rule applies but the keys are missing, guests are asked to call and the Status tab warns you. A guest who pays for a table that was taken meanwhile is refunded automatically and told by email. The hourly job retries refunds that did not go through, gives back money paid for bookings that expired, closes fee links that ran out and deletes Stripe event ids after 30 days.

## Gift cards

Gift cards need Stripe keys, like deposits. Guests buy them at `/gift-cards` and pay on Stripe Checkout.

- Buying: a money card in one of the amounts of `giftcard_presets` (25, 50 and 100 by default) or another whole amount from 10 to 500, or an experience card for one of your published experiences and a party size (the price is the experience price per person times the party). The guest gives the buyer and recipient details, an optional message of up to 300 characters and an optional date to send it. The validity and your `giftcard_terms` are shown above the pay button. At most 50 unpaid cards can be open in an hour.
- Delivery: the card goes to the recipient (or to the buyer when there is no recipient email) at 08:00 on the chosen date in your time zone, or at once without a date, and the buyer gets a receipt. A failed send is retried by the mail job and a card is never mailed twice.
- The card page (`/gift-card`) shows the venue, the value, the message, the code, a QR code of the code, the valid-until date, a print link and a "Book" button. The code looks like `GC-XXXX-XXXX` (the prefix is `giftcard_prefix`).
- Balance page (`/gift-cards/balance`): anyone with the full code sees the balance and the valid-until date, nothing else. Unknown, unpaid and void codes all get the same answer, and checks are limited to 30 per 10 minutes for the whole site.
- At the desk (admin, Gift cards tab): the owner and editors check a code and redeem an amount, or use an experience card. The tab shows the outstanding total (the value of all active, unexpired cards), lists the cards, and exports them as CSV. Only the owner can issue a card, adjust its value (plus or minus, with a reason) or void it (with a reason).
- Against a booking: on the pay step of a deposit or prepaid experience, the guest can enter a code. A money card pays what it can of the amount, Stripe takes the rest, and a card that covers it all confirms the booking with no Stripe payment. An experience card of the booking's own experience covers its price for the card's party size and is used up. If the booking is cancelled before the cancel-by time, or the hold lapses, or the table is lost, the gift card gets its value (or its use) back.
- Validity: `giftcard_validity_months` after payment (60 by default). An expired card cannot be redeemed.
- Retention: cards and their ledger are deleted `retention_giftcard_years` years after they expire or are used up.
- Void does not refund. A void card is ended and no money moves: refund the buyer's payment in your Stripe dashboard.
- A gift card cannot pay a private-space enquiry deposit yet. Redeem the card at the desk and ask for a smaller deposit.
- If you refund a booking that was part paid by gift card, only the card payment is returned; adjust the gift card to give back the rest.

## Permissions

- `entities.read`: reads menu, experience and private space entries, and the address of your site for the links in booking emails.
- `db`: keeps its own tables in its own schema (`plugin_table_booking`).
- `settings`: reads its own settings.
- `http.fetch` (only `api.stripe.com`): Stripe Checkout sessions, PaymentIntents (the no-show charge) and refunds with your own Stripe account.
- `mail.send`: guest confirmations, changes, cancellations and reminders, and owner notices.
- `log`: writes its own log lines.
- `data.seal`: seals dietary notes at rest, the guest's manage link and gift card links so the plugin can put them in later emails.
- `builder.data`: offers menu items to the page builder.

It also reads the `stripe-signature` request header, to verify Stripe webhooks. Nothing else: no other outside hosts, no site scripts.

## Page paths

At the desk: the Today tab is the book for the evening, by sitting and table, with the covers booked in every 15 minutes against the pacing limit. Use `+ Phone booking` and `+ Walk-in` to enter a party. An entry takes the same race-safe hold as an online booking, so a table is never sold twice, but the desk ignores the cut-off, the booking window, the online party limit, the walk-in reserve and pacing: it can use every seat. Mark a party Seated when it sits down and Left when it goes, which frees its table for the rest of the sitting, or No-show. The no-show fee is charged only for a booking with a saved card and an agreed fee, and an editor may charge it; refunds stay with the owner. `Close a service` closes one sitting for a day and `Block tables` takes tables off the book for a span of hours. An area held for a private booking shows as held and is never sold at the desk: release it in Private dining. Gift cards are redeemed from the Gift cards tab, one tap from Today. The Guests tab finds a guest by email or name with the visits, no-shows and a note about the guest. `Print the list` opens a list-only view for the browser's print, one A4 page per sitting (the admin frame cannot open the print dialog itself). The owner can export bookings as CSV for up to 366 days with the marketing opt-in date and wording and without any dietary note.

This plugin's own pages (not shared with other booking plugins, so they can be installed side by side). The booking ones are `/reserve`, `/reserve/details`, `/reserve/confirmed` and `/my-reservation`, which read the query keys `date`, `party`, `time`, `service`, `area`, `t` and `step`. All of them: `/reserve`, `/reserve/details`, `/reserve/confirmed`, `/my-reservation`, `/enquire`, `/enquire/sent`, `/gift-cards`, `/gift-cards/thanks`, `/gift-cards/balance`, `/gift-card`.

## Data kept

- Holds: 10 minutes by default, then released. A hold that was never confirmed is deleted a day later.
- Bookings: name, email, phone, occasion, notes and the Stripe customer and card ids are erased `retention_booking_months` (24 by default) after the visit. The row stays with its party, the number of guests per price, time, status, tables and money, and its payment rows are kept.
- Guests: a guest record is deleted when no booking refers to it any more and it was last used more than `retention_booking_months` ago. The note about a guest is sealed (context `guest:<guest>`).
- Dietary notes and staff notes: the dietary note is sealed (context `diet:<booking>`); both are deleted the set number of days after the visit ends (`retention_diet_days`, 30 by default). They are shown only to signed-in staff.
- Tokens: the link a guest gets to manage a booking and the calendar link are stored only as HMAC hashes; the manage link is also kept sealed (context `tok:<booking>`) for the emails. The HMAC key lives in the plugin's own table, so the hashing protects exports and a leak of single rows, not a copy of the whole database.
- Newsletter tick: if the guest ticks it, the date and the wording they saw are kept. Keep your own record of consent.
- Payments: only Stripe ids (Checkout session, payment intent, setup intent, refund, customer and card id) and amounts are kept, never card data, with the booking, so a booking that has a payment is not deleted when old expired bookings are cleared. Stripe event ids are deleted after 30 days.
- Enquiries (`tb_enquiries`): the form fields, the replies and the deposit amount. Names, emails, phones, notes, occasions, budgets and replies are erased after `retention_enquiry_months` (24 by default) once the date has passed; the row stays with its date, party, space, status and money.
- Area holds (`tb_area_holds`): one row per booked enquiry with a hold, deleted a day after its date.
- Enquiry deposits are rows of `tb_payments` with kind `enquiry` and no booking: only Stripe ids and amounts, as for bookings.
- Gift cards (`tb_gift_cards`) and their ledger lines (`tb_gift_ledger`): the buyer and recipient names and emails, the message, the amounts and every change of value. Cards are deleted with their ledger `retention_giftcard_years` years (6 by default) after they expire or are used up or voided; a card that was never paid is deleted after 4 days (one whose payment did not match its amount is kept for the owner). The card code and the card page link are stored only as HMAC hashes; the link and the code are also kept sealed so the delivery email and the card page can show them.

## Limits

- One venue per site.
- The admin page is in English.
- Booking is for one location, in one language (English), with deposits, guarantees and prepaid experiences through Stripe only. Online bookings need the booking pages, and mail needs the site address and the mail setting of your site. While the site address is empty (Settings, General), the guest forms (enquiry, payment, gift cards, manage a booking) answer 503 with a sentence that says so. Mail is sent within its hourly quota; if the quota is used up, mail waits and goes out later.
- Menus show up to 12 menus, 40 sections per menu and 100 items per section. A menu with a "Valid on" date shows only on that date in the venue time zone. The board reads the 500 newest published menus; unpublish past dated menus, because older ones beyond that are not read.
- Menu text is in one language.
- QR posters are printed with the browser's print, because the admin page cannot open the print dialog itself.
- Lists show up to 100 services, 100 areas, 500 tables, 500 combinations and 1000 closed dates (newest first). A page notice says when more exist.
- A combination joins 2 to 8 tables.
- A closure covers up to 366 days.
- Today shows at most 300 bookings per day.
- The CSV export has at most 10000 rows and 700 KiB; a longer one is refused and you narrow the dates.
- A block created at the same moment as an online hold may lose to it; the timeline shows the booking.

## Build

From the repository root: `scripts/build-plugin.sh plugins/table-booking`.

The database tests are skipped unless `TABLE_BOOKING_TEST_DATABASE_URL` is set to a PostgreSQL connection string. The role must not be a superuser or allowed to create roles, and it may create schemas. For example `host=/tmp/pg user=tb_t dbname=postgres`. Run them from `plugins/table-booking` with `go test -count=1 -v -run PG .`.

## License

Apache-2.0.

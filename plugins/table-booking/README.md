# table-booking

Table and experience booking with deposits or card guarantees, private-space enquiries, gift cards and menus with diet tags, paid through your own Stripe.

Status: setup and menus. This version sets up the venue (services, areas, tables, combinations and closed dates) and shows menus: the menu board with a diet filter and allergens, menu structured data and QR code posters. Guests cannot book yet. The shared names (content types, sections, page paths, routes, settings, data model) are fixed in [CONTRACT.md](CONTRACT.md); the booking features arrive in later releases.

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

Guests cannot book yet in this version. Setup is kept for the releases that add booking.

## Sections

`menu_board` prints the published menus as tabs, one panel per menu, with sections, item names, descriptions, prices in the plugin currency, the word "Sold out", the diets and the allergens as words.

- `show`: `menus` (the default) prints the board; `allergens` prints the allergen key of the chosen list with your notice and the date you last checked.
- `key_url`: where the "Allergen guide" link points (default `/allergens`); `-` hides the link.

The classes start with `tb-`, so a theme can restyle it, and the colours and sizes can be set with `--tb-*` custom properties. It works without JavaScript: the menu tabs are links and the diet chips (Vegan, Vegetarian, Gluten-free) are radio buttons filtered by CSS. Dairy-free is printed as a word but is not a chip. A browser without `:has()` shows every menu and no chips. A vegan item also matches the Vegetarian chip.

Menus also add Menu, MenuSection, MenuItem and Offer structured data to each menu entry, and list the shown menus on the `/menu` page. The page builder gets a "Menu items" source.

## Settings

- Venue: name, contact email, phone and address.
- Money and time: currency and time zone.
- Booking rules: booking window in days, cut-off in minutes, largest online party, hold time in minutes, default walk-in share.
- Allergens: the list to use (EU 14 or US 9), a notice and the date it was last checked. The plugin prints your notice and your date as written and makes no claim that your menu meets any legal requirement.

The payment, gift card, promotion code and retention settings and the Stripe keys are used by later versions. The Stripe keys are stored write-only.

## Permissions

- `entities.read`: reads menu, experience and private space entries.
- `db`: keeps its own tables in its own schema (`plugin_table_booking`).
- `settings`: reads its own settings.
- `http.fetch` (only `api.stripe.com`): Stripe Checkout, PaymentIntents and refunds with your own Stripe account.
- `mail.send`: guest confirmations and reminders, owner notices.
- `log`: writes its own log lines.
- `data.seal`: seals dietary notes at rest.
- `builder.data`: offers menu items to the page builder.

It also reads the `stripe-signature` request header, to verify Stripe webhooks. Nothing else: no other outside hosts, no site scripts.

## Page paths

This plugin's own pages (not shared with other booking plugins, so they can be installed side by side): `/reserve`, `/reserve/details`, `/reserve/confirmed`, `/my-reservation`, `/enquire`, `/enquire/sent`, `/gift-cards`, `/gift-cards/thanks`, `/gift-cards/balance`, `/gift-card`.

## Data kept

This version keeps only setup (services, areas, tables, combinations, closed dates), with no personal data. Menus are site entries: the plugin stores nothing for them. Later versions add:

- bookings, kept 24 months and then anonymised;
- dietary notes, sealed and deleted 30 days after the visit;
- enquiries, kept 24 months;
- gift cards, kept 6 years;
- Stripe ids only, never card data.

## Limits

- One venue per site.
- The admin page is in English.
- Setup and menus only: there is no availability or booking yet.
- Menus show up to 12 menus, 40 sections per menu and 100 items per section. A menu with a "Valid on" date shows only on that date in the venue time zone. The board reads the 500 newest published menus; unpublish past dated menus, because older ones beyond that are not read.
- Menu text is in one language.
- QR posters are printed with the browser's print, because the admin page cannot open the print dialog itself.
- Lists show up to 100 services, 100 areas, 500 tables, 500 combinations and 1000 closed dates (newest first). A page notice says when more exist.
- A combination joins 2 to 8 tables.
- A closure covers up to 366 days.

## Build

From the repository root: `scripts/build-plugin.sh plugins/table-booking`.

The database tests are skipped unless `TABLE_BOOKING_TEST_DATABASE_URL` is set to a PostgreSQL connection string. The role must not be a superuser or allowed to create roles, and it may create schemas. For example `host=/tmp/pg user=tb_t dbname=postgres`. Run them from `plugins/table-booking` with `go test -count=1 -v -run PG .`.

## License

Apache-2.0.

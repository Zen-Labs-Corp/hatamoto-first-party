# club kit

Sets a site up for an amateur sports club or league: teams, fixtures, results and tables, membership
with season fees and households, training sessions with booking, events and sponsors. It installs the
`members`, `class-booking`, `fixtures`, `event-calendar`, `event-tickets`, `payment-links`, `popups`
and `form-alerts` plugins, the `kasumi` theme, six content types, 26 pages, one form (the sponsor
enquiry) and a header and a footer menu. It needs a Hatamoto that serves `sdk ^0.36` and has page
access levels (`content.access`) and kit forms (`kit.forms`).
Plugin details:
[members](../../plugins/members/README.md),
[class-booking](../../plugins/class-booking/README.md),
[fixtures](../../plugins/fixtures/README.md),
[event-calendar](../../plugins/event-calendar/README.md),
[event-tickets](../../plugins/event-tickets/README.md),
[payment-links](../../plugins/payment-links/README.md),
[popups](../../plugins/popups/README.md),
[form-alerts](../../plugins/form-alerts/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

## What it creates

- Content type **Teams** (`team`), addressed as `/teams/<slug>`; `/teams` lists them.
- Content type **Venues** (`venue`), addressed as `/venues/<slug>`; `/venues` lists them.
- Content type **Sessions** (`class`), addressed as `/training/<slug>`: the training sessions that
  `class-booking` books.
- Content type **Coaches** (`instructor`), addressed as `/coaches/<slug>`; `/coaches` lists them.
- Content type **Matches** (`match`), addressed as `/matches/<slug>`. The `fixtures` plugin creates
  these entries from the fixtures you add; you do not write them by hand.
- Content type **Booking pages** (`class-booking-page`), addressed as `/<path>`: the pages the
  `class-booking` plugin fills.
- 26 pages:
  - **Home**: an intro block, the next match, today's training, your latest news, a call to join and
    a sponsor strip. The match and the training show nothing until you have added them; the news says "No news yet."
  - **Join**, **Welcome**, **Sign in** and **Account**: the `members` pages for choosing a
    membership and managing it. **Sign in** and **Account** also carry the `class-booking` sign-in
    and account, so a member signs in once (after After applying step 1).
  - **Fixtures**, **Results** and **Tables**: the `fixtures` lists and league tables.
  - **Training**, **Training prices**, **New to training** and **Book**: the `class-booking` pages
    for the timetable, prices, first sessions and booking steps.
  - **Register**: the page a coach opens from the emailed register link (`class-booking` 0.1.6 or
    newer). It is not in the menus and shows nothing without a valid link.
  - **Find us**, **Sponsors**, **Sponsor us**, **Events**, **News**, **About**, **Committee**,
    **Safeguarding**, **Policies**, **Volunteer**, **Members' area**, **Contact** and **Privacy**,
    with placeholder text you replace. **Safeguarding**, **Policies** and **Privacy** are templates
    marked "have a lawyer check this"; they are not legal advice.
- Header menu: Teams, Fixtures, Results, Tables, Training, Join, Sponsors, News, Sign in. Footer
  menu: Find us, Events, About, Committee, Safeguarding, Policies, Volunteer, Contact, Privacy,
  Members' area. A location that already holds a menu is kept: add the items by hand.
- The eight plugins and the `kasumi` theme, from the registry.

Not included: sample teams, fixtures, sessions, coaches, members, sponsors, tiers, prices, photos and
more forms. The join interest and volunteer forms are yours to build in Forms (see After applying).
Only the sponsor enquiry form ships.

## What the owner ticks on the review screen

- Use **Home** as the homepage.
- Make `kasumi` the active theme (a fresh site does this by itself).
- Comments stay off on every content type: the kit does not use them.
- **Handle with care.** `fixtures` publishes match pages without review (each fixture you add is a
  page). `class-booking` learns the signed-in member's email from `members`, so a parent books
  training without signing in twice. `members` keeps medical notes sealed; only roles you pick can
  open them, and each opening is logged. `data.seal` is granted with the kit; who may open sealed
  details is the `sensitive_roles` setting. The other two are the ticks `entities.write.own` and
  `access.identity`; read the line for each before you accept it.

## Permissions

`grant: "all"` covers all eight plugins. Every permission the review screen marks "Handle with care"
stays a separate tick.

- `members`: `db`, `kv`, `settings`, `mail.send`, `entities.read`, `terms.read`, `http.fetch`,
  `builder.data`, `log` and `media.read`, and the web addresses of Stripe and the mail providers;
  also `data.seal`, which seals the emergency contact, medical notes and sensitive answers of the
  people on a membership. `members` also acts as the site's access provider and shares the signed-in
  member's identity with `class-booking`.
- `class-booking`: `db`, `settings`, `entities.read`, `mail.send`, `http.fetch` and `log`, and the
  web address `api.stripe.com`; also `access.read` and `access.identity` (used when its Sign-in mode
  setting is `site`).
- `fixtures`: `settings`, `db`, `kv`, `entities.read`, `mail.send` and `log`; also
  `entities.write.own`, which creates, updates and deletes its own match entries.
- `event-calendar`: `entities.read`, `builder.data`, `settings`, `db`, `http.fetch` and `mail.send`,
  and the web addresses of the calendar and event sources it can import from.
- `event-tickets`: `settings`, `db`, `entities.read`, `mail.send`, `http.fetch` and `builder.data`,
  and the web addresses of Stripe and PayPal.
- `payment-links`: `settings`, `http.fetch`, `db`, `mail.send` and `log`, and the web address
  `api.stripe.com`.
- `popups`: `settings`.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses of
  Slack, Telegram, Google Chat and Microsoft Power Platform.

These permissions are your own ticks, because nothing in the kit grants them:

- `entities.write.own` (`fixtures`): without it no match page is published.
- `access.identity` (`class-booking`): without it `signin_mode` must stay `own`, and a member signs
  in a second time to book (`/signin` and `/account` show two forms).
- `site.scripts` (`popups`): lets `popups` show an announcement bar on your public pages.
- `builder.island` and `http.fetch.any` (`event-calendar`): the event widget on a page, and
  importing events from any calendar address.
- `builder.island` and `client.key` (`event-tickets`): the ticket widget on a page, and the
  publishable key the buyer's browser uses for payment.
- `client.key` (`members`): limits sign-in requests per visitor address, storing only keyed hashes.
  Without it there is no per-visitor-address limit; the per-email limits still apply.

On the command line, pass them as one comma-separated `--grant` value, for example
`--grant fixtures:entities.write.own,class-booking:access.identity`. Repeating `--grant` keeps only
the last one.

## After applying

1. If you ticked `access.identity`, open Settings > Plugins > Class booking and set `signin_mode`
   to `site`. Until you do, `/signin` and `/account` show two sign-in forms, one from `members` and
   one from `class-booking`. Without the tick, leave it on `own`: `site` mode turns off
   `class-booking`'s own sign-in and nobody can book.
2. In `members`, add your membership tiers and season dates, and set household or family pricing and
   age groups. Choose which roles may open sensitive details (`sensitive_roles`).
   To hide the Free plan on **Join**, switch off `free_signup` (Offer the free plan) in `members`;
   families still create their account from Choose people and join, and the Members' area then needs
   a paid membership.
3. Open the **Members' area** page and set its access level to members. A kit cannot set that, so
   until you do the page is public.
4. In `fixtures`, create the season, competitions, divisions and sides (give each side a manager
   email for result links), then add fixtures one by one, import them from CSV or generate a round
   robin.
5. In `class-booking`, set the time zone, the club name and the currency, add your sessions, and add
   coaches with their emails (Instructors tab) so the register link reaches them. Add Stripe keys in
   test mode first.
6. Events: open the **Events** page and add the event calendar widget (it needs the `builder.island` tick for `event-calendar`). Use `event-tickets` for paid
   events.
7. Sponsors: add the logos to the logo strip on **Sponsors** and on **Home**. On **Sponsor us**,
   describe your packages. To take payment online, create payment links in `payment-links` and link
   each package name in the text to its payment link. The sponsor enquiry form is already on the
   page.
8. Optional: set up the announcement bar in `popups` (it needs the `site.scripts` tick).
9. The sponsor enquiry form ships on **Sponsor us**. Build the join interest and volunteer forms in
   Forms, put them on **Join** and **Volunteer**, and use `form-alerts` to be told when a form is
   sent.
10. Create news categories for each team if you want per-team news.
11. In the `kasumi` theme settings, set your crest and club colours.
12. Replace the placeholder text of every page.

## Data kept

Each plugin keeps what its own README lists. In short:

- `members`: members, and the people on a membership with their sealed details, kept `Keep people
  for (seasons)` seasons (default 2) after the membership ends. The log of sealed openings holds no
  names and is deleted after 24 months.
- `class-booking`: customers and bookings, anonymised `retention_months` (24 by default) after the
  last activity; attendees with the booking. Card data stays at Stripe.
- `fixtures`: seasons, fixtures and results until you delete the season; the manager name and email
  of a side until the side is deleted or you clear them. They never show on the site.
- `event-tickets`, `event-calendar`, `payment-links` and `form-alerts`: orders, events, payment
  records and alert settings as their READMEs describe.

If a number here differs from a plugin README, the plugin README wins.

## Updating an existing site

Update the plugins first, then apply the kit again. Pages and menus that already exist are kept as
they are: new pages are created, and new menu items go in by hand. A plugin update that asks for
wider access asks you again on the review screen.

## Apply

```
hatamoto kit apply club --grant fixtures:entities.write.own,class-booking:access.identity,members:client.key    # fresh site
hatamoto kit apply club --activate-theme --homepage --grant fixtures:entities.write.own,class-booking:access.identity,members:client.key    # existing site
```

Add `--dry-run` to print the steps and change nothing.

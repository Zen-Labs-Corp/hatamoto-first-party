# restaurant kit

Sets a site up for a restaurant or cafe: menus with diet filters and allergens, table booking with
deposits, private dining enquiries and gift cards, paid through your own Stripe account. It uses
the `table-booking` plugin, plus `reviews`, `social-feeds`, `popups`, `form-alerts` and
`subscriber-sync`, the `itadakimasu` theme, four content types, 22 pages and a header and a footer
menu. It needs Hatamoto v1.5.1 or newer (`sdk ^0.30`). Plugin details:
[table-booking](../../plugins/table-booking/README.md), [reviews](../../plugins/reviews/README.md),
[social-feeds](../../plugins/social-feeds/README.md), [popups](../../plugins/popups/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md).

## What it creates

- Content types Menu (`menu`), addressed as `/menu/<slug>`, Experience (`experience`), addressed as
  `/experiences/<slug>`, and Private space (`space`), addressed as `/private-dining/<slug>`.
- Content type Booking pages (`table-booking-page`), addressed as `/<path>`. It holds the ten pages
  the `table-booking` plugin serves, so `/reserve/details`, `/enquire/sent` and
  `/gift-cards/balance` nest under their parents.
- 22 pages:
  - Home: a welcome text, the booking widget, the menu, experience cards and reviews. The widget,
    menu and cards are `table-booking` sections and show nothing until the plugin has data to show.
  - Menu, Experiences and Private dining: an introduction and the list of your entries.
  - The ten pages the plugin serves: Book a table (`/reserve`), Your details, Booking confirmed,
    Manage booking (`/my-reservation`), Enquire (`/enquire`), Enquiry sent, Gift cards
    (`/gift-cards`), Thank you, Gift card balance and Gift card (`/gift-card`). Each holds the
    block the plugin fills, with a short fallback text for when it cannot.
  - Visit (hours, map, getting here, access), About, FAQ, Allergens, Policies, Careers, Contact and
    Privacy, with placeholder text you replace.
- Header menu: Menu, Book a table, Private dining, Experiences, Gift cards, Visit. Footer menu:
  About, FAQ, Allergens, Policies, Manage booking, Gift card balance, Careers, Contact, Privacy. A
  location that already holds a menu is kept: add the items by hand.
- The six plugins and the `itadakimasu` theme, from the registry.

Not included: sample menus, dishes, prices, photos, experiences, private spaces and legal text. The
legal text (privacy, policies, gift card terms) depends on who runs the restaurant: write it
yourself.

## What the owner ticks on the review screen

- Use Home as the homepage.
- Make `itadakimasu` the active theme (a fresh site does this by itself).
- `popups` declares `site.scripts`, which is your own tick (see Permissions).
- Comments stay off: the kit does not use them.

## Permissions

`grant: "all"` covers all six plugins. Every permission the review screen marks "Handle with care"
stays a separate tick.

- `table-booking`: `entities.read`, `db`, `settings`, `http.fetch`, `mail.send`, `log`,
  `data.seal` and `builder.data`, and the web address `api.stripe.com`.
- `reviews`: `settings`, `http.fetch`, `db`, `builder.data` and `log`, and the web addresses
  `places.googleapis.com` and `api.trustpilot.com`.
- `social-feeds`: `settings`, `http.fetch`, `db`, `kv`, `builder.data` and `log`, and the web
  addresses `api.instagram.com`, `graph.instagram.com` and `www.googleapis.com`.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses
  `hooks.slack.com`, `api.telegram.org`, `chat.googleapis.com`, `*.logic.azure.com` and
  `*.environment.api.powerplatform.com`.
- `subscriber-sync`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses
  `*.api.mailchimp.com`, `api.brevo.com`, `connect.mailerlite.com` and `api.kit.com`.
- `popups`: `settings`.

`popups` declares `site.scripts`. That is your own tick: nothing in the kit grants it. On the
command line it is `--grant popups:site.scripts`. With the tick, `popups` can show an offer bar on
your public pages, for example for gift cards or a seasonal menu. Without it, no bar shows and
nothing else breaks.

## After applying

1. Open Settings > Plugins > Table booking and fill in `venue_name`, `contact_email`, `phone`,
   `address`, `timezone` and `currency`.
2. Set the booking rules: `booking_window_days`, `cutoff_minutes`, `party_max_online`,
   `hold_minutes` and `walkin_default_pct`.
3. Open Plugins > Table booking and use the Setup tab, in this order: services, areas, tables,
   combinations and closed dates.
4. Paste the Stripe secret key (`stripe_secret_key`) and the webhook signing secret
   (`stripe_webhook_secret`), test mode first. The plugin stores them write-only. The booking pages
   take them once booking ships, so a guest cannot book yet in the current plugin version.
5. Create your menus under Content > Menu with diets and allergens. Set `allergen_list`,
   `allergen_notice` and `allergen_checked_on`, and fill in the Allergens page.
6. Create experiences under Content > Experience and private spaces under Content > Private space.
   Give each space an `area_code` that matches an area on the Setup tab.
7. For gift cards, set `giftcard_presets`, `giftcard_validity_months` and `giftcard_terms`. Check
   your local law on gift card validity first.
8. Choose the mail sender under Settings > Email, and set the reviews place ID in `reviews`.
   Connect your Instagram account in `social-feeds`. Create your contact, enquiry and newsletter
   forms in Hatamoto's forms, and point `form-alerts` and `subscriber-sync` at them.
9. Replace the placeholder text of every page (on Visit: opening hours, map, getting here and
   access), and write the policies and the privacy notice.

## Data kept

By `table-booking`, in the plugin's own database, as its README describes for the versions that
add booking:

- Bookings: 24 months, then anonymised (`retention_booking_months`).
- Dietary notes: sealed at rest and deleted 30 days after the visit (`retention_diet_days`).
- Private dining enquiries: 24 months (`retention_enquiry_months`).
- Gift cards: 6 years after they expire or are used up (`retention_giftcard_years`).
- Card data: only at Stripe. The site never receives, stores or logs it.

`reviews`, `social-feeds`, `form-alerts` and `subscriber-sync` keep what their own READMEs list. If
a number here differs from a plugin README, the plugin README wins.

## Updating an existing site

Update the plugins first, then apply the kit again. Pages and menus that already exist are kept as
they are: new pages are created, and new menu items go in by hand.

## Apply

```
hatamoto kit apply restaurant                                # fresh site
hatamoto kit apply restaurant --activate-theme --homepage    # existing site
```

Add `--dry-run` to print the steps and change nothing.

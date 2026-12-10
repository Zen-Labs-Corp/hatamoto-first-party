# studio kit

Sets a site up for a yoga, pilates or fitness studio (one to three rooms): a class timetable, online
booking, packs and memberships with the `class-booking` plugin, plus `appointments`, `reviews`,
`social-feeds`, `popups`, `form-alerts` and `subscriber-sync`, the `kasumi` theme, classes and
instructors, 17 pages and a header and a footer menu. It needs Hatamoto v1.4.7 or newer
(`sdk ^0.30`). Plugin details:
[class-booking](../../plugins/class-booking/README.md),
[appointments](../../plugins/appointments/README.md),
[reviews](../../plugins/reviews/README.md),
[social-feeds](../../plugins/social-feeds/README.md),
[popups](../../plugins/popups/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md).

## What it creates

- Content type **Classes** (`class`), addressed as `/classes/<slug>`, with the list of published
  classes at `/classes`.
- Content type **Instructors** (`instructor`), addressed as `/team/<slug>`, with the list at
  `/team`.
- Content type **Booking pages** (`class-booking-page`), addressed as `/<path>`: the pages the
  `class-booking` plugin fills.
- 17 pages:
  - **Home**: an intro offer for first-timers, today's classes, class cards, instructor cards and
    your reviews. The classes, the cards and the reviews show nothing until you have classes,
    instructors and a reviews place.
  - **Schedule**, **Pricing**, **New here**, **Book a class**, **Sign in** and **My account**: the
    six booking pages the `class-booking` plugin fills with the timetable, your products, the
    booking steps, the sign-in and the account.
  - **Classes** and **Team**: an intro text and the cards of your classes and instructors.
  - **Private sessions**: an intro text and the `appointments` booking block.
  - **Waiver**, **Policies** and **Privacy**: templates for you to replace. Each is marked "have a
    lawyer check this"; they are not legal advice.
  - **About**, **Location**, **FAQ** and **Contact**, with placeholder text you replace.
- Header menu: Schedule, Classes, Pricing, Team, New here, Book a class. Footer menu: Location,
  Private sessions, FAQ, Policies, Contact, Privacy, My account. A location that already holds a
  menu is kept: add the items by hand.
- The seven plugins and the `kasumi` theme, from the registry.

Not included: sample classes, instructors, photos, prices, products, forms or legal text. The
contact and trial-class form is yours to build in Forms (see After applying).

## What the owner ticks on the review screen

- Use **Home** as the homepage.
- Make `kasumi` the active theme (a fresh site does this by itself).
- The acknowledgement "I will add my own waiver, cancellation and membership terms before taking
  bookings". The waiver, policies and privacy pages the kit creates are placeholders marked "have a
  lawyer check this".
- Comments stay off on classes, instructors and studio pages: the kit does not use them.

## Permissions

`grant: "all"` covers all seven plugins. Every permission the review screen marks "Handle with care"
stays a separate tick.

- `class-booking`: `db`, `settings`, `entities.read`, `mail.send`, `http.fetch` and `log`, and the
  web address `api.stripe.com`.
- `appointments`: `settings`.
- `reviews`: `settings`, `http.fetch`, `db`, `builder.data` and `log`, and the web addresses
  `places.googleapis.com` and `api.trustpilot.com`.
- `social-feeds`: `settings`, `http.fetch`, `db`, `kv`, `builder.data` and `log`, and the web
  addresses `api.instagram.com`, `graph.instagram.com` and `www.googleapis.com`.
- `subscriber-sync`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses
  `*.api.mailchimp.com`, `api.brevo.com`, `connect.mailerlite.com` and `api.kit.com`.
- `popups`: `settings`.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses
  `hooks.slack.com`, `api.telegram.org`, `chat.googleapis.com`, `*.logic.azure.com` and
  `*.environment.api.powerplatform.com`.

`appointments` and `popups` declare `site.scripts`. That is your own tick: nothing in the kit grants
it. On the command line it is `--grant appointments:site.scripts` and `--grant popups:site.scripts`.
With the tick, `appointments` shows its booking widget on the Private sessions page and `popups` can
show an announcement bar on your public pages. Without it, no widget or bar shows and nothing else
breaks. On a Hatamoto older than v1.5.0, leave the tick off: Hatamoto does not grant it to a
community package there, and ticking it stops the apply.

## After applying

1. Open Settings > Plugins > Class booking. Set the time zone first (until you do, class times read
   in UTC), then the studio name and the currency.
2. Payments: paste your Stripe secret key (`stripe_secret_key`) and the webhook signing secret
   (`stripe_webhook_secret`), in test mode first. Add the webhook address
   `/p/class-booking/stripe/webhook` on your site in the Stripe dashboard and select the 9 events
   listed in the plugin README. Use live keys only after a test purchase works end to end.
3. Add your products: drop-in, class pack, intro offer and membership.
4. Add your rooms and their number of spaces.
5. Build the timetable: repeating classes and one-off sessions.
6. Add your instructors and classes under Content (Instructors, Classes), with photos.
7. Write the waiver, policies and privacy texts (have a lawyer check this). Keep the waiver at
   `/waiver`, which is the `terms_path` setting, and raise `terms_version` whenever the terms
   change so customers accept again.
8. Set `cancel_window_hours` and `late_cancel_rule`.
9. Choose the mail sender under Settings > Mail, and set `mail_from_name`, so booking emails come
   from your own address.
10. Paste your Cal or Calendly link in `appointments`.
11. Set your review sources in `reviews`.
12. Set `retention_months`, how long after a customer's last visit their data is kept.
13. Open Settings > Business type and choose `HealthClub`. Otherwise the structured data of your
    studio uses the default, Gym.
14. Build your contact and trial-class form in Forms, put it on the Contact page, and use
    `form-alerts` to be told when one is sent.
15. Optional: connect your mail service in `subscriber-sync` for a newsletter, and Instagram in
    `social-feeds`.
16. Replace the placeholder text of every page.

## Data kept

By `class-booking`, in the plugin's own database:

- Customers (name, email, optional phone) and their bookings: kept while the customer is active,
  then anonymised `retention_months` (24 by default) after the last visit, or at once when the
  customer deletes their account.
- Purchases and memberships: the finance rows are kept anonymised for accounting.
- Card data: only at Stripe. The site never receives, stores or logs it.

`appointments`, `reviews`, `social-feeds`, `subscriber-sync` and `form-alerts` keep what their own
READMEs list. If a number here differs from the class-booking README, the plugin README wins.

## Updating an existing site

Update the plugins first, then apply the kit again. Pages and menus that already exist are kept as
they are: new pages are created, and new menu items go in by hand.

## Apply

```
hatamoto kit apply studio                                # fresh site
hatamoto kit apply studio --activate-theme --homepage    # existing site
```

Add `--dry-run` to print the steps and change nothing.

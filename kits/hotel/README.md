# hotel kit

Sets a site up for a small hotel (about 10 to 60 rooms): direct booking and online check-in with
the `stay-booking` plugin, plus `reviews`, `form-alerts`, `subscriber-sync` and `popups`, the
`yuugen` theme, rooms and offers, 18 pages and a header and a footer menu. It needs Hatamoto
v1.4.7 or newer (`sdk ^0.30`). Plugin details:
[stay-booking](../../plugins/stay-booking/README.md), [reviews](../../plugins/reviews/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md),
[popups](../../plugins/popups/README.md).

## What it creates

- Content type **Rooms** (`room`), addressed as `/rooms/<slug>`, and **Offers** (`offer`), addressed
  as `/offers/<slug>`.
- Content type **Stay pages** (`stay-page`), addressed as `/<path>`. It holds the six booking and
  check-in pages, so `/book/details`, `/book/confirmed` and `/check-in/done` nest under their
  parents.
- 18 pages:
  - **Home**: the booking bar, a welcome text, room cards and offer cards. The cards are `yuugen`
    sections and show nothing until you publish rooms and offers.
  - **Rooms** and **Offers**: an introduction and the list of your entries.
  - The six pages the `stay-booking` plugin serves, one per path it owns: Book (`/book`), Your
    details (`/book/details`), Booking confirmed (`/book/confirmed`), My booking (`/my-booking`),
    Check in (`/check-in`) and Checked in (`/check-in/done`). Each holds the block the plugin
    fills; the confirmed and my-booking pages also link to online check-in.
  - About, Dining, Location, Gallery, FAQ, Policies, Book direct, Contact and Privacy, with
    placeholder text you replace.
- Header menu: Rooms, Offers, Dining, Location, About, Book now. Footer menu: Contact, FAQ,
  Policies, Manage booking, Check in online, Book direct, Gallery, Privacy. A location that already
  holds a menu is kept: add the items by hand.
- The five plugins and the `yuugen` theme, from the registry.

Not included: sample rooms, offers, photos, prices, terms and conditions. Prices come from the
rates you enter in `stay-booking`, never from a page or a room entry. The legal text (privacy,
terms, house rules) depends on who runs the hotel: write it yourself.

## What the owner ticks on the review screen

- Use **Home** as the homepage.
- Make `yuugen` the active theme (a fresh site does this by itself).
- Comments stay off: the kit does not use them.

## Permissions

`grant: "all"` covers all five plugins. Every permission the review screen marks "Handle with care"
stays a separate tick.

- `stay-booking`: `entities.read`, `db`, `settings`, `http.fetch`, `mail.send`, `log` and
  `data.seal`, and the web addresses `api.stripe.com`, `*.booking.com`, `*.airbnb.com`,
  `*.expedia.com`, `*.vrbo.com` and `calendar.google.com`.
- `reviews`: `settings`, `http.fetch`, `db`, `builder.data` and `log`, and the web addresses
  `places.googleapis.com` and `api.trustpilot.com`.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses
  `hooks.slack.com`, `api.telegram.org`, `chat.googleapis.com`, `*.logic.azure.com` and
  `*.environment.api.powerplatform.com`.
- `subscriber-sync`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses
  `*.api.mailchimp.com`, `api.brevo.com`, `connect.mailerlite.com` and `api.kit.com`.
- `popups`: `settings`.

`popups` also declares `site.scripts`. Hatamoto does not grant it to a community package, so leave the
switch off: ticking it stops the apply. `popups` installs with its settings only and cannot add its
script to your pages until Hatamoto treats it as a first-party plugin.

Grants are applied when a plugin is installed. On a fresh site the apply grants everything listed
above. If an apply of 0.1.0 stopped part-way, the plugins it installed without permissions (`reviews`, `form-alerts`,
`subscriber-sync`, `popups`) are still there that way, and applying 0.1.1 again does not add them.
`stay-booking` already had its permissions. Grant the permissions on the Permissions tab of each of
those four plugins (Settings > Plugins > the plugin); there is no need to uninstall anything.

## After applying

1. Open Settings > Plugins > Stay booking. Paste the Stripe secret key and the webhook signing
   secret (test mode first). The webhook address and the four events are in the
   [stay-booking README](../../plugins/stay-booking/README.md), step 8. Without keys the
   booking pages take pay at hotel bookings once `allow_pay_at_hotel` is on and a rate plan with
   payment mode pay at hotel exists (step 4); otherwise they say online booking opens soon, with
   your contact details.
2. Fill in `contact_email`, `phone`, `address` and `timezone`, the currency, the room tax and the
   city tax per person and night (with its maximum nights; `city_tax_collect` is `hotel` by default).
3. Create your rooms under Content > Rooms. Each published room becomes a room type at once (or on the next booking page view when it was
   created with the CLI).
   Then, on the plugin's Rooms and rates tab, add the units, rate plans, seasons and prices. Prices
   are never typed into a room entry.
4. Set the free cancellation days of each rate plan, the deposit percent where you want one, and
   `allow_pay_at_hotel` (off by default; turn it on to take bookings without Stripe). Other settings worth a look: `hold_minutes` (30) and
   `child_free_under_age` (4, then the rate plan's child supplement).
5. Online check-in: pick a `checkin_preset` (default `off`, which sends no check-in email; `basic`,
   `es`, `it`, `de` or `pt`), then `checkin_days_before` (3), `arrival_notes` and
   `retention_id_days`.
6. Channels tab: paste each room type's calendar link from Booking.com, Airbnb, Expedia, Vrbo or
   Google, and paste the export link into each channel.
7. Choose the mail sender under Settings > Mail, and set the reviews place ID in `reviews`.
8. Offers: create offer entries and give each the `rate_code` of a rate plan. Its "Book this offer"
   button then opens `/book?rate=<rate_code>`.
9. Replace the placeholder text of every page, add photos, and write the privacy notice, terms and
   house rules.
10. Add a conversion trigger on `/book/confirmed` in core tracking.

The front desk (editors) sees Today, Calendar, Bookings and Check-in. Rates, refunds, channels,
emails and exports are for the owner.

## Data kept

All of it by `stay-booking`, in the plugin's own database:

- Bookings and guest details (name, email, phone, arrival time): 3 years after check-out
  (`retention_booking_days`, 1095 days), then deleted.
- ID details from online check-in (document numbers, addresses): 30 days after check-out
  (`retention_id_days`), stored encrypted (`data.seal`), then cleared.
- Card data: only at Stripe. The site never receives, stores or logs it.

`reviews`, `form-alerts` and `subscriber-sync` keep what their own READMEs list. If a number here
differs from the stay-booking README, the plugin README wins.

## Updating an existing site

Update the plugins first, then apply the kit again. Pages and menus that already exist are kept as
they are: new pages are created, and new menu items go in by hand.

## Apply

```
hatamoto kit apply hotel                                # fresh site
hatamoto kit apply hotel --activate-theme --homepage    # existing site
```

Add `--dry-run` to print the steps and change nothing.

# rentals kit

Sets a site up for an owner of 1 to 20 holiday homes and cabins: direct booking with the
`stay-booking` plugin, calendar sync with the listing sites and a private house guide for every
guest, plus `reviews`, `form-alerts`, `subscriber-sync` and `popups`, the `yuugen` theme, a page
for each home, 16 pages and a header and a footer menu. It needs Hatamoto v1.5.7 or newer
(`sdk ^0.35`). Plugin details:
[stay-booking](../../plugins/stay-booking/README.md), [reviews](../../plugins/reviews/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md),
[popups](../../plugins/popups/README.md).

## What it creates

- Content type **Homes** (`room`), addressed as `/homes/<slug>`. Its fields are: Booked as, gallery,
  area, size, bedrooms, bathrooms, beds, max adults and max children, pets welcome and a pets note,
  amenities, view, highlights, check-in from, check-out by, house rules, registration number and
  house guide. "Booked as" is required: choose "Entire place" for every home.
- Content type **Booking pages** (`stay-page`), addressed as `/<path>`. It holds the seven booking,
  check-in and house guide pages, so `/book/details`, `/book/confirmed` and `/check-in/done` nest
  under their parents.
- 16 pages:
  - **Home**: the booking bar, a welcome text and home cards. The cards are a `yuugen` section and
    show nothing until you publish homes.
  - **Homes**: an introduction and the list of your homes.
  - The seven pages the `stay-booking` plugin serves, one per path it owns: Book (`/book`),
    Details (`/book/details`), Confirmed (`/book/confirmed`), My booking (`/my-booking`), My stay
    (`/my-stay`, the house guide), Check-in (`/check-in`) and Done (`/check-in/done`). Each holds
    the block the plugin fills.
  - The area, Your hosts, Book direct, FAQ, Policies, Contact and Privacy, with placeholder text
    you replace.
- Header menu: Homes, The area, Your hosts, FAQ, Book. Footer menu: Book direct, My booking,
  Policies, Contact, Privacy. A location that already holds a menu is kept: add the items by hand.
- The five plugins and the `yuugen` theme, from the registry.

Not included: sample homes, photos, prices, an enquiry form and legal texts. Prices come from the
rates you enter in `stay-booking`, never from a page or a home entry. The legal text (privacy,
house rules, cancellation terms) depends on who runs the homes: write it yourself.

## What the owner ticks on the review screen

- Use **Home** as the homepage.
- Make `yuugen` the active theme (a fresh site does this by itself).
- I will add my Stripe keys and each home's calendar links after applying.

## Permissions

`grant: "all"` covers all five plugins. Every permission the review screen marks "Handle with care"
stays a separate tick.

- `stay-booking`: `entities.read`, `db`, `settings`, `http.fetch`, `mail.send`, `log` and
  `data.seal`, and the web addresses `api.stripe.com`, `*.booking.com`, `*.airbnb.com`,
  `*.expedia.com`, `*.vrbo.com`, `calendar.google.com`, `outlook.office365.com` and
  `*.icloud.com`.
- `reviews`: `settings`, `http.fetch`, `db`, `builder.data` and `log`, and the web addresses
  `places.googleapis.com` and `api.trustpilot.com`.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses
  `hooks.slack.com`, `api.telegram.org`, `chat.googleapis.com`, `*.logic.azure.com` and
  `*.environment.api.powerplatform.com`.
- `subscriber-sync`: `forms.read`, `settings`, `http.fetch`, `db`, `log` and `events.personal`, and
  the web addresses `*.api.mailchimp.com`, `api.brevo.com`, `connect.mailerlite.com` and
  `api.kit.com`.
- `popups`: `settings`.

`popups` also declares `site.scripts`. Hatamoto does not grant it to a community package, so leave the
switch off: ticking it stops the apply. `popups` installs with its settings only and cannot add its
script to your pages until Hatamoto treats it as a first-party plugin.

## After applying

1. Open Settings > Plugins > Stay booking. Paste the Stripe secret key and the webhook signing
   secret (test mode first). The webhook address and the four events are in the
   [stay-booking README](../../plugins/stay-booking/README.md), step 8. Without keys the booking
   pages take pay at hotel bookings only, once `allow_pay_at_hotel` is on and a rate plan with that
   payment mode exists.
2. Fill in `contact_email`, `phone`, `address` and `timezone`, the currency and the tourist tax.
3. Create each home under Content > Homes and choose **Entire place** in **Booked as**. The field is
   required and starts empty. A home created with the CLI or the API must set `stay_kind` to
   `entire_place`: a missing value makes the entry a room, with the room wording and the 30-night
   limit.
4. For each home, on the plugin's Rooms and rates tab: the single unit, prices and seasons, the
   cleaning and pet fees, changeover days and gap nights, the weekly and monthly discount, and the
   deposit and balance days. Prices are never typed into a home entry.
5. Channels tab: paste each home's calendar link from Airbnb, Booking.com, Vrbo, Expedia, Google,
   Outlook or iCloud, and paste the export link into each listing site.
6. Stay info tab, for each home: the address, arrival window, directions, door code and wifi. Write
   the house guide text on the home entry. `guide_days_before` (default 7) sets how many days
   before arrival the guest sees the private details.
7. Enter the registration number of each home where your area has a scheme.
8. Replace the placeholder text of every page. Write the Policies, house rules, cancellation and
   Privacy texts yourself and have a lawyer check them. Add photos.
9. The kit has no enquiry form. Create one under Forms, place it on the Contact page and set up a
   `form-alerts` channel for it.
10. Choose the mail sender under Settings > Mail, and set the review link in `reviews`.
11. Add a conversion trigger on `/book/confirmed` in core tracking.

## Data kept

All of it by `stay-booking`, in the plugin's own database:

- Bookings and guest details (name, email, phone, arrival time): 3 years after check-out
  (`retention_booking_days`, 1095 days), then deleted.
- Stay info for each home: the address, arrival window and directions. The door code and the wifi
  password are stored sealed (`data.seal`) and shown only to a confirmed booking inside the guide
  window.
- ID details from online check-in, if you turn it on: 30 days after check-out
  (`retention_id_days`), stored encrypted, then cleared.
- Card data: only at Stripe. The site never receives, stores or logs it.

`reviews`, `form-alerts` and `subscriber-sync` keep what their own READMEs list. If a number here
differs from the stay-booking README, the plugin README wins.

## Updating an existing site

The kit is meant for a new site, or a site that has no `room` content type with the Homes fields.
Hatamoto refuses a kit when an installed plugin or theme is outside the kit's version range, so on
an existing site update these first:

1. `stay-booking` to 0.3. The update asks for your confirmation and clears the plugin's
   permissions, because it adds two calendar hosts (`outlook.office365.com` and `*.icloud.com`):
   grant them again on the plugin's Permissions tab.
2. The `yuugen` theme to 0.4 or newer.
3. `subscriber-sync` to 0.2 or newer, if it is installed.

Then apply the kit. Pages and menus that already exist are kept as they are. A `room` content type
that already exists (for example from the hotel kit) is kept as it is too: it does not get the
Homes fields and has no `stay_kind`, so its entries stay rooms. To sell whole homes, use a new
site.

## Apply

```
hatamoto kit apply rentals                                # fresh site
hatamoto kit apply rentals --activate-theme --homepage    # existing site
```

Add `--dry-run` to print the steps and change nothing.

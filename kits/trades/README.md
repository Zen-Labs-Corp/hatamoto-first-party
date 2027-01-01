# trades kit

Sets a site up for a plumber, electrician, builder or cleaner: service and area pages, a quote
request form that takes photos, online quotes with a deposit through the `quotes` plugin, and booking
for survey visits with the `service-booking` plugin. It also installs `reviews`, `form-alerts` and
`popups`, the `hearth` theme, 21 pages and a header and a footer menu. It needs a Hatamoto with the
`kit.forms` and `kit.theme-settings` features (`sdk ^0.36`) and `hearth` 2.0 or newer.
Plugin details: [quotes](../../plugins/quotes/README.md),
[service-booking](../../plugins/service-booking/README.md),
[reviews](../../plugins/reviews/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[popups](../../plugins/popups/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

## What it creates

- Content type Services (`service`), addressed as `/services/<slug>`, with the list at `/services`.
- Content type Team (`team-member`), addressed as `/team/<slug>`, with the list at `/team`.
- Content type Booking pages (`service-booking-page`), addressed as `/<path>`, so
  `/appointments/details` and `/appointments/confirmed` nest under `/appointments`.
- Content type Service areas (`service-area`), addressed as `/areas/<slug>`.
- Content type Projects (`project`), addressed as `/projects/<slug>`.
- Three forms: Quote request (service, message, urgency, up to three photos, name, phone, email,
  postcode and consent), Call me back (name, phone, postcode, best time and consent) and Contact
  (name, email, message and consent). Each keeps its answers for 365 days and stores no IP address.
- 21 pages:
  - Two pages the `quotes` plugin serves: Quote (`/quote`) and Cover check (`/coverage`). Each holds
    the block the plugin fills.
  - Six pages the `service-booking` plugin serves: Book (`/appointments`), Book details
    (`/appointments/details`), Booking confirmed (`/appointments/confirmed`), Manage my booking
    (`/my-appointment`), Gift vouchers (`/gift-vouchers`) and Your gift voucher (`/voucher`). The two
    voucher pages exist because the plugin owns those addresses. They stay unused, and in no menu,
    until you set `voucher_amounts`.
  - Thirteen site pages with placeholder text you replace: Home, Services, Areas, Projects, Reviews,
    Prices, Emergency call-outs, About, Get a quote, FAQ, Terms, Contact and Privacy.
  - The Services page sits at `/services`, the address of the service list, and wins over it. The
    Areas and Projects pages list their entries.
- Header menu: Services, Areas, Projects, Reviews, Prices, Get a quote, Book. Footer menu: Emergency
  call-outs, About, FAQ, Terms, Privacy, Contact, Manage my booking. A location that already holds a
  menu is kept: add the items by hand.
- The five plugins and the `hearth` theme, from the registry.

Not included: sample services, areas, projects or prices, and Stripe keys. The kit creates pages and
types, not entries, so the area list starts empty. Create one Service area for each area you really
cover, each with its own text. Pages that only swap the town name are thin content and a search risk.
The legal text (terms, privacy) depends on who you are and where you work: write it yourself.

## What the owner ticks on the review screen

- Use Home as the homepage.
- Make `hearth` the active theme (a fresh site does this by itself).
- Comments stay off: the kit does not use them.
- The Terms and Privacy pages carry draft text. Replace it before you take quotes or deposits.
- Show a customer's photos on a Projects entry only with the customer's consent.

## Permissions

`grant: "all"` covers all five plugins. Every permission the review screen marks "Handle with care"
stays a separate tick.

- `quotes`: `db`, `forms.read`, `entities.read`, `mail.send`, `http.fetch`, `settings` and `log`, and
  the web address `api.stripe.com`.
- `service-booking`: `entities.read`, `db`, `settings`, `log`, `mail.send`, `http.fetch` and
  `data.seal`, and the web address `api.stripe.com`.
- `reviews`: `settings`, `http.fetch`, `db`, `builder.data` and `log`, and the web addresses
  `places.googleapis.com` and `api.trustpilot.com`.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses
  `hooks.slack.com`, `api.telegram.org`, `chat.googleapis.com`, `*.logic.azure.com` and
  `*.environment.api.powerplatform.com`.
- `popups`: `settings`.

`popups` declares `site.scripts`. That is your own tick: nothing in the kit grants it. On the
command line it is `--grant popups:site.scripts`. With the tick, `popups` can show an offer bar on
your public pages. Without it, no bar shows and nothing else breaks. Until you tick it, no plugin in
this kit runs a script on your pages.

## After applying

1. Enter your phone number in Settings > Business details. The call-out and contact pages use it.
2. Set the site address in Settings > General > Site address (the full address with `https://`, for
   example `https://www.example.com`). Online booking and quote links need it.
3. Open Settings > Plugins > Quotes. Paste the Stripe secret key (`stripe_secret_key`) and the
   webhook signing secret (`stripe_webhook_secret`), test mode first. In Stripe add a webhook
   endpoint at `https://<your site>/p/quotes/stripe/webhook` with the events
   `checkout.session.completed`, `checkout.session.async_payment_succeeded`,
   `checkout.session.async_payment_failed` and `checkout.session.expired`. You need the keys only if
   quotes take a deposit.
4. Open Settings > Plugins > Service booking and paste its own Stripe keys. Its webhook is at
   `https://<your site>/p/service-booking/stripe/webhook`, with the events its README lists.
5. In Quotes, set `notify_email`, `currency`, `tax_rate_bp`, the deposit rule (`deposit_rule`),
   `valid_days`, `quote_terms`, `cancellation_notice` and `review_link`. Check that `request_forms`
   watches the `quote-request` and `callback` forms and maps their fields.
6. Create a service with the slug `survey` under Content > Services. The Quote request form links to
   `/appointments?service=survey`. Then edit the `service` field of the Quote request form and add
   your real services next to Survey visit and Other. Every published service entry is bookable
   online by default, so each service page you add also appears on the Book page.
7. Create one Service area for each area you really cover, with its own text. Add Projects with
   photos only when the customer agrees.
8. Fill in `contact_email`, `phone`, `address`, `timezone` and `currency` in Service booking, then
   open Plugins > Appointments to set working hours, services and the payment rule. In Services,
   switch online booking off for every service except the survey visit (or any you really book as
   visits).
9. Open Settings > Locales > Business details and set your business type. Turn on This locale has
   an office and fill in the address, or no business details are printed.
10. Set the reviews place ID (`google_place_id`) in `reviews`, and point `form-alerts` at the forms
   you want alerts for.
11. Replace the draft Terms and Privacy text, and have a lawyer check it.

## Data kept

- Form answers and photos: 365 days, with no IP address, as set on each form.
- Quotes: open and lost requests for 12 months (`retention_open_months`), accepted requests and their
  customer for 6 years (`retention_accepted_years`).
- Bookings: clients 24 months after their last visit (`retention_client_months`), test records 24
  months and vouchers 6 years after expiry.
- Card data: only at Stripe. The site never receives, stores or logs it.

`reviews` and `form-alerts` keep what their own READMEs list. If a number here differs from a plugin
README, the plugin README wins.

## Updating an existing site

Update the plugins first, then apply the kit again. Pages and menus that already exist are kept as
they are: new pages are created, and new menu items go in by hand.

## Apply

```
hatamoto kit apply trades                                # fresh site
hatamoto kit apply trades --activate-theme --homepage    # existing site
```

Add `--dry-run` to print the steps and change nothing. On a site that already has a page at
`/appointments`, `/quote`, `/coverage` or `/get-a-quote`, rename or move it before you apply: two
pages would claim the same address.

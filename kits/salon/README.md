# salon kit

Sets a site up for a hair salon, barbershop, beauty salon or day spa: a service menu, team pages,
online booking with deposits and gift vouchers with the `service-booking` plugin, plus `reviews`,
`social-feeds`, `popups`, `form-alerts` and `subscriber-sync`, the `ikigai` theme, 16 pages and a
header and a footer menu. It needs a Hatamoto release that reports SDK 0.36 or newer (`sdk ^0.36`) and `ikigai` 0.2 or newer.
Plugin details: [service-booking](../../plugins/service-booking/README.md),
[reviews](../../plugins/reviews/README.md), [social-feeds](../../plugins/social-feeds/README.md),
[popups](../../plugins/popups/README.md), [form-alerts](../../plugins/form-alerts/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md).

## What it creates

- Content type **Services** (`service`), addressed as `/services/<slug>`, with the list at
  `/services`.
- Content type **Team** (`team-member`), addressed as `/team/<slug>`, with the list at `/team`.
- Content type **Booking pages** (`service-booking-page`), addressed as `/<path>`. It holds the six
  pages the plugin serves, so `/appointments/details` and `/appointments/confirmed` nest under
  `/appointments`.
- 16 pages:
  - The six pages the `service-booking` plugin serves, one per path it owns: Book an appointment
    (`/appointments`), Your details (`/appointments/details`), Appointment confirmed
    (`/appointments/confirmed`), My appointment (`/my-appointment`), Gift vouchers
    (`/gift-vouchers`) and Your gift voucher (`/voucher`). Each holds the block the plugin fills.
  - **Home**: a welcome text and links to the service menu, the team and online booking.
  - About, Gallery, New clients, Visit, Careers, FAQ, Policies, Contact and Privacy, with
    placeholder text you replace.
  - There is no Services or Team page: the two lists above are the pages at `/services` and
    `/team`.
- Header menu: Services, Team, Gallery, Gift vouchers, Visit, Book. Footer menu: New clients,
  Policies, FAQ, Careers, Contact, Privacy, Manage my booking. A location that already holds a menu
  is kept: add the items by hand.
- The six plugins and the `ikigai` theme, from the registry.

Not included: sample services, staff, photos, prices and forms. Create the contact, enquiry and
careers forms yourself. The legal text (policies, privacy, voucher terms) depends on who runs the
salon and where: write it yourself.

## What the owner ticks on the review screen

- Use **Home** as the homepage.
- Make `ikigai` the active theme (a fresh site does this by itself).
- Comments stay off: the kit does not use them.
- The Policies, Privacy and Gift vouchers pages carry draft text. Replace it before you take
  bookings or sell vouchers.
- Put a client's photo on the Gallery page only with the client's consent.

## Permissions

`grant: "all"` covers all six plugins. Every permission the review screen marks "Handle with care"
stays a separate tick.

- `service-booking`: `entities.read`, `db`, `settings`, `log`, `mail.send`, `http.fetch` and
  `data.seal`, and the web address `api.stripe.com`.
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
your public pages, for example for gift vouchers or new clients. Without it, no bar shows and
nothing else breaks.

## After applying

1. Set the site address in Settings > General > Site address (the full address with `https://`, for
   example `https://salon.example.com`). Until it is set, the booking pages say "Online booking is
   not open", and the plugin's Status tab shows a warning. A site made in the setup wizard with the
   "Your site" address left blank has none.
2. Open Settings > Plugins > Service booking. Paste the Stripe secret key (`stripe_secret_key`) and
   the webhook signing secret (`stripe_webhook_secret`), test mode first. In the Stripe dashboard
   create a webhook endpoint at `https://<your site>/p/service-booking/stripe/webhook` with the
   events `checkout.session.completed`, `checkout.session.expired`, `payment_intent.succeeded`,
   `payment_intent.payment_failed` and `charge.refunded`; its signing secret (`whsec_`) is the
   webhook secret. Both keys must be set before a service that takes a deposit or a card can be
   booked online. More in the [service-booking README](../../plugins/service-booking/README.md).
3. Fill in `contact_email`, `phone`, `address`, `timezone` and `currency`.
4. Open Settings > Locales > Business details and set your business type. Also turn on
   **This locale has an office** and fill in the address, or no business details are printed.
5. Create team members under Content > Team and services under Content > Services (name, duration
   and from-price). Do this before you open the plugin's Team tab: the plugin builds its staff
   from the Team pages, and a person added by hand there is listed twice once their page exists.
6. Open Plugins > Appointments. On the Team tab set working hours and time off. On the Rooms tab
   add the rooms or stations. On the Services tab set who does what, the buffer, the payment rule,
   the no-show fee and, for a service that needs a patch test or test visit, the test rule.
7. In Settings > Plugins > Service booking, set the deposit rule (`deposit_percent_default`), the
   cancellation window (`cancel_window_hours`), `test_valid_days` and `test_lead_hours`.
8. For gift vouchers, set `voucher_amounts` and `voucher_validity_months`. Check your local law on
   voucher validity first.
9. Replace the draft policies, privacy and voucher terms, and have a lawyer check them.
10. Choose the mail sender under Settings > Email, and set the reviews place ID in `reviews`.
11. Connect your Instagram account in `social-feeds`, and add photos with your clients' consent.
12. Set the retention periods (`retention_client_months`, `retention_test_months`,
    `retention_voucher_years`). The plugin reads them in a later version.
13. Create the contact, enquiry and careers forms in Hatamoto's forms, and point `form-alerts` at
    them.

## Data kept

All of it by `service-booking`, in the plugin's own database:

- Client name, email and phone, and the booking history: 24 months after the last visit
  (`retention_client_months`).
- Notes and test records: while the client is active, then 24 months (`retention_test_months`).
- Voucher buyer and recipient details: 6 years after expiry (`retention_voucher_years`), for
  accounting.
- Card data: only at Stripe. The site never receives, stores or logs it.

The retention job ships in a later version; until then nothing is deleted automatically.
`reviews`, `social-feeds`, `form-alerts` and `subscriber-sync` keep what their own READMEs list. If a
number here differs from the service-booking README, the plugin README wins.

## Updating an existing site

Update the plugins first, then apply the kit again. Pages and menus that already exist are kept as
they are: new pages are created, and new menu items go in by hand.

## Apply

```
hatamoto kit apply salon                                # fresh site
hatamoto kit apply salon --activate-theme --homepage    # existing site
```

Add `--dry-run` to print the steps and change nothing. On a site that already has a page at
`/appointments`, `/my-appointment`, `/gift-vouchers` or `/voucher`, rename or move it before you
apply: two pages would claim the same address.

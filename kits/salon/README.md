# salon kit

Sets a site up for a hair salon, barbershop, beauty salon or day spa: a service menu, team pages,
online booking with deposits and gift vouchers with the `service-booking` plugin, plus `reviews`,
`social-feeds`, `popups`, `form-alerts` and `subscriber-sync`, the `ikigai` theme, 16 pages and a
header and a footer menu. It needs Hatamoto v1.5.1 or newer (`sdk ^0.30`) and `ikigai` 0.2 or newer.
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

`popups` also declares `site.scripts`. Hatamoto does not grant it to a community package, so leave the
switch off: ticking it stops the apply. `popups` installs with its settings only and cannot add its
script to your pages until Hatamoto treats it as a first-party plugin.

## After applying

1. Open Settings > Plugins > Service booking. Paste the Stripe secret key (`stripe_secret_key`) and
   the webhook signing secret (`stripe_webhook_secret`), test mode first. The webhook address is in
   the [service-booking README](../../plugins/service-booking/README.md).
2. Fill in `contact_email`, `phone`, `address`, `timezone` and `currency`.
3. Set your business type, then add staff, their working hours and time off, and the rooms or
   stations they work at.
4. Create your services under Content > Services, with duration, buffers, prices and who does
   what. Create team members under Content > Team.
5. Set the deposit rule (`deposit_percent_default`), the no-show fee and the cancellation window
   (`cancel_window_hours`).
6. For a service that needs a patch test or test visit, set the rule per service, and check
   `test_valid_days` and `test_lead_hours`.
7. For gift vouchers, set `voucher_amounts` and `voucher_validity_months`. Check your local law on
   voucher validity first.
8. Replace the draft policies, privacy and voucher terms, and have a lawyer check them.
9. Choose the mail sender under Settings > Mail, and set the reviews place ID in `reviews`.
10. Connect your Instagram account in `social-feeds`, and add photos with your clients' consent.
11. Set the retention periods (`retention_client_months`, `retention_test_months`,
    `retention_voucher_years`). The plugin reads them in a later version.
12. Create the contact, enquiry and careers forms in Hatamoto's forms, and point `form-alerts` at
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

Add `--dry-run` to print the steps and change nothing.

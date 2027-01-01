# clinic kit

Sets a site up for a private clinic, dentist, physio or therapist: treatment, condition and
practitioner pages, online and video booking with deposits (`service-booking`), pre-visit health
forms with encrypted answers (`patient-intake`), plus `reviews`, `form-alerts`, `subscriber-sync`
and `popups`, the `ikigai` theme, a contact form, 18 pages and a header and a footer menu. It needs
a Hatamoto release that reports SDK 0.36 or newer (`sdk ^0.36`) with `kit.forms`, and `ikigai` 0.4
or newer.
Plugin details: [service-booking](../../plugins/service-booking/README.md),
[patient-intake](../../plugins/patient-intake/README.md),
[reviews](../../plugins/reviews/README.md), [form-alerts](../../plugins/form-alerts/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md),
[popups](../../plugins/popups/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

## What it creates

- Content type **Treatments** (`service`), addressed as `/treatments/<slug>`, with the list at
  `/treatments`.
- Content type **Practitioners** (`team-member`), addressed as `/practitioners/<slug>`, with the list
  at `/practitioners`. Each page has fields for profession, regulator, registration number, register
  link, languages and whether the person offers video appointments.
- Content type **Conditions** (`condition`), addressed as `/conditions/<slug>`, with the list at
  `/conditions`. A condition names its symptoms and links to treatments and practitioners.
- Content type **Booking pages** (`service-booking-page`), addressed as `/<path>`. It holds the six
  pages the booking plugin serves.
- Content type **Form pages** (`intake-page`), addressed as `/<path>`. It holds the two pages the
  patient forms plugin serves.
- 18 pages:
  - The six pages `service-booking` serves: Book an appointment (`/appointments`), Your details
    (`/appointments/details`), Appointment confirmed (`/appointments/confirmed`), My appointment
    (`/my-appointment`), Gift vouchers (`/gift-vouchers`) and Your gift voucher (`/voucher`). The
    gift voucher pages exist because the plugin serves them; they are in no menu.
  - The two pages `patient-intake` serves: your form (`/intake`) and Thank you (`/intake/done`).
  - **Home**: a welcome text, links to treatments, conditions, practitioners and booking, and a
    line for your emergency number.
  - New patients, Fees, Video appointments, Visit us, About, FAQ, Policies, Privacy and Contact,
    with blanks and questions you answer.
  - There is no Treatments, Conditions or Practitioners page: the three lists above are the pages
    at those addresses.
- A **Contact** form with four fields (name, email, phone, message), answers kept 365 days and no
  IP address stored. The Contact page shows it. The message field says not to send health details.
- Header menu: Treatments, Conditions, Practitioners, New patients, Fees, Book. Footer menu: Visit
  us, Video appointments, Policies, FAQ, Privacy, Contact, Manage my booking, About. A location
  that already holds a menu is kept: add the items by hand.
- Comments stay off.
- The six plugins and the `ikigai` theme, from the registry.

Not included: sample treatments, practitioners, conditions, fees or photos, and no plugin settings.
Starter forms, consents and the privacy page hold blanks and questions, never legal text: write it
yourself and have it checked.

## Before you apply

- [ ] I will set how long each form's answers are kept before the forms go live.
- [ ] The starter forms, consents and privacy page have blanks; I will have them checked for my
  country and profession.
- [ ] US practices: my hosting, database and mail provider have signed a business associate
  agreement.

## What the owner ticks on the review screen

- Use **Home** as the homepage.
- Make `ikigai` the active theme (a fresh site does this by itself).
- `popups` asks for `site.scripts`: that tick is yours, see Permissions.

## Permissions

`grant: "all"` covers all six plugins. Every permission the review screen marks "Handle with care"
stays a separate tick.

- `service-booking`: `entities.read`, `db`, `settings`, `log`, `mail.send`, `http.fetch` and
  `data.seal`, and the web address `api.stripe.com`.
- `patient-intake`: `db`, `settings`, `log`, `mail.send`, `data.seal` and `entities.read`. It asks
  for no network and no scripts. `entities.read` is used for the site address of a sent form link
  and nothing else is read.
- `reviews`: `settings`, `http.fetch`, `db`, `builder.data` and `log`, and the web addresses
  `places.googleapis.com` and `api.trustpilot.com`.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses
  `hooks.slack.com`, `api.telegram.org`, `chat.googleapis.com`, `*.logic.azure.com` and
  `*.environment.api.powerplatform.com`.
- `subscriber-sync`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses
  `*.api.mailchimp.com`, `api.brevo.com`, `connect.mailerlite.com` and `api.kit.com`.
- `popups`: `settings`.

`popups` declares `site.scripts`. That is your own tick: nothing in the kit grants it. On the
command line it is `--grant popups:site.scripts`. With the tick, `popups` can show an offer bar on
your public pages, for example for new patients. Without it, no bar shows and nothing else breaks.

## After applying

1. Set the site address in Settings > General > Site address (the full address with `https://`).
   Until it is set, the booking pages say online booking is not open. Then open Settings > Plugins >
   Service booking and fill in `contact_email`, `phone`, `address`, `timezone` and `currency`
   (the defaults are UTC and EUR, and with no `contact_email` no booking notices are sent), then paste
   the Stripe secret key (`stripe_secret_key`) and the webhook signing
   secret (`stripe_webhook_secret`), test mode first. In the Stripe dashboard create a webhook
   endpoint at `https://<your site>/p/service-booking/stripe/webhook` with the events
   `checkout.session.completed`, `checkout.session.expired`, `payment_intent.succeeded`,
   `payment_intent.payment_failed` and `charge.refunded`. If you take payment at the clinic only,
   skip Stripe and set no deposit on your treatments.
2. Add your practitioners, working hours, rooms and time off: create practitioners under Content >
   Practitioners, then open Plugins > Appointments, Team tab for hours and time off and the Rooms
   tab for rooms.
3. Add your treatments under Content > Treatments with durations, buffers and prices, and on the
   Services tab say who does each one. For a follow-up treatment, set the prerequisite rule so it
   can be booked only after the first visit. In that rule the selects are labelled "Needs a test
   visit" and "If missing": read "test visit" as "first visit / assessment", choose your
   first-visit treatment (for example Initial assessment) under "Needs a test visit", and say what
   happens to a patient without one under "If missing".
4. Give each practitioner who sees patients by video a video link on the Team tab, and tick "Offers
   video appointments" on their practitioner page.
5. Turn on discreet messages (`discreet_messages`) in Settings > Plugins > Service booking, so
   pages, emails and calendar files say "Appointment with <practitioner>" and never name the
   treatment.
6. Open Plugins > Forms, Settings tab, choose Make a key and copy the link key (shown once).
   Paste it into Settings > Plugins > Service booking > Form link key (`intake_link_key`; it starts with `pik1_`). On
   the Services tab, type the slug of the published form each treatment sends in the form column
   (`intake_form`; it is a column, not a setting). On the Forms Settings tab, choose Test the link to check the pairing: the pasted key is checked
   only there, so a wrong key shows no error before that.
7. Edit the starter forms and consent texts in Plugins > Forms. Have them checked by your indemnity
   provider or lawyer before you publish.
8. Set the retention period of each form (Keep answers for). A form cannot go live without one.
9. Add readers on the Readers tab: the owner always reads, an editor reads only once added.
10. Fill in the blanks of the privacy notice and have it checked for your country and profession.
11. On each practitioner page, enter the regulator and the registration number.
12. Replace "[your emergency line]" on Home with the number a patient should call in an
    emergency.
13. Place reviews only where your regulator allows it (see below).
14. US practices: make sure your hosting, database and mail provider have signed a business
    associate agreement before you collect health information.

To add a "Fill in your form" button to New patients, add an `intake_cta` block to that page with the
slug of your published form.

## Why reviews are not placed

`reviews` is installed but sits on no page. Some regulators restrict patient testimonials: for
example, Australia's Ahpra bans clinical testimonials in advertising. Check the rules of your
regulator before you add the reviews section to a page. This is a reminder, not legal advice.

## Data kept

Booking data is kept by `service-booking` and form answers by `patient-intake`, each in the plugin's
own database. The form answers are sealed, and each form keeps them for the retention period you set.
Card data is only at Stripe. The Contact form keeps answers 365 days and no IP address.
`reviews`, `form-alerts` and `subscriber-sync` keep what their own READMEs list. If a number here
differs from a plugin README, the plugin README wins.

## Updating an existing site

Update the plugins first (`service-booking` and `patient-intake`), then apply the kit again. Pages
and menus that already exist are kept as they are: new pages are created, and new menu items go in
by hand. The contact form is kept by its slug, so a form you edited stays as it is. Applying again
with nothing new prints `already applied: nothing to change`.

## Apply

```
hatamoto kit apply clinic                                # fresh site
hatamoto kit apply clinic --activate-theme --homepage    # existing site
```

Add `--dry-run` to print the steps and change nothing. On a site that already has a page at
`/appointments`, `/my-appointment`, `/gift-vouchers`, `/voucher` or `/intake`, rename or move it
before you apply: two pages would claim the same address.

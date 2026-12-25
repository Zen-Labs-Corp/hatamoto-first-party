# venue kit

Sets a site up for a wedding and event venue: spaces with capacities, packages, prices by season and
day, a live date check and calendar, enquiry, brochure and contact forms, viewings, and proposals with
holds and deposits. It installs `quotes`, `appointments`, `event-calendar`, `reviews`, `form-alerts`
and `payment-links`, the `yuugen` theme, 20 pages and a header and a footer menu. It needs a Hatamoto
with the `kit.forms`, `forms.prefill` and `plugin.page-sections` features (`sdk ^0.36`), `quotes`
0.5.2 or newer and `yuugen` 0.4.1 or newer.
Plugin details: [quotes](../../plugins/quotes/README.md),
[appointments](../../plugins/appointments/README.md),
[event-calendar](../../plugins/event-calendar/README.md),
[reviews](../../plugins/reviews/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[payment-links](../../plugins/payment-links/README.md).

## What it creates

- Content type Spaces (`space`), addressed as `/spaces/<slug>`, with the list at `/spaces`.
- Content type Packages (`package`), addressed as `/packages/<slug>`, with the list at `/packages`.
- Content type Real weddings (`story`), addressed as `/stories/<slug>`, with the list at `/stories`.
  Comments are off on all three types.
- Three forms: Enquiry (event type, date, flexible dates, guests, space, package, budget, name, email,
  phone, how you heard, message and consent), Brochure (name, email, event type, date and consent) and
  Contact (name, email, message and consent). Each keeps its answers for 365 days and stores no IP
  address. The Enquiry form starts with the date, guests and space you chose in Check a date, when you came
  from there. The package is not carried over; the field is there to fill in.
- 20 pages:
  - Two pages the `quotes` plugin serves: Dates (`/dates`, the date check and the month calendar) and
    Proposal (`/quote`, where a couple sees their proposal, holds the date and pays the deposit).
  - Eighteen site pages with placeholder text you replace: Home, Spaces, Weddings, Meetings and
    events, Packages, Prices, Real weddings, Enquire, Thank you, Viewings, Brochure, Suppliers,
    Getting here, FAQ, About, Contact, Terms and Privacy.
  - The Spaces, Packages and Real weddings pages sit at the list address of their type and win over
    it.
- Header menu: Spaces, Weddings, Events, Prices, Real weddings, Viewings, Check a date, Enquire.
  Footer menu: Brochure, Suppliers, Getting here, FAQ, About, Terms, Privacy, Contact. A location that
  already holds a menu is kept: add the items by hand.
- The six plugins and the `yuugen` theme, from the registry.

Not included: sample spaces, packages or stories, plugin settings (a kit cannot set them: see After
applying) and Stripe keys. The legal text (terms, privacy) depends on who you are and where you
work: write it yourself.

## What the owner ticks on the review screen

- Make `yuugen` the active theme (a fresh site does this by itself).
- Use Home as the homepage.
- The three permissions marked "Handle with care": `site.scripts` for `appointments`, and
  `builder.island` and `http.fetch.any` for `event-calendar` (see Permissions).
- Comments stay off: the kit does not use them.
- The Terms and Privacy pages carry draft text. Replace it before you take proposals or deposits.

## Permissions

`grant: "all"` covers all six plugins. Every permission the review screen marks "Handle with care"
stays a separate tick.

- `quotes`: `db`, `forms.read`, `entities.read`, `mail.send`, `http.fetch`, `settings` and `log`, and
  the web address `api.stripe.com`.
- `appointments`: `settings`.
- `event-calendar`: `entities.read`, `builder.data`, `settings`, `db`, `http.fetch` and `mail.send`,
  and a list of web addresses for imports.
- `reviews`: `settings`, `http.fetch`, `db`, `builder.data` and `log`, and the web addresses
  `places.googleapis.com` and `api.trustpilot.com`.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses
  `hooks.slack.com`, `api.telegram.org`, `chat.googleapis.com`, `*.logic.azure.com` and
  `*.environment.api.powerplatform.com`.
- `payment-links`: `settings`, `http.fetch`, `db`, `mail.send` and `log`, and the web address
  `api.stripe.com`.

Three permissions are your own tick: nothing in the kit grants them. On the command line they are
`--grant appointments:site.scripts,event-calendar:builder.island,event-calendar:http.fetch.any`.

- `site.scripts` (`appointments`): shows the Cal or Calendly booking frame on the Viewings page.
  Without it core drops the whole booking section, so the Viewings page (and any other page with
  the section) shows only its text, with no calendar and no link. Tick it, or add your own link
  block to those pages.
- `builder.island` (`event-calendar`): interactive calendar widgets in the page builder. Without it
  the event lists still render, without the interactive parts.
- `http.fetch.any` (`event-calendar`): lets an import read events from any address. Without it only
  the plugin's own list of addresses can be imported, and nothing else breaks.

## After applying

1. Open Settings > Locales > Business details and set your business type to **Event venue**. Turn on
   This locale has an office and fill in the address, or no business details are printed.
2. Set the site address in Settings > General > Site address (the full address with `https://`, for
   example `https://www.example.com`). Proposal and payment links need it.
3. Open Settings > Plugins > Quotes and set `resource_type` to `space`. It is empty by default, which
   keeps dates off. Do this before you add spaces and prices. Check that `resource_capacity_field` is
   `seated` and `resource_exclusive_field` is `exclusive`.
4. Add your spaces under Content > Spaces, with a capacity for each layout, whether the space is
   licensed for ceremonies and whether it can be hired for exclusive use. Use `covers` in Quotes if
   exclusive use should take only some spaces.
5. Open Quotes > Prices and enter the seasons, the day prices for each of the `day_groups`, the
   special dates and the closed dates.
6. Set the hold rules in Quotes: `hold_days`, `hold_reminder_days`, `hold_expiry`, `queue`,
   `show_held`, `show_prices`, `hold_on_send` and `date_window_months`.
7. In Quotes set `units_label` to `Guests`, so the date check asks for guests (the default is
   "People").
8. Add packages under Content > Packages (price per guest in minor units, minimum guests) and the
   quote templates in Quotes. The package cards on the Home, Weddings, Meetings and events and
   Packages pages show no currency until you set `currency` on each of those blocks in the builder.
9. Paste the Stripe secret key (`stripe_secret_key`) and the webhook signing secret
   (`stripe_webhook_secret`) in Quotes, test mode first. In Stripe add a webhook endpoint at
   `https://<your site>/p/quotes/stripe/webhook` with the events `checkout.session.completed`,
   `checkout.session.async_payment_succeeded`, `checkout.session.async_payment_failed` and
   `checkout.session.expired`. You need the keys only if proposals take a deposit.
10. In Quotes set the deposit rule (`deposit_rule`, with `deposit_percent` or `deposit_fixed_minor`),
   `currency`, `tax_rate_bp`, `notify_email` and `valid_days`.
11. Write your hire terms (`quote_terms`), your cancellation scale and the cooling-off notice
    (`cancellation_notice`). Dated leisure services are often exempt from a cooling-off period: check
    what applies where you work. Have a lawyer check all of it, and the Terms page.
12. Viewings: in Appointments set `provider` and `link` (your Cal or Calendly address). Mark event
    days busy in that calendar, or subscribe it to the private iCal feed from the Calendar tab in
    Quotes. Set `tour_page` in Quotes to `/viewings`.
13. Open days: add them as Calendar events. The kit cannot place a list on a page, so on the Viewings
    page add a list bound to **Event calendar: Upcoming events** in the builder.
14. Brochure: upload the PDF in Media and put its link in the Brochure form's confirmation message
    (Settings > Forms).
15. Video tour: set the video address on the video tour block of the Thank you page. Until then the
    block shows nothing.
16. Reviews: set `google_place_id` (or the Trustpilot keys) in `reviews`, and set `review_link` in
    Quotes.
17. Alerts: in `form-alerts` choose the channel and the forms to watch (`enquiry`, `brochure` and
    `contact`).
18. Real weddings: publish a story only with the couple's and guests' consent.
19. Set the mail sender in Settings > Email, so holds and proposals arrive.
20. Set up `payment-links` for balances, and replace the Terms and Privacy text.

## Data kept

- Form answers: 365 days, with no IP address, as set on each form.
- Quotes: enquiries that never booked for 12 months (`retention_open_months`), booked events and
  their customer for 6 years (`retention_accepted_years`).
- The public date calendar shows only whether a date is free, held, booked or closed. It never shows
  names or event types. The iCal feed is a private address with a token: rotate it in Quotes.
- Card data: only at Stripe. The site never receives, stores or logs it.

`reviews`, `form-alerts`, `payment-links` and `event-calendar` keep what their own READMEs list. If a
number here differs from a plugin README, the plugin README wins.

## Updating an existing site

Update the plugins first, then apply the kit again. Applying only adds: pages, forms and menus that
already exist are kept as they are, and new menu items go in by hand. A second apply of the same
version prints `already applied: nothing to change`.

## Apply

```
hatamoto kit apply venue \
  --grant appointments:site.scripts                      # fresh site, with the booking embed
hatamoto kit apply venue --activate-theme --homepage \
  --grant appointments:site.scripts,event-calendar:builder.island,event-calendar:http.fetch.any
                                                         # existing site, with the three ticks
```

Add `--dry-run` to print the steps and change nothing. On a site that already has a page at `/dates`,
`/quote`, `/enquire`, `/spaces`, `/packages` or `/stories`, rename or move it before you apply: the
kit keeps your existing page and skips its own, so the kit's page at that address is not created.

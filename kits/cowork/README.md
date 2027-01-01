# cowork kit

Sets a site up for a coworking space: day passes, meeting rooms by the hour, monthly plans with
included hours, tours, events and an office enquiry form. It installs the `class-booking`,
`appointments`, `event-calendar`, `event-tickets`, `reviews`, `form-alerts` and `subscriber-sync`
plugins, the `kasumi` theme, three content types, 19 pages, one form and a header and a footer
menu. It adds what is missing and keeps what you have. It needs a Hatamoto that serves `sdk ^0.36`
and has kit forms (`kit.forms`) and kit plugin settings (`kit.plugin-settings`): Hatamoto 1.5.12 or
newer. Hatamoto 1.5.11 refuses the kit with an "unknown object member name plugin_settings" error, so update Hatamoto first. The kit sets Class booking > Terms
page path to `/house-rules`; a value you change later is kept.
Plugin details:
[class-booking](../../plugins/class-booking/README.md),
[appointments](../../plugins/appointments/README.md),
[event-calendar](../../plugins/event-calendar/README.md),
[event-tickets](../../plugins/event-tickets/README.md),
[reviews](../../plugins/reviews/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md).

## What it creates

- Plugins (7):
  - `class-booking`: sign-in, plans, day passes, rooms by the hour, front desk.
  - `appointments`: tour booking from your Cal or Calendly link.
  - `event-calendar`: community events and an iCal feed.
  - `event-tickets`: RSVP and tickets, with a member code.
  - `reviews`: star ratings and quotes.
  - `form-alerts`: alerts for new form entries.
  - `subscriber-sync`: sends sign-ups to your mailing list. The kit has no newsletter form: build a separate
    sign-up form with its own consent, and never sync `office-enquiry`.
- Theme: `kasumi`.
- Content types: `space` (`/spaces/<slug>`, list at `/spaces`), `location` (`/locations/<slug>`;
  `/locations` is a page) and Booking pages, the type of the booking pages.
- Form: Office enquiry (name, email, company, team size, move-in month, budget, message and the
  privacy consent). It sits on `/private-offices` and `/contact`. New enquiries are emailed to the
  site's admin address; `form-alerts` can also push them to a chat app.
- 19 pages: Home, Pricing, Day pass, Meeting rooms, Private offices, Virtual office, Book a tour,
  Events, Community, Locations, About, FAQ, House rules, Policies, Contact, Privacy, Sign in,
  My account and Book.
- Header menu (6): Pricing, Day pass, Meeting rooms, Private offices, Events, Book a tour.
- Footer menu (9): Locations, Virtual office, Community, House rules, FAQ, Policies, Contact,
  Privacy, My account.
- Home as the homepage, and comments off.

## What the owner ticks on the review screen

- Use the new Home as the homepage.
- Activate the `kasumi` theme.
- Comments stay off.
- The "Handle with care" permissions listed below, if you want them.

## Permissions

`grant: "all"` covers all seven plugins. Every permission the review screen marks "Handle with care"
stays a separate tick.

- `class-booking`: `db`, `settings`, `entities.read`, `mail.send`, `http.fetch` and `log`, and the
  web address `api.stripe.com`; also `access.read` and `access.identity` (used when its Sign-in mode
  setting is `site`).
- `appointments`: `settings`; also `site.scripts`.
- `event-calendar`: `db`, `settings`, `entities.read`, `builder.data`, `http.fetch` and
  `mail.send`; also `builder.island` and `http.fetch.any`.
- `event-tickets`: `db`, `settings`, `entities.read`, `builder.data`, `http.fetch` and
  `mail.send`; also `builder.island` and `client.key`.
- `reviews`: `settings`, `db`, `http.fetch`, `builder.data` and `log`.
- `form-alerts`: `forms.read`, `settings`, `db`, `http.fetch` and `log`.
- `subscriber-sync`: `forms.read`, `settings`, `db`, `http.fetch` and `log`.

These permissions are your own ticks, because nothing in the kit grants them:

- `access.identity` (`class-booking`): leave it off. Sign-in mode stays `own`, so a customer signs
  in with the booking site's own form.
- `site.scripts` (`appointments`): lets the tour page load your Cal or Calendly embed.
- `builder.island` and `http.fetch.any` (`event-calendar`): the event widget on a page, and
  importing events from any calendar address.
- `builder.island` and `client.key` (`event-tickets`): the ticket widget on a page, and reading
  visitor and network identifiers to cap open unpaid bookings per connection and per network.
  Payments work without `client.key`; the plugin then falls back to its other booking caps.
- `events.personal` (`subscriber-sync`): needed only for cart purchases, which this kit does not
  install. Leave it off.

## After applying

1. Connect Stripe in Class booking: the restricted key and the webhook secret. Turn on the customer
   portal, and set up Stripe Tax or your tax rates. Switch off adaptive pricing in your Stripe
   Checkout settings, or a visitor sees the fixed prices converted to their own currency.
2. Set the desk-day rule: how many desks you have and your opening hours.
3. Add your rooms: hourly rules, prices, buffer time, and the space entry each room links to.
4. Add your plans with their included days and hours, the member discount and the member info.
5. Add the day pass and the 10-day pack.
6. Fill in the arrival info for each room. It goes in Class booking, never in a public space entry.
7. Set the cancellation windows.
8. Rewrite House rules and the membership terms in Policies, and have a lawyer check them.
9. Paste your Cal or Calendly link in Appointments.
10. Add your event-tickets keys and a member code. Paste the same code in Class booking > Members'
    event code.
11. Check the enquiry email: enquiries go to the site's admin address. `form-alerts` is optional.
12. Set the mail sender for Class booking and the other mail plugins.
13. Pick a review source in Reviews.
14. Set the retention periods (see Data kept).
15. Set Theme > Colour preset to Bright (needs `kasumi` 0.2.5 or later).
16. Add your spaces and locations under Spaces and Locations.

## Data kept

- Office enquiries are kept 365 days, with no IP address. The consent line links to `/privacy`.
- `class-booking` keeps customers for 24 months after their last visit (its retention setting).
- Door codes and wifi passwords never go in space or location entries, which are public.
- The other plugins keep what their READMEs list.

If a number here differs from a plugin README, the plugin README wins.

Terms: `/house-rules` is the terms page the customer ticks when booking.

## Members

`members` is not part of this kit: next to `class-booking` it would mean two sign-ins and two
subscriptions. Add it later only for a separate gated blog.

## Updating an existing site

Update the plugins first, then apply the kit again. Pages and menus that already exist are kept as
they are: new pages are created, and new menu items go in by hand. A plugin update that asks for
wider access asks you again on the review screen.

Update `class-booking` (0.1.12 or later) and `kasumi` (0.2.5 or later) before you apply. On older
versions apply still works, but `/day-pass` and `/meeting-rooms` show only their intro text, and
the space and location sections on Home are empty.

## Apply

```
hatamoto kit apply cowork    # fresh site
hatamoto kit apply cowork --activate-theme --homepage    # existing site
```

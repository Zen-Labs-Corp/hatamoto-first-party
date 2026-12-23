# tours kit

Sets a site up for a tour operator or experience host: booking by date and time with card payments,
online cancel and change, and a week board for your departures with the `event-tickets` plugin, plus
`reviews`, `form-alerts` and `share-buttons`, the `yuugen` theme, the Tours and Guides content
types, 10 pages, plus the Tours and Guides lists, a private tour enquiry form and a header and a footer
menu. It needs Hatamoto with `sdk ^0.33`. Plugin details:
[event-tickets](../../plugins/event-tickets/README.md), [reviews](../../plugins/reviews/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[share-buttons](../../plugins/share-buttons/README.md).

## What it creates

- Content type **Tours** (`tour`), addressed as `/tours/<slug>`, with its list at `/tours`, and
  **Guides** (`guide`), addressed as `/guides/<slug>`, with its list at `/guides`. The `yuugen` theme
  draws both lists. The kit creates no page with those names, so the lists stay live.
- 10 pages, plus the Tours and Guides lists:
  - **Home**: a hero, tour cards, your rating, guide cards, a private tours band and a "Before you
    book" band. The cards show nothing until you publish tours and guides. The home has no band with
    the next departures yet.
  - **Private tours**: what a private tour is, and the private tour enquiry form.
  - **Reviews**: an introduction and your rating and quotes.
  - About, FAQ, Meeting points and Contact, with placeholder text you replace.
  - **Booking terms**, **Cancellation policy** and **Privacy**, starter text that starts with
    "Edit before publishing".
- Header menu: Tours, Private tours, Guides, Reviews, FAQ, Book now (to `/tours`). Footer menu: About,
  Contact, Meeting points, Booking terms, Cancellation policy, Privacy. A location that already holds
  a menu is kept: add the items by hand.
- The form **Private tour enquiry** (`private-tour`): name, email, phone, preferred date, group size
  and message. It is live on the Private tours page; submissions are kept 365 days, with no IP address.
- The four plugins and the `yuugen` theme, from the registry.

Not included: sample tours, guides, times, prices or photos. Prices and times come
from what you enter in `event-tickets`.

## What the owner ticks on the review screen

- Use **Home** as the homepage.
- Make `yuugen` the active theme (a fresh site does this by itself).
- `event-tickets` declares `builder.island`, which the review screen marks "Handle with care": it is
  your own tick. The camera permission for check-in is asked on the plugin's own tab. Leave
  `builder.island` unticked and the Book a time widget shows only "Turn on JavaScript to book a
  time". You can tick it later (see step 3).
- Comments stay off: the kit does not use them.

## Permissions

`grant: "all"` covers all four plugins. Every permission the review screen marks "Handle with care"
stays a separate tick.

- `event-tickets`: `settings`, `db`, `entities.read`, `mail.send`, `http.fetch`, `builder.data` and
  `builder.island`, and the web addresses `api.stripe.com`, `api-m.paypal.com` and
  `api-m.sandbox.paypal.com`.
- `reviews`: `settings`, `http.fetch`, `db`, `builder.data` and `log`, and the web addresses
  `places.googleapis.com` and `api.trustpilot.com`.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses
  `hooks.slack.com`, `api.telegram.org`, `chat.googleapis.com`, `*.logic.azure.com` and
  `*.environment.api.powerplatform.com`.
- `share-buttons`: `settings`.

## After applying

1. Open Settings > Plugins > Event tickets. Paste the Stripe secret key and the webhook signing
   secret (PayPal is optional), and test a booking in test mode before you take real ones. The
   webhook address and events are in the [event-tickets README](../../plugins/event-tickets/README.md).
2. Set the currency, the sender name, the site address, the months to keep attendee details, the review link
   (`review_url`), the cancellation window (`cancel_hours`, 24 is a good start) and `cancel_refund`.
   Online cancel and change stay off until you set the window. The settings `review_url`, `cancel_hours`,
   `cancel_refund` and `slot_window_days` appear in the form from event-tickets 0.7.
3. For each tour: open the Times tab, choose "Make an entry bookable" and set its schedule. Then set the
   price categories, the private price and the questions you want to ask (phone, pick-up, diet). Open
   the tour in the page builder and drop the **Book a time** widget on it (and **Weekly times** if you
   want it). The widget needs `builder.island` for `event-tickets`. If you left it unticked on the review
   screen, tick `builder.island` under Settings > Plugins > Event tickets > Permissions (a later
   `hatamoto kit apply` does not grant it; `--grant event-tickets:builder.island` works only on the
   first apply). Until then the tour page shows "Turn on JavaScript to book a time". Check-in by QR
   code also needs the camera, asked on the plugin's own tab.
4. On a site set up with 0.1.1 or later, the Private tours page already holds the enquiry form (if you
   unticked the form on the review screen, it shows nothing). Route it to your team chat with `form-alerts`,
   and check its fields and reply text under Forms.
5. In `reviews`, enter your Google place ID and API key, or your Trustpilot business unit.
6. Replace the starter Booking terms, Cancellation policy (use the window from step 2) and Privacy with
   your own text. Put your licence number in the `yuugen` footer setting and your contact details on
   the Contact page.
7. Add photos, your tours (with meeting point and price from) and your guides, and list your meeting
   points on the Meeting points page.

## Data kept

Bookings are kept by `event-tickets`, in the plugin's own database:

- Orders and bookings of a time (name, email, answers): cleared the number of months set in **Keep
  attendee details for** after the tour (24 by default).
- Checkouts that were started but never paid: deleted after 7 days.
- A record of each guest cancel or move: 90 days.
- Card data: only at Stripe or PayPal. The site never receives, stores or logs it.

Private tour enquiries (name, email, phone, preferred date, group size, message) are kept by Forms for
365 days, with no IP address. You can change this under Forms.

`reviews`, `form-alerts` and `share-buttons` keep what their own READMEs list. If a number here differs
from the event-tickets README, the plugin README wins.

## Updating an existing site

Update the plugins and `yuugen` first, then apply the kit again. It only adds: pages, menus and content
types that already exist (including a `tour` or `guide` type you changed) are kept as they are, new pages
are created, and new menu items go in by hand. Applying again changes nothing.

From 0.1.0: applying creates the form Private tour enquiry, but your Private tours page is kept as it is.
Put `[form slug="private-tour"]` on that page in place of the placeholder text.

## Apply

```
hatamoto kit apply tours                                # fresh site
hatamoto kit apply tours --activate-theme --homepage    # existing site
```

Add `--dry-run` to print the steps and change nothing.

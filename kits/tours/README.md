# tours kit

Sets a site up for a tour operator or experience host: booking by date and time with card payments,
online cancel and change, and a week board for your departures with the `event-tickets` plugin, plus
`reviews`, `form-alerts` and `share-buttons`, the `yuugen` theme, the Tours and Guides content
types, 10 pages and 2 sample tours, plus the Tours and Guides lists, a private tour enquiry form and a
header and a footer menu. It needs Hatamoto with `sdk ^0.36` and the core feature `kit.page-doc`, which is
a Hatamoto release later than 1.5.10 (an older Hatamoto refuses the kit). Plugin details:
[event-tickets](../../plugins/event-tickets/README.md), [reviews](../../plugins/reviews/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[share-buttons](../../plugins/share-buttons/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

## What it creates

- Content type **Tours** (`tour`), addressed as `/tours/<slug>`, with its list at `/tours`, and
  **Guides** (`guide`), addressed as `/guides/<slug>`, with its list at `/guides`. The `yuugen` theme
  draws both lists. The kit creates no page with those names, so the lists stay live.
- 10 pages and 2 sample tours, plus the Tours and Guides lists:
  - **Home**: a hero, tour cards, your rating, guide cards, a private tours band and a "Before you
    book" band. The cards show nothing until you publish tours and guides. The home has no band with
    the next departures yet.
  - **Private tours**: what a private tour is, and the private tour enquiry form.
  - **Reviews**: an introduction and your rating and quotes.
  - About, FAQ, Meeting points and Contact, with placeholder text you replace.
  - **Booking terms**, **Cancellation policy** and **Privacy**, starter text that starts with
    "Edit before publishing".
  - **Sample tour: old town walk** and **Sample tour: food tasting** (`/tours/sample-old-town-walk`,
    `/tours/sample-food-tasting`): empty tours whose page already holds the **Book a time** widget.
    Fill them in as your own tours, or set them to draft. A sample tour you delete comes back if you
    apply the kit again. The Home tour cards show the two sample tours.
- Header menu: Tours, Private tours, Guides, Reviews, FAQ, Book now (to `/tours`). Footer menu: About,
  Contact, Meeting points, Booking terms, Cancellation policy, Privacy. A location that already holds
  a menu is kept: add the items by hand.
- The form **Private tour enquiry** (`private-tour`): name, email, phone, preferred date, group size
  and message. It is live on the Private tours page; submissions are kept 365 days, with no IP address.
- The four plugins and the `yuugen` theme, from the registry.

Not included: guides, times, prices or photos, or text on the sample tours. Prices and times come
from what you enter in `event-tickets`.

## What the owner ticks on the review screen

- Use **Home** as the homepage.
- Make `yuugen` the active theme (a fresh site does this by itself).
- `event-tickets` declares `builder.island`, which the review screen marks "Handle with care": it is
  your own tick. The camera permission for check-in is asked on the plugin's own tab. Leave
  `builder.island` unticked and the Book a time widget, on the sample tours too, shows only "Turn on
  JavaScript to book a time". You can tick it later (see step 3).
- `event-tickets` also declares `client.key`, which the review screen marks "Handle with care": it is
  your own tick. The plugin uses it to limit how many unpaid bookings one connection can hold at a
  time, so one visitor cannot fill every departure. No address is stored. Leave it unticked and the plugin
  still limits open unpaid holds, with a coarser cap that is not per connection.
- Comments stay off: the kit does not use them.

## Permissions

`grant: "all"` covers all four plugins. Every permission the review screen marks "Handle with care"
stays a separate tick.

- `event-tickets`: `settings`, `db`, `entities.read`, `mail.send`, `http.fetch`, `builder.data` and
  `builder.island`, and `client.key` (a separate tick), and the web addresses `api.stripe.com`, `api-m.paypal.com` and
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
   From event-tickets 0.7.3 unpaid bookings of times are capped per visitor connection and per network:
   2 bookings and 8 places per visitor, 6 and 24 per network (`client_holds`, `client_hold_places`,
   `network_holds`, `network_hold_places`), each held for `hold_minutes` (5 by default). Raise the network
   values for a hotel or office where many guests book from one connection. A first booking is never refused for its size, so a large group can still book.
   From event-tickets 0.7.4 the number of open unpaid holds is limited even without `client.key`, but only coarsely.
   Tick `client.key` (Settings > Plugins > Event tickets > Permissions) to get the stronger per-connection cap
   described above. A kit cannot grant that permission for you, so the tick is always yours.
3. For each tour (the two sample tours too): open the Times tab, choose "Make an entry bookable" and set
   its schedule. Save the schedule before anything else: the price categories of a new tour cannot be saved
   until it has a schedule (saving them first fails with Not found). Then set the price categories, the
   private price and the questions you want to ask (phone, pick-up, diet). The
   sample tours already hold the **Book a time** widget; a tour you add yourself starts empty: open it
   in the page builder and drop **Book a time** on it (and **Weekly times** if you want it). The widget
   needs `builder.island` for `event-tickets`. If you left it unticked on the review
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
7. Add photos, a summary and the rest of each tour (with meeting point and price from), and your guides,
   and list your meeting points on the Meeting points page.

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

From 0.1.0 or 0.1.1: 0.1.2 adds only the two sample tours with Book a time. Your Tours content type was
created by 0.1.0 or 0.1.1 with a required Summary, and applying never changes a content type, so applying 0.1.2 stops at
the first sample tour with `missing properties: 'summary'`; every other page, menu and form is already
in place by then and nothing is changed or lost. Either do not apply 0.1.2 and keep dropping Book a time
on each tour in the builder (step 3), or first make Summary optional on the Tours content type, then
apply.

From 0.1.2: 0.1.3 changes only what a new site gets. Each starter page (Private tours, Reviews, About, FAQ,
Meeting points, Contact, Booking terms, Cancellation policy, Privacy) starts with its main heading as a Heading
element set to H1, above the text blocks, and the form's group size says "Enter a group size of 1 or more".
Applying 0.1.3 keeps your pages and form as they are. To get the main heading on a page, open it in the builder,
add a Heading element at the top of the page, set its level to H1 and clear the Heading field of the first text
block (keep its text); set the group size message under Forms.

From 0.1.3: 0.1.4 changes no page, form or content type. It needs event-tickets 0.7.3, which adds the hold
cap and the `client.key` permission: update event-tickets, confirm the update, and tick `client.key`
under Settings > Plugins > Event tickets > Permissions (applying the kit again does not grant it). Then apply.

From 0.1.4: 0.1.5 changes no page, form or content type. It needs event-tickets 0.7.4, which limits open unpaid
holds even without `client.key`. Update event-tickets and confirm the update. To get the stronger per-connection cap,
tick `client.key` under Settings > Plugins > Event tickets > Permissions (applying the kit does not grant it).

## Apply

```
hatamoto kit apply tours                                # fresh site
hatamoto kit apply tours --activate-theme --homepage    # existing site
```

Add `--dry-run` to print the steps and change nothing.

Behind a reverse proxy or load balancer on another address, or in Docker, set `HATAMOTO_TRUSTED_PROXIES` to the proxy's address
(comma-separated CIDRs or addresses; see Trusted proxies in the Hatamoto configuration reference). Without it
Hatamoto sees the proxy as the only visitor, so everyone shares one rate limit for the booking widget (10
requests a second for all plugin calls together): a few guests booking at once already get "rate limit
exceeded".

# winery kit

A site for a winery, a brewery or a distillery: tastings and tours that people book and pay for, a
shop with delivery and pickup, a club that bills on a schedule and ships or holds each delivery,
events with tickets, private event enquiries, gift cards and an age check at the door. It installs
eight plugins (`table-booking`, `cart`, `members`, `event-calendar`, `event-tickets`, `reviews`,
`form-alerts` and `popups`) and the `itadakimasu` theme (0.3 or newer; 0.3.2 adds the page headings and the age form focus), adds five content types, 32
pages, two forms and a header and a footer menu. It needs a Hatamoto release that reports SDK 0.36
or newer (`sdk ^0.36`) with `site.age-confirm`, `kit.forms`, `media.private`, `kit.page-doc` and
`kit.theme-settings`, `members` 0.4 or newer, `cart` 0.4.1 or newer and `table-booking` 0.1.5 or newer (0.1.6 says why a form is refused while the site address is empty). Plugin
details: [table-booking](../../plugins/table-booking/README.md), [cart](../../plugins/cart/README.md),
[members](../../plugins/members/README.md),
[event-calendar](../../plugins/event-calendar/README.md),
[event-tickets](../../plugins/event-tickets/README.md),
[reviews](../../plugins/reviews/README.md), [form-alerts](../../plugins/form-alerts/README.md),
[popups](../../plugins/popups/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

Selling alcohol needs your own licences and permits, and in many places excise registration and an
adult signature on delivery. The kit sets none of that up. The licences and permits, the excise
rules and the adult-signature rule for your country or state are yours to meet.

## What it creates

- Content types Products (`product`), addressed as `/products/<slug>` with the shop at `/shop`,
  Experience (`experience`), addressed as `/tastings/<slug>`, Private space (`space`), addressed as
  `/private-events/<slug>`, and Menu (`menu`), addressed as `/pouring/<slug>`. The Booking pages
  type (`table-booking-page`) is addressed as `/<path>`: it holds the ten pages `table-booking`
  serves, so `/reserve/details`, `/enquire/sent` and `/gift-cards/balance` nest under their parents.
- 32 pages:
  - Home: a hero with Book a tasting and Shop buttons, experience cards, the four newest products,
    a club teaser and reviews. The cards and reviews show nothing until you have entries.
  - Visit (getting here, house rules and the Contact form; opening hours, address and map come from
    Settings > Business), Tastings and tours, What's pouring (`/pouring`), Private events, Events,
    Our story, Trade (with the Trade enquiry form), Delivery and returns, FAQ, Terms and Privacy.
  - The ten pages `table-booking` serves: Book a tasting (`/reserve`), Your details, Booking
    confirmed, Manage booking (`/my-reservation`), Enquire (`/enquire`), Enquiry sent, Gift cards
    (`/gift-cards`), Thank you, Gift card balance and Gift card (`/gift-card`).
  - The shop pages `cart` serves: Cart, Checkout, Order, Your orders, Unsubscribe and Back in stock.
  - The club pages `members` serves: Join the club (`/subscribe`), Sign in, Welcome and Your
    account. Your account shows the club plan only: `members` does not share the member's identity
    yet, so the orders of `cart` do not appear there (see Known limits).
  - Each plugin page holds the block the plugin fills, with a short fallback text for when it
    cannot. Events is a page built from the `event-calendar` list.
  - Default text on every page; edit it to tell your own story and check every policy page before you publish.
- Forms Contact and Trade enquiry, for the Visit and Trade pages.
- Header menu: Tastings, Shop, Club, Events, Visit, Cart. Footer menu: Our story, What's pouring,
  Private events, Gift cards, Trade, Delivery and returns, FAQ, Terms, Privacy, Manage booking. A
  location that already holds a menu is kept: add the items by hand.
- The eight plugins and the `itadakimasu` theme, from the registry. The kit sets the theme's
  Book a tasting button (to `/tastings`), the visit page (`/visit`), the compact drinks list style
  and the footer note "Please enjoy responsibly."

Not included: sample products, tastings, spaces, menus, prices, photos and legal text, plugin
settings, Stripe keys, a Collections page (browse the shop and its category archives; add a page for
`/collections` later if you want one) and member prices without a code. The legal text depends on
where you sell: write it yourself.

## What the owner ticks on the review screen

- Turn on the age check. It is your own tick: the kit never ticks it for you. On the command line it
  is `--age-confirm`. The check is a self-declared date of birth, not an identity check. It is a notice, not a lock: the page
  is still sent to the browser and covered by the form, so it keeps no one out who reads the page source,
  and a visitor can answer again as often as they like. Do not rely on it for anything that must not be public.
- Make `itadakimasu` the active theme (a fresh site does this by itself).
- Use Home as the homepage.
- Both forms, Contact and Trade enquiry (each is ticked by default).
- Six permissions are your own ticks (see Permissions): `site.scripts`, `builder.island`,
  `http.fetch.any`, `client.key` (on `event-tickets` and on `members`), `media.private` and
  `access.identity`.
- Comments stay off: the kit does not use them.

## Permissions

`grant: "all"` covers all eight plugins. Every permission the review screen marks "Handle with care"
stays a separate tick.

- `table-booking`: `entities.read`, `db`, `settings`, `http.fetch`, `mail.send`, `log`, `data.seal`
  and `builder.data`, and the web address `api.stripe.com`.
- `cart`: `entities.read`, `terms.read`, `db`, `settings`, `log`, `http.fetch`, `mail.send`,
  `builder.data`, `media.read` and `access.read`, plus the two ticks below, and the web
  addresses `api.stripe.com` and `checkout.stripe.com`.
- `members`: `db`, `kv`, `settings`, `mail.send`, `entities.read`, `terms.read`, `http.fetch`,
  `builder.data`, `media.read` (0.3 and newer, for podcast feeds) and `log`, and the web addresses of Stripe and of the mail services it can send
  through.
- `event-calendar`: `entities.read`, `builder.data`, `settings`, `db`, `http.fetch` and `mail.send`,
  plus the two ticks below, and the web addresses of the calendar and event sites it can read.
- `event-tickets`: `settings`, `db`, `entities.read`, `mail.send`, `http.fetch` and `builder.data`,
  plus the two ticks below, and the web addresses `api.stripe.com`, `api-m.paypal.com` and
  `api-m.sandbox.paypal.com`.
- `reviews`: `settings`, `http.fetch`, `db`, `builder.data` and `log`, and the web addresses
  `places.googleapis.com` and `api.trustpilot.com`.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses of the
  chat and workflow services it can post to.
- `popups`: `settings`.

Six permissions are your own ticks (`client.key` on two plugins): nothing in the kit grants them. On the command line each is
`--grant <plugin>:<permission>`.

- `site.scripts` (`popups`): lets `popups` show an offer bar on your public pages, for example for a
  release or a gift card offer. Without it no bar shows and nothing else breaks.
- `builder.island` (`event-calendar`): runs the interactive calendar views and the map on pages that
  use them. Without it the calendar shows its plain list.
- `builder.island` (`event-tickets`): runs the booking form and the seat picker on the event page.
  Without it a ticket widget cannot hold a form.
- `http.fetch.any` (`event-calendar`): lets a run you start by hand read any address, for Import now
  and for sources on other hosts. You tick the host in the admin before each run.
- `client.key` (`event-tickets`): reads keyed visitor and network identifiers of a booking request,
  only to cap how many unpaid bookings one connection holds open. Without it the plugin uses site-wide
  counts instead.
- `client.key` (`members`): limits sign-in requests per visitor address, storing only keyed hashes.
  Without it there is no per-visitor-address limit; the per-email limits still apply.
- `media.private` (`cart`): lets `cart` send expiring links to private media files, for example a
  digital download. Without it those links are not sent.
- `access.identity` (`cart`): lets `cart` know who the signed-in visitor is. Without it the shop
  cannot tie a signed-in visitor to their orders. Today `members` does not share identity, so it
  changes nothing on this kit's pages.

## After applying

1. Tick the age check on the review screen if you have not. Then open Settings > Privacy &
   tracking > Age confirmation. Set the countries, the minimum age of each
   (the default is 18, and 21 for the United States), a date of birth or a yes/no question and how many
   days the visitor is remembered. The kit never switches the check on by itself: tick it on
   the review screen (`--age-confirm` on the command line) or turn it on here. You check the ages for the
   places you sell in.
2. Open Settings > General and fill in the Site address (the full address of your site, for example
   `https://www.example.com`). While it is empty, the booking, enquiry and gift card forms answer 503
   and say the address is missing.
3. Open Settings > Business. Pick the type (Winery, Brewery or Distillery) and fill in the opening
   hours, holiday hours, address and map. The Visit page and the footer read them from there.
4. Set up Stripe, test mode first, with a restricted key and a webhook for each of `table-booking`,
   `cart`, `members` and `event-tickets`. The plugins store the keys write-only. Check that Stripe
   allows alcohol in your country before you go live.
5. Pick one currency for the whole site. Open Appearance > Theme settings and set Currency symbol to
   match the currency of `cart` (it shows `£` before shop prices until you change it), then set the
   Currency of `cart` (default GBP) and of `table-booking` (default EUR) to the same code. Until you do,
   the pouring list and the tastings can show a different currency from the shop.
6. In `cart`: the delivery zones and the regions you are licensed to ship to, the pickup point, the
   tax mode, the case size steps and the card statement text.
7. In `members`: create your club tiers: the price per delivery, how often it bills (every month,
   every 3 months or every year), delivery or pickup, the perks text and the member code. Make the
   same code in Stripe, and for a code that needs a minimum amount, set that there too.
8. In `table-booking`: the tastings and tours (prices for tasters and non-drinkers), the slots, the
   tasting bar covers, the private spaces, the gift cards and the age statement text.
9. Add your events, your tasting list and your products with their specs (alcohol by volume,
   allergens) and photos. Create entries under Content > Products, Experience, Private space and
   Menu.
10. Edit the default text of every page, and write the legal pages: terms (sale, club and
   bookings), delivery and returns, and the privacy notice. Terms and Privacy ship as stubs: replace
   them before going live. Point `form-alerts` at the two forms,
   and choose the mail sender under Settings > Email.

## Known limits

- The Gift card page (`/gift-card`) belongs to two plugins. The cart block comes first, and the
  gift card notice of `table-booking` can show below it when the page is opened without a gift card
  link. The gift cards the kit sells are the `table-booking` ones (`/gift-cards`); the kit adds no cart
  gift card products, and the two systems keep separate balances.
- The poster and menu links of `table-booking` look for a page at `/menu`. This kit's menu page is
  `/pouring`, so until the plugin lets you set that path they use each menu's own address.

- Orders do not show on `/account` yet: that needs `members` to share identity. Until then the
  account page shows the club plan only.
- The Tastings and tours page and Home show experience cards only once you create entries under
  Content > Experience; until then Tastings and tours shows its intro text. Bar slots are booked through the Book a tasting link to `/reserve`. The
  cards show entries with a code and a price, and need `table-booking` 0.1.5 or newer.
- Join the club (`/subscribe`) shows a Monthly/Yearly choice from the intervals your tiers sell,
  even for a tier billed every 3 months. The kit cannot set this; it needs a change in `members`.

## Data kept

By `table-booking`, `cart`, `members`, `event-tickets` and the other plugins, in each plugin's own
database. Each plugin README lists what it keeps and for how long, and the plugin README wins over
anything here. In short:

- Card data: only at Stripe. The site never receives, stores or logs it.
- Orders: the contact data is anonymised after the number of years you set in `cart`
  (`retention_years`, 6 by default); amounts and dates stay for your accounts.
- Bookings, dietary notes, enquiries and gift cards: `table-booking` keeps each for its set period.
- Club members and their delivery address: the address comes from Stripe, never typed by the member,
  and `members` keeps it only for the delivery list.
- The age check keeps no date of birth: only a signed cookie that says the visitor is confirmed.
- Form entries: kept 365 days, with no IP address (set in the form).

## Updating an existing site

Update the plugins first, then apply the kit again. Pages and menus that already exist are kept as
they are: new pages are created, and new menu items go in by hand.

Release order: `members` 0.2.0 and `itadakimasu` 0.3.0 must be listed in the registry before this kit
is published.

## Apply

```
hatamoto kit apply winery --age-confirm                                        # fresh site
hatamoto kit apply winery --activate-theme --homepage --age-confirm            # existing site
```

Add `--dry-run` to print the steps and change nothing.

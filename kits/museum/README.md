# museum kit

Sets a site up for a small museum or gallery: exhibitions, timed-entry tickets, collection pages,
yearly membership, donations with Gift Aid and a shop. It uses the `event-tickets`,
`event-calendar`, `members`, `donations`, `cart`, `form-alerts` and `share-buttons` plugins, the
`omotenashi` theme (shared with the charity kit), seven content types, three forms, 29 pages and a
header and a footer menu. It needs a Hatamoto with the `kit.forms` feature (`sdk ^0.36`). Plugin
details: [event-tickets](../../plugins/event-tickets/README.md),
[event-calendar](../../plugins/event-calendar/README.md), [members](../../plugins/members/README.md),
[donations](../../plugins/donations/README.md), [cart](../../plugins/cart/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[share-buttons](../../plugins/share-buttons/README.md).

## What it creates

- The seven plugins, from the registry, and the `omotenashi` theme, made the active theme.
  - `event-tickets`: free and paid tickets, and times with places left on any entry.
  - `event-calendar`: the events list and calendar.
  - `members`: yearly membership, sign-in and the member account.
  - `donations`: gifts and Gift Aid through Stripe.
  - `cart`: the shop.
  - `form-alerts`: sends form answers to your team.
  - `share-buttons`: share links on pages.
- Seven content types:
  - Exhibitions (`exhibition`), addressed as `/exhibitions/<slug>`.
  - Collection objects (`object`), as `/collection/<slug>`.
  - Makers (`maker`), as `/collection/makers/<slug>`.
  - Appeals (`appeal`), as `/support/appeals/<slug>`.
  - Admission (`admission`), as `/<slug>`. It holds one entry, the Tickets page.
  - Products (`product`), as `/products/<slug>`.
  - Museum pages (`museum-page`), as `/{path}`. Hatamoto only lets a page have child pages when it
    has a kit content type, so Donate uses it. It gives `/donate/thanks` and `/donate/manage`.
- The lists of Exhibitions (`/exhibitions`), Collection (`/collection`) and Shop (`/shop`) are the
  lists of their content types. They are not pages.
- Three forms: School and group visits (on Learning), Venue hire and Volunteering. Each keeps its
  answers for 365 days and stores no IP address. None asks for a child's name.
- 29 pages: Home (a story hero, exhibitions, objects, products and a visit text), Visit (`/visit`),
  Tickets (`/tickets`), What's on (`/whats-on`), Learning (`/learning`), Support us (`/support`),
  Donate, Thank you and Manage my gift (`/donate`, `/donate/thanks`, `/donate/manage`), Membership
  (`/subscribe`), Sign in (`/signin`), Welcome (`/welcome`), Your account (`/account`), the shop
  pages Cart, Checkout, Order, Your orders, Gift card, Unsubscribe and Back in stock (`/cart`,
  `/checkout`, `/order`, `/orders`, `/gift-card`, `/unsubscribe`, `/alert`), Access (`/access`),
  Venue hire (`/hire`), Volunteer (`/volunteer`), About (`/about`), Contact (`/contact`), FAQ
  (`/faq`), Terms (`/terms`), Privacy (`/privacy`) and Accessibility statement
  (`/accessibility-statement`). The plain pages hold placeholder text you replace.
- Header menu: Visit, Exhibitions, What's on, Collection, Shop, Membership, Book tickets. Footer
  menu: Support us, Donate, Learning, Venue hire, Volunteer, Access, About, Contact, FAQ, Terms,
  Privacy, Accessibility statement. A location that already holds a menu is kept: add the items by
  hand.
- Home is the homepage. Comments stay off.

Not included: sample exhibitions, objects, makers, appeals or products, plugin settings, prices,
times, membership tiers, Stripe keys and legal text. Add your own in the editor and in each plugin's
settings.

The Tickets page is the single entry of the Admission type, at `/tickets`. A page of your own with
the slug `tickets` would be hidden by that entry, so keep the slug for the entry.

The kit accepts `members` 0.1.13 or a later 0.1 release: the first with yearly-only tiers and the
free sign-up switch. Only one plugin per site decides who reads members-only posts. Here it is
Members.

## What the owner ticks on the review screen

- Use Home as the homepage.
- Make `omotenashi` the active theme (a fresh site does this by itself).
- `event-calendar` declares `builder.island` (the interactive calendar views) and `http.fetch.any`
  (importing an iCal link or event feed from another host). The review screen marks both "Handle
  with care": they are your own ticks. Without `builder.island` the calendar shows its plain list.
- `event-tickets` declares `builder.island` (the booking widgets) and `client.key` (limits how many
  unpaid bookings one connection can hold; no address is stored). Both are your own ticks. Without
  them the plugin still works, with plain forms and a coarser cap.
- `cart` declares `access.identity`, a warning permission and a separate tick. It reads a
  signed-in member's id and verified email to list their orders and keep one Stripe customer per
  member. Without it the account page cannot list orders.
- Nothing in the kit grants any of these. Comments stay off: the kit does not use them.

With the CLI, grant them with `--grant` on the apply (fresh or existing site). See Apply below.

## Permissions

`grant: "all"` covers all seven plugins. Every permission the review screen marks "Handle with
care" stays a separate tick (above).

- `event-tickets`: `settings`, `db`, `entities.read`, `mail.send`, `http.fetch`, `builder.data`,
  and the web addresses `api.stripe.com`, `api-m.paypal.com` and `api-m.sandbox.paypal.com`.
- `event-calendar`: `entities.read`, `builder.data`, `settings`, `db`, `http.fetch` and `mail.send`,
  and the hosts of the feeds and map lookups its README lists.
- `members`: `db`, `kv`, `settings`, `mail.send`, `entities.read`, `terms.read`, `http.fetch`,
  `builder.data` and `log`, and the web addresses `api.stripe.com`, the mail providers you may
  choose (Postmark, Amazon SES, Mailgun) and the Amazon SNS hosts.
- `donations`: `settings`, `http.fetch`, `db`, `kv`, `mail.send`, `entities.read` and `log`. It
  sends visitors to checkout.stripe.com and billing.stripe.com.
- `cart`: `entities.read`, `terms.read`, `db`, `settings`, `log`, `http.fetch`, `mail.send`,
  `builder.data`, `media.read`, `media.private` and `access.read`, and the web addresses
  `api.stripe.com` and `checkout.stripe.com`.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses of
  the chat services you may choose.
- `share-buttons`: `settings`.

Each plugin's README says what every permission is for.

## After applying

## Data kept

## Updating an existing site

Update the plugins and the theme first (`omotenashi` 0.3 or a later 0.3 release), then apply the kit
again. Pages, forms, types and menus that already exist are kept as they are: only the missing ones
are added. That includes a form with the same slug, such as a `volunteer` form your site already
has. A second apply prints `already applied: nothing to change`.

## Apply

```
hatamoto kit apply museum --grant event-calendar:builder.island,event-calendar:http.fetch.any,event-tickets:builder.island,event-tickets:client.key,cart:access.identity
                                                            # fresh site
hatamoto kit apply museum --activate-theme --homepage \
  --grant event-calendar:builder.island,event-calendar:http.fetch.any,event-tickets:builder.island,event-tickets:client.key,cart:access.identity
                                                            # existing site
```

Add `--dry-run` to print the steps and change nothing. In the admin, the same is under Settings > Kits.

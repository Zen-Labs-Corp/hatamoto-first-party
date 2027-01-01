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

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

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
- Three forms: School and group visit enquiry (on Learning), Venue hire enquiry and Volunteer
  application. Each keeps its answers for 365 days and stores no IP address. None asks for a
  child's name.
- 29 pages: Home (a story hero, exhibitions, objects, products and a visit text), Visit (`/visit`),
  Tickets (`/tickets`), What's on (`/whats-on`), Learning (`/learning`), Support us (`/support`),
  Donate, Thank you and Manage my gift (`/donate`, `/donate/thanks`, `/donate/manage`), Membership
  (`/subscribe`), Sign in (`/signin`), Welcome (`/welcome`), Your account (`/account`), the shop
  pages Cart, Checkout, Order, Your orders, Gift card, Unsubscribe and Back in stock (`/cart`,
  `/checkout`, `/order`, `/orders`, `/gift-card`, `/unsubscribe`, `/alert`), Access (`/access`),
  Venue hire (`/hire`), Volunteer (`/volunteer`), About (`/about`), Contact (`/contact`), FAQ
  (`/faq`), Terms of sale (`/terms-of-sale`), Privacy (`/privacy`) and Accessibility statement
  (`/accessibility-statement`). The plain pages hold placeholder text you replace.
- Header menu: Visit, Exhibitions, What's on, Collection, Shop, Membership, Book tickets. Footer
  menu: Support us, Donate, Learning, Venue hire, Volunteer, Access, About, Contact, FAQ, Terms of sale,
  Privacy, Accessibility statement. A location that already holds a menu is kept: add the items by
  hand.
- Home is the homepage. Comments stay off.

Not included: sample exhibitions, objects, makers, appeals or products, plugin settings, prices,
times, membership tiers, Stripe keys and legal text. Add your own in the editor and in each plugin's
settings.

The Tickets page is the single entry of the Admission type, at `/tickets`. A page of your own with
the slug `tickets` would be hidden by that entry, so keep the slug for the entry.

No `/collections` or `/enrol` page is created: add one if you use cart collections or member courses.

The kit accepts `members` 0.1.13 up to 0.2.x: 0.1.13 is the first with yearly-only tiers and the
free sign-up switch. Only one plugin per site decides who reads members-only posts. Here it is
Members.

## What the owner ticks on the review screen

- Use Home as the homepage.
- Make `omotenashi` the active theme (a fresh site does this by itself).
- `event-calendar` declares `builder.island` (the interactive calendar views) and `http.fetch.any`
  (importing an iCal link or event feed from another host). The review screen marks both "Handle
  with care": they are your own ticks. Without `builder.island` the calendar shows its plain list.
- `members` declares `client.key` (limits sign-in requests per visitor address; only keyed hashes
  are kept). It is your own tick. Without it there is no per-visitor-address limit; the per-email
  limits still apply.
- `event-tickets` declares `builder.island` (the booking widgets) and `client.key` (limits how many
  unpaid bookings one connection can hold; no address is stored). Both are your own ticks. Without
  them the plugin still works, with plain forms and a coarser cap.
- `event-tickets` also declares `ui.allow:camera`, a separate tick. It lets the plugin's admin page
  use the camera to scan ticket QR codes at the desk. Without it, staff type the ticket code in.
- `cart` declares `access.identity`, a warning permission and a separate tick. It reads a
  signed-in member's id and verified email to list their orders and keep one Stripe customer per
  member. The `members` plugin does not share identity yet, so until it does the tick has no effect
  and the account page shows the member's plan only. Leave the cart's `stripe_customer` setting off.
- `cart` declares `media.private`, a warning permission and a separate tick. It lets the shop send
  expiring download links to files in private folders after payment.
- Nothing in the kit grants any of these. Comments stay off: the kit does not use them.

With the CLI, grant them with `--grant` on the apply (fresh or existing site). See Apply below.

## Permissions

`grant: "all"` covers all seven plugins, except what the review screen marks "Handle with care" and
the `ui.allow` permissions. Those stay a separate tick (above).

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
  `builder.data`, `media.read` and `access.read`, and the web addresses
  `api.stripe.com` and `checkout.stripe.com`. `access.identity` and `media.private` are your own
  ticks.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses of
  the chat services you may choose.
- `share-buttons`: `settings`.

Each plugin's README says what every permission is for.

## After applying

1. Open Settings > Business. Set the business type to Museum (if your Hatamoto lists it, otherwise
   leave the default), your address and opening hours, special hours for closures, and whether
   entry is free.
2. Set up Stripe, in test mode first. Use one Stripe account and add four webhook endpoints, one for
   each paying plugin. Paste each signing secret (`whsec_`) into that plugin's settings.
   - `https://<your site>/p/event-tickets/stripe/webhook`, with the events
     `checkout.session.completed`, `checkout.session.async_payment_succeeded`,
     `checkout.session.async_payment_failed` and `checkout.session.expired`.
   - `https://<your site>/p/members/hooks/stripe`, with the events `checkout.session.completed`,
     `customer.subscription.created`, `customer.subscription.updated`,
     `customer.subscription.deleted`, `invoice.paid`, `invoice.payment_failed`, `charge.refunded`
     and `checkout.session.expired`.
   - `https://<your site>/p/donations/stripe/webhook`, with the events
     `checkout.session.completed`, `checkout.session.async_payment_succeeded`,
     `checkout.session.async_payment_failed`, `invoice.paid`, `invoice.payment_failed`,
     `customer.subscription.updated`, `customer.subscription.deleted` and `charge.refunded`.
   - `https://<your site>/p/cart/stripe/webhook`, with the events `checkout.session.completed`,
     `checkout.session.async_payment_succeeded`, `checkout.session.async_payment_failed`,
     `checkout.session.expired` and `charge.refunded`.

   If an event list here differs from a plugin README, the plugin README wins.
3. Open event-tickets > Times and make the `tickets` entry of the Admission type bookable (Make an
   entry bookable, then Edit schedule). Set the times, the places per time, the ticket types with
   their prices and the closed dates. Add free types such as Member, Under 5 and Carer. Give the
   entry a meeting point, for example the entrance. Do the same for each ticketed exhibition, and add
   the Book a time widget to that exhibition's page in the page builder. The Tickets page has it already.
4. Open Members. Turn off free sign-up (`free_signup`) so the Membership page shows no Free card.
   Make tiers that have a yearly price only: the page then shows prices as "a year". Add the
   benefits. Write a members-only post that carries the shop promotion code you made in Stripe.
   Member entry is checked at the desk, with a membership card or a sign-in on a phone. A Member
   ticket is a free ticket: the plugin does not check membership when it is booked.
5. Open Donations. Add funds (for example Where most needed, Conservation and Learning), the preset
   amounts with what each buys, your charity number, and turn Gift Aid on or off.
6. Open Cart. Add products, stock and delivery zones, a pickup point named "Front desk", and turn
   on `allow_promotion_codes` if you use a promotion code.
7. The three forms exist already. Set the `form-alerts` recipients for them.
8. Set up the collection. Add the term kinds you need (for example type, period, place and theme).
   Import objects and makers from a CSV file with the column map below. Give every image a
   `rights` value.
9. Write the legal texts: terms for tickets and shop orders, the Privacy page (use the table under
   Data kept) and the Accessibility statement. The starter text of the statement says "Edit before
   publishing".
10. Open What's on and add the Event calendar list or calendar.
11. Set the Book tickets link of the theme (`book_url`, or the header button URL) to `/tickets`.

### CSV column map

Common collection-system export columns, and the object field each one goes to:

| Export column | Field |
|---|---|
| ObjectNumber | `object_number` |
| Title | entry name |
| Maker | `maker_text` |
| DateMade | `date_made` |
| Medium | `medium` |
| Dimensions | `dimensions` |
| CreditLine | `credit_line` |

Never import a storage location. The `location` field is the public gallery name only.

### Gift Aid

Gift Aid applies to gifts made through Donations only. Gift Aid on admission has its own rules: take
advice before you offer it.

### Image rights

Every object has a `rights` value: `public_domain`, `cc0`, `cc_by`, `cc_by_nc`, `in_copyright`,
`unknown` or `no_images`.

- The download link shows only for `public_domain`, `cc0` and `cc_by`.
- `no_images` shows no image at all.
- Works by living artists, or still in copyright, need the artist's or the estate's licence before
  you publish their images.
- A `content_note` puts the images behind a note that the visitor opens first.

## Data kept

Use this table for your Privacy page. Card data stays with Stripe: payments use hosted Checkout and
signed webhooks, and free tickets take no payment. The kit keeps no data about children beyond a
ticket count. School bookings are an enquiry.

| Who | Plugin | Kept |
|---|---|---|
| Ticket buyers | `event-tickets` | Names and emails are erased some months after the event (setting "Keep attendee details for (months)", default 24). Addresses on the unsubscribe list stay, so that nobody is mailed again. |
| Members | `members` | Lapsed or unsubscribed members with no activity are deleted after `retention_months` (default 24). Active members are kept for as long as they are members. |
| Donors | `donations` | 7 years by default, for the Gift Aid audit (you can choose 1 to 10 years). A Gift Aid declaration (first and last name, house, postcode and email in lower case) stays 6 years after it ends, even when the donor record is erased or `retention_years` is shorter. |
| Shop buyers | `cart` | Order contact data for 6 years (`retention_years`, default 6). |
| Enquiries (the three forms) | Hatamoto forms | 365 days. No IP address is kept, but each entry keeps the visitor's browser (user agent) and the address of the page it was sent from. |
| Outgoing mail | Hatamoto | The mail log keeps recipients for 90 days and message bodies for 30 days. A body can hold a link to manage or show a ticket. |

The group visit form has a free text field, "Access or learning needs", with a hint not to give names
of children or medical details. Say the same on your Privacy page, because people sometimes write
them anyway and the text is kept for 365 days.

Each form accepts 10 submissions per hour from one visitor, and each submission mails you. This
limits floods but does not stop them. Turn on the captcha in Forms for a site that gets spam.

The form fields do not yet set `autocomplete` hints for browsers (name, email, phone). That needs a
change in Hatamoto forms.

If a number here differs from a plugin README, the plugin README wins.

## Updating an existing site

Update the plugins and the theme first (`omotenashi` 0.3.1 or a later 0.3 release), then apply the kit
again. Pages, forms, types and menus that already exist are kept as they are: only the missing ones
are added. That includes a form with the same slug, such as a `volunteer` form your site already
has. A second apply prints `already applied: nothing to change`.

## Apply

```
hatamoto kit apply museum --grant event-calendar:builder.island,event-calendar:http.fetch.any,event-tickets:builder.island,event-tickets:client.key,members:client.key,event-tickets:ui.allow:camera,cart:access.identity,cart:media.private
                                                            # fresh site
hatamoto kit apply museum --activate-theme --homepage \
  --grant event-calendar:builder.island,event-calendar:http.fetch.any,event-tickets:builder.island,event-tickets:client.key,members:client.key,event-tickets:ui.allow:camera,cart:access.identity,cart:media.private
                                                            # existing site
```

Add `--dry-run` to print the steps and change nothing. In the admin, the same is under Settings > Kits.

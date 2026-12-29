# association kit

A site for an association, a trade body or a society: members pay dues by card or invoice, find
each other in a member directory, book events with tickets and read a library of resources that
only members can open. It installs six plugins and the `kazahana` theme (1.7 or newer), adds a
Resources content type, 15 pages (Resources is the type archive at `/resources`) and a header and
a footer menu. It needs a Hatamoto release with `content.access`, `media.access` and
`kit.page-doc` (SDK 0.36), and `members` 0.2 or newer. Plugin details:
[members](../../plugins/members/README.md),
[event-calendar](../../plugins/event-calendar/README.md),
[event-tickets](../../plugins/event-tickets/README.md),
[downloads](../../plugins/downloads/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[share-buttons](../../plugins/share-buttons/README.md).

## What it creates

| Plugin | What it does here |
|---|---|
| `members` (0.2 or newer) | membership types and dues, sign-in, the member account, the member directory, and the access gate for entries and files |
| `event-calendar` (0.9 line) | the events calendar |
| `event-tickets` (0.8 line) | free and paid tickets for events, with Stripe |
| `downloads` (0.1 line) | counted download links (`/p/downloads/f/<id>`) to files in the media library |
| `form-alerts` (0.1 line) | sends a form's submissions to Slack, Telegram, Chat or Teams |
| `share-buttons` (0.1 line) | share buttons on posts |

- Content type **Resources** (`resource`), addressed as `/resources/<slug>`, with its archive at
  `/resources`. Fields: Summary (required), File, Type (Guide, Template, Standard, Recording or
  Briefing) and Year.
- 15 pages, each with short placeholder text you replace:
  - **Home**: the homepage, with a hero, the latest three news posts and a call to join.
  - **Membership**, **Sign in**, **Welcome**, **Account** and **Find a member**: one per path the
    `members` plugin serves (`/subscribe`, `/signin`, `/welcome`, `/account`, `/directory`). Each
    holds the section the plugin fills, with a short intro above it.
  - **Events**: the `event-calendar` calendar in list view.
  - **News**: every post, newest first.
  - **About**, **Board and committees**, **Governance**, **Partners**, **Contact**, **Privacy** and
    **Membership terms**.
- There is no page called Resources: the Resources archive serves `/resources`, and the menu links
  to it.
- Header menu: Membership, Find a member, Events, Resources, News, About, Sign in. Footer menu:
  Contact, Partners, Governance, Privacy, Membership terms. A location that already holds a menu is
  kept: add the items by hand.
- The `kazahana` theme as the active theme, and Home as the homepage.

Not included: sample content, a contact form, plugin settings, membership types or prices, legal
texts, or colour settings. Comments stay off.

## What the owner ticks on the review screen

- Use **Home** as the homepage.
- Make `kazahana` the active theme (a fresh site does this by itself).
- `event-calendar` declares `builder.island` (the interactive calendar views) and `http.fetch.any`
  (importing an iCal link or event feed from another host). The review screen marks both "Handle
  with care": they are your own ticks. Without `builder.island` the calendar shows its plain list.
- `members` declares `client.key` (limits sign-in requests per visitor address; only keyed hashes
  are kept). It is your own tick. Without it there is no per-visitor-address limit; the per-email
  limits still apply.
- `event-tickets` declares `builder.island` (the booking widgets) and `client.key` (limits how
  many unpaid bookings one connection can hold; no address is stored). Both are your own ticks.
  Without them the plugin still works, with plain forms and a coarser cap.

With the CLI, grant them with `--grant` on the apply (fresh or existing site):

```
hatamoto kit apply association --grant event-calendar:builder.island,event-calendar:http.fetch.any,event-tickets:builder.island,event-tickets:client.key,members:client.key --activate-theme --homepage
```

## Permissions

`grant: "all"` covers all six plugins. Every permission marked "Handle with care" stays a separate
tick (above).

- `members`: `db`, `kv`, `settings`, `mail.send`, `entities.read`, `terms.read`, `http.fetch`,
  `builder.data` and `log`, to run dues, sign-in, the directory and mail, and the web addresses of
  Stripe and the mail providers. It is also the access provider: it decides who may open an entry
  or a file set to Members.
- `event-calendar`: `entities.read`, `builder.data`, `settings`, `db`, `http.fetch` and
  `mail.send`, and `builder.island` and `http.fetch.any` as above.
- `event-tickets`: `settings`, `db`, `entities.read`, `mail.send`, `http.fetch` and `builder.data`,
  and `builder.island` and `client.key` as above, and the web addresses of Stripe and PayPal.
- `downloads`: `media.read`, `db`, `builder.data` and `settings`.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses of
  Slack, Telegram, Chat and Teams.
- `share-buttons`: `settings`.

## After applying

About 20 minutes. Nothing is charged until your Stripe keys are in. Tick items off as you go.

- [ ] Stripe: create a restricted key and a webhook endpoint for `members`, and put the key and the
  webhook signing secret in the `members` settings (see its README, § Stripe setup).
- [ ] Stripe: turn on Invoicing and bank transfer, so a member can pay dues by invoice.
- [ ] Tax: `members` does not add tax to dues (its Stripe Tax setting covers course sales only), and
  turning on Stripe Tax does not change that. If your dues are taxable, set the tax in your
  Stripe prices (tax-inclusive) or tax rates yourself.
- [ ] Stripe: set up the customer portal, so members can update their card and see invoices.
- [ ] `members`: create the membership types (tiers) with their yearly prices, and allow invoices
  where you want them.
- [ ] `members`: turn **Offer the free plan** (`free_signup`) off, so joining is paid.
- [ ] `members`: set the days to pay an invoice (`invoice_days_until_due`) and whether access
  starts with the first invoice (`invoice_first_access`).
- [ ] `members`: set the renewal reminder days (`renewal_reminder_days`).
- [ ] `members`: turn the member directory on (`directory_enabled`) and choose `directory_mode`,
  the fields and their visibility (`directory_fields`, at most two filter fields), listing
  approval (`directory_approval`) and the consent wording (`directory_consent_text`).
- [ ] `members`: set the sender name and email (`sender_name`, `sender_email`) and the postal
  address (`postal_address`) that mail carries.
- [ ] `event-tickets`: put your Stripe key and webhook signing secret in its settings.
- [ ] Write the Membership terms, the Privacy notice (paste the directory consent wording into it),
  and the Board and Governance texts.
- [ ] Add your partner logos on Partners.
- [ ] Contact form: the kit ships none. Add one under Forms, place it on Contact, and route it to
  Slack, Telegram, Chat or Teams with `form-alerts`.
- [ ] Gate resources at **Members**: set the access level of each resource entry to Members, and
  the media access level of its file as well (see below).
- [ ] Topics: use tags, or add a Topics taxonomy under Settings > Entity models > Taxonomies. A kit
  cannot create one.
- [ ] Optional: set the Calendar event URL pattern to `/events/{slug}`. The kit cannot set it,
  because `event-calendar` owns that type.
- [ ] Choose the **institutional** colour preset in Settings > Theme. The kit sets no theme
  settings.
- [ ] Member price for an event: print a coupon code on a members-only page, and create the coupon
  in `event-tickets`.

## Members-only resources and files

The file's media access level (set it to Members) is what keeps a file to members. Set it first.
The entry's access level only hides the body text: the summary, type, year and file link stay
public. Links made with `downloads` (`/p/downloads/f/<id>`) redirect to the media file and follow
its access level. A member's profile is at `/directory?member=<slug>`.

## Privacy and competition law

- Members-only resources are not a place to exchange prices, fees, wages or other commercially
  sensitive information. The Membership terms starter text says so; keep that line and tell
  whoever uploads.
- The directory consent wording (`directory_consent_text`) belongs in your privacy notice too.
- Card and bank data stay with Stripe. The site stores neither.

## Data kept

- `members` keeps members, their plan, invoices, directory listings and consents until a member is
  erased; see its README (§ Data kept).
- `event-tickets` keeps orders and attendees for the time set in its settings; see its README.
- The other plugins keep only their settings and what you upload.

If a number here differs from a plugin README, the plugin README wins.

## Updating an existing site

This is the first version. Applying the kit again keeps the pages and menus that exist and adds
only what is missing; new menu items go in by hand.

## Apply

```
hatamoto kit apply association --grant event-calendar:builder.island,event-calendar:http.fetch.any,event-tickets:builder.island,event-tickets:client.key,members:client.key    # fresh site
hatamoto kit apply association --activate-theme --homepage --grant event-calendar:builder.island,event-calendar:http.fetch.any,event-tickets:builder.island,event-tickets:client.key,members:client.key    # existing site
```

Add `--dry-run` to print the steps and change nothing.

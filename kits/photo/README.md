# photo kit

Sets a site up for a wedding, portrait or commercial photographer: a portfolio, packages, enquiry
and quote forms, a call booking page and private client galleries. It installs `client-gallery`,
`appointments`, `payment-links`, `reviews`, `social-feeds`, `form-alerts` and `subscriber-sync`, the
`koi-no-yokan` theme, three content types, four forms, 17 pages and a header and a footer menu. It
needs a Hatamoto with `plugin.entity-write`, `media.private` and `kit.forms` (core v1.5.6 or newer,
`sdk ^0.32`) and `koi-no-yokan` 0.1 or newer.
Plugin details: [client-gallery](../../plugins/client-gallery/README.md),
[appointments](../../plugins/appointments/README.md),
[payment-links](../../plugins/payment-links/README.md),
[reviews](../../plugins/reviews/README.md),
[social-feeds](../../plugins/social-feeds/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

## What it creates

- Content type **Work** (`project`), addressed as `/work/<slug>`. Each story has a category
  (Weddings, Portraits or Commercial), a date, a place, a story text, public pictures, credits and
  two owner-only consent fields that no page shows.
- Content type **Packages** (`package`), addressed as `/investment/<slug>`: what the package is
  for, a from price, hours and what it includes.
- Content type **Galleries** (`gallery`), addressed as `/g/<slug>`. The `client-gallery` plugin
  makes these entries. They are never indexed and have no list page.
- Comments stay hidden on all three types.
- Four forms: **Check my date** (enquiry), **Quote request**, **Contact** and **Newsletter**.
  Answers are kept 365 days and no IP address is stored. The enquiry and quote forms send people to
  `/thank-you`; the other two show a message.
- 17 pages: Home, Work, Weddings, Portraits, Commercial, Investment, Process, About, Reviews,
  Journal, Enquire, Thank you, Licensing, FAQ, Privacy, Terms and Galleries (where a client finds
  their gallery). Work and Investment are pages that list the entries: they replace the plain list
  at those addresses. Delete either page to get the theme's own list.
- Header menu (7 items): Work, Weddings, Portraits, Commercial, Investment, About, Enquire. Footer
  menu (8 items): Journal, Reviews, FAQ, Client galleries, Licensing, Terms, Privacy, Contact. A
  location that already holds a menu is kept: add the items by hand.
- Home is the homepage.
- The seven plugins and the `koi-no-yokan` theme, from the registry.

`payment-links`, `social-feeds`, `form-alerts` and `subscriber-sync` are installed but sit on no
page. `appointments` sits on the Thank you page and shows nothing until you set the booking link.

Not included: sample work, packages, galleries, prices or photos. The pages hold blanks in
`[brackets]` and the line "Replace this text with your own."

## Before you apply

- [ ] The theme `koi-no-yokan` is available on your site (a fresh site gets it from the registry).
- [ ] I will set my own terms and privacy text: the starter text is blanks, not legal advice.

## What the owner ticks on the review screen

- `client-gallery`: `media.private` ("keep private photos"), `entities.write.own`, `client.key`
  and `site.scripts`. `site.scripts` is optional: it adds the lightbox, keys and hearts without a
  page reload. Without it the galleries still work.
- `appointments`: `site.scripts`, for the booking widget on the Thank you page.
- Make `koi-no-yokan` the active theme (a fresh site does this by itself).
- Use **Home** as the homepage.

On the command line:

```
hatamoto kit apply photo --grant client-gallery:media.private,client-gallery:entities.write.own,client-gallery:client.key,client-gallery:site.scripts,appointments:site.scripts --activate-theme --homepage
```

## Permissions

`grant: "all"` covers `appointments`, `payment-links`, `reviews`, `social-feeds`, `form-alerts` and
`subscriber-sync`. `client-gallery` gets only `db`, `settings`, `mail.send` and `media.read`. Every
permission the review screen marks "Handle with care" stays a separate tick, as listed above. See
each plugin README for what it asks for.

## After applying

- [ ] Business profile: type, area served, prices from.
- [ ] Portfolio photos with alt text, and consent on file for each story.
- [ ] Package prices.
- [ ] The enquiry form's questions and budget bands.
- [ ] A `form-alerts` channel for new enquiries.
- [ ] The studio CRM inbound webhook (Settings > Webhooks).
- [ ] Your Cal or Calendly link in `appointments`.
- [ ] Stripe payment links for retainers (`payment-links`).
- [ ] The Google review source for `reviews`.
- [ ] Instagram for `social-feeds`.
- [ ] The mail sender: galleries email your clients.
- [ ] `MEDIA_MAX_SIZE_MB` raised to about 40, and object storage advised (a year of weddings is
  100-300 GB). See Storage below.
- [ ] Gallery defaults: access, PIN, closing period, pick limit and retention.
- [ ] Terms text for the gallery licence (have a lawyer check it).
- [ ] Privacy notice lines for galleries.
- [ ] Notifications for the four forms go to the site admin email: change it in Forms if you want
  another address.
- [ ] The Contact link in the footer points to `/enquire#contact`. Until the theme draws the
  anchor it opens the top of Enquire; the contact form is the last block on that page.

Upload each gallery into a private folder, one folder per set.

### Storage

Set `MEDIA_MAX_SIZE_MB` to about 40 so full-size pictures upload. A year of weddings is 100-300 GB:
use object storage rather than the server disk.

## Data kept

The four forms keep answers 365 days and no IP address. Gallery data is kept by `client-gallery`:
see [its README](../../plugins/client-gallery/README.md) (Data kept). `reviews`, `appointments`,
`form-alerts` and `subscriber-sync` keep what their own READMEs list. If a number here differs from
a plugin README, the plugin README wins.

## Updating an existing site

A kit only adds. Types, pages, forms and menus that already exist are kept as they are: new ones
are created and new menu items go in by hand. The gallery type gets only the settings it lacks.
Update the plugins first, then apply the kit again. Applying again with nothing new prints
`already applied: nothing to change`.

## Apply

```
hatamoto kit apply photo                                # fresh site
hatamoto kit apply photo --activate-theme --homepage    # existing site
```

Add `--dry-run` to print the steps and change nothing. On a site that already has a page at
`/galleries`, apply keeps that page and the plugin adds its find form to it.

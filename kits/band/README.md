# band kit

Sets a site up for a band or solo artist: releases with players and listen links, tour dates with
ticket status, videos, a press kit, merch links, a booking form and your own mailing list. It
installs `event-calendar`, `members`, `payment-links`, `social-feeds`, `downloads`, `share-buttons`
and `popups`, the `koi-no-yokan` theme, two content types, one form, 16 pages and a header and a
footer menu. It needs a Hatamoto with `kit.forms` (core v1.5.5 or newer, `sdk ^0.33`) and
`koi-no-yokan` 0.2 or newer, the version with the band layouts.
Plugin details: [event-calendar](../../plugins/event-calendar/README.md),
[members](../../plugins/members/README.md),
[payment-links](../../plugins/payment-links/README.md),
[social-feeds](../../plugins/social-feeds/README.md),
[downloads](../../plugins/downloads/README.md),
[share-buttons](../../plugins/share-buttons/README.md),
[popups](../../plugins/popups/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

## What it creates

- Content type Releases (`release`), addressed as `/music/<slug>`: cover, album, EP or single,
  release date, listen links, a buy link, a pre-save link, a player address and the track list
  with lyrics and credits. The Music page lists them.
- Content type Videos (`video`), addressed as `/videos/<slug>`: a YouTube or Vimeo address, a date,
  a thumbnail and the release it belongs to. The Videos page lists them.
- Comments stay hidden on both types.
- One form, Booking enquiry, with nine fields: name, email, date, city, venue, capacity, offer,
  message and consent. Answers are kept 365 days and no IP address is stored. Notifications go to
  the site admin email.
- 16 pages: Home, Music, Tour, Videos, Store, Press kit, About, Links, Contact, Subscribe, Sign in,
  Welcome, Account, Privacy, Terms and Email policy. Contact holds the booking form.
- Header menu (6 items): Music, Tour, Videos, Store, About, Join. Footer menu (7 items): Press
  kit, Book the band, Links, Tour calendar, Account, Privacy, Terms. A location that already holds
  a menu is kept: add the items by hand.
- Home is the homepage.
- The seven plugins and the `koi-no-yokan` theme, from the registry.

`payment-links`, `social-feeds`, `downloads`, `share-buttons` and `popups` are installed but sit on no
page. The page editor has no fields for a payment button, so Store has none: add `payment-links`
buttons in a template, as its README describes.

Not included: sample releases, videos, shows, photos or links. The pages hold placeholders in
`[brackets]` or empty lists for you to fill. The Links page starts with two buttons, Listen to the
latest release (to Music) and Store; point them at your newest release and your shop in the page
editor. The Press kit starts with a placeholder bio, one contact row and a hint where to add photos.

## Before you apply

- [ ] The theme `koi-no-yokan` is available on your site at version 0.2 or newer.
- [ ] I will set my own privacy and terms text: the starter text is blanks, not legal advice.

## What the owner ticks on the review screen

- `members`: `client.key`, which limits sign-in requests per visitor address and keeps keyed hashes only. Without it there is no per-visitor-address limit; the per-email limits still apply.
- `event-calendar`: `builder.island` (the interactive calendar and map views) and
  `http.fetch.any` (importing a tour-date feed or iCal link from another host).
- `popups`: `site.scripts`, for the pop-up script.
- Make `koi-no-yokan` the active theme (a fresh site does this by itself).
- Use Home as the homepage.

On the command line:

```
hatamoto kit apply band --grant event-calendar:builder.island,event-calendar:http.fetch.any,members:client.key,popups:site.scripts --activate-theme --homepage
```

## Permissions

`grant: "all"` covers all seven plugins, bar the four permissions listed above, which stay
separate ticks. In short:

- `event-calendar`: `entities.read`, `builder.data`, `settings`, `db` and `http.fetch` to keep and
  show tour dates; `mail.send` for public submissions; `builder.island` and `http.fetch.any` as
  above.
- `members`: `db`, `kv`, `settings`, `mail.send`, `entities.read`, `terms.read`, `http.fetch`,
  `builder.data` and `log`, to run the mailing list and sign-in.
- `payment-links`: `settings`, `http.fetch`, `db`, `mail.send` and `log`, for Stripe Payment Links.
- `social-feeds`: `settings`, `http.fetch`, `db`, `kv`, `builder.data` and `log`, to read your
  YouTube channel.
- `downloads`: `media.read`, `db`, `builder.data` and `settings`, for rider and stage plot files.
- `share-buttons`: `settings`.
- `popups`: `settings` and `site.scripts` as above.

See each plugin README for the details.

## After applying

- [ ] Band name, logo and a short bio.
- [ ] Links and Press kit: replace the placeholders.
- [ ] Settings > SEO: Kind of organisation set to Music group, and your social profiles.
- [ ] Settings > Embeds: turn on Apple Music and Bandcamp.
- [ ] Appearance > Colour mode set to Dark. This is the band default, and a kit cannot set it.
- [ ] Content types > Calendar event > URL pattern set to `/events/{slug}`. The kit does not set
  it, because `event-calendar` creates that type itself.
- [ ] Members: the mail sender and your postal address.
- [ ] `event-calendar` settings: event type Music event, performer name and type, and the
  tour-date service profile name and key (the key is stored sealed), or an iCal link.
- [ ] Forms > Booking enquiry: change the notification address if you want another one.
- [ ] Stripe Payment Links and a restricted key for `payment-links`; the YouTube channel id and
  key for `social-feeds`.
- [ ] The store address in the header menu, press photos with credits, and rider and stage plot
  PDFs.
- [ ] Privacy page: name the player services you embed (YouTube, Vimeo, Spotify, Apple Music,
  Bandcamp, SoundCloud). The starter text already lists them.
- [ ] Subscribe shows a plan card named Free. Paid plans appear only if you add tiers in Members;
  without Stripe the card says payments are not set up yet.
- [ ] The Book the band link in the footer points to `/contact#booking`. Until the theme draws the
  anchor it opens the top of Contact.

## Data kept

The mailing list is double opt-in, and each sign-up records its consent. A member is kept until
they unsubscribe, and inactive unsubscribed members are deleted after 24 months by the `members`
setting. The Booking enquiry form keeps answers 365 days and no IP address. No card data is kept
here: Stripe Payment Links and ticket sellers are off-site. `event-calendar`, `social-feeds`,
`downloads` and `popups` keep what their own READMEs list. If a number here differs from a plugin
README, the plugin README wins.

## Updating an existing site

A kit only adds. Types, pages, forms and menus that already exist are kept as they are: new ones
are created and new menu items go in by hand. Update the plugins first, then apply the kit again.
Applying again with nothing new prints `already applied: nothing to change`, and the kit never
overwrites what you edited.

To send the mailing list to an outside mail service, install `subscriber-sync` yourself. The kit
does not include it.

## Apply

```
hatamoto kit apply band                                # fresh site
hatamoto kit apply band --activate-theme --homepage    # existing site
```

Add `--dry-run` to print the steps and change nothing.

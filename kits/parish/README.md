# parish kit

Sets a site up for a place of worship: a church, mosque, synagogue or temple. It has service times,
sermons with a podcast feed, events, groups, notices, a visit form and giving through Stripe. It uses
the `donations`, `event-calendar`, `event-tickets`, `members`, `subscriber-sync`, `popups` and
`share-buttons` plugins, the `omotenashi` theme, five content types, six forms, 28 pages and a header and
a footer menu. It needs a Hatamoto with the `kit.forms` and `forms.prefill` features (`sdk ^0.36`).
Plugin details: [donations](../../plugins/donations/README.md),
[event-calendar](../../plugins/event-calendar/README.md),
[event-tickets](../../plugins/event-tickets/README.md), [members](../../plugins/members/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md), [popups](../../plugins/popups/README.md),
[share-buttons](../../plugins/share-buttons/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

## What it creates

- Content types Sermons (`sermon`), addressed as `/sermons/<slug>`, Sermon series (`sermon-series`), as
  `/series/<slug>`, Groups (`group`), as `/groups/<slug>` and Notices (`notice`), as `/notices/<slug>`.
- A fifth content type, Nested pages (`nested-page`), addressed as `/{path}`. Hatamoto only lets a page
  have child pages when it has a kit content type, so About, Life events and Give use it. The review
  screen therefore lists five content types.
- The event list comes from `event-calendar`, at `/events` (a page of this kit). Events are the plugin's
  own type: the kit adds no event content type.
- Six forms: Visit, Join a group, Enquiry, Prayer request, Contact and Newsletter. No form stores an IP
  address in its stored answers (see Data kept).
- 28 pages: Home (the front page), Visit, Times, Events, Live, Prayer, Ways to give, Contact, Newsletter,
  Privacy, Safeguarding, Accessibility, About, People, Beliefs, Life events, Baptism, Weddings, Funerals,
  Confirmation, Membership, Give, Thank you and Manage your giving (the last three are filled by
  `donations`), plus four `members` pages: Subscribe, Sign in, Welcome and Account. Those four are not
  linked from the menus, and once member sign-in is off they redirect to the home page. The plain pages
  hold placeholder text you replace.
- Header menu (6 items): Visit, Times, Sermons, Events, Groups, Give. Footer menu (10 items): Live, Life
  events, Notices, Prayer, About, Contact, Newsletter, Safeguarding, Privacy, Accessibility. A location
  that already holds a menu is kept: add the items by hand.
- Home is the front page and comments are off.
- The seven plugins and the `omotenashi` theme (0.3.2 or a later 0.3 release), from the registry.

Not included: sample sermons, groups, notices or events, photos, plugin settings and legal text. A kit
cannot set plugin settings, so the steps below are yours. Add your own content in the editor.

## What the owner ticks on the review screen

- Use Home as the homepage.
- Make `omotenashi` the active theme (a fresh site does this by itself).
- Four plugins declare permissions the review screen marks "Handle with care". Each is your own tick (see
  Permissions).
- Comments stay off: the kit does not use them.

## Permissions

`grant: "all"` covers all seven plugins. Every permission the review screen marks "Handle with care"
stays a separate tick:

- `builder.island` and `http.fetch.any` (`event-calendar`): the interactive calendar widgets and the map, and
  Import now from any host. The kit's Times and Events lists work without either.
- `builder.island` and `client.key` (`event-tickets`): `builder.island` runs the booking form and seat picker on
  an event page, so sales need it. `client.key` caps unpaid holds per visitor and network, storing only
  keyed hashes; without it site-wide caps apply and tickets still sell.
- `client.key` (`members`): limits sign-in requests per visitor address, storing only keyed hashes.
  Without it there is no per-visitor-address limit; the per-email limits still apply.
- `site.scripts` (`popups`): shows the notice bar and pop-ups. Without the tick there are none and
  nothing else breaks.

The other permissions are not marked: `donations` uses `settings`, `http.fetch`, `db`, `kv`,
`mail.send`, `entities.read` and `log` (it sends visitors to checkout.stripe.com and billing.stripe.com);
`members` uses `db`, `kv`, `settings`, `mail.send`, `entities.read`, `terms.read`, `http.fetch`,
`builder.data`, `log`, `media.read` and `data.seal`; `subscriber-sync` uses `forms.read`, `settings`,
`http.fetch`, `db`, `log` and `events.personal`; `share-buttons` uses `settings`.

On the command line this is
`--grant event-calendar:builder.island,event-calendar:http.fetch.any,event-tickets:builder.island,event-tickets:client.key,members:client.key,popups:site.scripts`.

## After applying

1. Set `PUBLIC_BASE_URL` (your site's public address, for example `https://example.org`) in the compose
   file or the environment. Without it the page cache stays off and busy pages such as Times and Events
   render slowly; the stored site address is not used for this.
2. In `members` settings, turn "Member sign-in and accounts" off. This site uses `members` only for the
   sermon podcast feed; with sign-in off the Subscribe, Sign in, Welcome and Account pages redirect to the
   home page.
3. In `members`, open the Podcast tab. Set `content_type` to `sermon` and `author_field` to `speaker`, add
   the artwork, the category and the owner email, then submit the feed to the podcast directories. Clear
   the funding link, or point it to `/give`: it defaults to `/subscribe`, which redirects to the home page
   while sign-in is off.
4. In the Donations settings, add your Stripe secret or restricted key (test keys first) and, in Stripe,
   the webhook `https://<your site>/p/donations/stripe/webhook` with its signing secret (`whsec_`). Set
   `frequencies` with weekly on, so a weekly offering is possible.
5. Create your funds in the Donations settings. A fund is linked as `/donate?for=fund:<fund-slug>`.
6. In the UK, turn Gift Aid on and check the declaration wording against HMRC guidance.
7. Add each service as a weekly event in `event-calendar`, in the category `services`, tagged with its
   language. The Times page reads them. Do not create a category named Events: categories are addressed as
   `/{slug}`, so it would take over the `/events` page.
8. Set the theme's header button label to "Give".
9. Set the form notification address. Kit forms send to the site's admin email.
10. Choose the mail service under Settings > Email. Prayer requests are sent by email; the email log
   keeps no body for form mails.
11. Set the business type (Place of worship, Church, Mosque and so on) and the address in the site settings.
12. On the Live page, set the Watch live block's video address (`video_url`) to your stream.
13. Set the `subscriber-sync` provider for the Newsletter form.
14. Write the Privacy, Safeguarding and Accessibility texts and replace the placeholder text.
15. Add your first sermon, group and notice in the editor (Content).

If your site already has a page at `/about`, rename or move it before applying, so the kit's About page
can be created.

## Data kept

Faith and belief data is special category data. The forms ask for no more than they need.

- No form stores an IP address in its stored answers. The web server access log still keeps the IP address
  and user agent of every request, including form posts; set the log's retention (or address truncation, if
  your Hatamoto offers it) to match your privacy text.
- Retention of stored answers: Visit 90 days, Join a group 180 days, Enquiry 365 days, Contact 365 days,
  Newsletter 90 days. Consent is the basis for Visit, Join a group, Enquiry and Contact.
- Prayer requests are emailed to the office and are not kept in the site's form records. If mail cannot be
  sent, the request is held for at most 30 days. The email log records that the message was sent but not its
  body (form mails never keep one).
- Groups show an area, never a home address.
- With sign-in off, the `members` podcast feed sets no cookie.
- `donations` anonymises gifts after 7 years by default (you can choose 1 to 10 years) and keeps Gift Aid
  declarations while they are in force plus 6 years. `event-tickets`, `event-calendar`, `members`, `subscriber-sync`, `popups` and
  `share-buttons` keep what their own READMEs list. If a number here differs from a plugin README, the
  plugin README wins.

## Updating an existing site

Update the plugins and the theme first, then apply the kit again. Pages, forms, types and menus that
already exist are kept as they are: only the missing ones are added. That includes a form with the same
slug, such as a `contact` form your site already has. A second apply prints
`already applied: nothing to change`.

## Apply

```
hatamoto kit apply parish --grant event-calendar:builder.island,event-calendar:http.fetch.any,event-tickets:builder.island,event-tickets:client.key,members:client.key,popups:site.scripts    # fresh site
hatamoto kit apply parish --activate-theme --homepage --grant event-calendar:builder.island,event-calendar:http.fetch.any,event-tickets:builder.island,event-tickets:client.key,members:client.key,popups:site.scripts    # existing site
```

Add `--dry-run` to print the steps and change nothing. In the admin, the same is under Settings > Kits.

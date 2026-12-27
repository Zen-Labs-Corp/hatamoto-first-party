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

## What it creates

- Content types Sermons (`sermon`), addressed as `/sermons/<slug>`, Sermon series (`sermon-series`), as
  `/series/<slug>`, Groups (`group`), as `/groups/<slug>` and Notices (`notice`), as `/notices/<slug>`.
- A fifth content type, Nested pages (`nested-page`), addressed as `/{path}`. Hatamoto only lets a page
  have child pages when it has a kit content type, so About, Life events and Give use it. The review
  screen therefore lists five content types.
- The event list comes from `event-calendar`, at `/events` (a page of this kit). Events are the plugin's
  own type: the kit adds no event content type.
- Six forms: Visit, Join a group, Enquiry, Prayer request, Contact and Newsletter. No form stores an IP
  address (see Data kept).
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
- Three plugins declare permissions the review screen marks "Handle with care". Each is your own tick (see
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
- `site.scripts` (`popups`): shows the notice bar and pop-ups. Without the tick there are none and
  nothing else breaks.

The other permissions are not marked: `donations` uses `settings`, `http.fetch`, `db`, `kv`,
`mail.send`, `entities.read` and `log` (it sends visitors to checkout.stripe.com and billing.stripe.com);
`members` uses `db`, `kv`, `settings`, `mail.send`, `entities.read`, `terms.read`, `http.fetch`,
`builder.data`, `log`, `media.read` and `data.seal`; `subscriber-sync` uses `forms.read`, `settings`,
`http.fetch`, `db`, `log` and `events.personal`; `share-buttons` uses `settings`.

On the command line this is
`--grant event-calendar:builder.island,event-calendar:http.fetch.any,event-tickets:builder.island,event-tickets:client.key,popups:site.scripts`.

## After applying

1. In `members` settings, turn "Member sign-in and accounts" off. This site uses `members` only for the
   sermon podcast feed; with sign-in off the Subscribe, Sign in, Welcome and Account pages redirect to the
   home page.
2. In `members`, open the Podcast tab. Set `content_type` to `sermon` and `author_field` to `speaker`, add
   the artwork, the category and the owner email, then submit the feed to the podcast directories.
3. In the Donations settings, add your Stripe secret or restricted key (test keys first) and, in Stripe,
   the webhook `https://<your site>/p/donations/stripe/webhook` with its signing secret (`whsec_`). Set
   `frequencies` with weekly on, so a weekly offering is possible.
4. Create your funds in the Donations settings. A fund is linked as `/donate?for=fund:<fund-slug>`.
5. In the UK, turn Gift Aid on and check the declaration wording against HMRC guidance.
6. Add each service as a weekly event in `event-calendar`, in the category `services`, tagged with its
   language. The Times page reads them.
7. Set the theme's header button label to "Give".
8. Set the form notification address. Kit forms send to the site's admin email.
9. Choose the mail service under Settings > Email, and set the email log's body retention short: prayer
   requests are sent by email.
10. Set the business type (Place of worship, Church, Mosque and so on) and the address in the site settings.
11. On the Live page, set the Watch live block's video address (`video_url`) to your stream.
12. Set the `subscriber-sync` provider for the Newsletter form.
13. Write the Privacy, Safeguarding and Accessibility texts and replace the placeholder text.
14. Add your first sermon, group and notice in the editor (Content).

If your site already has a page at `/about`, rename or move it before applying, so the kit's About page
can be created.

## Data kept

Faith and belief data is special category data. The forms ask for no more than they need.

- No form stores an IP address.
- Retention of stored answers: Visit 90 days, Join a group 180 days, Enquiry 365 days, Contact 365 days,
  Newsletter 90 days. Consent is the basis for Visit, Join a group, Enquiry and Contact.
- Prayer requests are emailed to the office and are not kept in the site's form records. If mail cannot be
  sent, the request is held for at most 30 days. The email log keeps the body for its own retention, so
  keep that short.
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
hatamoto kit apply parish --grant event-calendar:builder.island,event-calendar:http.fetch.any,event-tickets:builder.island,event-tickets:client.key,popups:site.scripts    # fresh site
hatamoto kit apply parish --activate-theme --homepage --grant event-calendar:builder.island,event-calendar:http.fetch.any,event-tickets:builder.island,event-tickets:client.key,popups:site.scripts    # existing site
```

Add `--dry-run` to print the steps and change nothing. In the admin, the same is under Settings > Kits.

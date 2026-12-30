# conference kit

Sets a site up for a conference or meetup: an agenda that visitors can star, speakers, a call for proposals,
tickets and sponsors. It installs `agenda`, `event-calendar`, `event-tickets`, `downloads`, `form-alerts`,
`subscriber-sync` and `share-buttons`, the `kyouka-suigetsu` theme (the 0.2 line, with conference layouts),
three content types, 17 pages and a header and a footer menu. It needs a Hatamoto with `sdk ^0.36`; an older
Hatamoto refuses the kit.
Plugin details: [agenda](../../plugins/agenda/README.md),
[event-calendar](../../plugins/event-calendar/README.md),
[event-tickets](../../plugins/event-tickets/README.md),
[downloads](../../plugins/downloads/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md),
[share-buttons](../../plugins/share-buttons/README.md).

## What it creates

- Content type Sessions (`session`), addressed as `/sessions/<slug>`, with the list at `/sessions`.
- Content type Speakers (`speaker`), addressed as `/speakers/<slug>`, with the list at `/speakers` (a photo wall).
- Content type Sponsors (`sponsor`), addressed as `/sponsors/<slug>`, with the list at `/sponsors` (grouped by
  tier: gold, silver and community).
- 17 pages:
  - Home, the homepage, with a hero and links to the rest.
  - Agenda, with the full programme, and My agenda, with the sessions a visitor starred.
  - Tickets, Venue, Travel and hotels.
  - Call for proposals (status and form), Edit your proposal and Your talk (the page an accepted speaker
    answers on), and Speaker guide.
  - Become a sponsor and Meetups.
  - Code of conduct, Accessibility, Financial aid and Privacy.
  - FAQ.
- Header menu: Agenda, Speakers, Venue, Sponsors, Call for proposals, Tickets. Footer menu: Meetups, Become a
  sponsor, Code of conduct, Accessibility, Financial aid, FAQ, Privacy. Speakers and Sponsors point to the
  lists. The kit has no pages at `/speakers` and `/sponsors` on purpose: a page there would hide the theme's
  photo wall and tiered sponsor list.
- The seven plugins and the `kyouka-suigetsu` theme, from the registry. Comments stay off.

Not included: sessions, speakers or sponsors, forms, plugin settings and legal texts. The lists start empty.
Every placeholder is in `[square brackets]`, and the four pages on conduct, access, aid and privacy start with
"Edit before publishing".

## What the owner ticks on the review screen

- Use Home as the homepage.
- Make `kyouka-suigetsu` the active theme (a fresh site does this by itself).
- The review screen leaves seven permissions unticked: Hatamoto never lets a kit grant a "Handle with care"
  permission or a `ui.allow` one. Tick each:
  - `agenda:site.scripts`: stars and My agenda, and the multi-line boxes of the proposal form (without it: no stars,
    My agenda asks for JavaScript, and abstract, notes and bio are one-line fields).
  - `event-calendar:builder.island`: the interactive calendar and the map.
  - `event-calendar:http.fetch.any`: importing a feed from any host.
  - `event-tickets:builder.island`: the booking form and seat picker. Without it nobody can buy: the event page
    shows the ticket list and "Turn on JavaScript to reserve tickets".
  - `event-tickets:client.key`: caps the open unpaid bookings per connection, for ticket checkouts and times.
  - `event-tickets:ui.allow:camera`: the camera on the plugin's admin page, to scan tickets at the door.
  - `subscriber-sync:events.personal`: only useful with the cart plugin.

Missed one? The apply result says Kit applied either way. Tick it later in Plugins, open the plugin,
Permissions; it works without a restart.

## Permissions

All seven plugins get `grant: "all"`, which grants everything Hatamoto lets a kit grant. The seven permissions
listed above under "What the owner ticks on the review screen" stay your own tick; each is named below.

- `agenda`: `entities.read`, `db`, `settings`, `mail.send`, `builder.data`, and `site.scripts` if you tick it
  (`--grant agenda:site.scripts`). The script keeps stars in the visitor's browser and shows My agenda.
  Without it stars and the star count stay hidden. Mails to speakers are sent private.
- `event-tickets`: `settings`, `db`, `entities.read`, `mail.send`, `http.fetch`, `builder.data`, and three
  ticks of your own. `builder.island` shows the booking form and the seat picker. `client.key` caps the open
  unpaid bookings per connection and keeps keyed hashes only. `ui.allow:camera` lets its admin page use the
  camera to scan tickets at check-in. Hosts: `api.stripe.com`, `api-m.paypal.com`,
  `api-m.sandbox.paypal.com`.
- `event-calendar`: `entities.read`, `builder.data`, `settings`, `db`, `http.fetch`, `mail.send`, and two ticks
  of your own. `builder.island` shows the interactive calendar and the map. `http.fetch.any` lets you import a
  feed from any host. Hosts: `nominatim.openstreetmap.org`, `calendar.google.com`, `outlook.office365.com`,
  `outlook.office.com`, `outlook.live.com`, `www.meetup.com`, `www.eventbrite.com`, `www.eventbriteapi.com`,
  `rest.bandsintown.com` and any other host you import from.
- `downloads`: `media.read`, `db`, `builder.data` and `settings`.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`. Hosts: `hooks.slack.com`,
  `api.telegram.org`, `chat.googleapis.com`, `*.logic.azure.com`, `*.environment.api.powerplatform.com`.
- `subscriber-sync`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and `events.personal` if you tick it
  (`--grant subscriber-sync:events.personal`). Hosts:
  `*.api.mailchimp.com`, `api.brevo.com`, `connect.mailerlite.com`, `api.kit.com`. `events.personal` only
  matters with the cart plugin, which this kit does not install.
- `share-buttons`: `settings`.

## After applying

1. **Event and tickets.** In Event calendar, create the conference event (dates and venue) and set the
   `time_zone` of `event-calendar`. In `event-tickets`, add the ticket types with sale windows (early bird),
   and a workshop as an extra type. Place the Tickets widget on the event page (page builder, Event details),
   then put that event's link on the Tickets page. For speakers, make a 100% coupon and send it to them.
2. **Payments.** Add Stripe test keys first, then live keys, and the webhook
   `<your site>/p/event-tickets/stripe/webhook` (the events are listed in the plugin README). Or set up
   PayPal. Turn on `invoice_details` ("Ask for company details") and Stripe makes an invoice PDF for companies.
   PayPal buyers get a confirmation mail instead.
3. **Call for proposals.** In `agenda` settings, set `time_zone`, `cfp_opens_at`, `cfp_closes_at`, `formats`,
   `tracks`, `levels`, `review_criteria` and `anonymous_review`. Add the reviewers as editor accounts. An editor's
   first sign-in opens Complete your profile with the Name field empty, even when you gave a name when you made the
   account: they type their name and save to go on. Write the mail texts `mail_accepted`, `mail_waitlisted`,
   `mail_declined` and `mail_reminder`, and set `sender_name`,
   `site_url` and `main_event` (the slug of the conference's Calendar event).
   The call takes at most 30 new proposals an hour for the whole site, and `/agenda` holds up to about 100 requests a
   second per host without a cache (more only with the core page cache).
4. **Forms.** Make the four forms listed below.
5. **Downloads.** Add the sponsor prospectus and a "convince your boss" PDF in Downloads, and link them on
   Become a sponsor.
6. **Legal texts.** Replace the Code of conduct, Accessibility, Financial aid and Privacy texts, and have them
   checked. Claim nothing that is not true for your event.
7. **Agenda settings.** Set `rooms` (in order), `retention_months`, `answer_days` and `notify_email`. Open
   Settings > Mail and set the mail sender.
8. **Content.** Add sessions (or let the call for proposals make drafts from the accepted talks), speakers,
   sponsors and photos. Give each session a day, a start, an end and a room.

### Forms to make by hand

Kits cannot carry forms yet; a later kit version may. Make these four in Forms and place each where the page
says so.

- Sponsor enquiry: place it on Become a sponsor.
- Code of conduct report: private, with the fewest fields you can. Keep it out of `form-alerts`' `forms`
  list so no chat tool receives it.
- Financial aid: private, with the fewest fields you can, and no chat alert.
- Newsletter: connect it with `subscriber-sync` and add a consent field.

## Data kept

- Proposals: `agenda` keeps them for the review. Declined and withdrawn proposals are deleted
  `retention_months` after the last agenda day (6 by default). A speaker's email stays in the plugin and is
  never on a public page.
- Tickets: what `event-tickets` lists in its README. Payments are handled by Stripe or PayPal; card data never
  touches the site.
- Stars: kept only in the visitor's browser.
- Forms: each form keeps what you set for it.

With the plugins configured, data also leaves the site: to Stripe or PayPal, to your email provider and to a
chat tool. Say so in your privacy notice. If a number here differs from a plugin README, the plugin README
wins.

## Updating an existing site

Any of the Header menu, the Footer menu or the Home page that already exists on the site is kept as it is: its
items (Header 6, Footer 7, listed under What it creates) or the conference home are not added. The review screen
lists those at the bottom under "Already on this site (kept as is)". Add them by hand.

Update the plugins and `kyouka-suigetsu` first, then apply the kit again. Pages and menus that already exist
are kept as they are, never updated: new ones are created, and new menu items go in by hand. On a site that
already has a page at `/speakers`, `/sponsors` or `/sessions`, move it first, because the page would hide the
list.

## Apply

```
hatamoto kit apply conference --grant agenda:site.scripts,event-tickets:builder.island,event-tickets:client.key,event-tickets:ui.allow:camera,event-calendar:builder.island,event-calendar:http.fetch.any,subscriber-sync:events.personal                                   # fresh site
hatamoto kit apply conference --activate-theme --homepage --grant agenda:site.scripts,event-tickets:builder.island,event-tickets:client.key,event-tickets:ui.allow:camera,event-calendar:builder.island,event-calendar:http.fetch.any,subscriber-sync:events.personal    # existing site
```

Add `--dry-run` to print the steps and change nothing.

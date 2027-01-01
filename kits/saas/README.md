# saas kit

Sets a site up for a software company: feature pages, customer stories, pricing with a monthly and yearly
switch, a changelog with a feed, a waitlist and demo booking. It installs `appointments`, `crm-sync`,
`subscriber-sync`, `form-alerts`, `ads-conversions` and `popups`, the `kyouka-suigetsu` theme, 11 pages and a
header and a footer menu. It needs a Hatamoto with the `kit.forms` and `schema.feed` features (`sdk ^0.35`);
an older Hatamoto refuses the kit.
Plugin details: [appointments](../../plugins/appointments/README.md),
[crm-sync](../../plugins/crm-sync/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[ads-conversions](../../plugins/ads-conversions/README.md),
[popups](../../plugins/popups/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

## What it creates

- Content type Features (`feature`), addressed as `/features/<slug>`, with the list at `/features`.
- Content type Customers (`customer`), addressed as `/customers/<slug>`, with the list at `/customers`.
- Content type Changelog (`update`), addressed as `/changelog/<slug>`, with the list at `/changelog` and an
  RSS and an Atom feed at `/changelog/feed.xml` and `/changelog/atom.xml`.
- Three forms:
  - Waitlist: work email, role and an optional product news tick. It is a band on Home and sends the
    visitor on to `/waitlist-thanks`.
  - Book a demo: name, work email, company, team size, goal and an optional product news tick. It sends the
    visitor on to `/demo-schedule`.
  - Contact.
- 11 pages: Home (hero, waitlist band, logos, features, figures, testimonials and a call to action),
  Pricing (plans with a monthly and yearly switch, a comparison table and billing questions), Book a demo,
  Pick a time (the `appointments` block), Waitlist thanks, Contact, About, Security, Terms, Privacy and Docs.
- Header menu: Product, Customers, Pricing, Changelog, Docs, Book a demo. Footer menu: Features, Pricing,
  Changelog, Customers, Blog, Docs, Security, Contact, Terms, Privacy, Changelog RSS. Blog points to `/blog`.
- The six plugins and the `kyouka-suigetsu` theme, from the registry. Comments stay off.

Not included: sample entries, prices or legal texts. The kit creates pages and types, not entries, so the
lists start empty, and every plan on Pricing shows "Custom" until you add prices. Every placeholder says
"Replace this text".

## What the owner ticks on the review screen

- Use Home as the homepage.
- Make `kyouka-suigetsu` the active theme (a fresh site does this by itself).
- `appointments` `site.scripts`, for the scheduler frame (see Permissions).
- `ads-conversions` `site.scripts`, for the click id script that runs after cookie consent.
- `popups` `site.scripts`, for the announcement bar.
- Each form line (they are ticked, and you can untick one).
- Comments stay off: the kit does not use them.

## Permissions

All six plugins get `grant: "all"`. Every permission the review screen marks "Handle with care" stays a
separate tick, and `site.scripts` is the owner's own tick for three plugins.

- `appointments`: `settings`, and `site.scripts` if you tick it. That tick is yours
  (`--grant appointments:site.scripts`). Without it core drops the whole booking section, so Pick a time
  shows only its text, with no calendar.
- `ads-conversions`: `forms.read`, `settings`, `http.fetch`, `db`, `kv`, `mail.send`, `log`,
  `events.personal`, and `site.scripts` if you tick it (`--grant ads-conversions:site.scripts`). The script
  keeps the ad click id only after the visitor agrees to marketing cookies. Hosts:
  `datamanager.googleapis.com`, `oauth2.googleapis.com`, `business-api.tiktok.com`, `api.linkedin.com`,
  `www.linkedin.com`. `events.personal` only matters with the cart plugin, which this kit does not install.
- `popups`: `settings`, and `site.scripts` if you tick it (`--grant popups:site.scripts`). Without it the
  bar does not show.
- `crm-sync`: `forms.read`, `settings`, `http.fetch`, `db`, `kv` and `log`. Hosts: `api.hubapi.com`,
  `*.pipedrive.com`, `*.my.salesforce.com`.
- `subscriber-sync`: `forms.read`, `settings`, `http.fetch`, `db`, `log` and `events.personal`. Hosts:
  `*.api.mailchimp.com`, `api.brevo.com`, `connect.mailerlite.com`, `api.kit.com`. `events.personal` only
  matters with the cart plugin, which this kit does not install.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`. Hosts: `hooks.slack.com`,
  `api.telegram.org`, `chat.googleapis.com`, `*.logic.azure.com`, `*.environment.api.powerplatform.com`.

## After applying

1. Open `appointments` settings and set `link` (a Cal.com or Calendly address). Tick `site.scripts` for the
   embed.
2. In `crm-sync`, set the provider key and its field map, `forms` to `demo` and `contact`, `email_field` to
   `email` and leave `consent_field` empty. Contact has no `product_news` field and Book a demo's is optional, so
   setting it here would skip every contact submission and most demo requests. With it empty, crm-sync sends every submission that has
   a valid email, so your privacy notice must cover that.
3. In `subscriber-sync`, pick the email provider list for the waitlist, with double opt-in set in the
   provider. Set `forms` to `waitlist`, `email_field` to `email` and `consent_field` to `product_news`, or
   map it as a tag.
4. In `form-alerts`, set the Slack or Teams webhook and `forms` to `demo` and `contact`. An empty `forms`
   means all forms, so set it.
5. In `ads-conversions`, connect your ad accounts only after you run a cookie consent banner. Set `forms` to
   `demo` (add `waitlist` if you count those too) and the consent field to `ads_consent`, the separate tick
   on both forms. Do not use `product_news`: it only agrees to product email. Leave consent empty only if
   your privacy notice covers sending a hashed email without a tick. Tick `site.scripts`.
6. In `popups`, add your announcement bar and tick `site.scripts`.
7. In the theme settings, set the app sign-in and sign-up URLs and `status_url`, and `offer_currency` if you
   want plan prices in the page data.
8. On Pricing, replace the plan names, prices, periods and comparison table with your own. Add a tax note,
   and "billed yearly" next to yearly prices.
9. Replace the Security, Terms and Privacy text, and have a lawyer check it. Claim no certification you do
   not hold.
10. Docs: move it to your documentation with a redirect (Settings > Redirects), or delete the page before
    you apply a docs kit.
11. Add logos and screenshots, then your first features, customers and changelog entries.
12. Open Settings > Mail and set the mail sender and the notification recipient (the site admin email). A kit
    applied on the command line has no signed-in user, so the notification address stays empty: open each form
    in Forms and fill in its notify email, or the site sends no notification. Applied from the admin, the kit
    uses the address of the user who applies it.

## Data kept

Every form keeps what it lists for 90 days, and the visitor's IP is not stored. A notification goes to the
site admin email. Card data never touches the site: the kit has no checkout, and Pricing only shows plans.

- `email`: to reply to the visitor and to add them to the waitlist.
- `name`: to address the visitor in the reply (Book a demo, Contact).
- `company`: to prepare the demo for the right team.
- `role`: to tailor the first message to the visitor's job.
- `team_size`: to pick the right plan and demo.
- `goal`: to prepare what to show in the demo.
- `message`: to answer the question asked.
- `source`: to know which page led to the demo request.
- `product_news`: to record that the visitor asked for product email; the email provider keeps its own
  opt-in record.
- `ads_consent`: to record that the visitor agreed to a hashed email going to the ad platforms.

With the plugins configured, form data also leaves the site. crm-sync sends submissions to your CRM, and
subscriber-sync sends the email address to your email provider. form-alerts posts to Slack, Teams or another
chat tool, and by default it sends all fields and alerts on every form while its `forms` list is empty.
ads-conversions sends a hashed email to the ad platforms. Say so in your privacy notice.

Plugin data: what each plugin README lists. If a number here differs from a plugin README, the plugin README
wins. A fresh install sends nothing to a CRM, a mailing tool or an ad platform until you set `forms` in the
plugin.

## Updating an existing site

Update the plugins and `kyouka-suigetsu` first, then apply the kit again. Pages, menus and forms that already
exist are kept as they are, never updated: new ones are created, and new menu items go in by hand.

## Apply

```
hatamoto kit apply saas --grant appointments:site.scripts --grant ads-conversions:site.scripts --grant popups:site.scripts                                # fresh site
hatamoto kit apply saas --activate-theme --homepage --grant appointments:site.scripts --grant ads-conversions:site.scripts --grant popups:site.scripts    # existing site
```

Add `--dry-run` to print the steps and change nothing. On a site that already has a page at `/features`,
`/customers` or `/changelog`, rename or move it before you apply: the page and the list would claim the same
address.

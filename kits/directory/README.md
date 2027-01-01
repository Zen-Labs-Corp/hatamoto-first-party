# directory kit

Sets a site up as a local directory: visitors find businesses by what they do and where they are,
read and write reviews, owners claim and manage their listing, and paid featured spots are
labelled. It uses the `listings` plugin, plus `form-alerts`, `subscriber-sync` and `share-buttons`,
the `hinata` theme, three content types, four forms, 20 pages and a header and a footer menu. It
needs a Hatamoto with the `kit.forms`, `kit.theme-settings`, `plugin.page-sections` and
`plugin.suggest-edits` features (`sdk ^0.33`) and `listings` 0.14.1 or later. Plugin details:
[listings](../../plugins/listings/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md),
[share-buttons](../../plugins/share-buttons/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

## What it creates

- Content types Place (`listing`, addressed as `/places/<slug>`), Category (`/category/<path>`) and
  Area (`/area/<path>`). Their fields are listed in [CONTRACT.md](CONTRACT.md).
- Four forms: Enquiry, Report a problem, Contact and Advertise. Each keeps its answers for 365 days
  and stores no IP address. They are listed in [forms.md](forms.md).
- 20 pages:
  - Home: a search box, categories, featured places, new places, recent reviews and a call to
    action to add a business.
  - Search (with a map), Categories, Areas and Guides.
  - Add your business, Claim, Sign in and Your account.
  - Saved searches (`/alerts`), the page that alert mail links lead to. It is in no menu. Keep it:
    the plugin finds your site address through it, and Stripe checkout does not work without it.
  - Advertise, with the featured spot plans and a form.
  - How we check reviews, How results are ranked, Content rules, Report a problem, About, Contact,
    Terms, Privacy and Cookies, with text you check and replace.
- Header menu: Categories, Areas, Search, Guides, Add your business, Sign in. Footer menu: About,
  Contact, Advertise, How we check reviews, How results are ranked, Content rules, Report a
  problem, Terms, Privacy, Cookies. A location that already holds a menu is kept: add the items by
  hand.
- The four plugins and the `hinata` theme, from the registry, with the theme's
  `listing_archive_url` set to `/search` (kept if you already set it).

Not included: sample places, categories, areas or reviews, plugin settings, payment keys and a
hosted demo.

## What the owner ticks on the review screen

- Use Home as the homepage.
- Make `hinata` the active theme (a fresh site does this by itself).
- `listings` declares `site.scripts` and `client.key`. Those are your own ticks (see Permissions).
- Comments stay off: the kit does not use them.

## Permissions

`grant: "all"` covers all four plugins. Every permission the review screen marks "Handle with
care" stays a separate tick; the plugin READMEs list the rest.

- `site.scripts`: `listings` uses it for the map on the Search page. Leave it off and the list
  still works without the map.
- `client.key`: `listings` uses it to limit sign-ups and reviews per visitor. No address is stored.

On the command line these are `--grant listings:site.scripts,listings:client.key`.

## After applying

1. Add your categories and areas in the editor (Content > Category, Content > Area).
2. Add your first places, or invite businesses to add themselves through the Add your business
   page.
3. Set up payments in the Listings settings: paste your Stripe keys and the webhook secret, then
   add your plans and prices in the Plans tab. Use Stripe test mode first and switch to live keys
   once a test payment works. Checkout needs the Saved searches page (`/alerts`) that the kit
   adds; do not delete it or change the Listings setting `alerts_path`. Leave the finance and
   test-drive fields empty: the settings page shows them, a directory does not use them.
4. Choose the mail sender under Settings > Email. Sign-in links, claim codes, review confirmations
   and reminders all go by email; on a busy site raise the plugin mail quota.
5. Read and replace the texts: How we check reviews, How results are ranked, Content rules, Terms,
   Privacy and Cookies. They describe what the plugin does and need your own wording and details.
6. Choose the map provider. OpenStreetMap with Nominatim is the default; a busy site should set its
   own key.
7. Set your alerts channel in `form-alerts` and your newsletter keys in `subscriber-sync`.

## Data kept

Form answers stay in Hatamoto for 365 days and no IP address is stored. Reviewer names are public
and their email addresses are private and deleted with the review. Unconfirmed reviews are deleted
after 7 days. Owner accounts are deleted on request and 30 days after the last claim ends; claim
evidence notes are deleted 30 days after the decision. Card details never reach the site. If a
number here differs from a plugin README, the plugin README wins.

## Updating an existing site

Update the plugins and the theme first, then apply the kit again. Pages, forms, types and menus that
already exist are kept as they are: only the missing ones are added.

## Apply

```
hatamoto kit apply directory                                 # fresh site
hatamoto kit apply directory --activate-theme --homepage \
  --grant listings:site.scripts,listings:client.key          # existing site
```

Add `--dry-run` to print the steps and change nothing. In the admin, the same is under Settings > Kits.

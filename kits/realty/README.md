# realty kit

Sets a site up for an estate or letting agent: homes for sale and to rent with search, a map,
viewing and valuation requests, property alerts and agent pages. It uses the `listings` plugin, plus
`appointments`, `reviews`, `form-alerts`, `crm-sync`, `subscriber-sync` and `share-buttons`, the
`hinata` theme, three content types, three forms, 19 pages and a header and a footer menu. It needs
a Hatamoto with the `kit.forms` and `plugin.page-sections` features (`sdk ^0.32`). Plugin details:
[listings](../../plugins/listings/README.md), [appointments](../../plugins/appointments/README.md),
[reviews](../../plugins/reviews/README.md), [form-alerts](../../plugins/form-alerts/README.md),
[crm-sync](../../plugins/crm-sync/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md),
[share-buttons](../../plugins/share-buttons/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

## What it creates

- Content types Properties (`listing`), addressed as `/property/<slug>` and all listed at `/properties`, Agents (`agent`), addressed as
  `/team/<slug>`, and Areas (`area`), addressed as `/areas/<slug>`.
- Three forms: Property enquiry (7 fields), Book a valuation (9 fields) and Contact us (4 fields).
  Each keeps its answers for 365 days, stores no IP address and sends no confirmation email.
- 19 pages:
  - Home: a welcome, featured homes, a valuation call to action and reviews.
  - Property for sale, Property to rent and Sold: an introduction and the search over your listings.
  - Book a valuation (with its form) and Valuation requested (with the scheduler).
  - Sell, Landlords, Buying guide and Renting guide.
  - Team and Areas: an introduction and the list of your agents and areas.
  - About, Contact (office details, form and map), Property alerts, Fees, Complaints, Privacy and
    Cookies, with placeholder text you replace.
- Header menu: Buy, Rent, Sell, Landlords, Valuation, Team, Contact. Footer menu: Areas, Sold,
  Buying guide, Renting guide, About, Fees, Complaints, Privacy, Cookies, Alerts. A location that
  already holds a menu is kept: add the items by hand.
- The seven plugins and the `hinata` theme, from the registry.

The search, map and alert sections belong to `listings`, which ships them in phases. Until a section
exists the page shows its introduction only. Home, the search pages, Contact and Property alerts hold
`listings` sections, so they are served fresh on every visit and not from the page cache.

Not included: sample properties, agents, areas, photos, plugin settings and legal text. The legal
text (fees, complaints, redress scheme, privacy, cookies) depends on who runs the agency: write it
yourself.

## Fields and statuses

- The `contact` field of a property is titled "Agent": `listings` reads `contact` by default and a
  kit cannot set plugin settings, so the estate agent wording lives in the field title.
- Status values: `available`, `under_offer`, `sold_stc`, `sold`, `let_agreed`, `let` and
  `withdrawn`. The archived ones are `sold` and `let`, the plugin default for `archived_statuses`.
  `withdrawn` is in the plugin default for `hidden_statuses`, so withdrawn entries drop out of search
  and of every builder source.
- `location_precision` defaults to `area`, a circle of about 500 m on the public map.
- The currency is GBP, the plugin default.
- The property type options of the valuation form are the values of the property type field.

## What the owner ticks on the review screen

- Use Home as the homepage.
- Make `hinata` the active theme (a fresh site does this by itself).
- `listings` and `appointments` declare `site.scripts`, and `listings` declares `client.key`. Those
  are your own ticks (see Permissions).
- Comments stay off: the kit does not use them.

## Permissions

`grant: "all"` covers all seven plugins. Every permission the review screen marks "Handle with care"
stays a separate tick; the plugin READMEs list the rest.

- `site.scripts`: `listings` uses it for the map and the payment estimate, `appointments` for the
  scheduler frame. Without the tick those parts do not load and nothing else breaks.
- `client.key`: `listings` uses it to limit alert sign-ups per visitor. No address is stored.

On the command line these are `--grant listings:site.scripts,appointments:site.scripts,listings:client.key`.
Add them to the first apply as well: without them the map stays empty. A grant added later with
`hatamoto package install --grant` takes effect after Hatamoto restarts.

## After applying

1. Set the site address in Settings > General > Site address (the full address with `https://`).
   Alert mails need it; until it is set, the alert form says the site address is missing.
2. Set the Notification email in Settings > General: it receives the valuation and contact form
   mail. The setup wizard sets it to your address; `hatamoto kit apply` leaves it empty.
3. Add your listings, photos, agents and areas in the editor (Content > Properties, Agents and Areas).
4. Choose a map tile provider in the Listings settings (`tile_url` and `tile_attribution`), for
   example OpenStreetMap's tile server or a MapTiler or Geoapify key. Without it the map shows a
   marker list only.
5. Write the legal texts: Fees, Complaints, your redress scheme membership, Privacy (name your
   map tile provider's host) and Cookies.
6. Set the valuation scheduler link in Appointments; it shows on Valuation requested.
7. Add your CRM, alert channel and newsletter keys (`crm-sync`, `form-alerts`, `subscriber-sync`).
8. Set the `reviews` source.
9. Choose the mail sender under Settings > Email. Enquiry routing and alerts need it.
10. Fill in the email of each agent on their Agent entry.
11. Set the office address in the Listings settings (it feeds the Contact page map).
12. Set the currency in the Listings settings if you do not price in pounds.

## Data kept

Form answers stay in Hatamoto for 365 days and no IP address is stored. `listings` keeps a pipeline
row per enquiry and the alert subscribers, as its [README](../../plugins/listings/README.md) lists.
`appointments`, `reviews`, `form-alerts`, `crm-sync` and `subscriber-sync` keep what their own READMEs
list. If a number here differs from a plugin README, the plugin README wins.

## Updating an existing site

Update the plugins and the theme first, then apply the kit again. Pages, forms, types and menus that
already exist are kept as they are: only the missing ones are added.

A site that applied 0.1.0 keeps its Properties type, so set the archive path to `/properties` by hand
(Content types > Properties). Its search and alert sections keep their words until you edit them.

## Apply

```
hatamoto kit apply realty \
  --grant listings:site.scripts,appointments:site.scripts,listings:client.key   # fresh site
hatamoto kit apply realty --activate-theme --homepage \
  --grant listings:site.scripts,appointments:site.scripts,listings:client.key   # existing site
```

Add `--dry-run` to print the steps and change nothing. In the admin, the same is under Settings > Kits.

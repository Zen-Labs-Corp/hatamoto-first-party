# dealer kit

Sets a site up for a used-car dealer: your stock with search, a page for every car, test drive
requests, finance with a representative example, part exchange and stock alerts. It uses the
`listings` plugin, plus `reviews`, `form-alerts`, `crm-sync`, `share-buttons` and `appointments`, the
`hinata` theme, one content type, four forms, 19 pages and a header and a footer menu. Needs Hatamoto v1.5.10 or later (the `listings` version the registry serves needs it), with the `kit.forms`, `kit.theme-settings` and `plugin.page-sections` features (`sdk ^0.33`). Plugin details:
[listings](../../plugins/listings/README.md), [reviews](../../plugins/reviews/README.md),
[form-alerts](../../plugins/form-alerts/README.md), [crm-sync](../../plugins/crm-sync/README.md),
[share-buttons](../../plugins/share-buttons/README.md),
[appointments](../../plugins/appointments/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

## What it creates

- Content type Used cars (`listing`), addressed as `/used-cars/<slug>`.
- Four forms: Car enquiry (9 fields), Finance enquiry (8 fields), Part exchange (15 fields, with up
  to 6 photos of up to 4 MB each) and Contact us (5 fields). Each keeps its answers for 365 days,
  stores no IP address and sends no confirmation email of its own; `listings` sends a short
  acknowledgement (the `reply_*` settings) for the three car forms.
- 19 pages:
  - Home: a search box, the newest cars, why buy from you, opening hours and visiting, reviews and
    calls to action for finance and part exchange.
  - Used cars and Recently sold: an introduction and the search over your stock.
  - Finance: how it works, a payment estimate and an enquiry form.
  - Part exchange and Sell your car (with the part exchange form), Test drives, Servicing and Reviews.
  - Contact (opening hours and visiting, and the form) and Stock alerts.
  - Warranty, Delivery, About, Complaints, How we are paid, Privacy, Cookies and Terms, with
    finished default text written as the dealer. Every page starts with a title (the page's `h1`).
- Header menu: Used cars, Finance, Part exchange, Sell your car, Reviews, About, Contact. Footer menu:
  Recently sold, Test drives, Warranty, Delivery, Stock alerts, Complaints, How we are paid, Privacy,
  Terms. A location that already holds a menu is kept: add the items by hand.
- The six plugins and the `hinata` theme, from the registry, with the theme's `listing_archive_url`
  set to `/used-cars` (kept if you already set it).

Not included: sample cars, a map, payments and plugin settings. The default legal text is general
and states no company facts. Review it with your adviser before you publish. No page prints your
legal name, company number or VAT number: add them to the text of the Contact page by hand.

## Fields and statuses

- The fields of a car and the statuses are listed in [CONTRACT.md](CONTRACT.md), sections 1 and 8.
- Mileage is in miles by default; each car can carry its own unit.
- The registration is hidden unless you tick it on the car. The VIN is never shown.
- Status values: `available`, `reserved` and `sold`. `sold` is archived, so it leaves the Used cars
  search and shows on Recently sold.

## What the owner ticks on the review screen

- Use Home as the homepage.
- Make `hinata` the active theme (a fresh site does this by itself).
- `listings` and `appointments` declare `site.scripts`, and `listings` declares `client.key`. Those
  are your own ticks (see Permissions).
- The review screen says notifications go to the site's admin email. That is the Notification email under Settings > General; step 1 of After applying says when it is set for you.
- Comments stay off: the kit does not use them.
- `appointments` installs idle until you set its scheduler link.

## Permissions

`grant: "all"` covers all six plugins. Every permission the review screen marks "Handle with care"
stays a separate tick; the plugin READMEs list the rest.

- `site.scripts`: `listings` uses it only for a map, which this kit does not place, so leave that
  tick off. `appointments` uses it for the scheduler frame.
- `client.key`: `listings` uses it to limit alert sign-ups per visitor. No address is stored.

On the command line these are `--grant listings:site.scripts,appointments:site.scripts,listings:client.key`.

## After applying

1. Set where leads go: one sales address in two places. The kit cannot fill either
   (a kit carries no plugin settings and no form recipient).
   - Notification email (Settings > General). It gets the mail for every form: Contact us, and
     the car, finance and part exchange forms. Applied from the setup wizard, the kit fills it
     with your own sign-in address when it is empty. Applied under Settings > Kits or with
     `hatamoto kit apply`, it stays as it was, and a fresh site has none: until you set it,
     no lead is mailed to you.
   - `owner_email` (Listings settings). The kit never sets it. It adds the Listings mail with the
     car's details for car enquiries, test drives, finance and part exchange. While it is empty
     those leads still wait in the Listings inbox and still reach the Notification email.
     With both set, each of those leads arrives twice: once from the form, once from Listings.
2. Add your cars, photos and descriptions in the editor (Content > Used cars).
3. Enter your finance figures in the Listings settings: `credit_apr`, `credit_fees`,
   `credit_terms`, `credit_final_payment_percent`, `credit_min_deposit_percent`, `credit_statement`
   and `credit_frn`. Read the How we are paid page too. `credit_statement` is required: without it no example shows, even with `credit_apr` set. If you are not a credit broker, leave
   `credit_apr` unset, remove the payment estimate block from the Finance page, and know that each
   car page still shows a simple estimate from `payment_rate_percent` and `payment_years` (set
   those in the Listings settings to figures you stand behind).
4. Read the default texts for Warranty, Delivery, Complaints, Privacy, Cookies, Terms and How we
   are paid, and change anything that does not match how you trade.
5. Set the `reviews` source. The plugin hides reviews below its `min_rating` (default 4): set `min_rating` to 1 in the Reviews settings if you want all reviews shown. Then set your CRM (`crm-sync`) and your alert channel (`form-alerts`).
6. Choose the mail sender under Settings > Email.
7. Fill in your business details: phone, address and the Hours note under Settings > Business
   details. They show at the top and bottom of every page only once set, and the Opening hours and
   visiting block on Home and Contact points visitors to them. Set the WhatsApp number under the contact button settings.
8. Set the workshop scheduler link in Appointments, or unpublish Servicing if you have no workshop: the page is live from the start and says you offer servicing if you do.

## Credit

The finance figures are your responsibility. The kit sets no default APR. Without `credit_apr`, the
Finance page shows no example, but each car page still shows the simple estimate built from
`payment_rate_percent` and `payment_years`. Set `credit_apr` (or those two values) to figures you
can stand behind. The site never takes a credit application or any credit data; the finance
form is only an enquiry.

## Buyers in the United States

The FTC Buyers Guide is the dealer's job. The kit does not add it.

## Data kept

Form answers stay in Hatamoto for 365 days and no IP address is stored. Part exchange photos stay
with the answer and are deleted with it. The driving licence is a tick only: no number is stored.
Stock alerts: an unconfirmed alert is deleted after 7 days, an unsubscribe deletes it at once, and a
confirmed alert gets a yearly confirmation mail after 12 months and is deleted 14 days later unless
confirmed again. The `listings` pipeline rows follow their submission. `appointments`, `reviews`,
`form-alerts` and `crm-sync` keep what their own READMEs list. If a number here differs from a plugin
README, the plugin README wins.

## Updating an existing site

Update the plugins and the theme first, then apply the kit again. Pages, forms, types and menus that
already exist are kept as they are: only the missing ones are added. On a site set up with 0.1.0 that means the new text is not applied: copy it from `kit.json`, or delete a page before re-applying, to get the 0.1.1 version. 0.1.2 changes no page, form or menu: on a site set up with 0.1.1 there is nothing new to copy.

## Apply

```
hatamoto kit apply dealer                                    # fresh site
hatamoto kit apply dealer --activate-theme --homepage \
  --grant listings:site.scripts,appointments:site.scripts,listings:client.key   # existing site
```

Add `--dry-run` to print the steps and change nothing. In the admin, the same is under Settings > Kits.

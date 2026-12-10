# retail kit

Sets a site up for a small independent shop (up to a few hundred products): a catalogue, a cart and
Stripe checkout with the `cart` plugin, plus `reviews`, `social-feeds`, `subscriber-sync`, `popups`
and `form-alerts`, the `ichi-go-ichi-e` theme, a Products content type, 13 pages and a header and a
footer menu. It needs Hatamoto v1.4.7 or newer (`sdk ^0.30`). Plugin details:
[cart](../../plugins/cart/README.md), [reviews](../../plugins/reviews/README.md),
[social-feeds](../../plugins/social-feeds/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md),
[popups](../../plugins/popups/README.md),
[form-alerts](../../plugins/form-alerts/README.md).

## What it creates

- Content type **Products** (`product`), addressed as `/products/<slug>`, with the list of published
  products at `/shop`. Its fields (price, photos, stock, categories and more) are the `cart`
  plugin's own.
- 13 pages:
  - **Home**: a welcome text, a "New in" grid of your newest products, category tiles, your
    reviews and a visit-us text. The grid, the tiles and the reviews show nothing until you have
    products, categories and a reviews place.
  - **Cart**, **Checkout** and **Order**: the pages the `cart` plugin fills. Until it does they say
    that online ordering is not available and ask the customer to contact you.
  - **Delivery and returns**, **Terms of sale**, **Privacy** and **Withdrawal**: templates for you
    to replace; they are not legal advice.
  - **Visit us**, **About**, **Contact**, **Trade** and **FAQ**, with placeholder text you replace.
- Header menu: Shop, New in (the new-in grid on Home), Visit us, About, Cart. Footer menu: Delivery
  and returns, FAQ, Contact, Trade, Terms of sale, Privacy, Withdrawal. A location that already
  holds a menu is kept: add the items by hand.
- The six plugins and the `ichi-go-ichi-e` theme, from the registry.

Not included: sample products, stock, photos, prices, or contact, trade and newsletter forms (you
build the forms yourself in the form builder). The legal text depends on who runs the shop: write it
yourself or have it checked.

## What the owner ticks on the review screen

- Use **Home** as the homepage.
- Make `ichi-go-ichi-e` the active theme (a fresh site does this by itself).
- Comments stay off: the kit does not use them.

## Permissions

`grant: "all"` covers all six plugins. Every permission the review screen marks "Handle with care"
stays a separate tick.

- `cart`: `entities.read`, `db`, `settings` and `log`, and no web addresses. Later versions of the
  plugin ask for more (taking payments needs access to Stripe); the plugin's README lists what the
  version you install asks for.
- `reviews`: `settings`, `http.fetch`, `db`, `builder.data` and `log`, and the web addresses
  `places.googleapis.com` and `api.trustpilot.com`.
- `social-feeds`: `settings`, `http.fetch`, `db`, `kv`, `builder.data` and `log`, and the web
  addresses `api.instagram.com`, `graph.instagram.com` and `www.googleapis.com`.
- `subscriber-sync`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses
  `*.api.mailchimp.com`, `api.brevo.com`, `connect.mailerlite.com` and `api.kit.com`.
- `popups`: `settings`.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and the web addresses
  `hooks.slack.com`, `api.telegram.org`, `chat.googleapis.com`, `*.logic.azure.com` and
  `*.environment.api.powerplatform.com`.

`popups` declares `site.scripts`. That is your own tick: nothing in the kit grants it. On the
command line it is `--grant popups:site.scripts`. With the tick, `popups` can show an announcement
bar on your public pages, for example a delivery notice. Without it, no bar shows and nothing else
breaks. On a Hatamoto older than v1.5.0, leave the tick off: Hatamoto does not grant it to a
community package there, and ticking it stops the apply.

## After applying

1. Open Settings > Plugins > Cart. Set your country, currency and whether prices include tax, and
   the tax rate you charge.
2. Payments (when the installed `cart` version takes them): paste your Stripe secret key and the
   webhook signing secret, in test mode first, and add the webhook address
   `/p/cart/stripe/webhook` on your site in the Stripe dashboard. Use live keys only after a test
   order works end to end.
3. Add your delivery zones and rates, and the pickup address if customers can collect (when the
   installed `cart` version has it).
4. Write the legal texts: terms of sale (its path is the `terms_path` setting, `/terms-of-sale`,
   when the installed `cart` version has it),
   privacy, withdrawal, and delivery and returns. The pages the kit creates are templates, not legal
   advice.
5. Create your categories, then your products under Content > Products, with photos and stock. A
   new product starts as sold out until you set its stock.
6. Build the forms you want in the form builder: contact and trade (wholesale enquiries), and put
   each on its page. Use `form-alerts` to be told when one is submitted.
7. Instagram: connect your account in `social-feeds` and add the strip to a page (Home or About).
8. Newsletter: connect your mail service in `subscriber-sync` and map the sign-up form.
9. Reviews: set your Google place in `reviews` (and the review link you want customers to use).
10. Choose the mail sender under Settings > Mail, so order emails come from your own address (when
    the installed `cart` version sends order emails).
11. Replace the placeholder text of every page and the opening hours and address on Home and
    Visit us.
12. Add a purchase trigger in Google Tag Manager (or your own tracking) on the `/order` page when
    its address has `new=1` (the first view after payment), so later visits to the order link do
    not count again.

The products feed for shopping listings is at `/p/cart/feed.xml` once the installed `cart` version
serves it.

## Data kept

By `cart`, in the plugin's own database:

- Orders and customer contact details (name, email, phone, delivery address): kept 6 years
  (`retention_years`), then anonymised; the order lines and amounts stay (when the installed `cart`
  version has it).
- Carts: removed 30 days after their last change.
- Card data: only at Stripe. The site never receives, stores or logs it.

`reviews`, `social-feeds`, `subscriber-sync` and `form-alerts` keep what their own READMEs list. If a
number here differs from the cart README, the plugin README wins.

## Updating an existing site

Update the plugins first, then apply the kit again. Pages and menus that already exist are kept as
they are: new pages are created, and new menu items go in by hand.

## Apply

```
hatamoto kit apply retail                                # fresh site
hatamoto kit apply retail --activate-theme --homepage    # existing site
```

Add `--dry-run` to print the steps and change nothing.

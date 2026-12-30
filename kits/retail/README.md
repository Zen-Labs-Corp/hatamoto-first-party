# retail kit

Sets a site up for a small independent shop (up to a few hundred products): a catalogue, a cart and
Stripe checkout with the `cart` plugin, plus `members`, `reviews`, `ratings`, `social-feeds`, `subscriber-sync`,
`popups` and `form-alerts`, the `ichi-go-ichi-e` theme, a Products content type, 22 pages and a header
and a footer menu. It needs a Hatamoto with private media folders (`sdk ^0.33`, the `media.private` feature); the review screen lists it as Private media files. Plugin details:
[cart](../../plugins/cart/README.md), [members](../../plugins/members/README.md), [reviews](../../plugins/reviews/README.md), [ratings](../../plugins/ratings/README.md),
[social-feeds](../../plugins/social-feeds/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md),
[popups](../../plugins/popups/README.md),
[form-alerts](../../plugins/form-alerts/README.md).

## What it creates

- Content type **Products** (`product`), addressed as `/products/<slug>`, with the list of published
  products at `/shop`. Its fields (price, photos, stock, categories and more) are the `cart`
  plugin's own.
- 22 pages:
  - **Home**: a welcome text, a "New in" grid of your newest products, category tiles, your
    reviews and a visit-us text. The grid, the tiles and the reviews show nothing until you have
    products, categories and a reviews place.
  - **Cart**, **Checkout** and **Order**: the pages the `cart` plugin fills. Until it does they say
    that online ordering is not available and ask the customer to contact you.
  - **Find your orders** (`/orders`): the page where a customer looks up an order with their email
    and order number. **Collections** (`/collections`): the list of your collections, and one
    collection for `?c=<slug>`. Both are filled by the `cart` plugin and say that the page is not
    available until it does.
  - **Your account** (`/account`): the `cart` plugin adds the signed-in member's last orders with a
    Reorder button to this page, when the site has an access provider that shares identity. Without
    one, or for a visitor who is not signed in, only the short text is shown. The `members` plugin
    fills the same page with the member's plan and email lists.
  - **Sign in** (`/signin`), **Join** (`/subscribe`) and **Welcome** (`/welcome`): the pages the
    `members` plugin needs for email sign-in and for membership levels. Join lists the levels you
    add in Members > Tiers and shows nothing to buy until you add one and connect Stripe.
  - **Gift card** (`/gift-card`): the form where anyone checks a gift card balance. **Unsubscribe**
    (`/unsubscribe`) and **Back in stock** (`/alert`): the pages behind the links in checkout
    reminder and back in stock emails. All three are filled by the `cart` plugin and say that the
    page is not available until it does.
  - **Delivery and returns**, **Terms of sale**, **Privacy** and **Withdrawal**: templates for you
    to replace; they are not legal advice.
  - **Visit us**, **About**, **Contact**, **Trade** and **FAQ**, with placeholder text you replace.
- Header menu: Shop, Collections, New in (the new-in grid on Home), Visit us, About, Account, Cart. Footer menu: Delivery
  and returns, FAQ, Contact, Trade, Terms of sale, Privacy, Withdrawal, Gift card balance. A location that already
  holds a menu is kept: add the items by hand.
- The eight plugins and the `ichi-go-ichi-e` theme, from the registry.

Not included: sample products, stock, photos, prices, or contact, trade and newsletter forms (you
build the forms yourself in the form builder). The legal text depends on who runs the shop: write it
yourself or have it checked.

## What the owner ticks on the review screen

- `members`: `client.key`, which limits sign-in requests per visitor address and keeps keyed hashes only. Without it there is no per-visitor-address limit; the per-email limits still apply.
- Use **Home** as the homepage.
- Make `ichi-go-ichi-e` the active theme (a fresh site does this by itself).
- Comments stay off: the kit does not use them.

## Permissions

`grant: "all"` covers all eight plugins. Every permission the review screen marks "Handle with care"
stays a separate tick.

- `cart`: `entities.read`, `terms.read`, `db`, `settings`, `http.fetch`, `mail.send`,
  `builder.data`, `media.read`, `media.private` and `log`, the web addresses `api.stripe.com` and
  `checkout.stripe.com` (Stripe Checkout and refunds; buyers are sent on to the second one). The
  plugin's README says what each one is for.
- `members`: `db`, `kv`, `settings`, `mail.send`, `entities.read`, `terms.read`, `http.fetch`,
  `builder.data` and `log`, and the web addresses `api.stripe.com`, the mail providers you may
  choose (Postmark, Amazon SES, Mailgun) and the Amazon SNS hosts. The plugin's README says what
  each one is for. The cart plugin also holds `access.read` (to apply member prices) and
  `access.identity` (a warning permission, a separate tick: it reads a signed-in member's id and
  verified email to list their orders and keep one Stripe customer per member).
- `reviews`: `settings`, `http.fetch`, `db`, `builder.data` and `log`, and the web addresses
  `places.googleapis.com` and `api.trustpilot.com`.
- `ratings`: `db` and `settings`. It makes no outbound requests.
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
2. Payments: paste your Stripe secret key and the
   webhook signing secret, in test mode first, and add the webhook address
   `/p/cart/stripe/webhook` on your site in the Stripe dashboard. Use live keys only after a test
   order works end to end.
3. Add your delivery zones and rates, and the pickup address if customers can collect.
4. Write the legal texts: terms of sale (its path is the `terms_path` setting, `/terms-of-sale`),
   privacy, withdrawal, and delivery and returns. The pages the kit creates are templates, not legal
   advice.
5. Create your categories, then your products under Content > Products, with photos and stock. A
   new product starts as sold out until you set its stock.
6. Build the forms you want in the form builder: contact and trade (wholesale enquiries), and put
   each on its page. Use `form-alerts` to be told when one is submitted.
7. Instagram: connect your account in `social-feeds` and add the strip to a page (Home or About).
8. Newsletter: connect your mail service in `subscriber-sync` and map the sign-up form.
9. Reviews: set your Google place in `reviews` (and the review link you want customers to use).
10. Choose the mail sender under Settings > Mail, so order emails come from your own address.
11. Replace the placeholder text of every page and the opening hours and address on Home and
    Visit us.
12. Products with variants: open a product in Shop / Products, add up to three options (size, colour) and
    set the price, stock and SKU of each variant. The product page shows the choices.
13. Collections: create them in Shop / Collections, by a rule or by picking products. The Collections page lists them and the header menu links to it.
14. Discounts: add discount codes or automatic offers in Shop / Discounts.
15. Tax: fill the tax table in Shop / Tax if you charge different rates by country or product.
16. Emails: read and edit the order emails in Shop / Emails, and send yourself a test.
17. Order lookup: the Find your orders page needs no setup. Add it to the footer menu or to your
    delivery page so customers can find it.
18. Star ratings: open Settings > Plugins > Star ratings and add `product` to the entity types. A
    product with at least the set number of votes then carries its average in its structured data
    for search engines. The ratings form shows on a page only when the theme's template places it.
    With ichi-go-ichi-e 0.3.1 or later the product page shows the ratings form, so the review
    links in cart's review request emails open a page where the buyer can rate.
19. Add a purchase trigger in Google Tag Manager (or your own tracking) on the `/order` page when
    its address has `new=1` (the first view after payment), so later visits to the order link do
    not count again.
20. Downloads: in the media library make a private folder for paid files and upload them there.
    Pick the files on a variant set to Digital in Shop / Products. Set Download limit and
    Download days in the cart settings.
21. Gift cards: add a product and set the kind of a variant to Gift card, one variant per amount.
    The Gift card page shows the balance form with no setup. Set Gift card expiry (months) in the
    cart settings if cards should lapse.
22. Reminder and alert texts: read and edit the checkout reminder and back in stock emails in
    Shop / Emails, and send yourself a test.
23. Stripe webhook: besides the events you added at step 2, enable `charge.refunded`, so a refund
    made in the Stripe dashboard is recorded in the shop. A restricted key needs the permission
    Refunds: read.
24. Member accounts: open Settings > Plugins > Members and set the sender name and address and your
    postal address. Sign-in is by a link sent by email, with no password. Under Members > Tiers add
    your levels, for example a free "Friends" tier (name `Friends`, price 0) or a paid one with
    its own benefits; paid levels need a Stripe restricted key in the members settings (Stripe test
    mode first). Visitors then join on `/subscribe` and sign in on `/signin`. The header menu has an
    Account item that opens `/account`.
25. Member prices: in Shop / Discounts add an offer, set its Members field to members or to chosen
    tiers (slugs), and the shop applies it to signed-in members only. A code limited to members
    answers like an unknown code for everyone else.
26. Orders and Stripe customer per member: the cart shows a member's last orders with a Reorder
    button on `/account`, fills the checkout email and, with the `stripe_customer` switch in the cart
    settings on, keeps one Stripe customer per member. All three need an access provider that shares
    identity and the `access.identity` tick. The `members` plugin does not share identity yet, so
    until it does the switch has no effect and `/account` shows the member's plan only. Leave
    `stripe_customer` off.
27. Purchase connections: each of these sends a paid order, and every one is off until you switch it
    on, after the shop is live (Stripe test orders are sent too). Install the plugin, then in
    Settings > Plugins switch on Send shop purchases in `ads-conversions` (to the ad platforms you
    connect there), the purchase event in `meta-capi` (the event ID is the order number, so a pixel
    Purchase with the same ID is not counted twice), and Send shop purchases in `subscriber-sync`
    (only buyers who ticked the newsletter box at checkout are added). `subscriber-sync` comes with
    the kit; `ads-conversions` and `meta-capi` are separate installs and need cart 0.4 or later.

The products feed for shopping listings is at `/p/cart/feed.xml`. It is on from the start and lists
published products only; switch it off with the `feed_enabled` setting.

## Data kept

By `cart`, in the plugin's own database:

- Orders and customer contact details (name, email, phone, delivery address): kept 6 years
  (`retention_years`), then anonymised; the order lines and amounts stay.
- Carts: removed 30 days after their last change.
- Card data: only at Stripe. The site never receives, stores or logs it.

`members`, `reviews`, `social-feeds`, `subscriber-sync` and `form-alerts` keep what their own READMEs list. If a
number here differs from the cart README, the plugin README wins.

## Updating an existing site

Update the plugins first, then apply the kit again. Pages and menus that already exist are kept as
they are: new pages (Find your orders, Collections, Gift card, Unsubscribe, Back in stock) are created, and new menu items go in by hand.
A site that applied 0.1 gets the Collections page on apply but not its header menu item: add
`Collections` linking to `/collections` yourself. A site that applied 0.2 gets the Gift card page on apply; add `Gift card balance` linking to `/gift-card` to the footer menu by hand. A site that applied 0.3 gets the Sign in, Join and Welcome pages on apply (the Your account page it already has gains the member block only if you add a members section to it: add the `members_account` section above the orders text); add `Account` linking to `/account` to the header menu by hand, and see steps 24 to 27.

## Apply

```
hatamoto kit apply retail                                # fresh site
hatamoto kit apply retail --activate-theme --homepage    # existing site
```

Add `--dry-run` to print the steps and change nothing.

# cart

Sell products from your own site: buy box with variants and live stock, cart, Stripe Checkout, delivery or collection, orders and refunds.

The buy box with variants and live stock on product pages, the cart page with its lines, subtotal and note, and the routes behind them (`/p/cart/add`, `/update`, `/remove`, `/note`). Prices, purchase rules and links always come from the product entry, never from a form. Checkout, payment, the order page and the order emails are described below. The shared names are in [CONTRACT.md](CONTRACT.md). `kit-schemas/product.json` is the reference product content type: kits create the type and must ship this file's schema unchanged (it is not packed with the plugin).

Requires a Hatamoto core with SDK 0.35 (the manifest asks for `^0.35`). An older host refuses the manifest.

## Permissions

- `entities.read`: reads product entries (price, variants, purchase rules, path).
- `terms.read`: reads the category names of a product entry (the feed, the structured data and the `category` filter of the products source).
- `db`: the plugin's own `plugin_cart` schema: carts, cart lines and the stock table (read only here).
- `settings`: reads the plugin's own settings (currency, tax, Stripe keys, order texts).
- `http.fetch`, host `api.stripe.com` only: opens and closes Stripe Checkout sessions, sends refunds and reads the refunds of a charge.
- `media.read`: lists and checks files of private media folders for digital variants (the picker shows private files only).
- `media.private`: mints 10-minute download links to private files after payment; no file of a private folder has a public address.
- `redirect_hosts` `checkout.stripe.com`: checkout sends the buyer straight to Stripe's hosted payment page (also in `allowed_hosts`, as core requires; never fetched).
- `mail.send`: the order confirmation and the notices to the owner.
- `builder.data`: answers the page builder's `products` source (product cards).
- `access.read`: asks core for the visitor's access level and tiers (from the site's access provider) to apply member prices.
- `access.identity` (a warning permission, existing installs are asked to grant it when they update): needs an access provider that shares identity (the members plugin in this repository does not yet); with one, reads the signed-in member's per-plugin id and verified email, to list their orders on /account, fill the checkout email and keep one Stripe customer per member. Nothing is read for visitors who are not signed in.
- `log`: one warning line when an upkeep or mail step fails (step and error code only, never a key or a body).

## Settings

- **Stripe secret key** (`sk_...` or restricted `rk_...`) and **Stripe webhook secret** (`whsec_...`): both are write-only. With a test key (`sk_test_`, `rk_test_`) the pages show a "test mode" banner. Without both, checkout stays closed.
- **Owner email**: receives the new order, stock-ran-out, address-check and low-stock notices. Leave it empty and those are not sent (the customer's confirmation still is); the Shop page shows a warning while it is empty.
- **Low-stock threshold** and **Low-stock hour** (`HH:MM`, site time zone): see Admin below.
- **Order confirmation text**: added to the customer's email. **Order prefix** (for example `HL-`), **Shop name**, **Sender name**, **Terms path** (default `/terms-of-sale`), **Hold minutes** (30 to 60), tax and promotion code options.
- **Discount codes and offers** (`discount_codes`, default on): turns the Discounts tab's codes and offers on or off. **Allow promotion codes** (`allow_promotion_codes`) shows Stripe's own promotion code box; it is ignored while any code or offer from Discounts is active, because Stripe takes one coupon or promotion codes, not both. Checkout sends the discount to Stripe as one single-use coupon and deletes it when the session ends.
- **Tax mode** (`tax_mode`): `flat` (one rate, `tax_rate_percent`, the default), `table` (the Tax tab) or `stripe` (Stripe Tax; the older **Stripe automatic tax** switch still turns it on and wins). **VAT number field** (`tax_id_collection`): lets buyers enter a VAT number at payment.
- **Right of withdrawal** (`withdrawal`): `auto` (on when the shop country is in the EU), `on` or `off`. **Withdrawal days** (14 to 365) and **Grace days after sending** (0 to 60) set the window.
- **Return address**: printed on the withdrawal receipt and email. **Return window (days)**: shown in the structured data as the return policy (0 means no returns).
- **Keep order contact data (years)** (`retention_years`, 1 to 12, default 6): see Data kept.
- **New variants at zero stock** (`oversell_default`, `deny` or `continue`): the rule a variant gets when the Products tab adds it. Each variant can be changed afterwards.
- **Download limit** (`download_limit`, default 5) and **Download days** (`download_days`, default 30): how many times each file of a digital line can be downloaded and for how many days after payment. See Digital downloads.
- **Gift card expiry (months)** (`gift_card_expiry_months`, default 0): how long a new gift card is valid. 0 means it never expires. See Gift cards.
- **Product feed** (`feed_enabled`): serves `/p/cart/feed.xml`.
- **Review request email** (`review_requests`, `off` or `opt_in`, default `off`) and **Review request delay (days)** (`review_after_days`, 1 to 60, default 7): with `opt_in`, checkout shows an unticked "Email me once to ask for a review" box. A buyer who ticks it gets one email after the delay, counted from shipping plus the grace days, or from collection. It has one link per product (`/products/<slug>?rate=<token>`) and a one-click unsubscribe. The link tokens are random, kept only as a hash and valid for 60 days; the plugin does not use them itself, a ratings plugin can.
- **Newsletter tick** (`newsletter_tick`, default off): shows an unticked "Send me the newsletter" box at checkout. The answer is passed to other plugins as `newsletter_consent` in `cart.purchase`; the cart sends no newsletter itself.
- **Stripe customer per member** (`stripe_customer`, default off): creates one Stripe customer for each signed-in member, per Stripe mode (test and live), and uses it in place of the customer email, so Link and saved cards work. Needs an access provider that shares identity (the members plugin in this repository does not share identity yet). If anything fails, checkout falls back to the customer email.

## Product data for search and cards

- Every published product page carries `Product` structured data (JSON-LD): name, brand, GTIN, image, description, category, facts, an `Offer` (or an `AggregateOffer` with one offer per variant), delivery details from the delivery zones and the return policy. Availability follows the live stock. The cart's offer, in the shop currency, replaces the generic offer the site adds from the price. If the stock cannot be read, the page carries no offer rather than a wrong one.
- The page builder source `products` lists products as cards: `title`, `url`, `image`, and the attributes `id`, `price_text` ("from £14" when variants differ), `compare_text` (the compare-at price of the cheapest variant, empty when none) and `availability` (`in_stock`, `low`, `sold_out`, `untracked`). Parameters: `category` (a term slug, or `kind:slug`) and `ids` (a comma list). One call reads the stock of all cards at once.
- The template function `plugin_cart_availability` takes a product entry id and returns "Sold out", "Only N left" or an empty text; it never fails a page. Badges can be up to one page-cache lifetime late.

## Free listings feed

`/p/cart/feed.xml` is an RSS 2.0 product feed (Google Merchant fields), one item per product or variant, from published products only. It needs the site address (links are absolute) and answers 404 without it or when switched off. The feed is served from a stored copy, rebuilt in the background within a minute of a product, variant, import or settings change and at least hourly. A request always gets the stored copy, also while it is out of date; before the first copy exists the feed answers 503. The plugin still sends `Cache-Control: public, max-age=3600`, but core makes it private for this plugin's routes, so the stored copy is what keeps it cheap. It sets no cookies and holds no personal data.

## Withdrawal

With `withdrawal` on (for `auto`: a shop country in the EU), a paid order's page offers "Withdraw from contract" in two steps: the buyer picks the items (products flagged "no right of withdrawal" are shown but cannot be picked), confirms, and gets a receipt with the time in UTC; the same receipt goes to the buyer by email and a notice to the owner. One withdrawal is stored per order; repeating the request shows the same receipt.

The window opens at payment. For delivery it closes the withdrawal days plus the grace days after the order was marked shipped; for collection, the withdrawal days after it was collected. Until then it stays open with no end date shown. The plugin records the request only: refunding is done by the owner.

## Set up payments

1. The theme's page for `/checkout` must exist (kits ship it) and the site address must be set: Stripe sends buyers back to the site's own address, never to one taken from the request.
2. In the Stripe dashboard add a webhook endpoint `https://<your site>/p/cart/stripe/webhook` and enable these events: `checkout.session.completed`, `checkout.session.async_payment_succeeded`, `checkout.session.async_payment_failed`, `checkout.session.expired`, `charge.refunded`. The last one lets the shop record refunds made in the Stripe dashboard.
3. Paste the endpoint's signing secret (`whsec_...`) and your secret key into the settings. Start with test keys. A restricted key (`rk_...`) needs the permission Refunds: read, besides the ones it needs to open Checkout sessions and create refunds, or the shop cannot read refunds. Without it, the webhook answers 503 to every `charge.refunded` event and Stripe sends it again for about three days, so add the permission as soon as you see those failures. A retry after that records the refund.

## Orders

Checkout holds the stock for the hold time, then opens a Stripe Checkout session. The payment is booked only from a signed webhook event, and only for the order the event names: lines and totals always come from the stored order. A hold that lapses is released by the upkeep job; a payment that still arrives later takes the stock again when it is free, otherwise the order is marked paid-short and the owner is told to refund or back-order it. A delivery address outside the regions of the order's delivery zone flags the order "Paid, check address".

The buyer's page is `/order?t=<token>`: the token is a random 128-bit secret in the link of the confirmation email, and a wrong or garbled token shows "Order not found." The page is uncached.

## Admin

The **Shop** page in the admin has eleven tabs (Discounts, Gift cards, Tax, Emails and Reports only for the owner). Owners and editors can see and work orders (pack, print slips, mark shipped in parcels with a tracking link, bulk ship, add notes and tags, mark ready and collected), see the Customers list, correct stock and look at products, their variants and the collections. Only the owner can refund, cancel, export the CSV, export or erase a customer and change collections, zones, pickup places and tax rates.

- **Orders**: To pack, Partly shipped, To collect, Shipped, Not paid, Withdrawals and All, with counts. Not paid is empty for now: unpaid checkouts are listed there from 0.3. An order paid for an address outside its zone's regions is flagged "paid, check address" and comes first in To pack. The detail shows the customer, address or pickup place, lines, note and region. The packing slip (order number, date, address or pickup place, lines with SKU and quantity, note) has a "Hide prices" tick for gift orders; print it from the browser, the page cannot open a print dialog. The All tab searches by order number (with or without the prefix), the start of a name or email, a date range, a status and a tag, 50 orders at a time. A discount code filter (the whole code, any case) narrows the All tab to the orders that used it.
- **Discounts** (owner): codes and automatic offers. A discount is a percentage, a fixed amount or free delivery, for the whole order, up to 100 chosen products or up to 20 collections, with an optional minimum spend or quantity, start and end dates (entered and shown in UTC), a total number of uses and a once per email tick. A discount with no code is an automatic offer and needs a title; once per email needs a code. At most 200 discounts. The list shows each one's uses, those still in checkout and the amount taken off. A discount that an order used cannot be deleted: turn it off instead. The cart applies the best automatic offer, and a typed code replaces it only when it takes more off; one code per order, never below zero. A use is counted when checkout starts and given back when the hold lapses or is cancelled, so a limited code cannot be over-used by buyers checking out at the same time. Once per email compares the address lower-cased only: `a+tag@example.org` is a different address. Only a hash of the address is kept for it. A discount that takes the whole total, with free delivery, still goes through Stripe with nothing to pay. Refunds of part of an order refund the discounted line amounts. The **Members** field limits a discount to anyone, members or paid members, and optionally to tiers (slugs): a code limited to members answers like an unknown code for everyone else, and an order keeps its discount once it has started checkout.
- **Gift cards** (owner): every card with its last four characters, balance, recipient, send and expiry dates, and its ledger of sales, spends, releases and refunds. The owner can issue a card by hand with an amount and an optional recipient, and disable a card. The code of a hand-issued card is shown once, in the reply to the issue. See Gift cards below.
- **Refunds** (owner): full or part, through Stripe, with an optional "put items back in stock" that returns the chosen quantities of counted lines in the same step as the refund is recorded. A failed Stripe call changes nothing. Cancelling a paid order can refund what is left and restock in one step. A refund made in the Stripe dashboard is recorded from the `charge.refunded` event: it raises the refunded amount, marks the order refunded when nothing is left, writes a timeline entry and emails the buyer, once per refund. It does not put stock back.
- **CSV** (owner): the Download buttons for orders, stock and reports save a file; on a Hatamoto without the download bridge the CSV is shown in a box to copy instead. The customers export stays a copy box. The orders file holds at most 5000 orders and about 1.25 MB; a longer list is refused with a hint to search the All tab, then export: the file holds the orders the search finds (number, name or email, dates, status, tag, discount code). Other CSV files over about 4 MiB are refused with a hint to narrow the range or filter. Orders columns: `number`, `created_utc`, `status`, `method`, `name`, `email`, `phone`, `address_line1`, `address_line2`, `city`, `state`, `postal_code`, `country`, `items`, `subtotal`, `discount`, `delivery`, `tax`, `total`, `refunded`, `currency`, `note`, `region`, `address_check`. Cells that start with `=`, `+`, `-` or `@` are prefixed with `'`. It holds personal data: handle it as such.
- Shipping in parcels: in the order detail choose how many of each line go in this parcel and add an optional tracking link, which must be an `https` address without a user name. An order with items left is "Partly shipped" and stays open for refunds and withdrawals; the buyer gets one email per parcel listing that parcel's items. The order counts as shipped, and its withdrawal window starts, when the last item has gone. A quantity above what is left, after earlier parcels and restocked refunds, is refused. If the rest will never go out, for example a back-ordered item that was refunded, "Nothing more to send" on a partly shipped order marks it shipped as of its last parcel, with no email.
- Bulk actions: tick orders in a list (up to 50) to mark them shipped, every remaining item and no tracking link, or to print their slips one after another, one per page. Orders that cannot ship, such as collection orders, are skipped and reported.
- Timeline, notes and tags: the order detail lists payments, status changes, refunds, sent customer emails and staff notes, newest first, each marked "by you", "by a team member", "Stripe" or "buyer". A staff note is never shown to the buyer, in an email or on the order page. Tags (up to 10 per order, 30 characters each) are for your own filtering.
- **Stock**: one row per variant with the on-hand count to edit in place. A count below the units held in open checkouts is refused. "Stop tracking" lets a variant sell without limit; untracked variants never reserve or run out. A product whose max per order does not fit its step or minimum is flagged. The product itself is edited in Content.
- **Products**: one row per product, opened into its options and variant grid (see Variants below). The owner edits options, prices, compare-at prices, SKUs, the tax class of each row (standard, reduced or zero; it applies when the tax mode is table) and the at-zero rule, and archives variants. Editors see the same grid and change stock counts only. "Edit content" opens the product in the editor on cores that support it, and is plain text on older ones. Each row has a History button with its newest 20 stock changes.
- **Reports** (owner): sales, orders, average order, refunds, discount codes used, top products, gift card balance owed and stock value at cost, for a range of up to 366 days (the last 30 days by default). Days and months follow the site time zone; where the Hatamoto does not share it, the tab says it uses UTC. Bars show days for 92 days or fewer, else months. Download CSV saves one row per day with a totals row.
- **Products import** (owner): the Products tab has an Import panel for a Shopify or WooCommerce product CSV.
  1. Choose the source and pick the file, or paste it.
  2. Check file runs a dry run: it counts the products and variants and lists skipped rows with their line and reason. Nothing is written.
  3. Start import stages the products. The panel then shows "Batch 1 of N" with a button that starts the `import_products` run; your Hatamoto asks you to confirm.
  4. Review and publish the changes under Changes. Variants and stock are applied once the product pages exist.
  Images are not imported. Limits: 2000 rows a file, 3 options and 250 variants per product; a product over a limit is skipped and named. A product that already exists is left as it is: variants and stock are written only to the products the import creates, once you publish the changes. Staged rows are kept 30 days.
- **Low-stock email**: once a day, on the first hourly check at or after the **Low-stock hour** (site time zone, minutes rounded down to the hour; UTC on a Hatamoto that does not share the zone), the owner gets a list of tracked variants at or below the **Low-stock threshold**, only when the list is not empty and differs from the previous day's check (a check that sent nothing still counts as the previous one).
- **Delivery** (owner): zones (at most 10) with countries, up to 5 rates and an optional "Only these regions" list of up to 50 state codes or postcode starts, each included or excluded; up to 3 pickup places. A rate is priced flat, by the total weight of the order (grams) or by the order value, in up to 8 bands: the first band starts at 0, each starts where the one before ends and the last has no upper limit. Weight rates need a weight on the product or variant; Stock flags lines without one. A rate with postcode starts is local delivery: it is offered only when the buyer's postcode begins with one of them (spaces and case are ignored), and a minimum order hides any rate below that subtotal, with a "Local delivery from" hint at checkout. The postcode is checked at checkout only, not against the address Stripe collects.
- **Tax** (owner): the tax table, one row per country or per state with a standard and a reduced rate and whether shipping is taxed. It is used when the tax mode is `table`. With an empty table the one-rate setting is shown as a row you can save. The mode and the VAT number switch are changed in Settings. In table mode prices that include tax keep their amounts and the tax is the part inside the total; prices that exclude tax get the tax added to the total, shown as a Tax line in Stripe Checkout, on the order page and in the emails. A place missing from the table is not taxed.

The Customers tab lists one row per email address, from the orders that are not yet anonymised: orders, amount spent and last order. The consent column reads "none recorded": the list does not show the review and newsletter ticks, which are stored on each order. The owner can export one person's data as JSON and CSV, to copy from boxes, or erase it, which anonymises all of that person's orders now in the way the retention job does. The address is sent in the request body and is never part of a URL.

## Emails

The owner edits the text of the 22 shop emails in **Shop / Emails**: 15 sent to buyers (order confirmed, downloads ready, gift card sent to the recipient, gift card receipt for the buyer, shipped, ready to collect, collected, refunded, cancelled, withdrawal received, the order lookup mail, the checkout reminder, the review request, the back in stock confirmation and the back in stock mail) and 7 sent to the owner (new order, paid but stock ran out, check the address, paid twice, withdrawal received, low stock, gift card alarm). Each email has a subject, an intro and a footer. A field left empty keeps the built-in text, and "Reset to default" clears all three.

- Placeholders: `{order}` (the order number), `{name}` (the buyer's name) and `{shop}` (the shop name). Any other text in braces stays as typed.
- Rules: the subject is one line of at most 150 characters; the intro and footer are at most 2000 characters each. Text is plain. Text with `://`, `www.` or `mailto:` is refused in every field. Each line break starts a new paragraph.
- The order lines, totals, address and links are always generated and cannot be edited.
- Order confirmed: the Order confirmation text setting is that email's default intro. Once you save an intro for it, your intro replaces the setting.
- Preview shows the subject and the text of the saved email on a fixed sample order; no real order is read. Save before you preview a change.
- "Send a test" mails the email on the sample order to the owner email, with "Test:" before the subject, at most 5 an hour. It needs the owner email set in Settings.

Only the owner can see or change any of this. Emails sent to the owner and the test mails are not added to an order's timeline.

## Events

The cart publishes four events after the order state is stored, for other plugins and for core webhooks (forwarded as `plugin.cart.<event>`). Amounts are minor units. No address, phone or name is ever sent, and no token: `cart.review_requested` carries only a hash of each review token.

- `cart.purchase`: an order is paid. This includes an order paid with no card charge (zero total, a gift card covering it) and a paid order whose stock ran out (`paid_short`).
- `cart.shipped`: a parcel is sent, once per parcel. A collection order has no parcel and gives no `cart.shipped`.
- `cart.refunded`: a refund is made in the admin or on the Stripe dashboard, once per refund. A refund onto a gift card only, and a cancel with no money returned, give none.
- `cart.review_requested`: a review request email was sent, once per order, with one token hash per product so a ratings plugin can mark verified buyers. It is published by the background job a few minutes after the email.

Every payload has an `event_key` (`<event>-<order id>-<number>`, also the delivery key). Delivery is at least once and not ordered, so a receiver dedupes on `event_key`. The only personal fields are `email` in `cart.purchase` and `tracking_url` in `cart.shipped` (a carrier link can hold a postcode), and only receivers that hold `events.personal` see them.

```json
{"event_key":"cart.purchase-42-1","order_ref":"HL-1042","currency":"GBP","total":3295,"discount_total":0,"shipping_total":395,"tax_total":549,
 "lines":[{"product_id":"p-1","variant_key":"m","sku":"POT-M","title":"Clay pot","qty":2,"unit":1450}],
 "email":"buyer@example.com","newsletter_consent":false}
```

```json
{"event_key":"cart.shipped-42-7","order_ref":"HL-1042","lines":[{"product_id":"p-1","variant_key":"m","sku":"POT-M","title":"Clay pot","qty":2,"unit":1450}],"tracking_url":"https://tracking.example.com/abc"}
```

```json
{"event_key":"cart.refunded-42-3","order_ref":"HL-1042","currency":"GBP","amount":1450,"lines":[],"source":"dashboard"}
```

```json
{"event_key":"cart.review_requested-42-1","order_ref":"HL-1042","items":[{"product_id":"p-1","token_hash":"50d858e0985ecc7f60418aaf0cc5ab587f42c2570a884095a9e8ccacd0f6545c"}],"expires_at":"2027-02-22T09:00:00Z"}
```

Example receiver, in a separate plugin (`"subscribes": ["cart.purchase"]` in its `plugin.json`):

```go
func init() {
	guest.OnEvent("cart.purchase", func(ev sdk.EventDelivery) error {
		var p struct {
			EventKey string `json:"event_key"`
			OrderRef string `json:"order_ref"`
			Total    int64  `json:"total"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil
		}
		// dedupe on p.EventKey, then act
		return nil
	})
}
```

## Variants

A product has up to three options (at most 20 values each) and at most 250 variants, one per combination. The Products tab builds the grid from the options. The first time a product is opened there, the variant list of its entry is copied into the plugin's own table, once. Until then, and for any product without rows in the table, the entry's variants stay in use (at most 100). An entry with more variants than one option takes (20) is not copied: the Products tab shows a notice instead of the grid and refuses option saves until the entry is reduced.

A variant's price, SKU, barcode, weight and image fall back to the product's when left empty: an empty price means "the product price", so changing the product price still reaches such variants. Removing an option value archives its variants instead of deleting them, so orders, stock and history keep pointing at them, and adding the value back restores the same variants.

Roles: the owner edits options, prices, the tax class (used when the tax mode is table) and archive; editors can open the grid and set stock counts, nothing else. Cost is only ever sent to the owner and never appears on the site, in structured data or in the feed.

At zero stock a variant either stops selling (the default) or keeps selling. A keep-selling variant holds the units that are free; when the free units do not cover the quantity, the line is taken as back-ordered: it holds nothing, leaves the stock count unchanged and is marked on the order page and the packing slip with the variant's note (or "Back-ordered").

## Digital downloads

Needs a host with SDK 0.33 and private media storage.

1. In the media library of the site, make a private folder and upload the files into it. Files in a private folder have no public address.
2. In **Shop / Products**, set the variant's kind to Digital and pick up to 5 files. The picker lists private files only. A digital variant is not counted in stock, so it never sells out.
3. Optionally let the buyer name the price (below).

Buyers see the downloads on the order page once the order is paid, and the `download_ready` email links to it. Each click on a file makes a new link that works for 10 minutes and then redirects to the file; a repeat within those 10 minutes does not use up another download. A file can be downloaded `download_limit` times within `download_days` days. When a file is used up or has expired, the page says so. In the order detail the owner can reset the downloads of one line: the uses start again and the end date moves out by `download_days`. Signing the links needs the host's server secret; if signing fails, no download is counted.

A full refund or a cancel closes all the downloads of the order. A part refund leaves them open.

Right of withdrawal: when `withdrawal` is on and the cart holds a download, checkout asks the buyer to agree that the download starts now and that the right of withdrawal ends once it has. The tick is saved with the order, repeated in the confirmation email and on the order page. A line whose download has started cannot be withdrawn.

Pay what you want: a variant can have a minimum and a suggested amount. The buyer types an amount in the buy box, at least the minimum and at most 100 times the suggested amount. Cart, Stripe and the order use that amount.

A cart of downloads only skips delivery and collection, and Stripe is not asked for an address. Tax follows the tax mode: with the flat rate or the tax table, a digital-only order is taxed at the shop country, since no delivery country is known; turn on Stripe Tax to tax by the buyer's location.

## Gift cards

To sell a gift card, add a product and set the kind of a variant to Gift card in the Products tab. Make one variant for each fixed amount. For a free amount, add a variant that also uses pay what you want, with a minimum and a suggested amount. A gift card variant is not counted in stock and is never delivered, so it needs no weight or address. The buy box asks for the recipient's email, an optional message of up to 500 characters and an optional send date, from today to 365 days ahead (UTC). With no recipient the card goes to the buyer, and with no date it is sent when the order is paid.

When the order is paid the buyer gets a receipt. On the send date the recipient gets an email with the code. The code is made at that moment from the host's random source: 16 characters in groups of four. It appears in that email and nowhere else. The plugin keeps only a hash of it and the last four characters, so nobody can read a code back, not even the owner. If a mail never arrives, disable the card in Shop / Gift cards and issue a new one. A card cannot be spent before its send date.

A buyer pays with a card in the cart. One card applies to one order. The card pays the part of the order it can cover, and Stripe takes the rest. When the card covers everything, the order still goes through Stripe with nothing to pay, so that Stripe collects the delivery address. A gift card line is not taxed, gets no discount and does not count towards free delivery.

The page `/gift-card` lets anyone check a balance. Wrong codes are counted for each cart cookie and each hour. After 5 wrong codes the lookups of that cart stop answering until the next hour, and an unknown, expired or disabled code always gets the same answer. If wrong codes for the whole site pass 200 in an hour, the owner gets one alarm email at most once an hour. A shop kit needs a page with the path `/gift-card` and the cart block; the retail kit has one.

If the shop uses Stripe Tax, a card must cover a whole order. Stripe sees such an order as nothing to pay and records no tax on it, so account for the VAT of orders paid with a card yourself. Gift cards are sold as untaxed vouchers.

A refund goes to Stripe first, up to what the buyer paid by card, and the rest goes back to the gift card. In the refund dialog the owner can also take back gift cards sold on that order. A card is taken back only while it is untouched, and it is disabled. The setting Gift card expiry (months) sets the end date of cards sold or issued after the change.

## Collections

A collection groups products. The Collections tab lists them with the number of products each holds, and the owner creates, edits and deletes them; editors can look but not change. A shop has up to 100 collections. One built-in collection, `all`, holds every published product; it is always published and cannot be edited or deleted.

A collection made by rules holds the published products that match up to 12 rules, either all of them or any of them. A rule is one of: a category or tag (its kind and slug), a brand, a price range (lowest and highest, in the shop currency, either may be left empty), on sale (a compare-at price above the price), in stock, or published within the last 1 to 365 days. A collection with no rules holds every published product. A hand-picked collection holds up to 500 products chosen from a list of the shop's products and kept in the order set with the Up and Down buttons. Draft products are shown in the picker with their status and are left out of the page until they are published.

Buyers see collections on the `collections` page. Without a choice it lists the published collections. `/collections?c=<slug>` shows one: its title and description, a filter form that works without script (lowest and highest price, in stock only, and a choice per option position), a sort choice (newest, price low to high, price high to low, title, and collection order for a hand-picked one), the product count, 24 products per page and links to the other pages. An unknown or draft slug shows the list again. A price is read as whole units of the shop currency. Where a page exists at `/collections/<slug>` the same block is added there too; a clean address for every slug needs support in the host and is not part of this release.

The `products` source of the page builder takes three more settings: `collection` (a slug), `related_to` (a product id: products that share a collection with it first, then products with the same category, newest first, at most 12, never the product itself) and `sort`. The older `category` and `ids` settings work as before.

Which products a collection holds is worked out from the whole catalogue and kept. A product or variant change, or an import, marks every collection as out of date; the five-minute upkeep job then works it out again, and a kept result is also worked out again after an hour. Viewing a page never recomputes it, so collection pages and page builder grids can lag a product change by up to about five minutes, the shop's upkeep interval. A new collection shows right after you save it, or at the latest within that interval; until then a page builder grid for it is empty. Stock is never kept: "in stock only" and the stock notes always read the live counts. Each plugin instance keeps the decoded list of the collections it has shown and only checks that it is current, so a collection view does not move the whole list again.

Search engine features for collections are not in this release: filtered views are not yet marked noindex, and there is no collection structured data (JSON-LD) yet. They need a change in the host and will follow.

## Cart summary for themes

`GET /p/cart/summary` answers JSON for the visitor's cart, for a header cart count or a mini cart: `count`, `lines` (up to 50, each with `title`, `variant_label`, `qty` and `price_text`), `subtotal_text` and `currency`. It reads the cart cookie, sets no cookie, sends `Cache-Control: private, no-store` and answers `count: 0` without touching the database when the visitor has no cart.

## A5 manual round trip

Run this with Stripe test keys before relying on a new site. You need the [Stripe CLI](https://stripe.com/docs/stripe-cli), a site running the plugin and a product with stock.

1. Put the test secret key in the settings. Run `stripe listen --forward-to https://<your site>/p/cart/stripe/webhook` (for a local site, `http://localhost:<port>/p/cart/stripe/webhook`) and paste the `whsec_...` it prints into the webhook secret setting.
2. Set the owner email. Add a product to the cart, go to `/checkout`, choose delivery, tick the boxes and continue to the pay step, then pay with card `4242 4242 4242 4242`, any future date, any CVC.
3. Stripe sends you back to `/order?t=...&new=1`: it shows "Order <prefix>N · paid" and the thank-you line. If it says "We are confirming your payment", refresh once.
4. Within a minute or two the customer confirmation and the owner notice arrive (the mail job runs every minute). Each arrives once.
5. Repeat with collection to check the pickup card and steps.
6. Open `/order?t=00000000000000000000000000000000`: it shows "Order not found."
7. Optional: replay the event with `stripe events resend <evt_id>`; nothing is booked or mailed twice.

The Go tests cover the same path with signed test-event fixtures (`TestA5CheckoutToPaidOrderAndMail`).

## Cookies

Both are strictly necessary and set only when the visitor changes the cart or a form is refused.

- `cart` (`hmp_cart_cart`): a random 128-bit id naming the visitor's cart, 30 days.
- `msg` (`hmp_cart_msg`): one short message code after a refused form post, 60 seconds, cleared when shown.

## Data kept

Carts, cart lines and an optional order note, in `plugin_cart`. The catalogue stores no personal data (a note is free text the visitor writes). A cart is pruned 30 days after its last change.

Orders, their lines, the delivery zones and pickup points, the product options and variants, the stock history (change, reason, order number and the staff member's id, or "system") and the mail queue are kept in the same schema. A paid order holds the name, email, phone and delivery address Stripe collected; card data never reaches the site. Queued mail is deleted once sent.

A paid digital line has one `downloads` row per file, holding the media id, the use count, the end date and a hash of the link token. It holds no personal data and goes with its order.

Email texts you save are kept in `mail_texts` (the texts, the id of the person who saved them and the time). `mail_limits` holds the hourly counters that cap lookups and test sends: the key is a hash of the address, never the address, and rows are deleted after 2 hours.

A gift card has one `gift_cards` row with the hash of its code, the last four characters, the balance, the recipient's email and message and the dates, and a ledger row in `gift_card_moves` for every change. The recipient's email is cleared by the retention job. Failed code counters in `gift_card_fails` are deleted after 2 hours.

A buyer who ticks the box on the checkout page gets one reminder: the plugin keeps the cart id, the address, the time of the tick and the send and unsubscribe times in `reminders`. A visitor who asks to hear when a sold out variant is back keeps an address, the time of the confirmation and the send and unsubscribe times in `stock_alerts`. An alert that is not confirmed is deleted after 7 days (a day if its confirm mail was never sent). Both are deleted 12 months after they were sent or unsubscribed, when the cart is pruned or its order is anonymised (reminders), and when the owner erases the customer. A paid order deletes the reminder of its cart.

The event queue (`event_queue`) holds one row per event: its name, the order, a reference row and the key, and no personal data (the payload is built from the order when the event is sent). Sent rows are deleted after 7 days. A buyer who ticked the review box has one row in `review_requests` (the send and unsubscribe times and the hash of the unsubscribe token) and one row per product in `review_tokens` (the hash of the link token, its end date and a use time); both are deleted when the order is anonymised. The two checkout ticks are stored on the order as times (`review_consent_at`, `news_consent_at`).

A signed-in member's orders keep the member's per-plugin subject (a pseudonym from the access provider), cleared when the order is anonymised. With **Stripe customer per member** on, `stripe_customers` holds the subject, the Stripe mode, the customer id and the time; it is deleted when the owner erases the customer and when the member's last kept order is anonymised. The customer record at Stripe is the owner's to remove in the Stripe dashboard.

A withdrawal request stores the time, the chosen lines and nothing else: no name or address of its own.

Orders older than **Keep order contact data (years)** are anonymised by the five-minute upkeep job: name, email, the email typed at checkout, phone, delivery address, region, note and tracking link are cleared, the email hash kept for once per email limits is cleared, the tracking links of parcels and the text of staff notes are cleared, and the reason of any withdrawal is cleared, and so is the member subject. Lines, amounts, dates, countries and the payment reference stay for the accounts. A second run changes nothing.

## Pages

- `/checkout` asks for the buyer's email (required). It is saved on the order, sent to Stripe as the customer email and used for once per email limits.
- `/orders` shows a form where a buyer types an email address. Whatever is entered, the answer is a redirect to `/orders?sent=1`, which says that an email is on its way if the address has orders. If it does, one email lists links to its orders of the last 2 years (at most 20). The address gets at most 3 lookups an hour and the site 20, so a burst of lookups can pause lookups for the rest of the hour. The lookup email is sent at once, not queued, and the address is not stored. A shop that uses a kit needs an `orders` page with the cart block; the retail kit has one.
- `/account` is the access provider's account page: with a signed-in member that has orders, cart appends an Orders block with the last 10 paid orders (matched by the member's subject or verified email) and a Reorder button for each, and a link to `/orders` when there are more. Reorder adds the available lines of that order to the cart at today's prices and says how many were skipped. The page is uncached. With no provider or a provider that shares no identity, nothing is added.
- With a signed-in member, `/checkout` shows the verified account email read-only ("from your account") and the order is saved with it.
- Every `/products/*`, `/cart`, `/checkout`, `/order` and `/orders` view is uncached (`private, no-store`).
- The theme's single-product layout must print the page blocks (`.Blocks`) so the buy box shows.
- A product edited with builder-only page content gets no buy box: the host skips the page filter for it.
- Locale-prefixed product URLs (`/fr/products/...`) get no buy box.
- Static hosting cannot keep a cart.
- The theme's base layout must call the plugin-head slot so `assets/plugin.css` is linked.

## Build

From the repository root: `scripts/build-plugin.sh plugins/cart`.

## License

Apache-2.0.

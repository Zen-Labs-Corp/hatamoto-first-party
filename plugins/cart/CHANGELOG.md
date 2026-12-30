# Changelog

## 0.4.2 (unreleased)

- The orders export holds at most 5000 orders and about 1.25 MB per file (it was 10000 orders). A bigger file could fail and pause the shop's other pages for up to 30 seconds. A refusal now names the limit and says to search the All tab by date or status, then export again.
- The export follows the All tab search (number, name or email, dates, status, tag, discount code): the file holds the orders the search finds.
- The mail job runs every minute (it was every five), so order mail goes out at the pace the hourly mail limit allows.
- While order mail waits for the mail limit, review requests, reminders and stock alerts wait too.
- No new permission, setting or migration.

## 0.4.1 (unreleased)

- The orders export (orders.csv) is built batch by batch instead of holding every order and several copies of the file, so a shop with thousands of orders can download it from a small instance. A list over the row or size limit is still refused with the same message, now as soon as the limit is passed.
- Placing an order and paying free the memory the instance keeps for collection pages first, so checkout no longer fails when the instance has been busy with browsing. Collection pages rebuild their lists from the stored copy afterwards.
- The product import dry run frees that memory too and reads only the id and slug of existing products. The import limit of 2000 rows is unchanged.
- No new permission, setting or migration.

## 0.4.0 (unreleased)

- Needs Hatamoto core with SDK 0.35 (the manifest asks for ^0.35); a host outside that range refuses the plugin.
- Four events other plugins and core webhooks can use: `cart.purchase` (an order is paid), `cart.shipped` (a parcel is sent), `cart.refunded` (a refund is made) and `cart.review_requested` (a review request email was sent; one hash of each product's review link token, never the token, no personal data). Each carries an `event_key` to dedupe on. The buyer's email and a parcel's tracking link are only passed to receivers that were granted personal data.
- A review request email, off by default (setting `review_requests`, then `opt_in`): buyers who tick the box at checkout get one email, `review_after_days` (default 7) after the order shipped plus the grace days, or after it was collected, with a link per product. It has an unsubscribe link and counts toward the hourly recovery mail limit. The email text is editable under Shop / Emails.
- Two optional checkout ticks, never pre-ticked: the review request tick (with `review_requests` on) and a newsletter tick (setting `newsletter_tick`, default off) whose answer is passed in `cart.purchase`.
- Three new settings: `review_requests`, `review_after_days` and `newsletter_tick`.
- New tables for the event queue and the review requests (migration 016).
- The product feed is served from the stored copy only. A background job (`refresh`, every minute) rebuilds it, so a change shows in the feed within a minute, and a request never builds it. Until the first copy exists the feed answers 503, and many feed requests no longer hold up adding to the cart or checkout.
- Collection pages keep the filtered and sorted list of each view, read stock for the shown page only, and recompute the list after a product or stock change. A collection whose list is missing is built by the background job, and until then its page says the collection cannot be shown right now.
- Saving a collection no longer reads the whole catalogue. Its product count shows once the background job has built the list.
- The Products tab lists every product (it stopped at 2000), read page by page. A shop over 10000 products, or a read that takes too long, gets a clear message instead of a partial list.
- The plugin may run 8 instances at once (was 4) with up to 24 MiB of memory each (was 16), at most 384 MiB in total.
- New permissions `access.read` and `access.identity` (a warning permission): existing installs are asked to grant them when they update.
- The members account page (/account) lists the member's last 10 orders with a Reorder button. It needs an access provider that shares identity; the members plugin in this repository does not share identity yet.
- Reorder puts the order's available items in the cart at today's prices and says how many could not be added.
- Checkout fills the email from the member's account.
- New setting `stripe_customer` (off by default): one Stripe customer per member, so Link and saved cards work.
- Discounts and automatic offers can be limited to members, paid members or tiers (member prices).
- The member subject on orders and the Stripe customer map (migration 017).

## 0.3.2 (2026-12-24)

- The gift card balance page (/gift-card) shows the balance form on a plain visit. Before, it fell back to "Gift cards are not available on this page right now" except for the one view right after a code was checked. Shops with a gift card validity period set were not affected.
- No new permission, setting or migration.

## 0.3.1 (2026-12-24)

- Collection pages stay fast on large catalogues: each plugin instance keeps the decoded member list and only checks that it is current, and the in-stock filter reads stock only for the products that pass the other filters.
- A collection that cannot be shown right now (a host error, or its list is still being built) now says so instead of showing an empty page.
- The product feed (/p/cart/feed.xml) is built once and stored, then served from the stored copy. It is rebuilt after a product, variant or import change, when the feed settings change, and at least every 60 minutes; only one build runs at a time. Many simultaneous feed requests no longer take the shop down.
- New tables for the stored feed (migration 015). No new permission.

## 0.3.0 (2026-12-24)

- Needs Hatamoto core v1.5.6 or later (SDK 0.33; the manifest asks for ^0.33); a host outside that range refuses the plugin.
- New permissions `media.read` and `media.private`. Existing installs are asked to grant them when they update.
- Digital variants: a variant can be set to Digital and given up to 5 files from a private media folder. Digital variants are not counted in stock.
- The order page lists the downloads of a paid digital line. Each file can be fetched a number of times within a number of days after payment (new settings `download_limit`, default 5, and `download_days`, default 30). Every click makes a fresh link that works for 10 minutes; no file has a public address.
- A new `download_ready` email tells the buyer the downloads are ready. The shop now has 15 editable emails.
- The owner can reset the downloads of one order line from the order detail.
- A full refund or a cancel closes the order's downloads; a part refund leaves them open.
- Digital content consent: when the right of withdrawal is on and the cart holds a download, checkout asks for the EU consent tick. It is saved with the order and repeated in the email and on the order page. Once a download has started, the line can no longer be withdrawn.
- Pay what you want: a variant can set a minimum and a suggested amount. The buyer types an amount of at least the minimum and at most 100 times the suggested amount.
- A cart of downloads only skips delivery and does not ask Stripe for an address.
- Checkout and the pay restart now send the buyer straight to Stripe's payment page. The pay step page stays as a fallback and as the page shown after a cancelled payment.
- Gift cards: a variant can be a gift card with a fixed or free amount, a recipient, a message and a send date. The recipient gets the code by email on that date, and it is shown nowhere else.
- A buyer can pay part or all of an order with a gift card, one card per order. With Stripe Tax a card pays whole orders only, and such orders show no tax at Stripe.
- A refund goes to Stripe first and the rest goes back to the gift card. The owner can take back a sold card that is still untouched.
- New page `/gift-card` checks a balance, with a limit on wrong codes for each cart and a site-wide alarm email to the owner.
- New Shop / Gift cards tab: issue a card, disable one and read its ledger. New setting `gift_card_expiry_months`, default 0 for no expiry.
- The shop now has 18 editable emails: gift card sent, gift card receipt and the owner's gift card alarm are new.
- Checkout reminder: the checkout page has an unticked box asking for one email if the buyer does not finish. After `remind_after_minutes` (setting, default 60, 30 to 1440) without payment, one email goes out with a link that restores the cart and a one-click unsubscribe. Paying deletes the reminder.
- Back in stock: a sold out variant shows an email form. The address is confirmed by a link in a first email; nothing else is sent to an unconfirmed address. When the variant is back in stock the confirmed address gets one email, with an unsubscribe link.
- The mail has `List-Unsubscribe` headers on an `https` shop. The three mails together are capped at 120 an hour; the confirm mail at 20 an hour. The new pages `/unsubscribe` and `/alert` hold the buttons; opening a link in a mail never changes anything.
- Orders has a Not paid tab: the checkouts of the last 30 days that were cancelled or ran out of time, with the reminder state.
- Reminder and alert rows are deleted 12 months after they were sent or unsubscribed, unconfirmed alerts after 7 days, and with the cart or the customer erase.
- The shop now has 21 editable emails: the checkout reminder and the two back in stock mails are new.
- New Shop / Reports tab (owner): sales, orders, average order, refunds, discount codes used, top products, gift card balance owed and stock value at cost, by day or month in the site time zone, with a CSV.
- CSV buttons now save a real file; if the host's download bridge is missing or refuses, the copy box stays.
- New stock CSV: every variant with on hand, reserved, available, cost and value.
- The CSV size limit is now about 4 MiB.
- The low-stock hour is read in site time. Existing values are kept and now mean site time; on the day of the update one email may be skipped or sent twice.
- Product import from a Shopify or WooCommerce CSV through the `import_products` run, with a dry run first. Images are not imported.
- Migration 014: `refunds.created_at` (backfilled approximately for older refunds) and `import_items`, kept 30 days.
- Not in this release: clean `/collections/<slug>` addresses, which need SDK 0.34.

## 0.2.0

- Orders can be searched by number, name or email and filtered by date, status and tag.
- Discount codes and automatic offers (Shop / Discounts, owner only): percent, fixed amount or free delivery; the whole order, chosen products or collections; a minimum spend or quantity; start and end dates (UTC); a total number of uses and once per email. The cart shows a code box and the discount before payment; Stripe gets one single-use coupon per payment attempt, which is removed afterwards. New setting `discount_codes` turns codes and offers off. While a code or offer is active, Stripe's promotion code box is not shown, because Stripe takes one or the other.
- Checkout asks for the buyer's email and passes it to Stripe as the customer email.
- Orders can be filtered by discount code on the All tab.
- Orders ship in parcels: choose the quantity of each line, add an `https` tracking link, and the buyer gets one email per parcel. The new status "Partly shipped" has its own tab; the withdrawal window starts at the last parcel. Tracking links must now be `https`.
- Each order has a timeline of payments, status changes, refunds and sent emails, plus staff notes that buyers never see, and up to 10 tags.
- Bulk actions: mark up to 50 orders shipped, or print their slips one per page.
- Refunds made in the Stripe dashboard are recorded from the new `charge.refunded` webhook event. Enable it on the endpoint; a restricted key needs Refunds: read.
- A Customers tab lists customers by email. The owner can export one person's data or erase it with the same anonymising the retention job uses, which now also clears parcel tracking links and staff note text.
- `GET /p/cart/summary` returns the visitor's cart as private JSON for theme scripts.
- Names for the coming cart features are fixed in the contract.
- Delivery rates can be priced by weight or by order value in bands, and the Stock screen flags lines without a weight when a weight rate is in use.
- Local delivery: a rate can be limited to postcode starts and a minimum order. Checkout asks for the postcode when a local rate is offered and hides a rate below its minimum with a hint.
- Tax table: a new owner-only Tax tab holds the rates per country or state, standard and reduced, with shipping taxed or not. New settings `tax_mode` (`flat`, `table` or `stripe`) and `tax_id_collection` (a VAT number field at payment).
- Every Stripe line and the delivery option now say whether prices include tax. With prices that exclude tax and the tax table, the tax is added to the total and shown as a Tax line, on the order page and in the emails.
- Products can have up to three options (for example colour and size) and up to 250 variants, edited on the new Products tab. The product entry's variant list is copied in the first time a product is opened there and stays the fallback.
- Each variant can keep selling at zero stock with its own note. Such order lines are marked back-ordered on the order page and the packing slip. A new setting, "New variants at zero stock", sets the rule for variants added later.
- Every stock change (sale, refund restock, count, import) is kept with who made it. The newest 20 show under each Stock row and in the Products grid.
- A variant can have its own tax class (standard, reduced or zero), set per row in the Products grid by the owner and used by the tax table at checkout.
- The buy box offers one choice per option and a table of every combination for up to 12 variants.
- Product structured data and the product feed read variant prices, compare-at prices and barcodes, and mark pre-order variants.
- Shop / Emails (owner only): edit the subject, intro and footer of each of the 14 shop emails with the placeholders {order}, {name} and {shop}, preview them on a sample order and send a test to the owner email (5 an hour). Texts are plain, at most 150 characters for the subject and 2000 for the intro and footer, and links are not allowed. The order lines, totals, address and links stay generated. An intro for Order confirmed replaces the Order confirmation text setting.
- A new /orders page lets buyers type their email and get one email with links to their orders of the last 2 years (up to 20). The page gives the same answer whether or not the address has orders; at most 3 lookups per address and 20 per site an hour. Shops using a kit need an `orders` page with the cart block (the retail kit adds it).

- Collections: group products by up to 12 rules (category or tag, brand, price range, on sale, in stock, newest) or by hand with an order set by Up and Down buttons, in a new Collections tab. Editors can look; only the owner changes them. The built-in "all" collection holds every published product.
- The collections page lists the published collections, and `/collections?c=<slug>` shows one with a price, in-stock and option filter and a sort choice that work without script, 24 products per page. Where a page exists at `/collections/<slug>` the collection shows there too.
- The page builder `products` source takes `collection`, `related_to` and `sort`.
- Not in this release: search engine features for collections (noindex on filtered views, collection structured data). They need a change in the host.

## 0.1.2

- The buy box shows a "Quantity" label on the quantity box.
- Error notices in the buy box, the cart, checkout and the pay step are announced to screen readers. At checkout the error also takes focus, and when a tick is missing the unticked boxes are marked as needing a tick. The notices shown at checkout when the cart needs changes, or when the cart is empty, are not announced yet.
- The cart's minus, plus and Remove buttons name the item they act on.
- Order steps not reached yet keep full text contrast.
- The Stock and Delivery admin screens name every quantity and rate field.

## 0.1.1

- The product summary is a plain-text box in the editor instead of the rich-text editor.
- Product structured data, the listings feed and builder cards show the summary as plain text, also for summaries saved with HTML before this version.
- Product structured data carries the cart's offer in the shop currency and replaces the generic offer the site adds from the price; with no readable stock there is no offer.

## 0.1.0

- First release.

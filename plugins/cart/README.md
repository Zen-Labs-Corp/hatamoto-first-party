# cart

Sell products from your own site: buy box with variants and live stock, cart, Stripe Checkout, delivery or collection, orders and refunds.

The buy box with variants and live stock on product pages, the cart page with its lines, subtotal and note, and the routes behind them (`/p/cart/add`, `/update`, `/remove`, `/note`). Prices, purchase rules and links always come from the product entry, never from a form. Checkout, payment, the order page and the order emails are described below. The shared names are in [CONTRACT.md](CONTRACT.md). `kit-schemas/product.json` is the reference product content type: kits create the type and must ship this file's schema unchanged (it is not packed with the plugin).

## Permissions

- `entities.read`: reads product entries (price, variants, purchase rules, path).
- `db`: the plugin's own `plugin_cart` schema: carts, cart lines and the stock table (read only here).
- `settings`: reads the plugin's own settings (currency, tax, Stripe keys, order texts).
- `http.fetch`, host `api.stripe.com` only: opens and closes Stripe Checkout sessions.
- `mail.send`: the order confirmation and the notices to the owner.
- `log`: one warning line when an upkeep or mail step fails (step and error code only, never a key or a body).

## Settings

- **Stripe secret key** (`sk_...` or restricted `rk_...`) and **Stripe webhook secret** (`whsec_...`): both are write-only. With a test key (`sk_test_`, `rk_test_`) the pages show a "test mode" banner. Without both, checkout stays closed.
- **Owner email**: receives the new order, stock-ran-out and address-check notices. Leave it empty and those are not sent (the customer's confirmation still is).
- **Order confirmation text**: added to the customer's email. **Order prefix** (for example `HL-`), **Shop name**, **Sender name**, **Terms path** (default `/terms-of-sale`), **Hold minutes** (30 to 60), tax and promotion code options.

## Set up payments

1. The theme's page for `/checkout` must exist (kits ship it) and the site address must be set: Stripe sends buyers back to the site's own address, never to one taken from the request.
2. In the Stripe dashboard add a webhook endpoint `https://<your site>/p/cart/stripe/webhook` and enable these events: `checkout.session.completed`, `checkout.session.async_payment_succeeded`, `checkout.session.async_payment_failed`, `checkout.session.expired`.
3. Paste the endpoint's signing secret (`whsec_...`) and your secret key into the settings. Start with test keys.

## Orders

Checkout holds the stock for the hold time, then opens a Stripe Checkout session. The payment is booked only from a signed webhook event, and only for the order the event names: lines and totals always come from the stored order. A hold that lapses is released by the upkeep job; a payment that still arrives later takes the stock again when it is free, otherwise the order is marked paid-short and the owner is told to refund or back-order it. A delivery address outside the regions of the order's delivery zone flags the order "Paid, check address".

The buyer's page is `/order?t=<token>`: the token is a random 128-bit secret in the link of the confirmation email, and a wrong or garbled token shows "Order not found." The page is uncached.

## A5 manual round trip

Run this with Stripe test keys before relying on a new site. You need the [Stripe CLI](https://stripe.com/docs/stripe-cli), a site running the plugin and a product with stock.

1. Put the test secret key in the settings. Run `stripe listen --forward-to https://<your site>/p/cart/stripe/webhook` (for a local site, `http://localhost:<port>/p/cart/stripe/webhook`) and paste the `whsec_...` it prints into the webhook secret setting.
2. Set the owner email. Add a product to the cart, go to `/checkout`, choose delivery, tick the boxes and continue to the pay step, then pay with card `4242 4242 4242 4242`, any future date, any CVC.
3. Stripe sends you back to `/order?t=...&new=1`: it shows "Order <prefix>N · paid" and the thank-you line. If it says "We are confirming your payment", refresh once.
4. Within five minutes the customer confirmation and the owner notice arrive (the mail job runs every five minutes). Each arrives once.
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

Orders, their lines, the delivery zones and pickup points, and the mail queue are kept in the same schema. A paid order holds the name, email, phone and delivery address Stripe collected; card data never reaches the site. Queued mail is deleted once sent.

## Pages

- Every `/products/*`, `/cart`, `/checkout` and `/order` view is uncached (`private, no-store`).
- The theme's single-product layout must print the page blocks (`.Blocks`) so the buy box shows.
- A product edited with builder-only page content gets no buy box: the host skips the page filter for it.
- Locale-prefixed product URLs (`/fr/products/...`) get no buy box.
- Static hosting cannot keep a cart.
- The theme's base layout must call the plugin-head slot so `assets/plugin.css` is linked.

## Build

From the repository root: `scripts/build-plugin.sh plugins/cart`.

## License

Apache-2.0.

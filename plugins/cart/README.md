# cart

Sell products from your own site: buy box with variants and live stock, cart, Stripe Checkout, delivery or collection, orders and refunds.

The buy box with variants and live stock on product pages, the cart page with its lines, subtotal and note, and the routes behind them (`/p/cart/add`, `/update`, `/remove`, `/note`). Prices, purchase rules and links always come from the product entry, never from a form. Checkout, payment and orders arrive in later releases. The shared names are in [CONTRACT.md](CONTRACT.md). `kit-schemas/product.json` is the reference product content type: kits create the type and must ship this file's schema unchanged (it is not packed with the plugin).

## Permissions

- `entities.read`: reads product entries (price, variants, purchase rules, path).
- `db`: the plugin's own `plugin_cart` schema: carts, cart lines and the stock table (read only here).
- `settings`: reads the plugin's own settings (currency, new product stock).
- `log`: one warning line when the upkeep job fails.

## Cookies

Both are strictly necessary and set only when the visitor changes the cart or a form is refused.

- `cart` (`hmp_cart_cart`): a random 128-bit id naming the visitor's cart, 30 days.
- `msg` (`hmp_cart_msg`): one short message code after a refused form post, 60 seconds, cleared when shown.

## Data kept

Carts, cart lines and an optional order note, in `plugin_cart`. No name, email, address or other personal data is stored by the catalogue (a note is free text the visitor writes). A cart is pruned 30 days after its last change. Stock is only read here.

## Pages

- Every `/products/*` and `/cart` view is uncached (`private, no-store`).
- The theme's single-product layout must print the page blocks (`.Blocks`) so the buy box shows.
- A product edited with builder-only page content gets no buy box: the host skips the page filter for it.
- Locale-prefixed product URLs (`/fr/products/...`) get no buy box.
- Static hosting cannot keep a cart.
- The theme's base layout must call the plugin-head slot so `assets/plugin.css` is linked.

## Build

From the repository root: `scripts/build-plugin.sh plugins/cart`.

## License

Apache-2.0.

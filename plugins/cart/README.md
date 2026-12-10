# cart

Sell products from your own site: buy box with variants and live stock, cart, Stripe Checkout, delivery or collection, orders and refunds.

Status: contract scaffold. No hook runs yet; the shared names are in [CONTRACT.md](CONTRACT.md). `kit-schemas/product.json` is the reference product content type: kits create the type and must ship this file's schema unchanged (it is not packed with the plugin).

## Permissions

None yet; each part adds its own, see CONTRACT.md section 2.

## Build

From the repository root: `scripts/build-plugin.sh plugins/cart`.

## License

Apache-2.0.

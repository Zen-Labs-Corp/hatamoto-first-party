# Cart contract

Canonical names for the cart plugin, the themes that style it and every kit that sells with it. Later releases may append; never rename or renumber.

The Phase/owner column names the part that ships each item: `contract`, `cart-catalogue`, `cart-checkout`, `cart-admin`, `cart-discovery`, `kits`, `themes`.

## 1. Plugin

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| name | `cart` | contract | manifest `name` |
| DB schema | `plugin_cart` | contract | one schema per plugin |
| version | `0.1.0` | contract | the contract scaffold declares it; first release after `cart-discovery` and `cart-admin` |
| `sdk` | `^0.30` | contract | no 0.31 feature needed; 0.31 adds only `access_provider` |
| description | `Sell products from your own site: buy box with variants and live stock, cart, Stripe Checkout, delivery or collection, orders and refunds.` | contract | 138 characters |

## 2. Permissions

All plain; nothing Handle-with-care. Each part adds its own to `plugin.json`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `entities.read` | permission | cart-catalogue | product entries |
| `terms.read` | permission | cart-discovery | category names in the feed and JSON-LD |
| `db` | permission | cart-catalogue | |
| `settings` | permission | cart-catalogue | |
| `log` | permission | cart-catalogue | |
| `http.fetch` | permission | cart-checkout | Stripe (host in section 3) |
| `mail.send` | permission | cart-checkout | order emails |
| `builder.data` | permission | cart-discovery | source `products` |

Never `entity_schema` (it would force `entities.write.own`), never `site.scripts`, `kv` or `http.fetch.any`.

## 3. `allowed_hosts`

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `api.stripe.com` | host | cart-checkout | |

## 4. `request_headers`

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `stripe-signature` | header | cart-checkout | webhook signature |

## 5. Cookies

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `cart` | browser `hmp_cart_cart` | cart-catalogue | random 128-bit id, 30 days (`max_age` 2592000), HttpOnly, SameSite=Lax, Secure on HTTPS, strictly necessary |

A public route response with a declared cookie is never shared-cacheable (core rewrites `public`/`s-maxage` to private, no-store), including `GET /feed.xml`. Set it with `set_cookies`, never a `Set-Cookie` header.

## 6. Page paths and kit pages

Manifest `page_paths` are exactly `/cart`, `/checkout`, `/order`; `page_path_prefixes` is exactly `/products/`. Request paths only: a locale prefix (`/fr/cart`) is not covered. Declared pages are `private, no-store`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `/cart` | kit page slug `cart` | cart-catalogue, kits | |
| `/checkout` | kit page slug `checkout` | cart-checkout, kits | |
| `/order` | kit page slug `order` | cart-checkout, kits | |
| `/products/` | prefix: entries of kit type `product` at `url_pattern` `/products/{slug}` | cart-catalogue | no kit page; a 404 under the prefix does not call the plugin |
| `/shop` | the `product` type's `archive_path` | kits, themes | served by core, NOT a page path; category term archives are core too |

## 7. `page_query`

Exactly four keys; first value only.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `t` | order token | cart-checkout, cart-discovery | `/order` |
| `step` | `pay` | cart-checkout | `/checkout`; the on-site "Review and pay" step |
| `new` | `1` | cart-checkout | `/order`, first view after payment |
| `w` | withdrawal step | cart-discovery | `/order`; values fixed by that part |

## 8. Public routes

Manifest path; served at `/p/cart<path>`; `public: true`, no roles. A redirect `Location` is always a same-site path.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `POST /add` | public | cart-catalogue | 303 to the product page or `/cart` |
| `POST /update` | public | cart-catalogue | 303 to the product page or `/cart` |
| `POST /remove` | public | cart-catalogue | 303 to the product page or `/cart` |
| `POST /note` | public | cart-catalogue | 303 to the product page or `/cart` |
| `POST /checkout` | public | cart-checkout | 303 to `/checkout?step=pay` |
| `POST /pay` | public | cart-checkout | restarts an expired payment |
| `POST /stripe/webhook` | public | cart-checkout | signed by `stripe-signature` |
| `POST /withdraw` | public | cart-discovery | |
| `GET /feed.xml` | public | cart-discovery | free listings feed, published products only, no personal data, switch `feed_enabled` |

## 9. Admin `ui` and admin routes

Manifest `"ui": {"title": "Shop", "roles": ["owner", "editor"]}` (cart-admin). Routes are served at `/api/v1/p/cart<path>`; owner+editor means roles `["owner", "editor"]`; owner means no `roles` key.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `GET /admin/orders` | owner+editor | cart-admin | |
| `GET /admin/orders/{id}` | owner+editor | cart-admin | |
| `POST /admin/orders/{id}/ship` | owner+editor | cart-admin | tracking URL |
| `POST /admin/orders/{id}/ready` | owner+editor | cart-admin | |
| `POST /admin/orders/{id}/collected` | owner+editor | cart-admin | |
| `POST /admin/orders/{id}/refund` | owner | cart-admin | full or part, restock tick |
| `POST /admin/orders/{id}/cancel` | owner | cart-admin | |
| `GET /admin/orders/{id}/slip` | owner+editor | cart-admin | packing slip print view |
| `GET /admin/orders.csv` | owner | cart-admin | personal data export |
| `GET /admin/stock` | owner+editor | cart-admin | |
| `POST /admin/stock` | owner+editor | cart-admin | |
| `GET /admin/zones` | owner | cart-admin | |
| `POST /admin/zones` | owner | cart-admin | |
| `GET /admin/pickups` | owner | cart-admin | |
| `POST /admin/pickups` | owner | cart-admin | |
| `GET /admin/status` | owner+editor | cart-admin | |

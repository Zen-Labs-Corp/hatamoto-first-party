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

## 10. Sections and kit page anchors

Plugin sections `sections/<type>.html` defining `section-<type>`, placed by `render.page`. Kit pages `/cart`, `/checkout`, `/order` carry a core `content` block with `props.anchor: "cart"` that the plugin replaces; the kit part adds `cart` to `scripts/kit-anchor-plugins.txt`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `cart_buy` | buy box on `/products/` entries | cart-catalogue | appended after the entry content |
| `cart_lines` | `/cart` | cart-catalogue | |
| `cart_notice` | one-line messages on any cart page | cart-catalogue | |
| `cart_checkout` | `/checkout` | cart-checkout | |
| `cart_pay` | `/checkout?step=pay` | cart-checkout | |
| `cart_order` | `/order` | cart-checkout | |
| `cart_withdraw` | `/order?w=...` | cart-discovery | |
| `assets/plugin.css` | stylesheet | cart-catalogue | minimal own CSS so the plugin is usable under any theme |

## 11. Builder source

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `products` | kind `items`, label "Products" | cart-discovery | |
| `category` | param, text | cart-discovery | term slug |
| `ids` | param, text | cart-discovery | comma-separated entry ids |
| `title` | item field | cart-discovery | product name |
| `url` | item field | cart-discovery | |
| `image` | item field | cart-discovery | |
| `id` | item `attrs` key | cart-discovery | entry id |
| `price_text` | item `attrs` key | cart-discovery | loops read `loop.item.attributes.price_text` |
| `availability` | item `attrs` key | cart-discovery | `in_stock`, `low`, `sold_out`, `untracked` |

Item fields follow core's builder item shape; see section 21.

## 12. Func

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `availability` | template `plugin_cart_availability <entry id>` gives plain text "Sold out" / "Only N left" / "" | cart-discovery | for theme cards and archives; a template that names it fails to parse on a site without cart, so themes guard it as their part decides |

## 13. Cron

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `maintain` | every `5m` | cart-catalogue | hook `on_cron_maintain`; prunes carts 30 days after the last change; cart-checkout expires holds |
| `mail` | every `5m` | cart-checkout | hook `on_cron_mail`; the mail queue |
| `daily` | every `1h` | cart-admin | hook `on_cron_daily`; low-stock email at `low_stock_hour`; cart-discovery adds retention |

## 14. Hooks

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `render.page` | the three page paths and `/products/` | cart-catalogue, cart-checkout | |
| `http_handle` | sections 8-9 | cart-catalogue | |
| `jsonld.enrich` | Product + Offer/AggregateOffer on product pages | cart-discovery | |
| `builder.data` | section 11 | cart-discovery | |
| `on_cron_maintain` | section 13 | cart-catalogue | |
| `on_cron_mail` | section 13 | cart-checkout | |
| `on_cron_daily` | section 13 | cart-admin | |

## 15. Database

Schema `plugin_cart`. Per plugin, goose Up only; append, never renumber.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `001_catalogue.sql` | `carts`, `cart_lines`, `stock` | cart-catalogue | |
| `002_checkout.sql` | `orders`, `order_lines`, `zones`, `pickup_locations`, `withdrawals`, `stripe_events`, `mail_queue`, plus `zones.regions` (jsonb), `orders.region` (text), `orders.address_check` (bool) | cart-checkout | `withdrawals` is created here so cart-admin and cart-discovery need no schema edge |
| `003_admin.sql` | only if the part needs one | cart-admin | |
| `004_discovery.sql` | only if the part needs one | cart-discovery | |
| `stock` invariant | `CHECK (reserved >= 0 AND reserved <= on_hand)` | cart-catalogue | |
| data kept | carts pruned 30 days after the last change; order contact data anonymised after `retention_years` (lines and amounts kept) | cart-checkout | `orders.region` is kept and anonymised with the order |
| `max_pickup_locations` | 3 | cart-admin | a code limit, not a setting |

## 16. Settings, emails and markup classes

### 16.1 Settings keys

`settings_schema`; Value is the default.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `shop_name` | "" | cart-checkout | "" = site name |
| `shop_country` | `GB` | cart-catalogue | ISO 3166-1 alpha-2 (example) |
| `currency` | `GBP` | cart-catalogue | ISO 4217 (example) |
| `prices_include_tax` | true | cart-catalogue | |
| `tax_rate_percent` | 0 | cart-catalogue | shown as "incl. VAT" only |
| `new_product_stock` | `sold_out` | cart-catalogue | `sold_out` or `untracked` |
| `stripe_automatic_tax` | false | cart-checkout | |
| `stripe_secret_key` | "" | cart-checkout | write-only |
| `stripe_webhook_secret` | "" | cart-checkout | write-only |
| `allow_promotion_codes` | false | cart-checkout | |
| `invoice_creation` | false | cart-checkout | |
| `collect_phone` | false | cart-checkout | |
| `order_prefix` | "" | cart-checkout | |
| `sender_name` | "" | cart-checkout | |
| `confirmation_text` | "" | cart-checkout | |
| `owner_email` | "" | cart-checkout | "" = site admin email |
| `terms_path` | `/terms-of-sale` | cart-checkout | |
| `hold_minutes` | 30 | cart-checkout | 30-60 |
| `low_stock_threshold` | 3 | cart-admin | |
| `low_stock_hour` | `08:00` | cart-admin | site time zone |
| `withdrawal` | `auto` | cart-discovery | `auto`, `on`, `off`; auto = on when `shop_country` is in the EU |
| `withdrawal_days` | 14 | cart-discovery | |
| `withdrawal_grace_days` | 7 | cart-discovery | |
| `return_address` | "" | cart-discovery | |
| `return_days` | 14 | cart-discovery | for `hasMerchantReturnPolicy` |
| `retention_years` | 6 | cart-discovery | 1-12 |
| `feed_enabled` | true | cart-discovery | |

27 keys.

### 16.2 Emails

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `order_confirmed` | customer | cart-checkout | |
| `order_shipped` | customer | cart-admin | |
| `order_ready` | customer | cart-admin | |
| `order_collected` | customer | cart-admin | |
| `order_refunded` | customer | cart-admin | |
| `order_cancelled` | customer | cart-admin | |
| `withdrawal_received` | customer | cart-discovery | |
| `owner_new_order` | owner | cart-checkout | |
| `owner_paid_short` | owner | cart-checkout | |
| `owner_address_check` | owner | cart-checkout | see section 17 |
| `owner_withdrawal` | owner | cart-discovery | |
| `owner_low_stock` | owner | cart-admin | |

### 16.3 Markup classes

| Name | Element/where | Phase/owner | Notes |
|---|---|---|---|
| `cart` | block root | cart-catalogue | |
| `cart-buy` | buy box | cart-catalogue | |
| `cart-buy__price` | buy box | cart-catalogue | |
| `cart-buy__variants` | buy box | cart-catalogue | |
| `cart-buy__stock` | buy box | cart-catalogue | |
| `cart-buy__qty` | buy box | cart-catalogue | |
| `cart-buy__add` | buy box | cart-catalogue | |
| `cart-buy__incart` | buy box | cart-catalogue | |
| `cart-buy__rule` | buy box | cart-catalogue | purchase rule line |
| `cart-lines` | `/cart` | cart-catalogue | |
| `cart-line` | `/cart` | cart-catalogue | |
| `cart-line__qty` | `/cart` | cart-catalogue | |
| `cart-summary` | `/cart` | cart-catalogue | |
| `cart-gap` | `/cart` | cart-catalogue | |
| `cart-note` | `/cart` | cart-catalogue | |
| `cart-methods` | `/checkout` | cart-checkout | |
| `cart-method` | `/checkout` | cart-checkout | |
| `cart-ticks` | `/checkout` | cart-checkout | |
| `cart-total` | `/checkout` | cart-checkout | |
| `cart-pay` | `/checkout?step=pay` | cart-checkout | |
| `cart-order` | `/order` | cart-checkout | |
| `cart-steps` | `/order` | cart-checkout | |
| `cart-step` | `/order` | cart-checkout | modifiers `is-done`, `is-current` |
| `cart-withdraw` | `/order?w=...` | cart-discovery | |
| `cart-notice` | any cart page | cart-catalogue | |
| `cart-testmode` | `/checkout` | cart-checkout | |
| `cart-badge` | product cards and archives | cart-catalogue | modifiers `is-sold-out`, `is-low` |
| `cart-button` | any cart page | cart-catalogue | |
| `cart-specs` | facts table in `cart_buy` | cart-catalogue | see section 17 |
| `cart-specs__row` | row of `cart-specs` | cart-catalogue | see section 17 |
| `cart-region` | region select on `/checkout` | cart-checkout | see section 17 |
| `cart-flag` | "paid, check address" flag | cart-checkout, cart-admin | modifier `is-address-check`; see section 17 |

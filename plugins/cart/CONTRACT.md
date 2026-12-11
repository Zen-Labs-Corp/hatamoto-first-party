# Cart contract

Canonical names for the cart plugin, the themes that style it and every kit that sells with it. Later releases may append; never rename or renumber.

The Phase/owner column names the part that ships each item: `contract`, `cart-catalogue`, `cart-checkout`, `cart-admin`, `cart-discovery`, `kits`, `themes`.

## 1. Plugin

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| name | `cart` | contract | manifest `name` |
| DB schema | `plugin_cart` | contract | one schema per plugin |
| version | `0.1.2` | contract | the contract scaffold declares it; first release after `cart-discovery` and `cart-admin` |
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
| `sec-fetch-site` | header | every part with a POST route | cross-site POST refusal (§ 8) |

## 5. Cookies

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `cart` | browser `hmp_cart_cart` | cart-catalogue | random 128-bit id, 30 days (`max_age` 2592000), HttpOnly, SameSite=Lax, Secure on HTTPS, strictly necessary |
| `msg` | browser `hmp_cart_msg` | cart-catalogue | one-shot message code after a refused or failed form post (for example `step6`), `max_age` 60, HttpOnly, SameSite=Lax, Secure on HTTPS, cleared when shown, strictly necessary |

Message codes of `msg`: `qty`, `lines`, `step`, `min`, `max`, `owner`, `unknown`, `gone`, `soldout`, `stock`, `note`, `error`, `method`, `region`, `ticks`, `payment`; a code may carry a number of up to 4 digits (`max_per_order` goes up to 9999).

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
| `w` | withdrawal step | cart-discovery | `/order`; `confirm`, `pick`, `done`, `error` |

## 8. Public routes

Manifest path; served at `/p/cart<path>`; `public: true`, no roles. A redirect `Location` is always a same-site path.

Every POST route except `/stripe/webhook` refuses a request whose `Sec-Fetch-Site` header (declared in § 4, so core passes it) is `cross-site` with 403 and sets no cookie on a refusal. The rule needs no site host: a request without the header is not refused.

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
| `maintain` | every `5m` | cart-catalogue | hook `on_cron_maintain`; prunes carts 30 days after the last change; cart-checkout expires holds; cart-discovery anonymises orders past `retention_years` |
| `mail` | every `5m` | cart-checkout | hook `on_cron_mail`; the mail queue |
| `daily` | every `1h` | cart-admin | hook `on_cron_daily`; low-stock email at `low_stock_hour` |

## 14. Hooks

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `render.page` | the three page paths and `/products/` | cart-catalogue, cart-checkout | |
| `http_handle` | sections 8-9 | cart-catalogue | |
| `jsonld.enrich` | Product + Offer/AggregateOffer on product pages; cart owns `offers` and `description` and replaces core's generic Offer (or drops it when the product, settings or stock cannot be read); other keys are only added | cart-discovery | |
| `builder.data` | section 11 | cart-discovery | |
| `on_cron_maintain` | section 13 | cart-catalogue | |
| `on_cron_mail` | section 13 | cart-checkout | |
| `on_cron_daily` | section 13 | cart-admin | |

## 15. Database

Schema `plugin_cart`. Per plugin, goose Up only; append, never renumber.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `001_catalogue.sql` | `carts`, `cart_lines`, `stock` | cart-catalogue | |
| `carts` columns | `id`, `created_at`, `updated_at`, `note` | cart-catalogue | `id` is the cookie value, 32 lowercase hex; `note` max 500 |
| `cart_lines` columns | `cart_id`, `product_id`, `variant_key`, `qty`, `price_seen`, `added_at` | cart-catalogue | `price_seen` minor units at the last add or update |
| `stock` columns | `product_id`, `variant_key`, `on_hand`, `reserved`, `updated_at` | cart-catalogue | `variant_key` '' for an entry without variants; cart-catalogue only reads it |
| `002_checkout.sql` | `orders`, `order_lines`, `zones`, `pickup_locations`, `withdrawals`, `stripe_events`, `mail_queue`, plus `zones.regions` (jsonb), `orders.region` (text), `orders.address_check` (bool) | cart-checkout | `withdrawals` is created here so cart-admin and cart-discovery need no schema edge |
| `004_admin.sql` | `stock.tracked` (per-variant untracked stock), `order_lines.restocked`, table `daily_runs`, index `withdrawals_order` | cart-admin | `003` is `003_one_hold_per_cart.sql`; additive only |
| cart-discovery migrations | none | cart-discovery | it adds no migration file; it reads and writes `withdrawals` and the `orders` columns of `002_checkout.sql`, so `004_admin.sql` is the last number |
| `carts` column `country` | `002_checkout.sql` | cart-checkout | country chosen on `/checkout`, `''` until chosen |
| `stock` invariant | `CHECK (reserved >= 0 AND reserved <= on_hand)` | cart-catalogue | |
| data kept | carts pruned 30 days after the last change; order contact data anonymised after `retention_years` (lines and amounts kept) | cart-checkout | `orders.region` is kept and anonymised with the order |
| anonymisation | `maintain` clears `orders` columns `email`, `name`, `phone`, `ship_name`, `ship_line1`, `ship_line2`, `ship_city`, `ship_state`, `ship_postal_code`, `region`, `note`, `tracking_url`, `stripe_session_url` to `''` and `withdrawals.reason`, and sets `anonymised_at`; it keeps `country`, `ship_country`, lines, amounts, dates, `payment_intent` and `confirms` | cart-discovery | age is `orders.created_at`; every status is eligible; a second run changes nothing |
| `withdrawals` rows | one per order: `requested_at` (UTC), `status` `received`, `lines` `[{"pos":1,"qty":1}]` (whole lines), `reason` `''`, `handled_at` NULL until cart-admin handles it; the admin screens return each line as `{pos, qty, name, variant_label}`, the name read from `order_lines` | cart-discovery | written by `POST /withdraw`; `order_lines.no_withdrawal` is copied from the product when the hold is made |
| holds | `orders.hold_state`, `orders.hold_until` | cart-checkout | a hold is its order; there is no holds table |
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
| `owner_email` | "" | cart-checkout | "" = no owner emails (no host value for the admin email); the admin warns |
| `terms_path` | `/terms-of-sale` | cart-checkout | |
| `hold_minutes` | 30 | cart-checkout | 30-60 |
| `low_stock_threshold` | 3 | cart-admin | |
| `low_stock_hour` | `08:00` | cart-admin | UTC until the host exposes the site time zone |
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
| `owner_double_paid` | owner | cart-checkout | appended: a second payment for an order already paid; the dedupe key ends in the Stripe payment intent to refund |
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
| `cart-notice` | any cart page | cart-catalogue | the buy box, cart, checkout and pay step error notices carry `role="alert"`; the shared `cart_notice` section does not; the checkout step-1 error also has `id="cart-error"`, `tabindex="-1"` and `autofocus`, and only the tick error marks the boxes `aria-invalid` |
| `cart-testmode` | `/checkout` | cart-checkout | |
| `cart-pickup` | `/order` | cart-checkout | the collection location card: heading "Collect from", then name, address, hours, instructions, ready text |
| `cart-badge` | product cards and archives | cart-catalogue | modifiers `is-sold-out`, `is-low` |
| `cart-button` | any cart page | cart-catalogue | |
| `cart-specs` | facts table in `cart_buy` | cart-catalogue | see section 17 |
| `cart-specs__row` | row of `cart-specs` | cart-catalogue | see section 17 |
| `cart-region` | region select on `/checkout` | cart-checkout | see section 17 |
| `cart-flag` | "paid, check address" flag | cart-checkout, cart-admin | modifier `is-address-check`; see section 17 |

## 17. Shared extras

Three generic additions every kit with cart gets from 0.1.0. No new settings, permissions, routes, page paths or page query keys.

### Product keys

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `specs` | array of {`label` plaintext max 40, `value` plaintext max 120}, max 20 rows, optional | cart-catalogue, cart-discovery | rendered as `table.cart-specs` in `cart_buy` in entry order, rows `cart-specs__row`, cells `th`/`td`; JSON-LD `additionalProperty` `PropertyValue` {`name`, `value`} |
| `quantity_step` | integer 1-48, default 1 | cart-catalogue, cart-checkout | |
| `min_per_order` | integer 0-480, default 0 = none | cart-catalogue, cart-checkout | |

Rules: step, minimum and `max_per_order` count all variants of one product together; they are enforced on `/add`, `/update`, `/checkout` and when the payment session is created; they are shown in the buy box as purchase rules (example: "Sold in 6s", "Minimum 12"); the quantity input steps by `quantity_step`. A product whose `max_per_order` is not a multiple of its step, or is below its minimum, is refused at add with a plain message and flagged on the Stock screen.

### Delivery limited to regions

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `regions` | zone field: list of {`kind`, `code`, `mode`}, max 50 per zone, empty = whole country | cart-checkout, cart-admin | `kind` is `subdivision` (ISO 3166-2 code, compared with the Stripe shipping `address.state`) or `postcode` (prefix, compared with `address.postal_code`); `mode` is `include` or `exclude`; edited in the zone form |
| `region` | order column, text | cart-checkout | the region chosen on `/checkout` with `select.cart-region` |
| `address_check` | order column, bool | cart-checkout | set by the signed `checkout.session.completed` webhook when the shipping address misses the zone's regions, or a needed state is blank |
| `owner_address_check` | owner email | cart-checkout | |
| `cart-region` | class | cart-checkout | the region select |
| `cart-flag` | class, modifier `is-address-check` | cart-checkout, cart-admin | "paid, check address" in the admin order list, detail and order page |

An address mismatch never refunds or cancels: the order stays paid; the owner refunds or offers collection.

## 18. Product content type (kits)

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| slug | `product` | kits | |
| name | `Products` | kits | example display name |
| `url_pattern` | `/products/{slug}` | kits | |
| `archive_path` | `/shop` | kits | core archive with paging; themes style `archive-product` |
| reference file | `plugins/cart/kit-schemas/product.json` | contract | not packed with the plugin |
| reference settings | `plugins/cart/kit-schemas/product.settings.json` | contract | `url_pattern` and `archive_path`; not packed |

Each kit ships a `schemas[]` entry `product` whose `schema` equals the reference file (`jq -S`); `scripts/check-kit.sh` fails a kit that lists cart and differs or lacks it, or whose entry's `settings` keys differ from `product.settings.json` (`<p>: kit schema <slug> <key> is <got>, want <want>`). The plugin ships no `schemas/` directory: core would install it as a plugin-owned type and refuse sites that already have `product`.

The 19 keys, in editor order:

| Key | Type | Limits | Phase/owner |
|---|---|---|---|
| `gallery` | array of image | max 12 | cart-catalogue |
| `price` | number | minimum 0, at most 2 decimals; required; amounts are rounded half-up to the currency's minor unit when read, by the one helper `minorUnits(text, currency)` that every part copies: it parses the decimal text of the value (never float math, so `1.005` gives 101 and not 100) and rounds half-up on the digit after the minor unit; Stripe gets the rounded minor units; display uses the same value | cart-catalogue |
| `compare_at_price` | number | minimum 0 | cart-catalogue |
| `summary` | plaintext (textarea, `format: textarea`) | | cart-catalogue |
| `details` | rich text | | cart-catalogue |
| `option_label` | plaintext | max 40 | cart-catalogue |
| `variants` | array of {`key`, `label`, `sku`, `price`, `image`, `weight_g`, `gtin`} | max 100; `key` and `label` required | cart-catalogue |
| `sku` | plaintext | max 64 | cart-catalogue |
| `weight_g` | integer | minimum 0 | cart-checkout |
| `brand` | plaintext | max 120 | cart-discovery |
| `gtin` | string | 8 or 12-14 digits | cart-discovery |
| `tax_code` | plaintext | max 64 | cart-checkout |
| `confirm_text` | plaintext | max 200 | cart-checkout |
| `pickup_only` | boolean | default false | cart-checkout |
| `max_per_order` | integer | minimum 0, default 0 = no limit | cart-catalogue |
| `no_withdrawal` | boolean | default false | cart-discovery |
| `specs` | array of {`label`, `value`} | max 20 | cart-catalogue |
| `quantity_step` | integer | 1-48, default 1 | cart-catalogue |
| `min_per_order` | integer | 0-480, default 0 | cart-catalogue |

## 19. Markup samples

Informative; the plugin's goldens are the source of truth once each part lands. Themes may copy these into their own dev fixture.

Every section's markup must avoid the elements core's section check bans: `script`, `iframe`, `object`, `embed`, `link`, `meta`, `base`, `svg`, `math`, `use`, `animate`, `set`, `foreignobject`, `noscript`, `template`, `textarea`, `title`, `xmp`, `plaintext`, `noembed`, `noframes`, `frame`, `frameset`, `applet`, `portal`, `dialog` (only `<form>` with an http(s) or relative `action`, and `<style>`, are allowed), plus event-handler, `srcdoc`, `formaction` attributes and `javascript:`/`data:` URLs. A free-text note is a single-line `<input>` of at most 500 characters.

`cart_buy`:

```html
<div class="cart cart-buy">
  <p class="cart-buy__price">£24.00 <!-- example --></p>
  <p class="cart-buy__rule">Sold in 6s</p>
  <form method="post" action="/p/cart/add">
    <input type="hidden" name="entry" value="42">
    <label>Size <!-- example -->
      <select class="cart-buy__variants" name="variant">
        <option value="m">Size M <!-- example --></option>
      </select>
    </label>
    <p class="cart-buy__stock">Only 3 left</p>
    <label>Quantity <input class="cart-buy__qty" type="number" name="qty" value="6" min="6" step="6"></label>
    <button class="cart-button cart-buy__add" type="submit">Add to cart</button>
  </form>
  <p class="cart-buy__incart">6 in your cart</p>
  <table class="cart-specs">
    <tr class="cart-specs__row"><th>Material <!-- example --></th><td>Cotton <!-- example --></td></tr>
  </table>
</div>
```

`cart_lines`:

```html
<div class="cart cart-lines">
  <form method="post" action="/p/cart/update">
    <div class="cart-line">
      <span>Tee, Size M <!-- example --></span>
      <input class="cart-line__qty" type="number" name="qty" value="2" min="0">
      <span>£48.00 <!-- example --></span>
    </div>
    <button class="cart-button" type="submit">Update</button>
  </form>
  <form method="post" action="/p/cart/note">
    <input class="cart-note" type="text" name="note" maxlength="500">
    <button class="cart-button" type="submit">Save note</button>
  </form>
  <p class="cart-gap">Add £12.00 more for free delivery <!-- example --></p>
  <dl class="cart-summary">
    <dt>Subtotal</dt><dd>£48.00 <!-- example --></dd>
  </dl>
  <form method="post" action="/p/cart/checkout">
    <button class="cart-button" type="submit">Checkout</button>
  </form>
</div>
```

`cart_checkout`:

```html
<div class="cart cart-methods">
  <form method="post" action="/p/cart/checkout">
    <label class="cart-method"><input type="radio" name="method" value="delivery" checked> Delivery <!-- example --></label>
    <label class="cart-method"><input type="radio" name="method" value="collection"> Collection <!-- example --></label>
    <select class="cart-region" name="region">
      <option value="">Choose a region</option>
    </select>
    <label class="cart-ticks"><input type="checkbox" name="confirm" value="1"> I confirm the terms <!-- example --></label>
    <p class="cart-total">Total £52.00 <!-- example --></p>
    <button class="cart-button" type="submit">Review and pay</button>
  </form>
</div>
```

`cart_pay`:

```html
<div class="cart cart-pay">
  <p class="cart-testmode">Test mode: no money is taken.</p>
  <dl class="cart-summary">
    <dt>Total</dt><dd>£52.00 <!-- example --></dd>
  </dl>
  <a class="cart-button" href="https://example.invalid/pay">Pay £52.00 with Stripe <!-- example --></a>
  <form method="post" action="/p/cart/pay">
    <button class="cart-button" type="submit">Start the payment again</button>
  </form>
</div>
```

`cart_order`:

```html
<div class="cart cart-order">
  <ol class="cart-steps">
    <li class="cart-step is-done">Paid</li>
    <li class="cart-step is-current">Packed</li>
    <li class="cart-step">Sent</li>
  </ol>
  <p class="cart-flag is-address-check">Paid, check address</p>
  <p class="cart-total">Total £52.00 <!-- example --></p>
</div>
```

`cart_withdraw`:

```html
<div class="cart cart-withdraw">
  <form method="post" action="/p/cart/withdraw">
    <input type="hidden" name="t" value="token">
    <button class="cart-button" type="submit">Withdraw from this order</button>
  </form>
</div>
```

`cart_notice`:

```html
<p class="cart cart-notice">Added to your cart.</p>
```

## 20. Reserved

Names kept for later releases, not built in 0.1.0: back-in-stock alerts, checkout recovery, digital downloads, gift cards, buyer reviews, reports, a second payment provider, a header cart count. (none named yet)

## 21. Renamed

These names are the ones to use.

| Was | Now |
|---|---|
| `name` (builder item field) | `title` (core builder item field; `id`, `price_text`, `availability` are `attrs`) |

## 22. SDK surface

- SDK `^0.30` (core v1.4.7+).
- Fields used and their SDK minimums: `cookies`, `page_paths` (0.24), `page_path_prefixes` and `page_query` (0.27), `builder_sources`, `request_headers`, `allowed_hosts`.
- Nothing from 0.31 (`access_provider`).

## Appendix: product schema

The full kit `schemas[]` entry.

```json
{
  "slug": "product",
  "name": "Products",
  "schema": {
    "type": "object",
    "title": "Product",
    "description": "A product buyers can add to the cart.",
    "properties": {
      "gallery": {
        "type": "array",
        "title": "Gallery",
        "items": {
          "type": "string",
          "x-hm-field": "image"
        },
        "maxItems": 12
      },
      "price": {
        "type": "number",
        "title": "Price",
        "description": "Price in the site currency, at most 2 decimals.",
        "minimum": 0
      },
      "compare_at_price": {
        "type": "number",
        "title": "Compare-at price",
        "minimum": 0
      },
      "summary": {
        "type": "string",
        "title": "Summary",
        "format": "textarea",
        "x-hm-field": "plaintext"
      },
      "details": {
        "type": "string",
        "title": "Details",
        "x-hm-field": "richtext"
      },
      "option_label": {
        "type": "string",
        "title": "Option label",
        "x-hm-field": "plaintext",
        "maxLength": 40
      },
      "variants": {
        "type": "array",
        "title": "Variants",
        "maxItems": 100,
        "items": {
          "type": "object",
          "properties": {
            "key": {
              "type": "string",
              "title": "Key",
              "pattern": "^[a-z0-9][a-z0-9-]{0,39}$"
            },
            "label": {
              "type": "string",
              "title": "Label",
              "x-hm-field": "plaintext",
              "maxLength": 60
            },
            "sku": {
              "type": "string",
              "title": "SKU",
              "x-hm-field": "plaintext",
              "maxLength": 64
            },
            "price": {
              "type": "number",
              "title": "Price",
              "minimum": 0
            },
            "image": {
              "type": "string",
              "title": "Image",
              "x-hm-field": "image"
            },
            "weight_g": {
              "type": "integer",
              "title": "Weight (g)",
              "minimum": 0
            },
            "gtin": {
              "type": "string",
              "title": "GTIN",
              "pattern": "^([0-9]{8}|[0-9]{12,14})$"
            }
          },
          "required": [
            "key",
            "label"
          ],
          "x-hm-order": [
            "key",
            "label",
            "sku",
            "price",
            "image",
            "weight_g",
            "gtin"
          ]
        }
      },
      "sku": {
        "type": "string",
        "title": "SKU",
        "x-hm-field": "plaintext",
        "maxLength": 64
      },
      "weight_g": {
        "type": "integer",
        "title": "Weight (g)",
        "minimum": 0
      },
      "brand": {
        "type": "string",
        "title": "Brand",
        "x-hm-field": "plaintext",
        "maxLength": 120
      },
      "gtin": {
        "type": "string",
        "title": "GTIN",
        "pattern": "^([0-9]{8}|[0-9]{12,14})$"
      },
      "tax_code": {
        "type": "string",
        "title": "Tax code",
        "x-hm-field": "plaintext",
        "maxLength": 64
      },
      "confirm_text": {
        "type": "string",
        "title": "Buyer must confirm",
        "x-hm-field": "plaintext",
        "maxLength": 200
      },
      "pickup_only": {
        "type": "boolean",
        "title": "Collection only",
        "default": false
      },
      "max_per_order": {
        "type": "integer",
        "title": "Max per order",
        "minimum": 0,
        "default": 0
      },
      "no_withdrawal": {
        "type": "boolean",
        "title": "No right of withdrawal",
        "default": false
      },
      "specs": {
        "type": "array",
        "title": "Facts",
        "maxItems": 20,
        "items": {
          "type": "object",
          "properties": {
            "label": {
              "type": "string",
              "title": "Label",
              "x-hm-field": "plaintext",
              "maxLength": 40
            },
            "value": {
              "type": "string",
              "title": "Value",
              "x-hm-field": "plaintext",
              "maxLength": 120
            }
          },
          "required": [
            "label",
            "value"
          ],
          "x-hm-order": [
            "label",
            "value"
          ]
        }
      },
      "quantity_step": {
        "type": "integer",
        "title": "Sold in steps of",
        "minimum": 1,
        "maximum": 48,
        "default": 1
      },
      "min_per_order": {
        "type": "integer",
        "title": "Minimum per order",
        "minimum": 0,
        "maximum": 480,
        "default": 0
      }
    },
    "required": [
      "price"
    ],
    "x-hm-order": [
      "gallery",
      "price",
      "compare_at_price",
      "summary",
      "details",
      "option_label",
      "variants",
      "sku",
      "weight_g",
      "brand",
      "gtin",
      "tax_code",
      "confirm_text",
      "pickup_only",
      "max_per_order",
      "no_withdrawal",
      "specs",
      "quantity_step",
      "min_per_order"
    ]
  },
  "settings": {
    "url_pattern": "/products/{slug}",
    "archive_path": "/shop"
  }
}
```

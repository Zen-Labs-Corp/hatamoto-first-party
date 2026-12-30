# Cart contract

Canonical names for the cart plugin, the themes that style it and every kit that sells with it. Later releases may append; never rename or renumber.

The Phase/owner column names the part that ships each item: `contract`, `cart-catalogue`, `cart-checkout`, `cart-admin`, `cart-discovery`, `kits`, `themes`.

## 1. Plugin

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| name | `cart` | contract | manifest `name` |
| DB schema | `plugin_cart` | contract | one schema per plugin |
| version | `0.2.0` | contract | 0.2.0 is being built (CHANGELOG "0.2.0 (unreleased)"); 0.1.2 was the last 0.1 release |
| `sdk` | `^0.35` | contract | `^0.30` up to 0.3.x; 0.4.0 needs 0.35 for `emits` (section 32) |
| description | `Sell products from your own site: buy box with variants and live stock, cart, Stripe Checkout, delivery or collection, orders and refunds.` | contract | 138 characters |

## 2. Permissions

`access.identity` is a warning permission (existing installs are asked to grant it when they update); the rest are plain. Each part adds its own to `plugin.json`.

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
| `access.read` | permission | cart-accounts | visitor level and tiers for member prices |
| `access.identity` | permission | cart-accounts | warning permission; subject and verified email for /account, the checkout email and the Stripe customer; needs an access provider that shares identity, which the in-repo members plugin does not yet |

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

Message codes of `msg`: `qty`, `lines`, `step`, `min`, `max`, `owner`, `unknown`, `gone`, `soldout`, `stock`, `note`, `error`, `method`, `region`, `postcode`, `ticks`, `payment`; a code may carry a number of up to 4 digits (`max_per_order` goes up to 9999).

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
| `GET /feed.xml` | public | cart-discovery | free listings feed, published products only, no personal data, switch `feed_enabled`; served from the stored copy only, 503 before the first copy |

## 9. Admin `ui` and admin routes

Manifest `"ui": {"title": "Shop", "roles": ["owner", "editor"]}` (cart-admin). Routes are served at `/api/v1/p/cart<path>`; owner+editor means roles `["owner", "editor"]`; owner means no `roles` key.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `GET /admin/orders` | owner+editor | cart-admin | |
| `GET /admin/orders/{id}` | owner+editor | cart-admin | |
| `POST /admin/orders/{id}/ship` | owner+editor | cart-admin | tracking URL; body `{"finish": true}` ships no parcel and moves a partly shipped order to shipped (409 otherwise) |
| `POST /admin/orders/{id}/ready` | owner+editor | cart-admin | |
| `POST /admin/orders/{id}/collected` | owner+editor | cart-admin | |
| `POST /admin/orders/{id}/refund` | owner | cart-admin | full or part, restock tick; body `cards`: sold gift cards to take back (each untouched, then disabled); a refund goes to Stripe first, the rest back to the gift card |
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
| `mail` | every `1m` | cart-checkout | hook `on_cron_mail`; the mail queue |
| `daily` | every `1h` | cart-admin | hook `on_cron_daily`; low-stock email at `low_stock_hour` |
| `refresh` | every `1m` | cart-collections | hook `on_cron_refresh`; builds the stored feed, then the missing or stale collection caches; `maintain` no longer does either |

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
| `on_cron_refresh` | section 13 | cart-collections | |
| `entity.published` | from 0.2: a product marks the collection caches stale | cart-collections | no permission; returns before any host call for another schema |
| `entity.updated` | from 0.2: a product marks the collection caches stale | cart-collections | as `entity.published` |
| `entity.deleted` | from 0.2: a product marks the collection caches stale | cart-collections | as `entity.published` |
| `import.completed` | from 0.2: marks the collection caches stale | cart-collections | |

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
| `low_stock_hour` | `08:00` | cart-admin | site time zone from 0.3 (section 28), UTC when the host refuses `site.info` |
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

The pages `/unsubscribe` and `/alert` (section 26) add one optional form to the same section, set from code only (`form.action`, `form.t`, `form.button`):

```html
<p class="cart cart-notice">Stop these emails?</p>
<form method="post" action="/p/cart/remind/unsubscribe">
  <input type="hidden" name="t" value="0123456789abcdef0123456789abcdef">
  <button class="cart-button" type="submit">Unsubscribe</button>
</form>
```

## 20. Reserved

Names kept for later releases in 0.1.0 (back-in-stock alerts, checkout recovery, digital downloads, gift cards, buyer reviews, reports, a header cart count) are named in sections 23 to 33. Still not named: a second payment provider.

## 21. Renamed

These names are the ones to use.

| Was | Now |
|---|---|
| `name` (builder item field) | `title` (core builder item field; `id`, `price_text`, `availability` are `attrs`) |

## 22. SDK surface

- SDK `^0.33`.
- Fields used and their SDK minimums: `cookies`, `page_paths` (0.24), `page_path_prefixes` and `page_query` (0.27), `builder_sources`, `request_headers`, `allowed_hosts`.
- From 0.3: `redirect_hosts` and `media.private` (0.32), declared with `^0.33`, the first published SDK that has them. Nothing from 0.34 (`page_path_fallback`, `media.bundle`).
- Nothing from 0.31 (`access_provider`).

## 23. Releases and SDK

Sections 23 to 33 name what cart 0.2, 0.3 and 0.4 add. Sections 1 to 22 keep describing 0.1; where they say "exactly" (section 6 page paths, section 7 `page_query`), the lists below are appended in the release named. Every table below has a Release column (the release that first ships the name) and a Phase/owner column (the parts in the owner table). No table cell holds a pipe character.

| Name | Value | Release | Phase/owner | Notes |
|---|---|---|---|---|
| `0.2.0` | `sdk` `^0.30`; no new permission, host, header or cookie | 0.2 | contract | catalogue and selling rules; `plugin.json` says `0.2.0` while 0.2 is built |
| `0.3.0` | `sdk` `^0.33`; permissions `media.private`, `media.read`; `allowed_hosts` adds `checkout.stripe.com`; `redirect_hosts` `checkout.stripe.com`; `mail.send` `headers` `List-Unsubscribe`, `List-Unsubscribe-Post` | 0.3 | contract | digital files, gift cards, reminders, reports; a host older than 0.33 refuses the manifest; `plugin.json` says `0.3.2`, the load fixes of 0.3 |
| `0.3.1` | `sdk` `^0.33`; no new permission, host, header or cookie; migration `015_feed_copy.sql` | 0.3 | contract | load fixes: collection views decode the member list once per instance; the feed is served from a stored copy |
| `0.3.2` | `sdk` `^0.33`; no new permission, host, header, cookie or migration | 0.3 | contract | fix: the gift card balance page (`/gift-card`) shows its form without the message cookie |
| `0.4.0` | `sdk` `^0.35` (`go.mod` `hatamoto.dev/sdk` v0.36.0); `emits` of section 32; migration `016_events.sql`; permissions `access.read` and `access.identity` (cart-accounts); migration `017_accounts.sql`; cron `refresh` every `1m` (`on_cron_refresh`, section 13); `limits` `max_instances` 8 and `memory_pages` 384 | 0.4 | contract | needs core visitor access (cart-accounts) and core plugin events (SDK 0.35); a host older than 0.35 refuses the manifest |
| `0.4.1` | `sdk` `^0.35`; no new permission, host, header, cookie, setting or migration | 0.4 | contract | load fixes: the orders export is built batch by batch and answers 413 as soon as it passes a cap; checkout, pay and the import dry run free the per-instance caches first |
| `0.4.2` | `sdk` `^0.35`; no new permission, host, header, cookie, setting or migration | 0.4 | contract | orders export cap of 5000 rows and 1.25 MB, and the All tab filters; mail cron `1m`; order mail before recovery mail |

| Owner | Releases | Covers |
|---|---|---|
| `contract` | 0.1 to 0.4 | this file |
| `cart-catalogue` | 0.1 | section 5 owner list |
| `cart-checkout` | 0.1 | section 5 owner list |
| `cart-admin` | 0.1 | section 5 owner list |
| `cart-discovery` | 0.1 | section 5 owner list |
| `kits` | 0.1 to 0.4 | kit pages, menus and kit settings |
| `themes` | 0.1 to 0.4 | styles for the classes |
| `cart-variants` | 0.2 | product options, variants, stock moves, admin Products |
| `cart-collections` | 0.2 | collections, `/collections`, builder params |
| `cart-discounts` | 0.2 | codes and automatic offers |
| `cart-shipping-tax` | 0.2 | weight and value rates, postcodes, tax table |
| `cart-orders-v2` | 0.2 | fulfilments, timeline, tags, refunds mirror, Customers, `GET /summary` |
| `cart-emails` | 0.2 | editable email texts, `/orders` lookup |
| `cart-digital` | 0.3 | downloads, pay what you want, straight redirect to Stripe |
| `cart-giftcards` | 0.3 | gift cards |
| `cart-recovery` | 0.3 | checkout reminder, back-in-stock alerts |
| `cart-reports-import` | 0.3 | Reports, product CSV import |
| `cart-accounts` | 0.4 | member orders, member offers, Stripe customer |
| `cart-events` | 0.4 | events, review request email |

## 24. Tables 005 onwards

Schema `plugin_cart`, goose Up only, as section 15. File names and numbers are fixed now so parts can land in any order: `005` to `010` for 0.2, `011` to `013` for 0.3 (digital, gift cards, recovery); cart-reports-import adds `014_reports.sql` (`refunds.created_at`, `import_items`), `015_feed_copy.sql` (cart 0.3.1, the stored feed), cart-events adds `016_events.sql` (cart 0.4); cart-accounts adds `017_accounts.sql` (`orders.subject`, `stripe_customers`, cart 0.4). Section 15 saying `004_admin.sql` is the last number holds for 0.1 only. Amounts are minor units; times are UTC.

| Name | Value | Release | Phase/owner | Notes |
|---|---|---|---|---|
| `005_variants.sql` | `product_options`, `variants`, `stock_moves` | 0.2 | cart-variants | |
| `product_options` columns | `product_id`, `position`, `name`, `values` | 0.2 | cart-variants | `position` 1 to 3; `values` jsonb list of strings; at most 3 options per product |
| `variants` columns | `product_id`, `key`, `option1`, `option2`, `option3`, `price`, `compare_at`, `cost`, `sku`, `barcode`, `weight_g`, `image_id`, `tax_class`, `oversell`, `oversell_text`, `kind`, `pwyw_min`, `pwyw_suggested`, `files`, `position`, `archived_at` | 0.2 | cart-variants | `key` is the `variant_key` of `stock` and `cart_lines`; `oversell` `deny` or `continue`; `kind` `physical`, `digital` or `gift_card`; `kind`, `pwyw_min`, `pwyw_suggested` and `files` (jsonb media ids) are created here and used from 0.3 by cart-digital and cart-giftcards |
| `variants` fallback | the entry's `variants[]` | 0.2 | cart-variants | imported once into `variants`; the code cap of 100 for the entry list stays; the table cap is `variants_cap` (section 28) |
| `stock_moves` columns | `product_id`, `variant_key`, `delta`, `reason`, `ref`, `actor`, `at` | 0.2 | cart-variants | one row per stock change; `stock` stays the running total |
| `order_lines.backordered` | boolean, true when a `continue` line was taken without held units | 0.2 | cart-variants | added by `005_variants.sql` |
| `006_collections.sql` | `collections`, `collection_members` | 0.2 | cart-collections | |
| `collections` columns | `id`, `slug`, `title`, `description`, `kind`, `match`, `rules`, `entry_ids`, `sort`, `published`, `created_at`, `updated_at` | 0.2 | cart-collections | `slug` unique, the `c` value, never `all` (the built-in collection of every product is code, not a row); `kind` `rules` or `manual`; `match` `all` or `any`; `rules` jsonb, at most 12; `entry_ids` jsonb for `manual`; `sort` a section 26 `sort` value; `updated_at` is the optimistic concurrency token of the admin save |
| `collection_members` columns | `slug`, `items`, `stale`, `gen`, `computed_at` | 0.2 | cart-collections | a cache of member summaries per collection slug (`all` included), never the source of truth; `gen` rises with every stale mark so a walk that began before a mark leaves the row stale; `stale` is set when a product, variant or import changes, a row older than 60 minutes counts as stale; a view serves a stale row as it is and `on_cron_refresh` rebuilds it (it also builds the missing ones); a view never walks the catalogue: a collection with no row shows a short notice that it cannot be shown right now until `on_cron_refresh` builds the row, at most a minute (a placeholder row with `computed_at` at the epoch is no row); each instance keeps the decoded list of up to 8 collections and checks the row version on each view, and up to 32 filtered and sorted id lists keyed by the row version, the collection `updated_at`, the new-product stock setting, the query without the page and, for a stock view, a version of the stock table, so a repeated view reads no member row and stock is read for the shown page only; the page builder never walks, a grid whose collection has no row is empty until refresh builds it; stock is never cached |
| `collections.rules` elements | `{"field":"term","kind":"category","slug":"knitwear"}`, `{"field":"brand","value":"Acme"}`, `{"field":"price","min":0,"max":8000}`, `{"field":"on_sale"}`, `{"field":"in_stock"}`, `{"field":"newest","days":30}` | 0.2 | cart-collections | `price` in minor units, `max` 0 is no upper limit; `days` 1 to 365 |
| `007_discounts.sql` | `discounts`, `discount_uses`, `orders.discount_id`, `orders.discount_code`, `orders.discount_total`, `orders.checkout_email`, `orders.coupon_state`, `order_lines.discount`, `carts.discount_code` | 0.2 | cart-discounts | also creates `discounts.access_level` and `discounts.access_tiers`, empty until 0.4 |
| `discounts` columns | `id`, `code`, `title`, `type`, `value`, `scope`, `scope_ids`, `min_spend`, `min_qty`, `starts_at`, `ends_at`, `max_uses`, `uses`, `once_per_email`, `active`, `access_level`, `access_tiers`, `created_at`, `updated_at` | 0.2 | cart-discounts | `code` unique case-folded, NULL is an automatic offer; `uses` counts held and paid uses and is the race guard of the hold statement; `type` `percent` (basis points), `fixed` (minor units) or `free_shipping`; `scope` `order`, `products` (entry ids) or `collections` (collection ids); `free_shipping` takes scope `order`; `updated_at` is the optimistic concurrency token of the admin save |
| `discount_uses` columns | `discount_id`, `order_id`, `email_hash` | 0.2 | cart-discounts | `email_hash` is sha-256 of the case-folded email, for `once_per_email`; set to NULL by the `retention_years` anonymiser; a row exists while its order holds or has bought the discount, a released hold deletes it; `email_hash` is set only when the discount has `once_per_email` |
| `orders.discount_id` | bigint, NULL without a discount | 0.2 | cart-discounts | |
| `orders.discount_code` | text, '' for an automatic offer | 0.2 | cart-discounts | |
| `orders.discount_total` | minor units | 0.2 | cart-discounts | items discount only; a free shipping offer sets the delivery to 0 and leaves this 0 |
| `orders.checkout_email` | text | 0.2 | cart-discounts | typed on `/checkout`, passed to Stripe as `customer_email`; anonymised with the order |
| `carts.discount_code` | text, '' without a code | 0.2 | cart-discounts | the code `POST /discount` stored; re-checked on every render |
| `orders.coupon_state` | `''`, `open` or `done` | 0.2 | cart-discounts | the ad-hoc Stripe coupon of the order's session attempts (id `cart-<token>-<attempt>`); `on_cron_maintain` deletes them once the order is no longer held |
| `order_lines.discount` | minor units | 0.2 | cart-discounts | the line's share of `orders.discount_total` (largest remainder), for tax and refunds |
| `discounts.access_level` | access level for member offers | 0.4 | cart-accounts | created empty by `007_discounts.sql` |
| `discounts.access_tiers` | access tiers for member offers | 0.4 | cart-accounts | created empty by `007_discounts.sql` |
| `008_tax_rates.sql` | `tax_rates` | 0.2 | cart-shipping-tax | no other DDL: the zone rate keys below live in the `rates` jsonb |
| `tax_rates` columns | `country`, `region`, `class`, `rate_bp`, `shipping_taxed` | 0.2 | cart-shipping-tax | `class` `standard`, `reduced` or `zero`; `rate_bp` basis points; `region` '' is the whole country |
| `zones.rates` key `kind` | `flat`, `weight` or `value`; missing is `flat` | 0.2 | cart-shipping-tax | a key of each element of `zones.rates` (`002_checkout.sql`), beside `key`, `name`, `amount`, `free_over`, `days_min`, `days_max`; no new column |
| `zones.rates` key `bands` | list of `{"from", "to", "price"}`, at most 8 | 0.2 | cart-shipping-tax | example: `{"from": 0, "to": 2000, "price": 450}`; `from` and `to` are grams for `weight`, minor units for `value`; the last band has `to` 0, no upper limit |
| `zones.rates` key `postcodes` | list of postcode prefixes; empty is every postcode | 0.2 | cart-shipping-tax | local delivery |
| `zones.rates` key `min_order` | minor units; 0 is none | 0.2 | cart-shipping-tax | the rate is offered only from this subtotal |
| `009_orders_v2.sql` | `fulfilments`, `order_events`, `refunds`, `orders.tags` | 0.2 | cart-orders-v2 | |
| `fulfilments` columns | `id`, `order_id`, `lines`, `tracking_url`, `shipped_at`, `actor` | 0.2 | cart-orders-v2 | `lines` jsonb `[{"pos": 1, "qty": 1}]` as `withdrawals`; several per order |
| `order_events` columns | `order_id`, `at`, `actor`, `kind`, `text` | 0.2 | cart-orders-v2 | `kind` `note`, `status`, `payment`, `refund` or `mail` |
| `refunds` columns | `id`, `order_id`, `amount`, `stripe_refund_id`, `source`, `lines`, `restocked` | 0.2 | cart-orders-v2 | `stripe_refund_id` unique; `source` `admin` or `dashboard` |
| `orders.tags` | jsonb list of strings | 0.2 | cart-orders-v2 | |
| `orders.status` | adds `partly_shipped` | 0.2 | cart-orders-v2 | 009 replaces the 002 CHECK |
| `order data kept` | the anonymiser also clears `fulfilments.tracking_url` and the `text` of `note` rows of `order_events` | 0.2 | cart-orders-v2 | refund rows hold no personal data and are kept |
| `010_mail_texts.sql` | `mail_texts`, `mail_limits` | 0.2 | cart-emails | |
| `mail_texts` columns | `name`, `subject`, `intro`, `footer`, `updated_by`, `updated_at` | 0.2 | cart-emails | `name` is a section 29 email name; no row is the built-in text; an empty field is the built-in text of that field |
| `mail_limits` columns | `scope`, `hour`, `n` | 0.2 | cart-emails | hourly counters of `POST /orders` and the test send: `scope` is the hex sha-256 of the case-folded email, `site` (every lookup of the site) or `test` (test sends); `hour` the UTC hour; never an address; rows older than 2 hours are deleted by `maintain` |
| `max_lookups_email` | 3 | 0.2 | cart-emails | a code limit: order lookup mails per address per hour |
| `max_lookups_site` | 20 | 0.2 | cart-emails | a code limit: order lookups per site per hour |
| `max_test_mails` | 5 | 0.2 | cart-emails | a code limit: email test sends per site per hour |
| `max_lookup_orders` | 20 | 0.2 | cart-emails | a code limit: orders listed in one lookup mail (orders of the last 24 months) |
| `011_downloads.sql` | `downloads`, `orders.digital_consent_at`, `cart_lines.pwyw`, `orders.method` | 0.3 | cart-digital | |
| `downloads` columns | `id`, `order_id`, `pos`, `media_id`, `token_hash`, `used`, `counted_at`, `max_uses`, `until` | 0.3 | cart-digital | one row per file of an order line (one token per file); `token_hash` is the sha-256 of the token in the link, as `reminders`; `max_uses` from `download_limit`, `until` from `download_days`; `counted_at` is the time the last use was counted; `max_uses` 1 to 1000; `(order_id, pos, media_id)` is unique; rows go with their order (cascade) |
| `orders.digital_consent_at` | timestamptz | 0.3 | cart-digital | the digital content consent tick |
| `cart_lines.pwyw` | bigint, minor units | 0.3 | cart-digital | the buyer's amount of a pay what you want line; NULL is the variant price; added by `011_downloads.sql` |
| `orders.method` | adds `digital` | 0.3 | cart-digital | an order of digital lines only; 011 replaces the 002 CHECK |
| `012_gift_cards.sql` | `gift_cards`, `gift_card_moves`, `gift_card_fails`, `orders.giftcard_total`, `orders.giftcard_id`, `carts.giftcard_id`, `cart_lines.gc_email`, `cart_lines.gc_message`, `cart_lines.gc_send_on` | 0.3 | cart-giftcards | |
| `gift_cards` columns | `id`, `code_hash`, `last4`, `initial`, `balance`, `currency`, `order_id`, `pos`, `actor`, `recipient_email`, `message`, `send_at`, `sent_at`, `expires_at`, `disabled_at`, `created_at` | 0.3 | cart-giftcards | `code_hash` sha-256 of the normalised code, the code is never stored, and it is NULL until the code is handed out (sent, or shown once to the owner who issued it); a card of an order is inactive (balance 0, no `sale` or `issue` move) until the order is paid; `order_id` and `pos` NULL and `actor` set when staff issue it; `expires_at` NULL is never |
| `gift_card_moves` columns | `id`, `card_id`, `order_id`, `delta`, `reason`, `at` | 0.3 | cart-giftcards | `reason` is `sale`, `issue`, `spend`, `release` or `refund` |
| `gift_card_fails` columns | `scope`, `hour`, `n` | 0.3 | cart-giftcards | the gift card guard counters: `scope` is `cart:<cart cookie id>` or `all`, `hour` the UTC hour; `all` only feeds the alarm and never blocks a lookup; rows older than 2 hours are deleted by `maintain` |
| `orders.giftcard_total` | minor units | 0.3 | cart-giftcards | |
| `orders.giftcard_id` | bigint | 0.3 | cart-giftcards | the card that pays part of the order; NULL when none |
| `carts.giftcard_id` | bigint | 0.3 | cart-giftcards | the card applied to the cart; NULL when none |
| `cart_lines.gc_email` | text | 0.3 | cart-giftcards | the recipient address of a gift card line |
| `cart_lines.gc_message` | text | 0.3 | cart-giftcards | the message of a gift card line |
| `cart_lines.gc_send_on` | date | 0.3 | cart-giftcards | the send date of a gift card line; NULL sends at payment |
| `gift card code` | 16 characters of Crockford base32 (`0-9` and `A-Z` without `I`, `L`, `O`, `U`), 80 bits, shown in groups of 4 | 0.3 | cart-giftcards | generated from the host random source; read as upper case with spaces and dashes dropped; `code_hash` is the sha-256 of those 16 characters |
| `max_gift_fails_cart` | 5 | 0.3 | cart-giftcards | a code limit: failed codes per cart cookie per hour |
| `max_gift_fails_all` | 200 | 0.3 | cart-giftcards | an alarm threshold, not a limit: failed codes for the whole site per hour; past it the plugin logs a warning and sends `owner_gift_card_alarm` to `owner_email` at most once per hour; the global counter never blocks a lookup, so one client cannot lock out other buyers |
| `013_reminders.sql` | `reminders`, `stock_alerts`, `orders.remind_consent_at` | 0.3 | cart-recovery | |
| `reminders` columns | `id`, `cart_id`, `email`, `token_hash`, `consent_at`, `sent_at`, `unsubscribed_at` | 0.3 | cart-recovery | one row per `cart_id`; `token_hash` (hex sha-256) is NULL until the mail is sent: the token is 32 random hex characters minted at send, never stored; deleted when its order is paid (a row that carries an unsubscribe stays, so the address is still skipped) or its cart is pruned, else 12 months after sending or unsubscribing |
| `stock_alerts` columns | `id`, `product_id`, `variant_key`, `email`, `email_hash`, `token_hash`, `consent_at`, `confirm_sent_at`, `sent_at`, `unsubscribed_at`, `created_at` | 0.3 | cart-recovery | `consent_at` NULL until confirmed (double opt-in); `confirm_sent_at` is set when the `stock_alert_confirm` mail went out and NULL while it is pending, and `sent_at` is only the back in stock mail; `variant_key` is '' for a product without variants, never NULL; `email_hash` is the sha-256 of the case-folded email, unique with `product_id` and `variant_key`; an unconfirmed row is deleted 7 days after `created_at`, and a pending row (`confirm_sent_at` NULL) older than 1 day is deleted unsent; a confirmed one 12 months after sending or unsubscribing |
| `orders.remind_consent_at` | timestamptz | 0.3 | cart-recovery | |
| `014_reports.sql` | `refunds.created_at`, `import_items`, `orders_paid`, `refunds_created` | 0.3 | cart-reports-import | |
| `import_items` columns | `slug`, `import_id`, `source`, `batch`, `position`, `name`, `entry`, `options`, `variants`, `state`, `product_id`, `created_at`, `queued_at`, `applied_at` | 0.3 | cart-reports-import | a checked product import waiting for its entry (`state` staged, queued when its batch is offered to a run for a slug that names no product, applied after a changeset publish, dropped when the slug already named a product or, after a changeset publish that applied an item of its batch, still named none; a queued item otherwise expires after 7 days); deleted by `maintain` 30 days after `created_at` |
| `refunds.created_at` | timestamptz | 0.3 | cart-reports-import | backfilled from `order_events`, approximate for older orders with several refunds; new rows take the database time |
| `015_feed_copy.sql` | `feed_state`, `feed_parts` | 0.3 | cart-discovery | cart 0.3.1 |
| `feed_state` columns | `id`, `build`, `head`, `parts`, `settings_key`, `built_at`, `stale`, `gen`, `claimed_at` | 0.3 | cart-discovery | a single row with `id` 1, the stored copy of the public feed, never the source of truth; a request never builds it, `on_cron_refresh` does, one builder at a time through `claimed_at` (a claim older than 30 seconds is taken over); a request with no usable copy answers 503 with `no-store` and `Retry-After: 60` (core does not pass that header yet) and a stale copy is served as it is; `stale` is set with the collection stale mark and `gen` rises with it, so a build that began before a mark leaves the copy stale; a copy older than 60 minutes or built under other feed settings is rebuilt, and the one built under other settings is not served; `build` 0 means no copy yet and `head` is empty when there is no site address |
| `feed_parts` columns | `build`, `n`, `body` | 0.3 | cart-discovery | the items of one build in order, at most 128 KiB per part, cut at item boundaries; the parts of older builds are deleted at the next build |
| `016_events.sql` | `event_queue`, `review_requests`, `review_tokens`, `orders.review_consent_at`, `orders.news_consent_at` | 0.4 | cart-events | |
| `017_accounts.sql` | `orders.subject`, `stripe_customers` | 0.4 | cart-accounts | plus an index on `subject` and one on `lower(checkout_email)`; `lower(email)` is indexed since `009_orders_v2.sql` |
| `stripe_customers` columns | `subject`, `live`, `customer_id`, `created_at` | 0.4 | cart-accounts | one Stripe customer per member and Stripe mode; deleted by erase and when the last live order of the subject is anonymised |
| `event_queue` columns | `id`, `name`, `order_id`, `ref_id`, `key`, `created_at`, `emitted_at` | 0.4 | cart-events | the outbox of the four events, no personal data; `ref_id` is 1 for `cart.purchase` and `cart.review_requested`, the fulfilment id for `cart.shipped` and the refund id for `cart.refunded`; `key` is `<name>-<order id>-<ref_id>` and unique; `emitted_at` is NULL until the host took the event; deleted 7 days after `emitted_at` |
| `review_requests` columns | `order_id`, `due_at`, `sent_at`, `token_hash`, `unsubscribed_at`, `created_at` | 0.4 | cart-events | one row per order that gave the review consent; `token_hash` (hex sha-256) is the unsubscribe token minted at send, never stored in clear; deleted with the order when it is anonymised |
| `review_tokens` columns | `order_id`, `product_id`, `token_hash`, `expires_at`, `used_at` | 0.4 | cart-events | one row per order and product; only the hex sha-256 of the token is stored; `expires_at` is 60 days after sending; `used_at` stays NULL until a receiver consumes the token; the hashes are passed in `cart.review_requested` |
| `orders.review_consent_at` | timestamptz | 0.4 | cart-events | the review request tick at checkout |
| `orders.news_consent_at` | timestamptz | 0.4 | cart-events | the newsletter tick at checkout |
| `orders.subject` | access subject of the member who ordered | 0.4 | cart-accounts | added by `017_accounts.sql` |
| `max_options` | 3 | 0.2 | cart-variants | a code limit |
| `max_collection_rules` | 12 | 0.2 | cart-collections | a code limit |
| `max_collections` | 100 | 0.2 | cart-collections | a code limit |
| `max_collection_entries` | 500 | 0.2 | cart-collections | a code limit: products in one manual collection |
| `max_rate_bands` | 8 | 0.2 | cart-shipping-tax | a code limit; example: 8 weight steps per rate |
| `max_alert_mails_hour` | 20 | 0.3 | cart-recovery | a code limit: `stock_alert_confirm` mails per hour for the whole site; the default `mail.send` quota is 360 recipients per hour |
| `max_alert_pending` | 500 | 0.3 | cart-recovery | a code limit: stock alert rows with `confirm_sent_at` NULL for the whole site; past it `POST /alert` stores nothing and answers the `error` notice |
| `max_recovery_mails_hour` | 120 | 0.3 | cart-recovery | a code limit: `stock_alert_confirm`, `checkout_reminder` and `stock_alert_back` together per hour; `order_confirmed`, `owner_new_order` and the other order mail are not counted and always go first |
| `max_shipping_options` | 5 | 0.2 | cart-shipping-tax | Stripe shipping options per session |
| data kept | the `retention_years` anonymiser also clears `orders.checkout_email`, `discount_uses.email_hash` and `gift_cards.recipient_email` | 0.2 | cart-discounts, cart-giftcards | reminder and alert rows are deleted, not anonymised |

## 25. Public routes 0.2 to 0.4

Served at `/p/cart<path>`, `public: true`. New `msg` codes of 0.2 to 0.4 (the code list of section 5 stays): `gcbal` (the gift card balance in minor units, up to 9 digits, shown once then cleared), `gcnone`, `gctax` (a gift card that does not cover the whole order while Stripe Tax is on), `gcdate` (a send date outside the next 365 days), `alertok`, `email` (not a valid address), `option` (an option is missing), `pwyw` (amount outside the allowed range), `consent` (the digital content tick is missing), `dl` (a download link that is used up, expired or revoked), `reorder` (how many lines of a reordered order could not be added). Core answers every plugin route with a sandboxing `Content-Security-Policy` (no forms, no scripts, opaque origin), so no route below answers HTML meant for interaction: a page with a button is a declared page path (section 26), whose form posts to a route below. The section 8 `Sec-Fetch-Site` rule covers every POST route below except `POST /stripe/webhook`; a request without the header (a mail provider's one-click request) is not refused. A redirect `Location` is a same-site path, except `POST /pay` from 0.3.

| Name | Value | Release | Phase/owner | Notes |
|---|---|---|---|---|
| `GET /summary` | public, private JSON | 0.2 | cart-orders-v2 | `{"count", "lines": [{"title", "variant_label", "qty", "price_text"}], "subtotal_text", "currency"}`; `Cache-Control: private, no-store`; reads the `cart` cookie, sets none; for theme scripts such as a header cart count |
| `POST /discount` | public | 0.2 | cart-discounts | field `code` applies a code, `remove=1` removes it; 303 to `/cart?code=<result>` |
| `POST /orders` | public | 0.2 | cart-emails | field `email`; sends `orders_lookup` directly (no queue row, the address is never stored); at most `max_lookups_email` mails per address and `max_lookups_site` lookups per site per hour (`mail_limits`); 303 to `/orders?sent=1` for every input: unknown, invalid or limited address, bad form, failure; no `msg` code |
| `POST /gift-card` | public | 0.3 | cart-giftcards | field `code`; balance check under the gift card guard: a code that is not 16 valid characters or not a live card counts one failure in `gift_card_fails` for `cart:<cart cookie id>` and for `all`; a request without a cart cookie is given one in its answer and counts only for `all`, so it is never blocked and never blocks another buyer; at `max_gift_fails_cart` for that cart in the current hour the lookup is skipped and the answer is the unknown code answer; `max_gift_fails_all` only raises the alarm and never skips a lookup; one rule for both routes, no client address needed; 303 to `/gift-card` with the answer in the `msg` cookie (`gcbal` or `gcnone`); an unknown, expired, disabled or blocked code gets the same `gcnone` answer |
| `POST /gift-card/apply` | public | 0.3 | cart-giftcards | field `code` applies a card to the cart, `remove=1` removes it; 303 to `/cart` (a refused code sets `msg` `gcnone`); same gift card guard as `POST /gift-card`; with Stripe Tax on, a card pays whole orders only |
| `GET /dl/{id}` | public | 0.3 | cart-digital | `{id}` is the unguessable download token of one file (looked up by `token_hash`), not a row number; a use is counted only when `counted_at` is older than the signed link window (10 minutes), so a repeat or a resumed download within the window does not burn a second use (a scanner that opens the link can still use one); the token is the first 32 hex characters of the sha-256 of `cart-dl:<order token>:<pos>:<media id>`, so the order page can show it without storing it; the link is signed first (`media.sign`, 600 s, `download`) and the use is counted after, so a failed sign never burns a use; spent, expired, revoked or anonymised answers a plain `410` page, and a failed sign or count a plain `503`, never a redirect: the order token is a stronger credential than the download token and must not be reachable from it; an unknown token is a plain 404; `Cache-Control: no-store`; then 303 to the path part of the `media.sign` url (strip scheme and host: core refuses an absolute `Location`) |
| `POST /remind/unsubscribe` | public | 0.3 | cart-recovery | one-click unsubscribe (RFC 8058): the `List-Unsubscribe` header of `checkout_reminder` and `stock_alert_back` points here with `?t=<token>` as an absolute `https://` URL (core refuses http and paths) built from the origin of the `/checkout` page entity (the origin every mail link uses); with no `https` origin the header is left out and the body link remains; same answer for every token; the route reads `t` from the query, else from the body; the email body link is the page `/unsubscribe` (section 26), never a route |
| `POST /alert` | public | 0.3 | cart-recovery | fields `entry`, `variant`, `email`; back-in-stock double opt-in; one row per (`email_hash`, product, variant), a repeat sends nothing; `stock_alert_confirm` goes from the `mail` cron within `max_alert_mails_hour` and `max_recovery_mails_hour`, oldest pending row first, and the rest wait for the next hour; an address holds at most one unconfirmed row; the pending queue is bounded by `max_alert_pending`, and past it the answer is the `error` notice instead of the thanks; every other case answers the same 303 to the product page |
| `POST /alert/confirm` | public | 0.3 | cart-recovery | field `t` (token) from the `/alert` page; sets `consent_at`; 303 to the product page; a GET never confirms |
| `POST /reorder` | public | 0.4 | cart-accounts | field `t` (order token); adds that order's lines to the cart of the signed-in member, only for an order the visitor owns (subject or verified email); any other token, a visitor who is not signed in and an unknown token change nothing and get the same 303 to `/cart`; lines that cannot be added are counted in msg `reorder` |
| `POST /pay` | public, section 8 | 0.3 | cart-digital | from 0.3 answers 303 straight to `https://checkout.stripe.com/...` through `redirect_hosts` instead of the pay step page |
| `POST /stripe/webhook` | public, section 8 | 0.2 | cart-orders-v2, cart-discounts, cart-giftcards, cart-digital | adds the Stripe event `charge.refunded` (dashboard refunds into `refunds`, matched by `stripe_refund_id`, cart-orders-v2); books `discount_uses` (cart-discounts); from 0.3 takes gift card balances and mints `downloads` |

Form fields that the samples of section 30 use, so parts and themes agree:

| Name | Value | Release | Phase/owner | Notes |
|---|---|---|---|---|
| `field o1` | option value of `POST /add`, also `o2` and `o3` | 0.2 | cart-variants | position 1 to 3; the value is the option value text |
| `field email` | address on `POST /checkout` | 0.2 | cart-discounts | stored as `orders.checkout_email`; also the field of `POST /orders` and `POST /alert` |
| `field remind` | `1` on `POST /checkout` | 0.3 | cart-recovery | the reminder consent tick |
| `field review` | `1` on `POST /checkout` | 0.4 | cart-events | the review request tick; only shown with `review_requests` `opt_in`, stored as `orders.review_consent_at` |
| `field news` | `1` on `POST /checkout` | 0.4 | cart-events | the newsletter tick; only shown with `newsletter_tick`, stored as `orders.news_consent_at` |
| `field pwyw` | amount on `POST /add` in whole currency units, up to 2 decimals | 0.3 | cart-digital | for a pay what you want variant, within `pwyw_min` and the maximum the site allows |
| `field gc_to` | recipient email of a gift card line on `POST /add` | 0.3 | cart-giftcards | optional: empty sends to the buyer |
| `field gc_msg` | message of a gift card line on `POST /add` | 0.3 | cart-giftcards | up to 500 characters, a longer value is cut |
| `field gc_on` | send date `YYYY-MM-DD` of a gift card line on `POST /add` | 0.3 | cart-giftcards | today to 365 days ahead, UTC; empty sends at payment |
| `field postcode` | postcode on `POST /checkout` | 0.2 | cart-shipping-tax | needed only for a rate with `postcodes`; normalised upper case without spaces |
| `field consent_digital` | `1` on `POST /checkout` | 0.3 | cart-digital | the digital content consent tick |

## 26. Page paths, prefix and `page_query` 0.2 to 0.4

Appended to sections 6 and 7. Each page except `/account` is a kit page whose core `content` block has `props.anchor: "cart"` (section 33). Core passes the first value of a declared key only and drops a value over 256 bytes; with these keys the manifest declares 13 of core's 16.

| Name | Value | Release | Phase/owner | Notes |
|---|---|---|---|---|
| `/orders` | kit page slug `orders` | 0.2 | cart-emails, kits | order lookup form, then `sent=1` |
| `/collections` | kit page slug `collections` | 0.2 | cart-collections, kits | without `c` lists published collections; with `c` shows one |
| `/gift-card` | kit page slug `gift-card` | 0.3 | cart-giftcards, kits | balance check |
| `/unsubscribe` | kit page slug `unsubscribe` | 0.3 | cart-recovery, kits | the link in the email body, `?t=<token>`; `t` is the reminder token here; one button posting `t` to `POST /remind/unsubscribe`; a GET never unsubscribes (link scanners) |
| `/alert` | kit page slug `alert` | 0.3 | cart-recovery, kits | the link of `stock_alert_confirm`, `?t=<token>` (the alert token); one button posting `t` to `POST /alert/confirm`; a GET never confirms |
| `/account` | the members account page | 0.4 | cart-accounts | not a kit page of this plugin: cart appends the `cart_account` orders block to that page (as `cart_buy` on a product page); several plugins may declare one path |
| `/collections/` | prefix | 0.2 | cart-collections | the plugin is called only for paths core resolves (a 404 under the prefix does not call it), so `/collections?c=<slug>` is the address of every collection; under the prefix the plugin adds the `cart_collection` block of the collection whose slug is the last path segment, and nothing when there is none; a clean `/collections/<slug>` for every slug needs core (not scheduled); not part of 0.3 |
| `c` | collection slug | 0.2 | cart-collections | `/collections` |
| `t` | reminder token | 0.3 | cart-recovery | `/cart`; the link of `checkout_reminder`, `/cart?t=<token>`; within 7 days of the send it sets the cart cookie to the reminder's cart and shows the cart as usual; the link is reusable (a mail link scanner opens it first) until a checkout starts from that cart after the send, the order is paid or the cart is pruned; an unknown, expired or used token changes nothing; no `r` key |
| `min` | lowest price in whole currency units (the plugin converts), digits only | 0.2 | cart-collections | `/collections` |
| `max` | highest price in whole currency units (the plugin converts), digits only | 0.2 | cart-collections | `/collections` |
| `avail` | `1` | 0.2 | cart-collections | in stock only |
| `opt` | `<position>:<value>` pairs joined by `,` | 0.2 | cart-collections | one value, never a repeated key; at most 6 pairs; `<position>` 1 to 3; each `<value>` is percent-encoded before joining; example: `?opt=1%3ARed%2C2%3AM` is colour Red and size M; same position matches any, different positions all; filter links carry the joined value, a form can send one pair |
| `sort` | `new`, `price_asc`, `price_desc`, `title`, `manual` | 0.2 | cart-collections | default `manual` for `manual` collections, `new` for `rules` |
| `page` | page number from 1, digits only | 0.2 | cart-collections | `cart-pager` |
| `code` | `applied`, `removed`, `refused` | 0.2 | cart-discounts | `/cart`; the result of `POST /discount`, never the code itself |
| `sent` | `1` | 0.2 | cart-emails | `/orders` |

## 27. Admin tabs and routes 0.2 to 0.4

New tabs of the admin page (section 9 `ui`): Products, Collections, Discounts, Tax, Emails, Customers (0.2); Gift cards, Reports (0.3). Routes are served at `/api/v1/p/cart<path>`; owner+editor means roles `["owner", "editor"]`; owner means no `roles` key. Editors may view Products, Collections, Stock, Orders and Customers; every edit of products and collections, Discounts, Gift cards, Tax, Emails, Reports, the customer export and erase are owner only.

| Name | Value | Release | Phase/owner | Notes |
|---|---|---|---|---|
| `GET /admin/products` | owner+editor | 0.2 | cart-variants | Products tab list; every product, read one page at a time, 503 with a message over 10000 products or 8 s |
| `GET /admin/products/{id}` | owner+editor | 0.2 | cart-variants | options, variants, stock history |
| `POST /admin/products/{id}` | owner | 0.2 | cart-variants | options |
| `POST /admin/products/{id}/variants` | owner | 0.2 | cart-variants | variant grid |
| `POST /admin/products/import` | owner | 0.3 | cart-reports-import | product CSV; `dry=1` lists the changes without writing |
| `GET /admin/collections` | owner+editor | 0.2 | cart-collections | |
| `POST /admin/collections` | owner | 0.2 | cart-collections | create, edit, delete; the save answers `count: null` and builds no cache, the count appears once `refresh` has built it |
| `GET /admin/discounts` | owner | 0.2 | cart-discounts | |
| `POST /admin/discounts` | owner | 0.2 | cart-discounts | |
| `GET /admin/tax` | owner | 0.2 | cart-shipping-tax | |
| `POST /admin/tax` | owner | 0.2 | cart-shipping-tax | |
| `GET /admin/emails` | owner | 0.2 | cart-emails | |
| `POST /admin/emails` | owner | 0.2 | cart-emails | saves one `mail_texts` row |
| `GET /admin/emails/{name}/preview` | owner | 0.2 | cart-emails | |
| `POST /admin/emails/{name}/test` | owner | 0.2 | cart-emails | sends to `owner_email` |
| `GET /admin/customers` | owner+editor | 0.2 | cart-orders-v2 | `flags` is empty until a consent record exists (0.3); the discount code order filter waits for cart-discounts |
| `POST /admin/customers/export` | owner | 0.2 | cart-orders-v2 | one person's data; the address is a body field, never a query, so it stays out of access logs |
| `POST /admin/customers/erase` | owner | 0.2 | cart-orders-v2 | one person's data |
| `POST /admin/orders/{id}/note` | owner+editor | 0.2 | cart-orders-v2 | staff note into `order_events` |
| `POST /admin/orders/{id}/tags` | owner+editor | 0.2 | cart-orders-v2 | |
| `POST /admin/orders/ship` | owner+editor | 0.2 | cart-orders-v2 | mark up to 50 orders shipped, every remaining line, no tracking link |
| `POST /admin/orders/{id}/downloads/reset` | owner | 0.3 | cart-digital | body `{"pos"}`; `used` 0, `until` extended by `download_days` from now or the old end, whichever is later; timeline row |
| `GET /admin/media` | owner | 0.3 | cart-digital | the file picker: `media.list` filtered to private items (no `public_url`, no `access`); `folder`, `offset` query |
| `GET /admin/gift-cards` | owner | 0.3 | cart-giftcards | |
| `POST /admin/gift-cards` | owner | 0.3 | cart-giftcards | issue, disable |
| `GET /admin/reports` | owner | 0.3 | cart-reports-import | |
| `GET /admin/reports.csv` | owner | 0.3 | cart-reports-import | |
| `GET /admin/stock.csv` | owner | 0.3 | cart-reports-import | stock list as a file: product, variant, sku, on hand, reserved, available, cost, value |
| `GET /admin/products/import` | owner | 0.3 | cart-reports-import | import progress and the inputs of the next batch of the `import_products` run |
| `import_products` (run) | owner | 0.3 | cart-reports-import | inputs `payload`, `payload_2` to `payload_15`, `status`; started from the Products tab; source key `product:<slug>`; no images in 0.3 |
| `Reports tab` | owner | 0.3 | cart-reports-import | owner only as the routes; days in the site time zone |
| `import parts` | owner | 0.3 | cart-reports-import | body `import`, `part`, `parts`, `source`, `header`, `rows`, `lines`, `total`; at most 900 KiB a part, 2000 rows a file; `dry=1` writes nothing |

## 28. Settings keys 0.2 to 0.4

Appended to section 16.1; the keys there keep their meaning. Value is the default.

| Name | Value | Release | Phase/owner | Notes |
|---|---|---|---|---|
| `oversell_default` | `deny` | 0.2 | cart-variants | `deny` or `continue`, for new variants |
| `variants_cap` | 250 | 0.2 | cart-variants | a code limit, not a settings key: variants per product in the `variants` table; the cap of 100 on the entry's `variants[]` fallback stays |
| `discount_codes` | true | 0.2 | cart-discounts | switch; while on and any plugin code or automatic offer is active, `allow_promotion_codes` is ignored (Stripe takes one coupon or promotion codes, not both); one ad-hoc Stripe coupon per session |
| `tax_mode` | `flat` | 0.2 | cart-shipping-tax | `flat` (the 0.1 `tax_rate_percent`), `table` (`tax_rates`) or `stripe`; `stripe_automatic_tax` true keeps its 0.1 meaning and wins |
| `tax_id_collection` | false | 0.2 | cart-shipping-tax | Stripe Checkout tax id field |
| `gift_card_expiry_months` | 0 | 0.3 | cart-giftcards | 0 is never |
| `remind_after_minutes` | 60 | 0.3 | cart-recovery | after the hold expires |
| `review_requests` | `off` | 0.4 | cart-events | `off` or `opt_in`; opt_in shows the review tick at checkout and sends one review request mail per ticked order; any other value is `off` |
| `review_after_days` | 7 | 0.4 | cart-events | 1 to 60; days after shipped plus grace days, or after collection |
| `newsletter_tick` | false | 0.4 | cart-events | shows the unticked newsletter tick at checkout |
| `download_limit` | 5 | 0.3 | cart-digital | downloads per file |
| `download_days` | 30 | 0.3 | cart-digital | days after payment |
| `stripe_customer` | false | 0.4 | cart-accounts | one Stripe customer per member |
| `low_stock_hour` | `08:00` | 0.3 | cart-reports-import | from 0.3 in the site time zone from `site.info`, UTC when the host refuses it; this replaces the note of section 16.1 |

39 settings keys after 0.4 (27 plus 12; `variants_cap` is not one).

Tax at payment. The effective mode is `stripe` when `stripe_automatic_tax` is true, else `tax_mode`.

- `flat`: the 0.1 rule. With prices that include tax the stored tax is the part of the total at `tax_rate_percent`; with prices that exclude tax nothing is added.
- `table`: the country is the shipping country (`shop_country` for a collection) and the region is the value chosen on `/checkout` (a subdivision code without the country prefix, empty when none). A line takes the `tax_rates` row of its place and class, the region row first and then the country row; an empty class is `standard`; no row means no tax. Shipping is taxed at the `standard` rate of the place when that row has `shipping_taxed`. Lines with the same rate are taxed together, rounded half up (amount times rate over 10000 for prices that exclude tax, over 10000 plus the rate for prices that include it) and spread over the lines by largest remainder, ties to the lower line. Only the sum is stored, in `orders.tax_included`. With prices that include tax the unit amounts and `total` stay items plus shipping. With prices that exclude tax `total` is items plus shipping plus tax, and the Stripe session gets one more line item named `Tax` (quantity 1, amount `tax_included`).
- `stripe`: `automatic_tax[enabled]` is set and `tax_included` is 0.
- In every mode each line item and the shipping option carry `tax_behavior`: `inclusive` when `prices_include_tax`, else `exclusive`. `tax_id_collection[enabled]` is set when `tax_id_collection` is true. Amounts always come from the stored order, never from a new calculation.

## 29. Emails 0.2 to 0.4

`mail_texts.name` is the email name. 0.2 makes 14 emails editable: the 13 of section 16.2 plus `orders_lookup`.

| Name | Value | Release | Phase/owner | Notes |
|---|---|---|---|---|
| `order_confirmed` | customer | 0.2 | cart-emails | editable |
| `order_shipped` | customer | 0.2 | cart-emails | editable |
| `order_ready` | customer | 0.2 | cart-emails | editable |
| `order_collected` | customer | 0.2 | cart-emails | editable |
| `order_refunded` | customer | 0.2 | cart-emails | editable |
| `order_cancelled` | customer | 0.2 | cart-emails | editable |
| `withdrawal_received` | customer | 0.2 | cart-emails | editable |
| `owner_new_order` | owner | 0.2 | cart-emails | editable |
| `owner_paid_short` | owner | 0.2 | cart-emails | editable |
| `owner_address_check` | owner | 0.2 | cart-emails | editable |
| `owner_double_paid` | owner | 0.2 | cart-emails | editable |
| `owner_withdrawal` | owner | 0.2 | cart-emails | editable |
| `owner_low_stock` | owner | 0.2 | cart-emails | editable |
| `orders_lookup` | customer | 0.2 | cart-emails | links to the orders of that address, sent by `POST /orders` |
| `download_ready` | customer | 0.3 | cart-digital | download links |
| `gift_card_sent` | customer | 0.3 | cart-giftcards | to the recipient at `send_at` |
| `gift_card_receipt` | customer | 0.3 | cart-giftcards | to the buyer |
| `owner_gift_card_alarm` | owner | 0.3 | cart-giftcards | failed gift card codes passed `max_gift_fails_all` in an hour; at most one per hour; no code is quoted |
| `checkout_reminder` | customer | 0.3 | cart-recovery | one reminder, sent from the `mail` cron within `max_recovery_mails_hour`; `List-Unsubscribe` header |
| `stock_alert_confirm` | customer | 0.3 | cart-recovery | double opt-in link to the page `/alert` |
| `stock_alert_back` | customer | 0.3 | cart-recovery | back in stock; `List-Unsubscribe` header |
| `review_request` | customer | 0.4 | cart-events | opt in (setting `review_requests` and the buyer's tick); sent `review_after_days` after shipped plus the grace days, or after collection; `List-Unsubscribe` header; one link per product (`/products/<slug>?rate=<token>`) |

## 30. Markup classes and sample markup 0.2 to 0.4

### 30.1 Sections

| Name | Value | Release | Phase/owner | Notes |
|---|---|---|---|---|
| `cart_collection` | `/collections` | 0.2 | cart-collections | list of collections, or one with filter, sort and pager |
| `cart_lookup` | `/orders` | 0.2 | cart-emails | order lookup form |
| `cart_gift_card` | `/gift-card` | 0.3 | cart-giftcards | balance check |
| `cart_account` | `/account` | 0.4 | cart-accounts | the member's orders with Reorder |

### 30.2 Classes

| Name | Value | Release | Phase/owner | Notes |
|---|---|---|---|---|
| `cart-opt` | option groups in `cart_buy` | 0.2 | cart-variants | no script |
| `cart-opt__group` | one option | 0.2 | cart-variants | |
| `cart-opt__value` | one value | 0.2 | cart-variants | |
| `is-unavailable` | modifier of `cart-opt__value` | 0.2 | cart-variants | sold out or no such variant |
| `cart-pairs` | variant table in `cart_buy` | 0.2 | cart-variants | |
| `cart-filter` | filter form on `/collections` | 0.2 | cart-collections | |
| `cart-sort` | sort select on `/collections` | 0.2 | cart-collections | |
| `cart-pager` | pager on `/collections` | 0.2 | cart-collections | |
| `cart-code` | discount box on `/cart` | 0.2 | cart-discounts | |
| `cart-code__applied` | applied code line | 0.2 | cart-discounts | |
| `cart-email` | email field on `/checkout` | 0.2 | cart-discounts | |
| `cart-lookup` | order lookup form on `/orders` | 0.2 | cart-emails | |
| `cart-postcode` | postcode field on `/checkout` | 0.2 | cart-shipping-tax | |
| `cart-remind` | reminder tick on `/checkout` | 0.3 | cart-recovery | unticked by default |
| `cart-review` | review request tick on `/checkout` | 0.4 | cart-events | only with `review_requests` `opt_in`; unticked |
| `cart-news` | newsletter tick on `/checkout` | 0.4 | cart-events | only with `newsletter_tick`; unticked |
| `cart-alert` | back-in-stock form in `cart_buy` | 0.3 | cart-recovery | |
| `cart-dl` | downloads list on `/order` | 0.3 | cart-digital | |
| `cart-gc` | gift card form | 0.3 | cart-giftcards | `/gift-card` and `/cart` |
| `cart-gc__balance` | balance line | 0.3 | cart-giftcards | |
| `cart-account` | orders block on `/account` | 0.4 | cart-accounts | |

Samples follow the section 19 rules.

`cart_buy` options:

```html
<div class="cart cart-buy">
  <form method="post" action="/p/cart/add">
    <input type="hidden" name="entry" value="42">
    <fieldset class="cart-opt">
      <div class="cart-opt__group">
        <span>Colour <!-- example --></span>
        <label class="cart-opt__value"><input type="radio" name="o1" value="Red" checked> Red <!-- example --></label>
        <label class="cart-opt__value is-unavailable"><input type="radio" name="o1" value="Blue" disabled> Blue <!-- example --></label>
      </div>
    </fieldset>
    <table class="cart-pairs">
      <tr><th>Red, M <!-- example --></th><td>£24.00 <!-- example --></td></tr>
    </table>
    <button class="cart-button cart-buy__add" type="submit">Add to cart</button>
  </form>
  <form class="cart-alert" method="post" action="/p/cart/alert">
    <input type="hidden" name="entry" value="42">
    <input type="hidden" name="variant" value="blue-m">
    <label>Email me when it is back <input type="email" name="email"></label>
    <button class="cart-button" type="submit">Notify me</button>
  </form>
</div>
```

`cart_collection`:

```html
<div class="cart cart-filter">
  <form method="get" action="/collections">
    <input type="hidden" name="c" value="summer">
    <label>From <input type="number" name="min" value="10"></label>
    <label>To <input type="number" name="max" value="50"></label>
    <label><input type="checkbox" name="avail" value="1"> In stock only</label>
    <select class="cart-sort" name="sort">
      <option value="new">Newest</option>
      <option value="price_asc">Price, low to high</option>
    </select>
    <button class="cart-button" type="submit">Show</button>
  </form>
  <p><a href="/collections?c=summer&amp;opt=1%3ARed">Red <!-- example --></a></p>
  <nav class="cart-pager"><a href="/collections?c=summer&amp;page=2">Next page</a></nav>
</div>
```

`cart_lines` discount and gift card:

```html
<div class="cart cart-code">
  <form method="post" action="/p/cart/discount">
    <label>Discount code <input type="text" name="code" maxlength="64"></label>
    <button class="cart-button" type="submit">Apply</button>
  </form>
  <form class="cart-code__applied" method="post" action="/p/cart/discount">
    <span>SUMMER10 applied <!-- example --></span>
    <input type="hidden" name="remove" value="1">
    <button class="cart-button" type="submit">Remove</button>
  </form>
  <form class="cart-gc" method="post" action="/p/cart/gift-card/apply">
    <label>Gift card <input type="text" name="code" maxlength="64"></label>
    <button class="cart-button" type="submit">Use card</button>
  </form>
</div>
```

`cart_checkout` email and reminder:

```html
<div class="cart cart-methods">
  <form method="post" action="/p/cart/checkout">
    <label class="cart-email">Email <input type="email" name="email" maxlength="254"></label>
    <label class="cart-remind"><input type="checkbox" name="remind" value="1"> Email me one reminder if I do not finish</label>
    <label class="cart-review"><input type="checkbox" name="review" value="1"> Email me once to ask for a review</label>
    <label class="cart-news"><input type="checkbox" name="news" value="1"> Send me the newsletter</label>
    <button class="cart-button" type="submit">Review and pay</button>
  </form>
</div>
```

`cart_checkout` postcode, shown after the last rate that has `postcodes`:

```html
<div class="cart cart-methods">
  <form method="post" action="/p/cart/checkout">
    <label>Postcode <input class="cart-postcode" name="postcode" autocomplete="postal-code" maxlength="20"></label>
    <button class="cart-button" type="submit">Continue to payment</button>
  </form>
</div>
```

`cart_order` downloads:

```html
<ul class="cart cart-dl">
  <li><a class="cart-button" href="/p/cart/dl/0f3c9a7d2b6e4c1f8a5d3e2b1c0a9f8e">Download Guide.pdf <!-- example --></a> 4 of 5 left</li>
</ul>
```

`cart_gift_card`:

```html
<div class="cart cart-gc">
  <form method="post" action="/p/cart/gift-card">
    <label>Gift card code <input type="text" name="code" maxlength="64"></label>
    <button class="cart-button" type="submit">Check balance</button>
  </form>
  <p class="cart-gc__balance">Balance £20.00 <!-- example --></p>
</div>
```

`cart_lookup`:

```html
<div class="cart cart-lookup">
  <form method="post" action="/p/cart/orders">
    <label>Email <input type="email" name="email" maxlength="254"></label>
    <button class="cart-button" type="submit">Email me my orders</button>
  </form>
</div>
```

`cart_account`:

```html
<div class="cart cart-account">
  <table>
    <tr><th>A-1042 <!-- example --></th><td>£52.00 <!-- example --></td></tr>
  </table>
  <form method="post" action="/p/cart/reorder">
    <input type="hidden" name="t" value="token">
    <button class="cart-button" type="submit">Reorder</button>
  </form>
</div>
```

## 31. Builder source params and item attrs 0.2 to 0.4

Appended to section 11 (source `products`). Core sends a text param of at most 200 bytes.

| Name | Value | Release | Phase/owner | Notes |
|---|---|---|---|---|
| `collection` | param, text | 0.2 | cart-collections | collection slug |
| `related_to` | param, text | 0.2 | cart-collections | entry id; products sharing a collection or category, without the entry itself |
| `sort` | param, select: `new`, `price_asc`, `price_desc`, `title`, `manual` | 0.2 | cart-collections | `manual` is the collection order or the `ids` order |
| `compare_text` | item `attrs` key | 0.2 | cart-variants | compare-at price text, '' when none |
| `rating` | item `attrs` key | 0.4 | cart-events | reserved; absent until cart can read ratings |

## 32. Events (0.4)

Names `<plugin>.<event>`, declared in the manifest `emits` (name and JSON schema). Amounts are minor units. Each event carries `event_key`, the same string as the `events.emit` key: `<event>-<order id>-<seq>`, where `<seq>` is `1` for `cart.purchase` and `cart.review_requested`, and the fulfilment or refund id for the other two. Delivery is at least once and not ordered: a receiver dedupes on `event_key`. Events are queued in `event_queue` in the statement that books the change and emitted right after it, or by the `maintain` cron; `cart.review_requested` is queued right after the review request mail is sent and is published by the `maintain` cron. `lines` items are `{"product_id", "variant_key", "sku", "title", "qty", "unit"}` (`title` is the line name at purchase, `unit` the unit price). `email` (`cart.purchase`) and `tracking_url` (`cart.shipped`) are `x-personal`: they only reach receivers that hold `events.personal`. No address, phone, name or token is in any event: `cart.review_requested` carries only the hex sha-256 of each review token, never the token.

| Name | Value | Release | Phase/owner | Notes |
|---|---|---|---|---|
| `cart.purchase` | `event_key`, `order_ref`, `currency`, `total`, `discount_total`, `shipping_total`, `tax_total`, `lines`, `email`, `newsletter_consent` | 0.4 | cart-events | once per paid order, including `paid_short`; `email` is absent when empty; `newsletter_consent` is the checkout tick |
| `cart.shipped` | `event_key`, `order_ref`, `lines`, `tracking_url` | 0.4 | cart-events | per fulfilment (`lines` are the parcel's quantities); none for a collection order |
| `cart.refunded` | `event_key`, `order_ref`, `currency`, `amount`, `lines`, `source` | 0.4 | cart-events | per refund row, `source` `admin` (`lines` are the restocked lines) or `dashboard` (`lines` is empty); none for a gift card only refund or a cancel without money |
| `cart.review_requested` | `event_key`, `order_ref`, `items`, `expires_at` | 0.4 | cart-events | once per review request mail the host took; `items` are `{"product_id", "token_hash"}`, one per product with a link; `token_hash` is `review_tokens.token_hash`, the hex sha-256 of the link's `rate` token; `expires_at` is the tokens' expiry (UTC, RFC 3339); none when no mail is sent or the tokens are gone |

## 33. Kit names 0.2 to 0.4

Kits keep their cart range until a kit release moves it.

| Name | Value | Release | Phase/owner | Notes |
|---|---|---|---|---|
| `orders` | kit page, path `/orders`, anchor `cart` | 0.2 | kits | |
| `collections` | kit page, path `/collections`, anchor `cart` | 0.2 | kits | |
| `gift-card` | kit page, path `/gift-card`, anchor `cart` | 0.3 | kits | |
| `unsubscribe` | kit page, path `/unsubscribe`, anchor `cart` | 0.3 | kits | |
| `alert` | kit page, path `/alert`, anchor `cart` | 0.3 | kits | |
| `Collections` | header menu item to `/collections` | 0.2 | kits | |
| `schemas` | ratings plugin setting `["product"]` | 0.2 | kits | kits that ship ratings rate products |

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

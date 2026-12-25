# Winery kit contract

Canonical names for the `winery` kit, the `winery` site type and the winery additions to the `itadakimasu` theme, plus the generic additions to the `members` plugin. Later releases may append; never rename or renumber. Winery, wine, beer, brewery, club, cellar and vintage words live only in the kit, the site type and the theme, never in a shared plugin's names.

The Owner column names the part that ships each item: winery-kit (`kit.json`, README), site-type-winery (seed), itadakimasu-winery (theme), members-club-delivery (the `members` additions), `cart` and `table-booking` (names already folded into those plugins), `core`.

Status: fixed by part `winery-contract`. Core names follow core `docs/KITS.md`; owner names follow the merged plugin contracts (`plugins/cart/CONTRACT.md`, `plugins/table-booking/CONTRACT.md`) and `plugins/members/plugin.json`.

Folder: until `kits/winery/kit.json` exists, `scripts/changed-kits.sh` ignores this folder. winery-kit adds a `winery)` case (`CONTRACT\.md`) to the step 1 `allow` list in `scripts/check-kit.sh`, as the band kit did.

## W1 Core names

| Name | Value | Owner | Notes |
|---|---|---|---|
| `site.age-confirm` | core feature | core | the kit lists it in `requires` |
| `kit.forms` | core feature | core | the kit lists it in `requires` |
| `media.private` | core feature | core | needed by cart 0.3 and later (retail precedent); the kit lists it in `requires` |
| `switches.age_confirm` | bool, set by the owner, needs `site.age-confirm` | core | winery-kit ships it `true` |
| `/-/age-confirm` | POST path of the age gate | core | |
| `age-gate` | partial; the theme overrides it as `partials/age-gate.html` | core, itadakimasu-winery | |
| `hm-age-gate`, `hm-age-gate__dob`, `hm-age-gate__actions`, `hm-btn` | classes of the partial | core | the theme styles them |
| `hm-age-gate-title`, `hm-age-country`, `hm-age-day`, `hm-age-month`, `hm-age-year` | ids of the partial | core | |
| gate defaults | date of birth, age 18, age 21 for the US, remembered 30 days, the visitor picks the country | core | owner-editable, not set by the kit |
| `Winery`, `Brewery`, `Distillery` | business types (food types) | core | site-type-winery picks one |
| kit page cap | 32 | core | `MaxKitPages`; the kit uses all 32 (W5) |

## W2 Owner names reused

Versions read at `origin/main` when this contract was fixed. winery-kit owns the plugin version ranges; this kit assumes cart `^0.4.1` (retail parity).

| Name | Value | Owner | Notes |
|---|---|---|---|
| table-booking 0.1.3 content types | `experience`, `space`, `menu`, `table-booking-page` | table-booking | C2; the schemas are the plugin's (W4) |
| table-booking sections and partials | listing sections, flow sections, `tb_book_button`, `tb_enquire_button`, class prefix `tb-` | table-booking | C3 |
| table-booking page paths | 10 paths, all type `table-booking-page` | table-booking | C4; `page_query` is the plugin's |
| cart 0.4.1 `page_paths` | `/cart`, `/checkout`, `/order`, `/orders`, `/collections`, `/gift-card`, `/unsubscribe`, `/alert`, `/account` | cart | 9 paths; `plugins/cart/CONTRACT.md` § 6 and § 26 |
| cart prefixes | `/products/`, `/collections/` | cart | § 6 |
| cart `product` type | kit schema `plugins/cart/kit-schemas/product.json` | cart | § 18 and § 19 |
| members 0.1.13 `page_paths` | `/subscribe`, `/signin`, `/welcome`, `/account`, `/enrol`, `/directory` | members | 6 paths |
| members prefixes | `/courses/` | members | no kit page sits under it |
| members tier fields | `monthly_amount`, `annual_amount`, `monthly_price_id`, `annual_price_id`, `monthly_price_amount`, `annual_price_amount` | members | `plugins/members/tiers.go` |
| members checkout `interval` | `month`, `year` | members | `plugins/members/checkout.go` |
| members sections | `members_pricing`, `members_account`, `members_signin`, `members_welcome` | members | |

## W3 Extend names

Status `folded`: the owner plugin already ships the name; the section is the owner's contract. Status `here`: this contract fixes the name and the named part builds it.

### E1 members (here, members-club-delivery)

| Name | Value | Status | Notes |
|---|---|---|---|
| `quarterly_amount` | tier field, beside `monthly_amount` and `annual_amount` | here | |
| `quarterly_price_id` | tier field | here | |
| `quarterly_price_amount` | tier field | here | |
| `quarter` | new checkout `interval` value, beside `month` and `year`; shown as "every 3 months" | here | |
| `includes_delivery` | tier field, bool | here | |
| `delivery_countries` | tier field, list of ISO 3166-1 alpha-2 codes; default is the site's country | here | |
| `pickup_allowed` | tier field, bool | here | |
| `pickup_text` | tier field, text | here | |
| `perks_text` | tier field, text | here | |
| `perks_code` | tier field, text | here | |
| `confirm_text` | tier field, text the member must tick | here | |
| `fulfilment` | member field, `delivery` or `pickup` | here | |
| `delivery_address` | member field; filled from Stripe only, never typed by the member | here | |
| `delivery_runs` | table, columns `tier`, `name`, `date`, `state` | here | `state` values are not fixed yet: members-club-delivery lists them here before any code, and they never change after release |
| `delivery_items` | table, columns `run`, `member`, `method` (`delivery` or `pickup`), `state`, `address` (snapshot of the member's `delivery_address` when the item is made) | here | |
| `delivery_items.state` | `to_send`, `sent`, `to_collect`, `collected`, `hold`, `problem` | here | the only values; delivery items use `to_send` and `sent`, pickup items use `to_collect` and `collected` |
| `Deliveries` | admin tab | here | |
| `delivery_sent` | mail | here | |
| `ready_to_collect` | mail | here | |
| `hm-q`, `hm-perks`, `hm-perks__code`, `hm-fulfil`, `hm-confirm` | markup classes, `hm-q` beside `hm-m` and `hm-y` | here | |

The migration number is not fixed here: members is at `013_dues.sql`, so members-club-delivery takes the next free number.

### E2 cart (folded, `plugins/cart/CONTRACT.md` § 17)

| Name | Value | Status | Notes |
|---|---|---|---|
| `specs` | array of {`label`, `value`}, at most 20 | folded | product field |
| `quantity_step` | integer 1 to 48 | folded | product field |
| `min_per_order` | integer 0 to 480 | folded | product field |
| `regions` | array of {`kind` (`subdivision` or `postcode`), `code`, `mode` (`include` or `exclude`)}, at most 50 | folded | shipping zone field |
| `region` | order field | folded | |
| `address_check` | order field | folded | |
| `owner_address_check` | mail | folded | |
| `cart-region`, `cart-flag` | markup classes | folded | |

### E3 table-booking (folded, C8)

| Name | Value | Status | Notes |
|---|---|---|---|
| `price_options` | array of {`label`, `price` (decimal string)} | folded | experience field |
| `confirm_text` | text the guest must tick | folded | experience entries and services |
| `allow_promotion_codes` | setting, bool, default false, passed to Checkout | folded | |
| `tb-options` | markup, a `fieldset` | folded | |

### Fold requests

These are requests to the owner programme, not renames.

1. table-booking: render nothing on `/gift-card` when there is no `t` query value (today the page shows its `gift_invalid` notice, which a visitor following a cart balance link would see).
2. table-booking: a setting for the menu page path, so the `/menu` page lookup (`hasMenu` in the Menu JSON-LD, the builder menu-item links and the poster QR base in the admin menus) can point at `/pouring` (today only a page at `/menu` is found; without one the poster and links fall back to each menu's own address).

## W4 Content types

| Slug | `name` | `url_pattern` | `archive_path` | Parity file |
|---|---|---|---|---|
| `product` | the owner's | `/products/{slug}` | `/shop` | `plugins/cart/kit-schemas/product.json` |
| `experience` | the owner's | `/tastings/{slug}` | none | `plugins/table-booking/kit-schemas/experience.json` |
| `space` | the owner's | `/private-events/{slug}` | none | `plugins/table-booking/kit-schemas/space.json` |
| `menu` | the owner's | `/pouring/{slug}` | none | `plugins/table-booking/kit-schemas/menu.json` |
| `table-booking-page` | the owner's | `/{path}` | none | `plugins/table-booking/kit-schemas/table-booking-page.json` |

Parity rule: each kit `.schema` equals its parity file (compared with `jq -S`); `name` and `description` stay the owner's. Only `settings.url_pattern` of `experience`, `space` and `menu` is the kit's own. `scripts/check-kit.sh` step 4 enforces `plugins/table-booking/kit-schemas/<slug>.settings.json`, so winery-kit adds `winery) own_settings="experience.url_pattern space.url_pattern menu.url_pattern"` (clinic precedent).

Parity check, run when this contract was fixed: `.schema` of `plugins/table-booking/contract/<slug>.json` equals `plugins/table-booking/kit-schemas/<slug>.json` for `experience`, `menu`, `space` and `table-booking-page`.

## W5 Pages (32 of 32)

The core cap is 32, so there is no headroom.

| Slug | Path | `schema` | Parent | Blocks / anchor | Owner |
|---|---|---|---|---|---|
| `home` | `/` | `page` | | homepage | winery-kit |
| `visit` | `/visit` | `page` | | address, hours, map, form `contact` | winery-kit |
| `tastings` | `/tastings` | `page` | | `experience_cards`, `booking_widget` | winery-kit |
| `reserve` | `/reserve` | `table-booking-page` | | `content`, anchor `table-booking` | table-booking |
| `details` | `/reserve/details` | `table-booking-page` | `reserve` | `content`, anchor `table-booking` | table-booking |
| `confirmed` | `/reserve/confirmed` | `table-booking-page` | `reserve` | `content`, anchor `table-booking` | table-booking |
| `my-reservation` | `/my-reservation` | `table-booking-page` | | `content`, anchor `table-booking` | table-booking |
| `pouring` | `/pouring` | `page` | | `menu_board` | winery-kit |
| `cart` | `/cart` | `page` | | `content`, anchor `cart` | cart |
| `checkout` | `/checkout` | `page` | | `content`, anchor `cart` | cart |
| `order` | `/order` | `page` | | `content`, anchor `cart` | cart |
| `orders` | `/orders` | `page` | | `content`, anchor `cart` | cart |
| `unsubscribe` | `/unsubscribe` | `page` | | `content`, anchor `cart` | cart |
| `alert` | `/alert` | `page` | | `content`, anchor `cart` | cart |
| `subscribe` | `/subscribe` | `page` | | `members_pricing` | members |
| `signin` | `/signin` | `page` | | `members_signin` | members |
| `welcome` | `/welcome` | `page` | | `members_welcome` | members |
| `account` | `/account` | `page` | | `members_account`, then `content` anchor `cart` | members, cart |
| `events` | `/events` | `page` | | `page_doc`: heading, intro `content`, `event-calendar_calendar` (`view: list`) around a loop over `ext.event-calendar.upcoming` (association kit `events`) | winery-kit |
| `private-events` | `/private-events` | `page` | | `space_cards` | winery-kit |
| `enquire` | `/enquire` | `table-booking-page` | | `content`, anchor `table-booking` | table-booking |
| `sent` | `/enquire/sent` | `table-booking-page` | `enquire` | `content`, anchor `table-booking` | table-booking |
| `gift-cards` | `/gift-cards` | `table-booking-page` | | `content`, anchor `table-booking` | table-booking |
| `thanks` | `/gift-cards/thanks` | `table-booking-page` | `gift-cards` | `content`, anchor `table-booking` | table-booking |
| `balance` | `/gift-cards/balance` | `table-booking-page` | `gift-cards` | `content`, anchor `table-booking` | table-booking |
| `gift-card` | `/gift-card` | `table-booking-page` | | `content` anchor `table-booking`, then `content` anchor `cart` | table-booking, cart |
| `about` | `/about` | `page` | | `content` | winery-kit |
| `trade` | `/trade` | `page` | | `content`, form `trade` | winery-kit |
| `delivery-and-returns` | `/delivery-and-returns` | `page` | | `content` | winery-kit |
| `faq` | `/faq` | `page` | | `content` | winery-kit |
| `terms` | `/terms` | `page` | | `content` | winery-kit |
| `privacy` | `/privacy` | `page` | | `content` | winery-kit |

Notes:

- Not a page: `/shop` is the archive of the `product` type (core).
- Omissions per kit: `members:/enrol` and `cart:/collections`. Omitted globally: `members:/directory`. winery-kit adds `winery) omit_paths+=" members:/enrol cart:/collections"` to `scripts/check-kit.sh` step 6. Browsing is `/shop` plus category archives; the README says the owner can add a collections page later.
- Shared paths: `/account` (members and cart) and `/gift-card` (table-booking and cart). Each is one kit page. On `/gift-card` the cart block comes first, because a cart balance check always returns to `/gift-card` without a `t` value and table-booking shows its `gift_invalid` notice in that case.
- The gift-card system the kit sells is table-booking's: the footer links `/gift-cards`, and winery-kit seeds no cart gift-card products (the two systems keep separate balances). The `/gift-card` page stays only so cart balance links resolve. The invalid-token notice is not removed by the block order; it is logged as change request 1 (W3 Fold requests), and until the owner programme ships it the notice can show below the cart block.
- table-booking pages use the owner's paths (`/reserve...`, `/my-reservation`), not `/book...` or `/my-booking`.
- There is no `contact` page: it is merged into `visit`, which carries the form `contact`. No menu item links `/contact`.
- The next cut, if a plugin adds a page path: merge `delivery-and-returns` into `terms`; only then, with the owner, omit `cart:/alert`.

## W6 Menus

| Name | Items (label -> path) | Owner |
|---|---|---|
| `header` (6) | Tastings `/tastings`, Shop `/shop`, Club `/subscribe`, Events `/events`, Visit `/visit`, Cart `/cart` | winery-kit |
| `footer` (10) | Our story `/about`, What's pouring `/pouring`, Private events `/private-events`, Gift cards `/gift-cards`, Trade `/trade`, Delivery and returns `/delivery-and-returns`, FAQ `/faq`, Terms `/terms`, Privacy `/privacy`, Manage booking `/my-reservation` | winery-kit |

## W7 Switches, requires and forms

| Name | Value | Owner | Notes |
|---|---|---|---|
| `switches.homepage` | `home` | winery-kit | |
| `switches.age_confirm` | `true` | winery-kit | W1 |
| `switches.comments` | not set | winery-kit | |
| `requires` | `site.age-confirm`, `kit.forms`, `media.private`, `kit.page-doc` | winery-kit | `kit.page-doc` is for the `events` `page_doc` (W5); add `kit.theme-settings` only if winery-kit sets itadakimasu theme settings (restaurant precedent) |
| forms | `contact` (on `/visit`), `trade` (on `/trade`) | winery-kit | fields follow core `docs/KITS.md` forms; mailed by form-alerts |
| plugins (8) | `table-booking`, `cart`, `members`, `event-calendar`, `event-tickets`, `reviews`, `form-alerts`, `popups` | winery-kit | version ranges are winery-kit's (W2) |
| theme | `itadakimasu` | winery-kit | |
| site type | `winery` | site-type-winery | |

## W8 Markup the theme styles

| Owner | Names | Notes |
|---|---|---|
| core | `age-gate` partial; classes and ids in W1 | override `partials/age-gate.html` |
| table-booking | sections and partials of C3, prefix `tb-`, `tb-is-soldout`, `tb-is-held`, `tb-options`, `tb-price` | |
| cart | prefix `cart-`, `cart-specs`, `cart-specs__row`, `cart-region`, `cart-flag` with `is-address-check` | `plugins/cart/CONTRACT.md` |
| members | `hm-tier`, `hm-m`, `hm-y`, `hm-q`, `hm-perks`, `hm-perks__code`, `hm-fulfil`, `hm-confirm` | `hm-q` and later are E1 |
| layouts | existing `single-experience`, `single-space`, `single-menu`, `single-table-booking-page`; new `single-product` and `archive-product` | new ones by itadakimasu-winery |

Rule: style through `section-dispatch`, never through a plugin's internal `plugin_*` templates.

## Changes

A later part that needs a name adds it here first, in its own change. Never rename or renumber.

Follow-ups for winery-kit:

1. `scripts/check-kit.sh` step 1: a `winery)` case in the `allow` list with `CONTRACT\.md`.
2. Step 6: `winery) omit_paths+=" members:/enrol cart:/collections"`.
3. Step 4: `winery) own_settings="experience.url_pattern space.url_pattern menu.url_pattern"`.
4. `scripts/kit-theme-sections.txt`: lines for itadakimasu.
5. The two fold requests in W3 (table-booking).

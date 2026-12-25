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
| `delivery_countries` | tier field, ISO 3166-1 alpha-2 codes | here | |
| `pickup_allowed` | tier field, bool | here | |
| `pickup_text` | tier field, text | here | |
| `perks_text` | tier field, text | here | |
| `perks_code` | tier field, text | here | |
| `confirm_text` | tier field, text the member must tick | here | |
| `fulfilment` | member field, `delivery` or `pickup` | here | |
| `delivery_address` | member field | here | |
| `delivery_runs` | table | here | |
| `delivery_items` | table | here | states as in the winery brief |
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
2. table-booking: a setting for the menu page path, so the Menu JSON-LD (`hasMenu`) can attach to `/pouring` (today only a page at `/menu` gets it).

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

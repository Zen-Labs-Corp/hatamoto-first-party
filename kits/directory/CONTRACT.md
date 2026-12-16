# Directory contract

Canonical names for the directory kit, its site type, its theme and the listings additions the directory needs. Append only once merged; never rename or renumber. Realty names (`plugins/listings/CONTRACT.md`) and dealer names (`kits/dealer/CONTRACT.md`) are reused unchanged. Directory words live here, in the kit schemas, the forms, section props and page copy, never in `plugins/listings`: sections 1 to 10 use neutral words only ("entry", "contributor", "manager", "plan", "spot"). The listings lane `listings-dir-search` (E1) copies sections 1 to 10 into `plugins/listings/CONTRACT.md` as section 19, "Directory additions".

Sources of truth: `kits/directory/listing.schema.json`, `category.schema.json` and `area.schema.json` (each one kit `schemas[]` entry; flat files because core refuses a kit package that holds a directory) and `kits/directory/forms.md` (the four kit forms). The kit inlines them verbatim; the site type copies the listing properties. The kit folder will need this allowlist line in `scripts/check-kit.sh` step 1 when `kit.json` is added (the `directory-kit` part owns it): `directory) allow="$allow\|CONTRACT\.md\|forms\.md\|listing\.schema\.json\|category\.schema\.json\|area\.schema\.json"`.

The Owner column names the part that ships each row: `E1` listings-dir-search, `E2` listings-contributors, `E3` listings-suggest, `E4` listings-reviews, `E5` listings-placements, `kit` directory-kit, `site-type` site-type-directory, `theme` realty-theme-directory, `core`, `none` (a rule, nobody ships it).

Four decisions were fixed against what listings actually merged (0.8.0) and win over the programme brief:

- D1. Schemas are flat top-level files, not a `schemas/` folder: core refuses a kit package holding any directory.
- D2. `listing_claim` is folded into `contributor_dashboard` (prop `mode`: `signin`, `dashboard`, `claim`), as `contributor_signin` already was. Listings declares 4 page sections today (`payment_estimate` came with dealer); 4 + 4 would be 8/8 and leave nothing for jobs, so the directory adds 3 and stays at 7/8.
- D3. The area centre is the area entry's own `latitude` and `longitude` (listings section 12, realty's `area` schema), not `centre_lat` and `centre_lng`.
- D4. The listings version is 0.8.0 and the directory additions ship in the next minor; the manifest spelling is `runs[].suggests`; funcs return plain text, semicolon-separated, like `badge` and `payment`.

## 1. Budgets

Before-values measured on 2026-12-17 against `plugins/listings/plugin.json` 0.8.0. E1 re-runs the measurement and stops if a cap would break.

| Name | Value | Owner | Notes |
|---|---|---|---|
| `render_page.sections` | 4 + 3 = 7 / 8 | E1 | adds `contributor_dashboard`, `listing_submit`, `placement_plans`; before: `listing_search`, `listing_map`, `listing_alerts`, `payment_estimate` |
| builder sources | 6 + 1 = 7 / 8 | E1 | adds `by_ref` |
| `page_query` keys | 15 + 1 = 16 / 16 | E1 | adds `near`; nothing else may add a key |
| cookies | 0 + 1 = 1 / 8 | E2 | `sid` |
| routes | 19 + 25 = 44 / 64 | E1 | section 7 lists 25 rows, admin actions use one `{action}` segment route per resource |
| cron jobs | 3 + 3 = 6 / 16 | E2 | `contributors` daily, `reviews` hourly, `placements` every 15 minutes |
| funcs | 3 + 2 = 5 / 64 | E2 | before: `geo`, `payment`, `credit_statement`; `price` and `badge` are reserved by dealer, so 7 counting them; adds `rating`, `claimed` |
| `redirect_hosts` | 0 + 1 = 1 / 4 | E5 | `checkout.stripe.com`, also in `allowed_hosts` |
| builder params of `by_ref` | 8 / 8 | E1 | `MaxBuilderParams` |
| migration versions | 101 to 105 used | E1 | 106 to 199 stay free for jobs |

Jobs has 1 section and 0 query keys left. It must reuse `listing_submit`, `contributor_dashboard`, `placement_plans`, the `t` token and the filter kinds of section 6.

## 2. Sections

| Name | Value | Owner | Notes |
|---|---|---|---|
| `contributor_dashboard` | page section | E2 | in `render_page.sections`; prop `mode` is `signin`, `dashboard` or `claim`; mode `claim` reads `t` = signed entry token |
| `listing_submit` | page section | E3 | in `render_page.sections`; neutral `fields[]` prop, so jobs reuses it |
| `placement_plans` | page section | E5 | in `render_page.sections`; plans from the `lst_plans` table (section 9) |
| `placed_entries` | plain plugin section, cached | E5 | not in `render_page`; spot row for the home page |
| `latest_reviews` | plain plugin section, cached | E4 | not in `render_page`; home row |
| `listing_claim` | none | none | not a section: folded into `contributor_dashboard` mode `claim` (D2) |
| `contributor_signin` | none | none | not a section: `contributor_dashboard` mode `signin` |

## 3. Partials

| Name | Value | Owner | Notes |
|---|---|---|---|
| `listing_reviews` | entry page partial, cached | E4 | summary, list, reply, report link, form; theme dispatch like `payment_estimate` |
| `claim_badge` | entry page partial | E2 | claimed mark when claimed, otherwise an "Is this yours?" link to the claim page |

## 4. Funcs

Template call: `plugin_listings_<name> <entry id>`.

| Name | Value | Owner | Notes |
|---|---|---|---|
| `rating` | `<avg>;<count>` | E4 | average to one decimal, empty when count is 0 |
| `claimed` | `1` or empty | E2 | `1` when a verified contributor holds the entry |

## 5. Builder sources

| Name | Value | Owner | Notes |
|---|---|---|---|
| `by_ref` | `ext.listings.by_ref` | E1 | entries that reference a given category or area entry |
| `by_ref` param `attr` | `categories` or `area` | E1 | which reference attribute to follow |
| `by_ref` param `entry` | default: the current entry | E1 | the referenced entry id |
| `by_ref` param `descendants` | bool, default true | E1 | include child categories or areas, via the `ancestors` and `refs` columns |
| `by_ref` param `limit` | integer | E1 |  |
| `by_ref` param `placed_first` | bool, default true | E1 | items carry attr `placement` true when a spot put them first |
| `by_ref` param `market` | string | E1 | same meaning as in `listing_search` |
| `by_ref` param `filter_attr` | string | E1 | optional extra filter, with `filter_value` |
| `by_ref` param `filter_value` | string | E1 | 8 params in all, the cap |

## 6. Query keys

| Name | Value | Owner | Notes |
|---|---|---|---|
| `near` | `<lat>,<lng>` | E1 | the only new key (16 / 16); set by the browser, opt in, JavaScript only |
| `ref_any` | filter kind on `f1` to `f6` | E1 | comma list of entry ids, because only the first value of a repeated key reaches `render.page` (`events.go` PageContext.Query) |
| `rating_min` | filter kind on `f1` to `f6` | E4 | minimum average, 1 to 5; E1 wires the filter, E4 fills the index |
| `claimed` | filter kind on `f1` to `f6` | E2 | value `1` keeps claimed entries only |
| `t` | signed view token | E2 | exists for alerts; now also the claim target, the sign-in result, the dashboard tab and the checkout result for every listings section; never a mail token |
| sort id `rating` | sort option | E1 | by `rating_avg`, then `rating_count` |
| sort id `reviews` | sort option | E1 | by `rating_count` |

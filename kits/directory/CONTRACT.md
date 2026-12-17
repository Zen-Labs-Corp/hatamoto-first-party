# Directory contract

Canonical names for the directory kit, its site type, its theme and the listings additions the directory needs. Append only once merged; never rename or renumber. Realty names (`plugins/listings/CONTRACT.md`) and dealer names (`kits/dealer/CONTRACT.md`) are reused unchanged. Directory words live here, in the kit schemas, the forms, section props and page copy, never in `plugins/listings`: sections 1 to 10 use neutral words only ("entry", "contributor", "manager", "plan", "spot"). The listings lane `listings-dir-search` (E1) copies sections 1 to 10 into `plugins/listings/CONTRACT.md` as section 19, "Directory additions".

Sources of truth: `kits/directory/listing.schema.json`, `category.schema.json` and `area.schema.json` (each one kit `schemas[]` entry; flat files because core refuses a kit package that holds a directory) and `kits/directory/forms.md` (the four kit forms). The kit inlines them verbatim; the site type copies the listing properties. The kit folder will need this allowlist line in `scripts/check-kit.sh` step 1 when `kit.json` is added (the `directory-kit` part owns it): `directory) allow="$allow\|CONTRACT\.md\|forms\.md\|listing\.schema\.json\|category\.schema\.json\|area\.schema\.json"`.

The Owner column names the part that ships each row: `E1` listings-dir-search, `E2` listings-contributors, `E3` listings-suggest, `E4` listings-reviews, `E5` listings-placements, `kit` directory-kit, `site-type` site-type-directory, `theme` realty-theme-directory, `core`, `none` (a rule, nobody ships it).

Four decisions were fixed against what listings actually merged (0.8.0) and win over the original plan:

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
| routes | 20 + 34 = 54 / 64 | E1 | section 7 lists 34 rows; the earlier target of 32 was a plan target, 34 is fine under the 64 cap; admin actions use one `{action}` segment route per resource |
| cron jobs | 3 + 3 = 6 / 16 | E2 | `contributors` daily, `reviews` hourly, `placements` every 15 minutes; these win over the brief's shared daily `retention` job and its 5 minute placements job |
| funcs | 3 + 2 = 5 / 64 | E2 | before: `geo`, `payment`, `credit_statement`; `price` and `badge` are reserved by dealer, so 7 counting them; adds `rating`, `claimed` |
| `redirect_hosts` | 0 + 1 = 1 / 4 | E5 | `checkout.stripe.com`, also in `allowed_hosts` |
| `allowed_hosts` | 3 + 2 = 5 | E5 | adds `checkout.stripe.com` and `api.stripe.com` |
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

JSON-LD `address`, `geo` and opening hours come from E1 `jsonld.enrich`, not from schema annotations. Reads of an enquiry of kind `report` use the hidden `path` value (the `entry` param of the page), not `SourcePath`.

## 6. Query keys

| Name | Value | Owner | Notes |
|---|---|---|---|
| `near` | `<lat>,<lng>` | E1 | the only new key (16 / 16); set by the browser, opt in, JavaScript only |
| `ref_any` | filter kind on `f1` to `f6` | E1 | comma list of entry ids, because only the first value of a repeated key reaches `render.page` (`events.go` PageContext.Query) |
| sort id `distance` | sort option | E1 | only valid together with `near` |
| `rating_min` | filter kind on `f1` to `f6` | E4 | minimum average, 1 to 5; E1 wires the filter, E4 fills the index |
| `claimed` | filter kind on `f1` to `f6` | E2 | value `1` keeps claimed entries only |
| `t` | signed view token | E2 | exists for alerts; now also the claim target, the sign-in result, the dashboard tab and the checkout result for every listings section; never a mail token |
| sort id `rating` | sort option | E1 | by `rating_avg`, then `rating_count` |
| sort id `reviews` | sort option | E1 | by `rating_count` |

## 7. Routes

Public routes sit under `/p/listings`, admin routes under `/api/v1/p/listings/admin`. Every public form works without JavaScript and redirects back with a `t` view token.

| Name | Value | Owner | Notes |
|---|---|---|---|
| `POST /c/signin` | send the sign-in link | E2 | link valid `signin_minutes`, single use |
| `GET /c/link/{token}` | consume the link, set `sid`, redirect | E2 | the redirect goes to the page path carried in the signed hidden field |
| `POST /c/signout` | end this session | E2 |  |
| `POST /c/signout-all` | end every session of the contributor | E2 |  |
| `POST /c/delete-me` | delete the contributor and their data | E2 |  |
| `POST /c/claim` | start a claim, pick the method | E2 | code to the public email or to an address at the website's domain |
| `POST /c/claim/code` | verify the claim code | E2 | attempts capped by `claim_code_tries` |
| `POST /c/suggest` | store a suggested edit | E3 | into the 103 tables; see section 10 |
| `POST /c/submit` | store a new entry submission | E3 | into the 103 tables; see section 10 |
| `POST /c/reply/{review}` | owner reply to a review, once, editable | E4 | verified contributor of the entry only |
| `POST /r/new` | submit a review | E4 | held or published by `review_hold`, confirm link first |
| `GET /r/confirm/{token}` | confirm the reviewer's email | E4 | token valid `review_confirm_hours` |
| `GET /r/manage/{token}` | reviewer's own control page | E4 | edit or delete |
| `POST /r/manage/{token}` | save or delete the reviewer's own review | E4 |  |
| `POST /r/report` | report a review | E4 | reason and email; not the `listing-report` form (see `forms.md`) |
| `POST /checkout` | hold a spot and start the payment | E5 | contributor of a claimed entry; answers 303 to the payment page |
| `GET /checkout/return` | back from the payment | E5 | redirects with a `t` token |
| `POST /stripe/webhook` | payment events | E5 | signature checked, event id idempotent |
| `GET /admin/contributors` | contributors list | E2 | admin tab |
| `POST /admin/contributors/{id}/{action}` | act on a contributor | E2 | action `delete` |
| `GET /admin/claims` | claims queue | E2 | admin tab |
| `POST /admin/claims/{id}/{action}` | decide a claim | E2 | action `approve`, `reject`, `revoke` or `transfer` |
| `GET /admin/suggestions` | suggested edits seen so far | E3 | read only on the review-screen path |
| `GET /admin/submissions` | new entry submissions | E3 | admin tab |
| `POST /admin/submissions/{id}/{action}` | decide a submission | E3 | action `stage` or `decline` |
| `GET /admin/reviews` | held reviews | E4 | admin tab |
| `POST /admin/reviews/{id}/{action}` | decide a review | E4 | action `publish` or `remove` |
| `GET /admin/reports` | review reports | E4 | admin tab |
| `POST /admin/reports/{id}/{action}` | decide a report | E4 | action `keep`, `ask-proof` or `remove`; decision email with reasons |
| `GET /admin/plans` | plans tab | E5 | the `lst_plans` table |
| `POST /admin/plans/{id}/{action}` | save or delete a plan | E5 | action `save` or `delete`; id `new` creates |
| `GET /admin/placements` | spots list | E5 | admin tab |
| `POST /admin/placements/{id}/{action}` | change a spot | E5 | action `refund`, `comp` or `cancel` |
| `GET /admin/placements.csv` | spots export | E5 | accounting export |
| Rule: no kit page path | none | none | no route or setting holds a kit page path; a redirect back goes to the submitting page path carried in a signed hidden field |

## 8. Settings

Type and default in Value. WO means write-only: the host never returns the value.

| Name | Value | Owner | Notes |
|---|---|---|---|
| `category_attr` | string, `categories` | E1 | attribute holding the category references |
| `area_attr` | string, `area` | E1 | exists since 0.1 |
| `hours_attr` | string, `hours` | E1 | attribute holding the opening hours |
| `schema_type_attr` | string, `schema_type` | E1 | attribute on the category entry giving the JSON-LD type |
| `signin_minutes` | integer, 15 | E2 | sign-in link lifetime; this name wins over the brief's `signin_link_minutes` |
| `session_days` | integer, 30 | E2 | `sid` cookie lifetime |
| `claim_max_managers` | integer, 3 | E2 | verified contributors per entry; wins over the brief's `max_contributors` |
| `claim_code_minutes` | integer, 15 | E2 |  |
| `claim_code_tries` | integer, 5 | E2 |  |
| `claim_refused_domains` | string list, shipped list | E2 | free-mail, social and site-builder hosts; the owner can add; wins over the brief's `domain_blocklist` |
| `claim_auto_approve` | string, `listed_and_domain` | E2 | owner-decided claim policy |
| `suggest_fields` | string list, at most 32 | E3 | the allowlist of suggestible fields; also the `fields` of `runs[].suggests` |
| `review_hold` | string, `first` | E4 | `first`, `all` or `none` |
| `review_min_chars` | integer, 50 | E4 |  |
| `review_max_chars` | integer, 2000 | E4 |  |
| `review_confirm_hours` | integer, 24 | E4 |  |
| `reviews_per_visitor_day` | integer, 3 | E4 | per visitor and day; wins over the brief's `review_daily_cap_per_email` (per email) and `review_daily_cap_per_entry`, which is dropped |
| `stripe_secret_key` | string, WO | E5 | replaces the brief's `test_mode_note`; admin shows "Stripe test mode is on" when it starts `sk_test_` |
| `stripe_webhook_secret` | string, WO | E5 |  |
| `placement_hold_minutes` | integer, 30 | E5 | how long a spot is held during payment |
| `placement_reminder_days` | integer, 7 | E5 | reminder before a spot ends; wins over the brief's `reminder_days` |
| `placements_above_results` | integer, 3 | E5 | most spots shown above organic results; wins over the brief's `featured_cap`; not the editor's pick `featured` |

Dropped page-path settings `ranking_page`, `review_policy_page` and `content_rules_page`: result lists link to those pages through a section prop `text.ranking_path` (and likewise for the other two), set by the theme or site type.

Plans are not settings: they live in the `lst_plans` table (section 9), edited in the Plans tab (members `admin_tiers` precedent).

## 9. Tables

Schema `plugin_listings`. Value is the migration file; table names are `lst_<plural>`. Gaps after 007 are allowed.

| Name | Value | Owner | Notes |
|---|---|---|---|
| `101_dir_index.sql` | columns on `lst_entries`: `rating_avg`, `rating_count`, `claimed`, `ancestors uuid[]`, `refs uuid[]` | E1 | GIN on `refs`; counts stay 0 and `claimed` false until E4 and E2 fill them |
| `102_contributors.sql` | `lst_contributors`, `lst_claims`, `lst_signin_tokens`, `lst_sessions`, `lst_claim_codes`, `lst_claim_notes` | E2 | evidence notes deleted 30 days after the decision |
| `103_suggest.sql` | `lst_suggestions`, `lst_submissions` | E3 | suggestions kept 90 days after the decision |
| `104_reviews.sql` | `lst_reviews`, `lst_review_replies`, `lst_review_reports`, `lst_review_limits` | E4 | unconfirmed reviews purged after 7 days |
| `105_placements.sql` | `lst_plans`, `lst_placements`, `lst_checkouts`, `lst_stripe_events` | E5 | no card data, ever; spots kept 7 years for accounting |

## 10. Runs

The owner decided on 2026-12-10 that contributor edits and new entry submissions reach the review screen.

| Name | Value | Owner | Notes |
|---|---|---|---|
| `runs[]` entry id | `suggest` | E3 | with `suggests: [{"schema": "listing", "fields": [<suggest_fields>]}]`, fields at most 32 |
| kit `requires` | `plugin.suggest-edits` | kit | the feature name from the fleet core contract |
| path | `/c/suggest` and `/c/submit` store into the 103 tables | E3 | the suggestion reaches core's Changes screen as "Suggested by listings" through `changeset.entity.suggest` |
| core gap | core v1.5.6 allows `changeset.entity.suggest` only inside a run | core | `hostapi_suggest.go`, `runctx.go`; calling it from a public route is a core extension; E3 stops BLOCKED with evidence if the core release lacks it |
| fallback names | admin tabs `suggestions` and `submissions`, action `stage` | E3 | only if the review-screen path is dropped: an owner-started run stages the queued item |

## 11. Pages

The 20 kit page slugs and the block each holds. Directory words are allowed here.

| Name | Value | Owner | Notes |
|---|---|---|---|
| `home` | spot row (`placed_entries`), category and area links, `latest_reviews` | kit |  |
| `search` | `listing_search` and `listing_map` | kit | the kit page wins over core search |
| `categories` | category archive | kit | the category `icon` is a enum `cafe`, `trades`, `hair`, `health`, `food`, `shops`, `pets`, `other`; this contract owns it, append only |
| `areas` | area archive | kit |  |
| `add-business` | `listing_submit` | kit |  |
| `claim` | `contributor_dashboard` mode `claim` | kit |  |
| `sign-in` | `contributor_dashboard` mode `signin` | kit |  |
| `account` | `contributor_dashboard` mode `dashboard` | kit |  |
| `alerts` | `listing_alerts` | kit | the page the `alerts_path` setting (default `/alerts`) points at; without it the site address is unknown, Stripe checkout and alert mail do not work; in no menu |
| `advertise` | `placement_plans` and form `advertise` | kit |  |
| `review-policy` | text | kit | how reviews are collected and moderated |
| `ranking` | text | kit | how results are ordered |
| `content-rules` | text | kit |  |
| `report` | form `listing-report` | kit | the entry page links to `/report?entry=<path>`, which fills the hidden field; an enquiry of kind `report`, not a review report |
| `about` | text | kit |  |
| `contact` | form `contact` | kit |  |
| `terms` | text | kit |  |
| `privacy` | text | kit |  |
| `cookies` | text | kit | names the `sid` cookie |
| `guides` | text | kit | guide articles |

## Checks

The acceptance checks of this contract, for `directory-kit` to turn into a script:

```bash
c=kits/directory/CONTRACT.md
# headings, exact
diff <(grep '^## [0-9]' $c) <(printf '## %s\n' '1. Budgets' '2. Sections' '3. Partials' '4. Funcs' '5. Builder sources' '6. Query keys' '7. Routes' '8. Settings' '9. Tables' '10. Runs' '11. Pages')
# owners
awk -F'|' '/^## 11\./{on=0;next} /^## [0-9]+\./{on=1;next} on && /^\| / && !/^\| Name / && !/^\|---/ {o=$4; gsub(/ /,"",o); if (o !~ /^(E1|E2|E3|E4|E5|kit|site-type|theme|core|none)$/) print "bad owner: " $0}' $c
# neutral words in sections 1 to 10 (prints nothing)
awk '/^## 1\./{on=1} /^## 11\./{on=0} on' $c | grep -inwE 'business(es)?|shops?|directory|places?'
# route count: rows of section 7 starting with a verb, 20 + count <= 64
# spelling
grep -c 'runs\[\]\.suggests' $c; ! grep -n 'runs\.suggests' $c
```

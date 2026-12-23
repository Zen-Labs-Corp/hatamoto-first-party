# Quotes contract

Canonical names for quotes, service-booking-visits, hearth and the trades kit. Later releases may append; never rename or renumber.

The Phase/owner column names the part that ships each item: `scaffold`, `builder`, `client`, `areas`, `aftercare` (quotes), `visits` (service-booking), `hearth` (theme), `kit` (kit).

## 1. Plugin

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `name` | `quotes` | scaffold | manifest `name`, folder, route prefix `/p/quotes/` |
| DB schema | `plugin_quotes` | scaffold | one schema per plugin; tables inside carry no prefix (section 8) |
| version | `0.1.0` | scaffold | the plugin's own semver |
| `sdk` | `^0.30` | scaffold | the lowest range that serves `page_paths`, `forms.read` file refs and `settings`; `plugin.json` `sdk` matches the `hatamoto.dev/sdk` version in `go.mod`. The admin link is feature-detected through `hatamoto.ready.functions`, so there is no `^0.32` floor |
| description | "Quote requests from your forms, online quotes customers accept and pay a deposit on, follow-ups, a postcode coverage check and review requests." | scaffold | at most 200 characters; no `"`, backslash, pipe or `&` |
| neutral words | requests, customers, quotes, versions, lines, areas, visits | all | every name the plugin owns (table, route, setting, section, template) uses these words; no word that names a line of work |
| distribution | listed in the public registry | kit | |

## 2. Permissions

All plain; nothing is Handle with care. There is no `kv` (the database holds everything) and no `site.scripts`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `db` | own tables in `plugin_quotes` | scaffold | |
| `forms.read` | receive `form.submitted` for the forms named in `request_forms` | scaffold | file fields arrive as references, never as files |
| `entities.read` | service names and `service-area` entries | areas | coverage check and the service list on a request |
| `mail.send` | quote links, follow-ups, owner notices, review request | builder | |
| `http.fetch` | Stripe Checkout sessions, only the host in section 3 | client | |
| `settings` | the keys in section 7 | scaffold | |
| `log` | operational log lines, never a secret or a link token | scaffold | |

## 3. `allowed_hosts` and `request_headers`

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `allowed_hosts` | `["api.stripe.com"]` | client | Checkout session create and retrieve |
| `request_headers` | `["stripe-signature"]` | client | the only header the webhook route reads |

## 4. Page paths and kit pages

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `page_paths` | `/quote`, `/coverage` | scaffold | exact paths; a locale-prefixed copy is not covered |
| `page_query` on `/quote` | `t` (quote link token), `v` (printable version), `s` (Checkout return state) | client | |
| `page_query` on `/coverage` | `postcode` | areas | |
| kit page `quote` | title "Quote", path `/quote`, built-in `page` type | kit | a `page` page is `/<slug>`, so no page schema is needed; the plugin fills it through `render.page` |
| kit page `coverage` | title "Cover check", path `/coverage`, built-in `page` type | kit | same |
| kit page `get-a-quote` | path `/get-a-quote`, holds form `quote-request` | kit | the kit's page, not a `page_path` of the plugin |

## 5. Public routes

Routes live under `/p/quotes/`. Every form post works without JavaScript and answers with a same-site `Location` redirect.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| coverage check | `POST /coverage` | areas | reads `postcode`, redirects to `/coverage?postcode=...` |
| accept | `POST /q/accept` | client | current version, before `valid_until`, ticks stored with the acceptance |
| decline | `POST /q/decline` | client | |
| ask | `POST /q/ask` | client | a question to the owner; mails `owner_asked` |
| checkout | `POST /q/checkout` | client | creates the Stripe Checkout session and redirects to it |
| Stripe webhook | `POST /stripe/webhook` | client | signed with `stripe_webhook_secret`, idempotent by event id (section 13) |

## 6. Admin `ui` and admin routes

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `ui` title | "Quotes" | scaffold | roles `owner`, `editor` |
| inbox | `GET /admin/inbox` | scaffold | |
| request | `GET\|POST /admin/requests/{id}` | scaffold | unmapped fields shown as label/value |
| request status | `POST /admin/requests/{id}/status` | scaffold | edges below |
| request notes | `POST /admin/requests/{id}/notes` | scaffold | |
| request done | `POST /admin/requests/{id}/done` | client | accepted to done |
| quote editor | `GET\|POST /admin/quotes/{id}` | builder | |
| quote send | `POST /admin/quotes/{id}/send` | builder | |
| quote print | `GET /admin/quotes/{id}/print` | builder | |
| customers | `GET /admin/customers` | scaffold | |
| customers export | `GET /admin/exports/customers.csv` | aftercare | role `owner` only |
| admin link | `hatamoto.openAdmin({screen: "form.submission" \| "entity.edit", id})` | scaffold | feature-detected through `hatamoto.ready.functions` |
| statuses | `new`, `quoted`, `accepted`, `done`, `lost` | scaffold | |
| status edges | `new` to `quoted` to `accepted` to `done`; `new` or `quoted` to `lost`; `quoted` to `quoted` (a new version); `accepted` to `lost` only by the owner, with a reason (a refund happens outside the plugin) | scaffold | an expired quote moves its request to `lost` with reason "expired" |

The route list is closed by the scaffold; additions are additive.

# Quotes contract

Canonical names for quotes, service-booking-visits, hearth and the trades kit. Later releases may append; never rename or renumber.

The Phase/owner column names the part that ships each item: `scaffold`, `builder`, `client`, `areas`, `aftercare` (quotes), `visits` (service-booking), `hearth` (theme), `kit` (kit).

## 1. Plugin

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `name` | `quotes` | scaffold | manifest `name`, folder, route prefix `/p/quotes/` |
| DB schema | `plugin_quotes` | scaffold | one schema per plugin; tables inside carry no prefix (section 8) |
| version | `0.5.4` | scaffold, bumped for the quote builder and the customer page, then for the coverage check, then for the aftercare (review mail, opt-out, purge, CSV), then 0.5.1 for dates, then 0.5.2 for templates (see "Dates and templates"), then 0.5.3 for fixes from a fresh-install test, then 0.5.4 for load and payment fixes | the plugin's own semver |
| `sdk` | `^0.32` | aftercare | the lowest range that serves `mail.send` headers (the one-click unsubscribe of the review mail) and the admin bridge calls `hatamoto.openAdmin` and `hatamoto.download`; `go.mod` requires `hatamoto.dev/sdk v0.33.0` (no 0.32 tag exists), and the code uses nothing newer than 0.32. The page feature-detects both bridge calls with `typeof` |
| description | "Quote requests from your forms, online quotes customers accept and pay a deposit on, follow-ups, a postcode coverage check and review requests." | scaffold | at most 200 characters; no `"`, backslash, pipe or `&` |
| neutral words | requests, customers, quotes, versions, lines, areas, visits | all | every name the plugin owns (table, route, setting, section, template) uses these words; no word that names a line of work |
| distribution | listed in the public registry | kit | |

## 2. Permissions

All plain; nothing is Handle with care. The scaffold declares every permission, `allowed_hosts` and `request_headers`, so the install review does not change between 0.1.0 parts (adding one later needs a re-grant); the code that uses them arrives with the later parts. There is no `kv` (the database holds everything) and no `site.scripts`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `db` | own tables in `plugin_quotes` | scaffold | |
| `forms.read` | receive `form.submitted` for the forms named in `request_forms` | scaffold | file fields arrive as references, never as files |
| `entities.read` | service names and `service-area` entries | scaffold | coverage check and the service list on a request |
| `mail.send` | quote links, follow-ups, owner notices, review request | scaffold | |
| `http.fetch` | Stripe Checkout sessions, only the host in section 3 | scaffold | |
| `settings` | the keys in section 7 | scaffold | |
| `log` | operational log lines, never a secret or a link token | scaffold | |

## 3. `allowed_hosts` and `request_headers`

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `allowed_hosts` | `["api.stripe.com"]` | scaffold | Checkout session create and retrieve |
| `request_headers` | `["stripe-signature"]` | scaffold | the only header the webhook route reads |
| `redirect_hosts` | none | client | no route sends a visitor to another site; Checkout is reached by a link on the same-site `/quote` page (section 5), as `plugins/service-booking/CONTRACT.md` section 14 does, so no redirect host is needed |

## 4. Page paths and kit pages

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `page_paths` | `/quote`, `/coverage`, `/dates` | scaffold | exact paths; a locale-prefixed copy is not covered |
| `page_query` on `/quote` | `t` (quote link token), `v` (printable version), `s` (state: `pay`, `nopay` and the Checkout return states) | client | |
| `page_query` on `/coverage` | `postcode` | areas | |
| `page_query` on `/dates` and the date sections | `month` (`YYYY-MM`), `date` (`YYYY-MM-DD`), `resource` (slug or name), `units` (1 to 10000) | dates | a value that does not parse is ignored; `/dates` is a plain GET page, so the date check works without scripts |
| kit page `quote` | title "Quote", path `/quote`, built-in `page` type, one placeholder block (`props.anchor` `quotes`) | kit | a `page` page is `/<slug>`, so no page schema is needed; `render.page` replaces the placeholder with section `quotes_quote` (section 11) |
| kit page `coverage` | title "Cover check", path `/coverage`, built-in `page` type, one placeholder block (`props.anchor` `quotes`) | kit | `render.page` replaces the placeholder with sections `quotes_coverage` and `quotes_coverage_result` (section 11) |
| placeholder block | content block with `props.anchor` `quotes` | scaffold | the scaffold adds the `quotes` line to `scripts/kit-anchor-plugins.txt`, so `check-kit.sh` step 6 holds for `/quote` and `/coverage`; without a placeholder the page hook appends |
| free sections | `quotes_coverage`, `quotes_cta` | scaffold | the scaffold lists both in `scripts/kit-free-sections.txt` (they render without `render.page`, so a kit may put them on any page, the home page included); `quotes_quote` and `quotes_coverage_result` are page-only and are not listed |
| kit page `get-a-quote` | path `/get-a-quote`, holds form `quote-request` | kit | the kit's page, not a `page_path` of the plugin |

## 5. Public routes

Routes live under `/p/quotes/`. Every form post works without JavaScript and answers with a same-site `Location` redirect; the opt-out route answers a small page instead.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| coverage check | `POST /coverage` | areas | reads `postcode`, redirects to `/coverage?postcode=...` |
| print | `GET /q/print` | client | with `?t=<token>`: the A4 print view of the accepted version with the ticked extras, for the customer's "Print or save this quote" link; 404 for a bad token or a quote not accepted yet |
| opt-out | `GET\|POST /optout` | aftercare | with `?t=<token>` from a review mail: sets the customer's opt-out time once; GET is the link in the mail, POST the mail client's one-click unsubscribe (RFC 8058); answers a small page, no redirect |
| accept | `POST /q/accept` | client | current version, before `valid_until`, ticks stored with the acceptance |
| decline | `POST /q/decline` | client | |
| ask | `POST /q/ask` | client | a question to the owner; mails `owner_asked` |
| checkout | `POST /q/checkout` | client | creates the Stripe Checkout session, stores its URL on the `payments` row and answers 303 to the same-site `/quote?t=<token>&s=pay`, where `quotes_quote` links to the stored `checkout.stripe.com` URL with a plain `<a href>`; no keys, no deposit due or a failure: `/quote?t=<token>&s=nopay` |
| Stripe webhook | `POST /stripe/webhook` | client | signed with `stripe_webhook_secret`, idempotent by event id (section 13) |

## 6. Admin `ui` and admin routes

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `ui` title | "Quotes" | scaffold | roles `owner`, `editor` |
| inbox | `GET /admin/inbox` | scaffold | |
| request | `GET\|POST /admin/requests/{id}` | scaffold | unmapped fields shown as label/value; the reply adds `hold_on_send`, `hold_days` and `has_date` (the Send hold box) |
| request status | `POST /admin/requests/{id}/status` | scaffold | edges below |
| request notes | `POST /admin/requests/{id}/notes` | scaffold | |
| quote create | `POST /admin/requests/{id}/quote` | builder | one quote per request; returns the existing one |
| request done | `POST /admin/requests/{id}/status` with `done` | client | accepted to done; no separate route |
| quote editor | `GET\|POST /admin/quotes/{id}` | builder | |
| quote send | `POST /admin/quotes/{id}/send` | builder | optional body `hold {resource, date}` (the Send hold box, with `hold_on_send`: the box shows when the request has an asked date and resource and holds none, and starts ticked when `hold_on_send` is on); a hold the request already has follows the new version; the reply adds `hold`: `held` or `taken` (a refused hold never fails the send); with `resource_type` empty `hold` is ignored |
| quote print | `GET /admin/quotes/{id}/print` | builder | |
| customers | `GET /admin/customers` | scaffold | |
| customers export | `GET /admin/exports/customers.csv` | aftercare | role `owner` only |
| admin link | `hatamoto.openAdmin({screen: "form.submission" \| "entity.edit", id})` | scaffold | feature-detected with `typeof hatamoto.openAdmin === "function"` (`ready.functions` lists host functions only and does not name it); without it the link is not shown |
| statuses | `new`, `quoted`, `accepted`, `done`, `lost` | scaffold | |
| status edges | `new` to `quoted` to `accepted` to `done`; `new` or `quoted` to `lost`; `quoted` to `quoted` (a new version); `accepted` to `lost` only by the owner, with a reason (a refund happens outside the plugin) | scaffold | an expired quote moves its request to `lost` with reason "expired" |

The route list is closed by the scaffold; additions are additive.

## 7. Settings keys (`settings_schema`)

Every key has a default that works without editing, because a kit cannot set plugin settings. Money is in integer minor units, tax in basis points. Write-only secrets are never echoed. There is no `business_type` key: the owner sets Business type and Areas served in Settings > Business.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `request_forms` | list of `{form: <slug>, map: {role: field_id}}`; default `quote-request`, `callback` and `enquiry` (the ids of `enquiry` equal its roles); upgrade to 0.5.2: a site on the untouched default now treats a form slugged `enquiry` as a quote request, so set `request_forms` explicitly to opt out | scaffold | roles `name`, `email`, `phone`, `postcode`, `service`, `message`, `urgency`, `consent`, `photos` (a list of field ids), and since 0.5.2 `date` (`YYYY-MM-DD`), `units` (a whole number, 1 to 100000), `resource` (up to 200 characters, matched to a resource by slug or name, any case) and `budget` (up to 200 characters); an answer to `date` or `units` that does not parse is not mapped, so it stays in the unmapped answers and stores nothing; unmapped fields are shown as label/value, never parsed |
| mapping roles added later | `date`, `units`, `resource`, `budget` | added in 0.5.2 | additive roles; no role is renamed (section 18) |
| `notify_email` | empty | scaffold | owner notices; empty turns them off and shows an admin warning |
| `currency` | `EUR` | builder | ISO 4217 |
| `tax_rate_bp` | `0` | builder | 0 to 10000; 0 means no tax line |
| `prices_include_tax` | `false` | builder | |
| `deposit_rule` | `percent` | builder | `none`, `fixed` or `percent` |
| `deposit_percent` | `20` | builder | |
| `deposit_fixed_minor` | `0` | builder | |
| `valid_days` | `30` | builder | |
| `follow_up_days` | `[3, 7]` | client | days after sending |
| `quote_prefix` | `Q-` | builder | |
| `quote_terms` | empty text | builder | |
| `cancellation_notice` | empty text | builder | empty hides the notice |
| `early_start_request` | `false` | client | |
| `early_start_text` | neutral sentence | client | the words next to the early-start tick, stored with the acceptance as shown |
| `review_request` | `true` | aftercare | |
| `review_link` | empty URL | aftercare | empty means no review mail |
| `no_match_url` | `/contact` | areas | the "no" result of the coverage check links here |
| `stripe_secret_key` | empty, `writeOnly` | client | |
| `stripe_webhook_secret` | empty, `writeOnly` | client | |
| `retention_open_months` | `12` | aftercare | open and lost requests |
| `retention_accepted_years` | `6` | aftercare | accepted requests and their quotes |

## 8. Migrations and tables

Tables live in schema `plugin_quotes` without a prefix; the schema isolates them.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `001_requests.sql` | `customers`, `requests`, `request_events` | scaffold | unique `(form_id, submission_id)` on `requests`; `requests` keep `submission_id` and `photo_count` only (photos stay in core forms) |
| `002_quotes.sql` | `quotes`, `quote_versions`, `quote_lines` | builder | unique `(quote_id, version)` on `quote_versions`; `quote_numbers` is a sequence that starts at 1001, the shown reference is `prefix` plus the number and a number is never reused |
| `003_acceptance.sql` | `acceptances`, `payments`, `webhook_events`, `followups` | client | unique `event_id` on `webhook_events`; `payments.checkout_url` holds the Stripe Checkout URL (a session lasts 1 hour (`expires_at`), so a session with more than 5 minutes left is reused) |
| `004_aftercare.sql` | `review_requests`, `customers.opted_out_at` | aftercare | `review_requests` has one row per request (primary key `request_id`, claimed before the mail is sent) and `optout_hash`, the SHA-256 of the opt-out token; the token itself is never stored |
| `006_templates.sql` | `templates`, `template_lines`, `quote_minimums`, four `requests` columns | templates | see "Tables (`006_templates.sql`)" under "Dates and templates" |
| quote link token | 32 random bytes, base64url, stored as SHA-256 only | builder | one per quote; survives new versions; viewing works until retention purges the quote; accept and checkout only on the current version before `valid_until`; the owner can revoke (a new token on the next send). Every send mints a new token and replaces the stored hash (only the hash is kept, so a resend cannot reuse the old link); the previous link stops working |
| version hash | SHA-256 over the canonical JSON of the frozen version | builder | lines, optional flags, tax, deposit rule, `valid_until`, terms, notice text; stored on the version and on the acceptance. Canonical field order (`version_hash.go`): `ref`, `version`, `currency`, `lines` (`description`, `qty_h`, `unit`, `unit_price_minor`, `optional`, `ticked`), `tax_rate_bp`, `prices_include_tax`, `deposit_rule`, `deposit_percent`, `deposit_fixed_minor`, `valid_until` (YYYY-MM-DD), `terms`, `notice`, `subtotal_minor`, `tax_minor`, `total_minor`, `deposit_minor` |

## 9. Cron

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `maintain` | every 1h | client | follow-ups, expiry and review mails; with `resource_type` set also the resource cache refresh (when older than an hour) and the holds: reminders (`hold_reminder_days` before the end, once), expiry (`release` frees the hold, mails `hold_ended`, then offers the date to the queue; `warn` keeps it and tells the owner once) and the hand-over to the next request in the queue (a hold of `hold_days`, `queue_hold_passed`, an owner notice). A hold with a payment session still open, or ended less than an hour ago, is not released |
| `purge` | every 24h | aftercare | retention (section 7); with `resource_type` set it also drops queue rows of passed dates and lost requests (dates rows stay) |
| hook timeouts | `limits.hook_timeouts_ms`: `render.page` 5000, `http_handle` 10000, `jsonld.enrich` 1000, `render.site_graph` 500, `on_cron_maintain` 10000, `on_cron_purge` 10000 | scaffold | only keys core accepts (a hook name, `http_handle`, `on_cron_<job>` of a declared job, `func_<name>` of a declared func); quotes declares no funcs; `form.submitted` keeps the action default |

## 10. Hooks

All hooks fail open: a hook never fails a render or a request because of its own settings or a host error.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `form.submitted` | intake for the forms in `request_forms` | scaffold | spam submissions never arrive; file fields are references `{id, name, size, type}` |
| `render.page` | `/quote` and `/coverage` | client (quote), areas (coverage) | replaces the `props.anchor` `quotes` placeholder (section 4) with the sections of section 11; `page_paths` scope the hook, and the manifest declares `render_page.sections` for the three date sections only (section "Dates and templates"), which needs `sdk` `^0.36`; a page without a date section returns at once |
| `jsonld.enrich` | `service-area` entity nodes; with dates on, also the entries of `resource_type` | areas, dates | section 17 |
| `render.site_graph` | the business node (dates on only) | dates | section 17; no permission; timeout 500 |

## 11. Sections and CSS hooks

Themes call `quotes_coverage` and `quotes_cta` only through `section-dispatch`, which renders nothing when quotes is absent. `quotes_quote` and `quotes_coverage_result` are emitted by `render.page` in place of the placeholder; a theme never places them. No `plugin/quotes/` partial exists for a theme to call.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| section `quotes_coverage` | Content props `heading`, `placeholder`, `button_label` | areas | postcode form posting to `POST /coverage`; free (section 4) |
| section `quotes_quote` | no props; prints the quote page: version, `hm-quotes-lines`, the optional-line ticks, the accept form, the decline and ask forms, the notices, the status banner and the pay link (section 5) | client | page-only, placed by `render.page` on `/quote` |
| section `quotes_coverage_result` | no props; prints the answer for `?postcode=` (`hm-quotes-result--yes` or `--no`, the `no` result links to `no_match_url`) | areas | page-only, placed by `render.page` on `/coverage` after `quotes_coverage`; the yes result names the towns and the reply time and links to `/get-a-quote` and `/appointments` (kit pages) |
| section `quotes_cta` | Content props `service` (a service slug), `label`; links to `/get-a-quote?service=<slug>` | scaffold | free (section 4); the link carries `?service=` whether or not the form prefills (section 14, Q1) |
| `hm-quotes-coverage` | the coverage form | hearth | the class list is closed for the first release; additions append |
| `hm-quotes-result--yes`, `hm-quotes-result--no` | the coverage result | hearth | |
| `hm-quotes-quote` | the quote page | hearth | |
| `hm-quotes-lines` | the line table | hearth | |
| `hm-quotes-optional` | the optional-line tick | hearth | |
| `hm-quotes-accept` | the accept panel | hearth | |
| `hm-quotes-notice` | the notice box | hearth | |
| `hm-quotes-status` | the status banner | hearth | |
| `hm-quotes-head`, `hm-quotes-amount`, `hm-quotes-total` | the quote header, a money cell and the total row | hearth | appended after the first release; the section ships its own `<style>` for them |
| `hm-quotes-button`, `hm-quotes-primary` | a button or a link styled as one, and the main action | hearth | |
| `hm-quotes-receipt` | the accepted-quote receipt with the print link | hearth | |

Hearth styles exactly these classes and no other quotes markup.

## 12. Mail templates

Plain text plus simple HTML. Subjects are not owner-editable in the first release.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `quote_sent` | to the customer, with the quote link | builder | |
| `followup` | to the customer, at each day in `follow_up_days` | client | |
| `expired` | to the customer, when the quote passes `valid_until` | client | |
| `owner_accepted` | to `notify_email` | client | |
| `owner_declined` | to `notify_email` | client | |
| `owner_asked` | to `notify_email` | client | |
| `owner_paid` | to `notify_email`, after the deposit is paid | client | |
| `review_request` | to the customer after the request is done | aftercare | only when `review_request` is true, `review_link` is set, the site address is known and the customer has an email and has not opted out; subject "How did we do?"; once per request (`review_requests`); only jobs marked done in the last 7 days; the body carries the opt-out link and, on an https site, the `List-Unsubscribe` and `List-Unsubscribe-Post` headers; follow-up and expiry mails also skip opted-out customers |

Owner mail needs `notify_email`.

## 13. Stripe

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| Checkout mode | `payment` | client | card data never reaches the site |
| metadata | `hm_plugin=quotes`, `quote_id`, `version`, `acceptance_id` | client | |
| events | `checkout.session.completed`, `checkout.session.async_payment_succeeded`, `checkout.session.async_payment_failed`, `checkout.session.expired` | client | `completed` with `payment_status` other than `paid` (delayed method) is answered 200 and not stored; `async_payment_succeeded` marks paid like a paid `completed`; `async_payment_failed` closes the session like `expired` |
| idempotency | `event.id`, stored in `webhook_events` | client | a repeated event is acknowledged and ignored |
| foreign event | metadata `hm_plugin` is not `quotes` (another plugin's session on the same Stripe account, such as service-booking) | client | answered 200, ignored, not stored in `webhook_events` |
| unmatched payment | a paid event whose session is unknown, or whose amount or currency differs from the stored `payments` row | client | answered 200 `unmatched`, a warn log line (session id only) and a mail to `notify_email`; nothing is marked paid and the event id is not stored, so a resend from Stripe is processed again |
| second session | `POST /q/checkout` reads the last session of the acceptance (`GET /v1/checkout/sessions/<id>`, api.stripe.com) before it creates another | client | a `complete` session answers `s=paid` and creates nothing, so a missing webhook (wrong signing secret) cannot make the customer pay twice; the read confirms nothing, only the signed webhook marks a payment paid; if Stripe cannot be read the answer is `s=nopay` |
| outgoing idempotency | `Idempotency-Key: quotes-<acceptance_id>-<attempt>-<hash>`, hash = the first 8 bytes of SHA-256 of the encoded request form without `expires_at` (which moves with the clock, so a retry of the same attempt keeps its key and Stripe returns the session it already created), attempt = the count of earlier `payments` rows of that acceptance | client | `POST /q/checkout` inserts a `pending` row with the session id when it creates each session; an open session with more than 5 minutes left is reused, so a double click opens one session |
| amount | recomputed from the stored version and the stored ticks | client | never from the request |
| paid event books the date | the one statement that marks the session paid also books the date | dates | with `date_id`: `dates.id = date_id AND state = 'held' AND hold_version` matches and the request matches; without it, the quote's own `date_resource` and `date_on` are booked when still free, with the covered rows (a plain unique-key conflict re-runs the statement once and the retry sees the winner). Metadata is never trusted for amounts; the signature check and the stored amount rule are unchanged |
| outcome `lost_date` | `webhook_events.outcome` when the deposit was paid and the date was not booked | dates | the money is kept and the quote stays accepted; the owner gets `owner_lost_date_paid` plus the usual paid mail; `payments.lost_date_at` is set in a second write (the event row is the source of truth); the owner refunds from the Calendar tab. With `resource_type` empty the date part of the statement is inert |
| date metadata | `date_id`, `hold_version`, only when the request holds a date and `resource_type` is set | dates | a plain site sends exactly the form it always did, with the same idempotency key; the hold-aware key differs because the form differs; `payments.date_id` stores the hold |
| session expiry with a hold | `expires_at` = the earlier of the hold's end and 24 hours from now | dates | Stripe takes 30 minutes to 24 hours; under 32 minutes (30 and a margin) the customer is sent back with `s=holdshort` ("Ask us to extend your hold before paying.") and no session is made; an open session is reused only when it was made for the same hold |

## 14. Forms

Forms use the `kit.forms` shape `{slug, name, fields[{id, type, label, name, required, options, validation{accept, max_mb}, position}], settings{submit_button_text, success_message, store_submissions, retention_days, no_ip, confirmation_email}}`. Field `id` equals `name` equals the mapping role (section 7). A kit holds at most 12 forms and sets no `notify_email`. Consent fields use type `consent`; photo fields are type `file` with `accept` `jpg`, `jpeg`, `png`, `webp` and `max_mb` 10.

### `quote-request`

| Field id = name | Type | Required | Notes |
|---|---|---|---|
| `service` | `select` | no | options are the site's services plus "Other" |
| `message` | `textarea` | yes | |
| `urgency` | `select` | no | "As soon as possible", "In the next 2 weeks", "In the next 2 months", "Just planning" |
| `photo_1`, `photo_2`, `photo_3` | `file` | no | role `photos` lists the three ids |
| `name` | `text` | no | |
| `phone` | `text` | yes | |
| `email` | `email` | yes | |
| `postcode` | `text` | yes | |
| `consent` | `consent` | yes | |

Settings: `confirmation_email` true, `retention_days` 365, `no_ip` true, `success_message` "Thanks, we have your request" with a link to `/appointments?service=survey`.

### `callback`

| Field id = name | Type | Required | Notes |
|---|---|---|---|
| `name` | `text` | yes | |
| `phone` | `text` | yes | |
| `postcode` | `text` | yes | |
| `best_time` | `select` | no | label/value only, no role |
| `consent` | `consent` | yes | |

Settings: `retention_days` 365.

### `contact`

| Field id = name | Type | Required | Notes |
|---|---|---|---|
| `name` | `text` | yes | |
| `email` | `email` | yes | |
| `message` | `textarea` | yes | |
| `consent` | `consent` | yes | |

Settings: `retention_days` 365. `contact` is the kit's general form; it is not in the default `request_forms`.

Open question Q1: how `?service=` prefills the `service` select. Default: a plain select with an "Other" option; `quotes_cta` passes `?service=` either way. Settled by the fleet core contract; the answer changes no name here.

## 15. Shared schemas

The schemas are bare: `kit-schemas/<slug>.json` is the schema and `kit-schemas/<slug>.settings.json` holds the settings each kit entry must carry, as in service-booking (`plugins/service-booking/CONTRACT.md` section 18). They are not packed: a packed `schemas/` directory would make core install the types itself, without `url_pattern`. A kit pastes each schema byte for byte as `.schemas[].schema` and compares with `jq -S`; `check-kit.sh` step 4 enforces both files for a kit that lists the plugin. Comments stay off.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `service-area` | `/areas/{slug}`, files `kit-schemas/service-area.json`, `kit-schemas/service-area.settings.json` | scaffold | read by `areas` (coverage check, `jsonld.enrich`) and `kit`; fields `towns`, `postcode_prefixes`, `local_text`, `reply_time`, `image` |
| `project` | `/projects/{slug}`, files `kit-schemas/project.json`, `kit-schemas/project.settings.json` | scaffold | read by `kit` and `hearth`; fields `pairs`, `service`, `area`, `summary`, `finished_on`, `consent_recorded` |
| `service` | cited, not copied: `plugins/service-booking/kit-schemas/service.json` | service-booking | owned by `plugins/service-booking/CONTRACT.md` section 18 |
| `service-booking-page` | cited, not copied: `plugins/service-booking/kit-schemas/service-booking-page.json` | service-booking | same |

## 16. Visits fields

An additive request to service-booking (part `visits`). Nothing here changes `service.json`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| service rule `location` | `at_business` or `at_customer`; default `at_business` | visits | |
| setting `area_type` | content type slug read for coverage; default `service-area` | visits | |
| setting `travel_minutes` | `30` | visits | |
| arrival windows | `[{label, start, end}]` per service; default `08:00`-`12:00` and `12:00`-`16:00` | visits | |
| booking fields | `address` (text), `postcode`, `access_notes` | visits | |
| page paths | unchanged | visits | `/appointments` gains an address step when the service is `at_customer` |

## 17. JSON-LD split

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| quotes | `jsonld.enrich` on `service-area` entity nodes only: `areaServed` (the towns as `Place` names) and `provider` `{"@id": "<base>#organization"}` | areas | the id is the site organization node of core `backend/internal/render/graph_org.go` |
| service-booking | `jsonld.enrich` on `service` entity nodes only | service-booking | `plugins/service-booking/CONTRACT.md` section 12 |
| quotes (dates on) | `jsonld.enrich` on entries of `resource_type`: `@type` `EventVenue`, `maximumAttendeeCapacity` (the capacity attribute, when set), `containedInPlace` `{"@id": "<base>#organization"}`; `render.site_graph` on the business node (the `#organization` node, else a `#localbusiness` node): `containsPlace` (up to 64 `EventVenue` places from `resources_cache`, with `url` and `maximumAttendeeCapacity` when known) and `tourBookingPage` (origin plus the `tour_page` setting, when set) | dates | adds keys the node lacks, never `@id` or `@type`, never overwrites; dates off or any host error leaves nodes as they came |
| core business node | untouched by quotes unless dates are on, and by service-booking | core | `#localbusiness-<id>`, its `@type`, `telephone` and `areaServed` (core `backend/internal/render/graph_lb.go`); the owner sets Business type and Areas served in Settings > Business |

## 18. Extensibility

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| mapping roles | venue adds `date`, `units`, `resource`, `budget` to the roles of section 7 | venue (later part) | additive; no role, key, table or route is renamed |
| unmapped fields | keep showing as label/value | scaffold | |
| new tables, routes, keys | append rows to their sections | any | never renumber |

## 19. Renamed

| Was | Now |
|---|---|
| `plugins/quotes/schemas/{service-area,project}.json` | `plugins/quotes/kit-schemas/<slug>.json` plus `<slug>.settings.json` (section 15) |
| partial `plugin/quotes/cta` | section `quotes_cta`, called through `section-dispatch` (section 11) |
| admin link screens `form_submission` and `entity` | `form.submission` and `entity.edit` (section 6) |
| admin link detection through `hatamoto.ready.functions` | `typeof hatamoto.openAdmin === "function"` (sections 1 and 6) |
| a `business_type` setting | none; core Settings > Business owns it (section 7, section 17) |
| seven mail templates | eight: `owner_paid` added (section 12) |
| kit pages `quote` and `coverage` filled by `render.page` with no named section | each holds a `props.anchor` `quotes` placeholder; sections `quotes_quote` and `quotes_coverage_result` (sections 4 and 11) |
| hook timeouts "as `plugins/stay-booking/plugin.json`" | the exact map in section 9 (stay-booking's `func_from_price`, `on_cron_mail` and `on_cron_ical` keys are refused for quotes) |
| `POST /q/checkout` redirects to Stripe | 303 to the same-site `/quote`, which links to Checkout (section 5) |

## 20. Schema notes

- `x-hm-field` kinds used: `plaintext`, `richtext`, `lines`, `image`. `finished_on` is `"format": "date"`; `consent_recorded` is a boolean.
- The plugin normalises postcode prefixes (uppercase, no spaces); the `pattern` only guards input.
- Themes never print `consent_recorded`.
- `project.service` and `project.area` hold entry slugs as plain text.

## Dates and templates

Added by the dated-resources work. Everything here is off while the `resource_type` setting is empty (the default), so a trades site behaves as before. Names follow the shared dates contract; a row marked "addition" is not in that contract.

Note: `resource_type` defaults to empty (off). The shared contract's default `space` is set by the kit that needs it, in the plugin settings.

### Differences from the shared dates contract

| Name | Here | Shared contract | Why |
|---|---|---|---|
| `resource_type` default | empty (off) | `space` | a site that only quotes jobs must work as before; the kit that needs dates sets it |
| plugin version | `0.5.4`, `sdk` `^0.36` | patch release of a `0.1` line, range `^0.1` | quotes is on the `0.5` line; a kit that requires quotes needs `^0.5` (0.5.2 or later), and `^0.36` serves `render_page.sections` |
| `tour_page` setting | added, empty by default | not listed | the source of `tourBookingPage` in the business structured data |
| exclusive state | on the date check and the calendars an exclusive resource shows the state of the resources it covers (booked wins over held) | 0.5.3 | display only; no rows are written |
| `covers` editing | edited in Settings; the Calendar tab shows the effective covers read-only | "Calendar tab" | plugin pages do not write settings |
| `GET /admin/prices?year=` | also carries the `currency` | not listed | the Prices tab parses and formats money in that currency |
| feed route | the 43-character token and `.ics` in the path | the same | listed here for the route table above |

### Tables (`005_dates.sql`)

| Table | Columns | Notes |
|---|---|---|
| `resources_cache` | `slug`, `entry_id`, `name`, `capacity`, `exclusive`, `covers`, `refreshed_at`, `url` | `url` is an addition; refreshed hourly from the resource entries |
| `dates` | `id`, `resource`, `date`, `state` (`held`, `booked`, `closed`, `covered`), `request_id`, `quote_id`, `hold_version`, `expires_at`, `parent_id`, `created_at`, `reminded_at`, `warned_at`, `updated_at` | unique `(resource, date)` over every state is the per-date guard; `reminded_at`, `warned_at`, `updated_at` are additions; `request_id` and `quote_id` become null when the request is purged, the state stays; covered rows point at their main row with `parent_id` and go with it |
| `date_queue` | `resource`, `date`, `request_id`, `position`, `notified_at`, `id`, `created_at` | `id` and `created_at` are additions; unique `(resource, date, request_id)` |
| `seasons` | `id`, `name`, `year`, `"from"`, `"to"` | `from` and `to` are quoted in every statement |
| `date_prices` | `resource`, `season_id`, `day_group`, `amount_minor` | primary key `(resource, season_id, day_group)` |
| `special_dates` | `date`, `resource` (null = all), `day_group`, `amount_minor`, `closed`, `label`, `id` | exactly one of `day_group`, `amount_minor`, `closed`; `id` is an addition |
| `cal_tokens` | `resource` (null = all), `token_hash`, `created_at`, `id` | SHA-256 only; one token per scope; `id` is an addition |
| `payments` (columns) | `date_id`, `lost_date_at`, `refunded_at`, `refund_id` | additions |
| `quotes` (columns) | `date_resource`, `date_on` | additions: the date a quote is for |

### Tables (`006_templates.sql`)

| Table | Columns | Notes |
|---|---|---|
| `templates` | `id`, `name`, `package_entry_id`, `min_total_minor`, `min_by_day_group` (json: day group key to `{min_units, min_total_minor}`), `notes`, `created_at`, `updated_at` | owner content, at most 200; `package_entry_id` is only a note of where "From package" started and is never read back |
| `template_lines` | `id`, `template_id`, `position`, `kind` (`fixed`, `per_unit`, `date_price`), `label`, `unit_price_minor`, `min_units`, `optional` | unique `(template_id, position)`; at most 49 lines per template (one slot is left for the top-up); `id` is an addition |
| `quote_minimums` | `quote_id`, `template_id`, `min_total_minor`, `updated_at` | addition: the minimum spend a quote keeps from the template applied last; goes with its quote |
| `requests` (columns) | `asked_date`, `units`, `resource`, `budget` | additions: what an enquiry asked for; null or empty when the form does not map them |

### Templates

A template is resolved into ordinary quote lines when it is applied (`POST /admin/quotes/{id}/template`); the lines are then edited, saved, sent and frozen like any other, so the version hash and the accept and checkout amounts are unchanged.

- `fixed`: quantity 1 at the line price.
- `per_unit`: quantity is the larger of the request's `units` and the minimum units; unknown units give the minimum, or 1 when there is none. The unit text is `units_label`. The minimum units of the template's day group (the weekday of the date) replace the line's `min_units` when above 0.
- `date_price`: the price of the held resource and date of the quote, else of the request's date and the resource its text matches; with no date, no resource or no price that day the line is 0 and the reply says how many are `unpriced`.
- `optional` lines are applied optional and not ticked.
- Minimum spend: the template's `min_total_minor`, or the day group's when above 0. When the non-optional lines (in the price basis they are entered in, before tax when prices exclude tax) total less, a line "Minimum spend top-up" of the difference is added. The minimum is kept in `quote_minimums` and every draft save drops that line and adds a fresh one, so it follows edits; at 50 lines the save answers 400. Any non-optional line with exactly that description is treated as the top-up.
- Applying replaces the draft whole (same revision check as a save); a quote that is only sent starts the next version.
- Same date: `clash` on an inbox item and a request is the number of requests with the same `asked_date` in status `new`, `quoted` or `accepted`, whatever the resource; it is 0 for a request in any other status, and the page shows the note from 2.
- Space: the inbox and request show the resource the text matches by slug or name, any case; text that matches nothing, or any failure to read the resources, shows as typed.

### Settings

| Name | Value | Notes |
|---|---|---|
| `resource_type` | empty (off) | differs from the shared contract, which names `space` as the default; the kit sets it |
| `resource_capacity_field` | `seated` | number attribute |
| `resource_exclusive_field` | `exclusive` | boolean attribute |
| `covers` | `{}` | object map resource slug to `[slug]`; overrides the exclusive attribute |
| `day_groups` | Mon to Wed; Thu and Sun; Friday; Saturday | `{label, days[mon..sun]}`; the stored key of a group is its days joined by `-`, for example `mon-tue-wed` |
| `hold_days` | `7` | 1 to 90 |
| `hold_reminder_days` | `2` | 0 to 30, below `hold_days` |
| `hold_expiry` | `release` | `release` or `warn` |
| `queue` | `true` | |
| `show_held` | `held` | `held` or `free` |
| `show_prices` | `true` | |
| `date_window_months` | `36` | 1 to 60 |
| `enquire_path` | `/enquire` | same-site path |
| `units_label` | `People` | up to 40 characters |
| `hold_on_send` | `true` | |
| `tour_page` | empty | addition; a same-site path printed as `tourBookingPage`; empty prints nothing |

### Page, sections and CSS (dates)

| Name | Value | Notes |
|---|---|---|
| page `/dates` | in `page_paths` | the date check in the `props.anchor` `quotes` slot (or appended) with the month calendars under it, unless the page holds date sections of its own; off while `resource_type` is empty (page unchanged) |
| `render_page.sections` | `quotes_date_check`, `quotes_calendar_month`, `quotes_price_grid` | they work on any page; the block `variant` field names one resource (slug or name), empty shows all |
| section `quotes_date_check` | a GET form (`date`, `units`, optional `resource`) to `/dates` | lists the resources that fit with state, the hire price and an "Enquire about this date" link to `enquire_path` |
| section `quotes_calendar_month` | one month per resource, from `month` | states are text plus a pattern, never colour alone |
| section `quotes_price_grid` | seasons by day groups per resource for the next 12 months, and the special dates | prints nothing when `show_prices` is off; says prices are not published yet when there are none |
| `hm-quotes-datecheck`, `hm-quotes-result` | the date check and one answer in it | the answer also takes `hm-quotes-result--yes` or `--no` |
| `hm-quotes-cal`, `hm-quotes-cal-free`, `hm-quotes-cal-held`, `hm-quotes-cal-booked`, `hm-quotes-cal-closed` | the calendar and its day states | |
| `hm-quotes-pricegrid` | the price grid | |
| `hm-quotes-hold-banner` | the quote page note "Your date is held for you until ..." or "Date secured"; it only says that another request is waiting, never whose | |
| page state `s=holdshort` | the quote page after a refused payment start | banner "Ask us to extend your hold before paying." |
| page state `s=datetaken` | the quote page after a refused payment start for a date another row now holds | banner "This date is no longer free; contact us." |

### Mail

Composed in Go like the other mails; the subject holds the quote reference only (or nothing), never a name or a date.

| Name | Value | Notes |
|---|---|---|
| `hold_placed` | to the customer when a date is held for them | transactional, like `quote_sent`; says how long the hold lasts and that the deposit keeps the date |
| `hold_reminder` | to the customer `hold_reminder_days` before the hold ends | |
| `hold_ended` | to the customer when the hold is released | |
| `queue_hold_passed` | to the next customer in line when the date is held for them | |
| `owner_hold_ending` | to `notify_email` with the reminder, and when a hold ends with `hold_expiry` `warn` | `ownerNote` kind `hold_ending` |
| `owner_lost_date_paid` | to `notify_email` when a deposit was paid for a date that is no longer free | `ownerNote` kind `lost_date`; names the Calendar refund |

### Routes

| Name | Value | Notes |
|---|---|---|
| prices | `GET\|POST /admin/prices` | roles `owner`, `editor`; `GET ?year=` lists the currency, seasons, day groups, resources, prices and special dates of a year; `GET ?resource=&date=` answers the price of one day and its quote line; `POST` replaces one year (seasons, prices, special dates); 404 while `resource_type` is empty |
| templates | `GET\|POST /admin/templates` | roles `owner`, `editor`; `GET` lists the templates with their lines, the published `package` entries to start from and the day groups; `POST` creates (`id` 0) or replaces one template whole |
| quote template | `POST /admin/quotes/{id}/template` | roles `owner`, `editor`; body `{template_id, rev}`; replaces the draft with the template resolved against the request and the held date, keeps the template minimum spend on the quote; the reply is the quote plus `unpriced`, the number of date-priced lines left at 0 |
| template delete | `POST /admin/templates/{id}/delete` | roles `owner`, `editor`; quotes built from the template keep their lines |
| calendar | `GET /admin/calendar` | roles `owner`, `editor`; `?month=YYYY-MM` (default the current month at the site); lists the resources with their effective covers (read-only), the dates rows of the month with the request ref and customer name (admin only), the queue of the month, the number of holds ending within a week and which feed scopes have a token; 404 while `resource_type` is empty |
| hold | `POST /admin/dates/hold` | roles `owner`, `editor`; body `{resource, date, request_id}`; holds until the end of the day `hold_days` after today at the site; the hold carries the latest sent quote version when there is one; `409 taken` when the date is not free |
| extend | `POST /admin/dates/{id}/extend` | roles `owner`, `editor`; optional body `{days}` (1 to 90, default `hold_days`); re-arms the reminder |
| release | `POST /admin/dates/{id}/release` | roles `owner`, `editor`; frees a hold and its covered rows, then offers the date to the queue |
| close | `POST /admin/dates/close` | roles `owner`, `editor`; body `{resource, date, label}`; an empty `resource` closes every resource that is free that day; `label` is accepted and not stored; `409 taken` when nothing could be closed |
| reopen | `POST /admin/dates/{id}/reopen` | roles `owner`, `editor`; opens a closed date |
| queue add | `POST /admin/queue` | roles `owner`, `editor`; body `{resource, date, request_id}`; refused while the `queue` setting is off; `409 taken` when the request is already queued for the date |
| queue remove | `POST /admin/queue/{id}/remove` | roles `owner`, `editor` |
| refund | `POST /admin/payments/{id}/refund` | role `owner` only; refunds the whole deposit of a payment whose date was lost (`POST /v1/refunds` on api.stripe.com with `Idempotency-Key: quotes-refund-<id>`) and stores `refunded_at` and `refund_id`; a payment already refunded answers ok; any other payment is 404. `GET /admin/calendar` lists these payments as `lost_dates` `{id, ref, name, amount_minor, currency, resource, date, refunded}`. Releasing a hold also expires its open Checkout sessions (best effort) |
| rotate | `POST /admin/cal/rotate` | role `owner` only; body `{resource}` (empty = the feed of every resource); mints a token, stores only its SHA-256 (one per scope, an upsert), and answers the link once (`<origin>/p/quotes/cal/<token>.ics`); the old link stops working; 404 while `resource_type` is empty |
| feed | `GET /cal/{file}` | public route; `{file}` is the 43-character token and `.ics`; answers `text/calendar` with `Cache-Control: no-store`: the held, booked and closed dates from 31 days back to the end of the booking window (covered rows only in a feed of one resource), at most 3000 events, with customer names (owner only); a wrong, missing or replaced token, a bad shape, or `resource_type` empty is a plain 404 |

## Appendix: service-area schema

```json
{
  "type": "object",
  "title": "Service area",
  "description": "An area you cover: its towns and postcode prefixes.",
  "properties": {
    "towns": {
      "type": "array",
      "title": "Towns",
      "items": { "type": "string" },
      "x-hm-field": "lines"
    },
    "postcode_prefixes": {
      "type": "array",
      "title": "Postcode prefixes",
      "description": "One per line, uppercase, no spaces, 1-8 characters.",
      "items": { "type": "string", "pattern": "^[A-Z0-9]{1,8}$" },
      "x-hm-field": "lines"
    },
    "local_text": {
      "type": "string",
      "title": "Local text",
      "x-hm-field": "richtext"
    },
    "reply_time": {
      "type": "string",
      "title": "Reply time",
      "x-hm-field": "plaintext"
    },
    "image": {
      "type": "string",
      "title": "Image",
      "x-hm-field": "image"
    }
  },
  "x-hm-order": ["towns", "postcode_prefixes", "local_text", "reply_time", "image"]
}
```

## Appendix: project schema

```json
{
  "type": "object",
  "title": "Project",
  "description": "A finished piece of work with before and after photos.",
  "properties": {
    "pairs": {
      "type": "array",
      "title": "Before and after",
      "maxItems": 6,
      "items": {
        "type": "object",
        "properties": {
          "before": { "type": "string", "title": "Before", "x-hm-field": "image" },
          "after": { "type": "string", "title": "After", "x-hm-field": "image" },
          "caption": { "type": "string", "title": "Caption", "x-hm-field": "plaintext" }
        }
      }
    },
    "service": {
      "type": "string",
      "title": "Service",
      "description": "Slug of a service entry.",
      "x-hm-field": "plaintext"
    },
    "area": {
      "type": "string",
      "title": "Area",
      "description": "Slug of a service-area entry.",
      "x-hm-field": "plaintext"
    },
    "summary": {
      "type": "string",
      "title": "Summary",
      "x-hm-field": "plaintext"
    },
    "finished_on": {
      "type": "string",
      "title": "Finished on",
      "format": "date"
    },
    "consent_recorded": {
      "type": "boolean",
      "title": "Customer agreed to publish",
      "description": "For your records; themes never print it."
    }
  },
  "x-hm-order": ["pairs", "service", "area", "summary", "finished_on", "consent_recorded"]
}
```

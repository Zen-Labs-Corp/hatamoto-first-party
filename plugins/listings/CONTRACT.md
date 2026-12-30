# Listings contract

Canonical names for listings and the themes, site types and kits built on it. Later releases may append; never rename or renumber.

The Phase column names the phase that ships each item: `scaffold`, `search`, `map`, `enquiries`, `alerts`, `blocks`, `facets`.

## 1. Plugin

| Name | Value | Phase | Notes |
|---|---|---|---|
| name | `listings` | scaffold | manifest `name` |
| description | Entries with a price, status and place: search with filters, a map, email alerts for saved searches and builder sources. | scaffold | at most 200 characters, exactly this text |
| DB schema | `plugin_listings` | scaffold | one schema per plugin |
| version | `0.1.0` | scaffold | the plugin's own semver |
| `sdk` | `^0.36` | scaffold | SDK v0.36.0, the first release that accepts `private` on `mail.send`; `plugin.json` `sdk` must match the `hatamoto.dev/sdk` version in `go.mod` |

## 2. Permissions

Adding a permission before the first release is free; after it the owner must approve (existing installs re-grant).

| Name | Value | Phase | Notes |
|---|---|---|---|
| `entities.read` | permission | scaffold | read entries, contact person entries and area entries |
| `db` | permission | scaffold | own tables, section 11 |
| `settings` | permission | scaffold | section 10 |
| `log` | permission | scaffold | |
| `kv` | permission | scaffold | backfill cursor (key `backfill_cursor`, used by cron `maintain` from the first phase); the map adds geocoder pacing stamp per site and office point |
| `http.fetch` | permission | map | geocoding only, hosts in section 3 |
| `site.scripts` | permission | map | warning permission; `assets/plugin.js` starts the map; without it the map sections render markup only |
| `forms.read` | permission | enquiries | `form.submitted` links a submission to its entry and contact person; the plugin creates no forms, so the focus on an enquiry form confirmation is core and kit work, and the core option-list query behind `attr_values` is core work |
| `mail.send` | permission | alerts | confirm mail and digests |
| `client.key` | permission | alerts | warning permission; sign-up limits via `addr_key` and `net_key`, no address stored |
| `builder.data` | permission | blocks | builder sources, section 7 |
| `forms.files.link` | permission | responses | warning permission; needs `forms.read`; `forms.file_link` mints a link to an uploaded file that works for 7 days (a dashboard link 10 minutes); existing installs must grant it again |

Not requested: `http.fetch.any`, `entities.filter`, `data.seal`, `media.read`, `terms.read`.

## 3. `allowed_hosts`

Geocoding sends a per-site UA header (plugin name plus the site host) and paces requests at 1 per second per site; the site host is the host of the origin in an entry's `url` (core fills it when the site address is set), else the setting `site_host`, and with neither geocoding waits; it never runs on a page view, and results are cached in `lst_geocode`. Map tiles are loaded by the visitor's browser from `tile_url`, not by `http.fetch`, so they need no entry.

| Name | Value | Phase | Notes |
|---|---|---|---|
| `nominatim.openstreetmap.org` | host | map | geocoder `nominatim` |
| `api.maptiler.com` | host | map | geocoder `maptiler` |
| `api.geoapify.com` | host | map | geocoder `geoapify` |
| `api.stripe.com` | host | placements | Checkout sessions and refunds (section 22); called from the checkout and refund routes only, never from a page render |

## 4. Manifest

The page sections are declared in `render_page.sections` beside `full_blocks`, spelled as in the fleet core contract.

`render_page.sections` plus one prefix, `page_path_prefixes: ["/places/"]` (the entry reviews block, section 12): pages holding one of these sections, and pages under `/places/`, call `render.page` and are uncached. No `page_paths` is declared. It needs `sdk` `^0.33` (a range that admits 0.31 is refused).

| Name | Value | Phase | Notes |
|---|---|---|---|
| `render_page` | `{"full_blocks": true, "sections": ["listing_search"]}` | search | the map and alerts phases append their own type when they ship the template; a listed type the plugin does not ship is refused at load |
| core feature | `plugin.page-sections` | search | a kit using these sections lists it in `requires` |
| `limits.hook_timeouts_ms` | `render.page` 500, `builder.data` 500, `func_payment` 1000, `func_credit_statement` 1000 | search | `render.page` 500 ships in search, `builder.data` 500 in blocks; search pages run facet counts on `db`; the core default is 250; only keys core accepts (a hook name, or `func_<name>` for a declared func) may be listed, and other funcs keep the default 250 |
| `full_blocks` | `true` | search | needed because block props are objects and lists |
| `payment_estimate` | not listed in `render_page` | blocks | an entry section, dispatched by the theme, section 5 |
| `page_query` | the 14 keys of section 6 | search | search declares 14 keys; alerts adds `t` |
| `funcs` | section 8 | blocks | no template func is shipped before the blocks phase |
| `builder_sources` | section 7 | blocks | |
| `ui` | `{"title": "Listings", "roles": ["owner","editor"]}` | scaffold | |
| hook `entity.created` | types in `schema_slugs` | scaffold | keep the index; fail open |
| hook `entity.updated` | types in `schema_slugs` | scaffold | status changes arrive here; map adds geocoding on save |
| hook `entity.published` | types in `schema_slugs` | scaffold | |
| hook `entity.deleted` | types in `schema_slugs` | scaffold | |
| hook `import.completed` | batch imports fire this and no `entity.*` | scaffold | the event carries counts only, no ids, so it only marks the index for a reconcile; fail open |
| hook `render.page` | matched pages only | search | output private, never page-cached |
| hook `form.submitted` | only the form in `enquiry_form` | enquiries | the entry is resolved from `source_path` with `entities.get`; an enquiry from a page that is not an entry has `entity_id` null |
| hook `builder.data` | section 7 | blocks | |
| cron `maintain` | every 1h, `on_cron_maintain` | scaffold | prune, then reconcile: index entries missing from or stale in `lst_entries` (page through `entities.list`) and remove rows whose entity is gone; the first run after install is a full backfill; each run stops at a time budget (well under the cron timeout) and continues from the kv key `backfill_cursor` on the next tick |
| cron `catchup` | every 1m, `on_cron_catchup` | scaffold | runs the reconcile only when the index lags: no complete pass yet, an active pass not saved in the last 30 s, an import after the last complete pass, or the newest published entry of a configured type has no row at its version; never runs the enquiry cleanup; silent when nothing is due |
| cron `geocode` | every 5m, `on_cron_geocode` | map | work the queue |
| cron `alerts` | every 15m, `on_cron_alerts` | alerts | digests |
| forms | none created by the plugin | enquiries | a kit ships them in `forms[]` (core feature `kit.forms`) |

## 5. Sections

Files `sections/<type>.html`, each defines `section-<type>`. A theme must not define these types (a theme type wins). CSS class prefix `lst-`. No `<script>`, `<svg>` or `on*` attribute in section markup; the map container is a `<div>` with `data-*` attributes and Leaflet loads from `/p/listings/assets/`.

| Name | Value | Phase | Notes |
|---|---|---|---|
| `listing_search` | page section | search | filter form (GET to the same page), result list, pager; props `filters`, `fixed`, `sort`, `labels`, `per_page`, `text`, `similar_path` |
| `listing_map` | page section or theme dispatch | map | prop or content `mode`: `results` (page section, reads the page query and `fixed`), `entry` (theme dispatch, content `{entry: <id>}`), `point` (office point from `office_address`); area precision draws a circle, never the exact point |
| `listing_alerts` | page section | alerts | sign-up form and, with `t`, the manage view; props `labels`. Without `t` it shows the sign-up form for all entries (saved with an empty search path, so digests have no "and N more" link). A `t` of `sent`, `limit`, `gone`, `unavailable`, `confirmed` or `no_address` shows that status message; an expired or unknown view token shows a link-expired message |
| `payment_estimate` | entry section, theme dispatch | blocks | content `{entry: <id>}` (pattern of stay-booking `room_from_price`); renders nothing without a price or for a `price_period` other than `none`; defaults from the func `payment` |
| prop `filters` | list of `{key, attr, label, kind, options?, any?, schema?}` | search | `key` is one of `f1` to `f6`, `area`, `type`, `min`, `max`; `kind` is one of `select` (equal to the value), `range` (at least the value) or `bool` (true when the value is `1`); `min` and `max` always mean the price; `options` is a list of `{value, label}` or plain scalars; `any` is the label of the empty option; `schema` is the area content type (default `area`) |
| prop `fixed` | object, attribute to value or list of values | search | e.g. `{"market": "sale"}`, `{"status": ["sold","let"]}` |
| prop `sort` | `{options: [sort ids], default: <id>}` | search | ids `newest`, `oldest`, `price_asc`, `price_desc`; default `newest` |
| prop `labels` | object, status value to `{label, tone}` | search | tone is one of `neutral`, `positive`, `warning`, `muted` |
| prop `per_page` | integer 1 to 48 | search | default is the setting `per_page` |
| prop `text` | object of words | search | optional keys `search`, `q_label`, `q_hint`, `any`, `sort`, `newest`, `oldest`, `price_asc`, `price_desc`, `grid`, `list`, `prev`, `next`, `count` (`{n} entries`), `count_one`, `none`, `reduced`, `enquire` (empty: no enquiry link), `similar`, and the maps `qualifiers` and `periods` (value to word); defaults are neutral English |
| alert form | in `listing_search` | alerts | a `<details class="lst-alert">` form (no script) posting to `/p/listings/alerts`, with a signed hidden field `s` holding the filter snapshot; not shown on archive sections or when the signing key cannot be read |
| prop `similar_path` | site path | search | the live search page; an archive card links to it with `?area=<id>` |
| card classes | `lst-card`, `lst-reduced`, `lst-tone-<tone>` | search | classes a theme can style; every class of the section starts with `lst-` |

## 6. Query keys

`page_query` has 14 of 16 (`MaxPageQueryKeys`) keys in search and 15 with alerts; the map phase adds no key (`view` already existed). First value only; values over 256 bytes are dropped.

| Name | Value | Phase | Notes |
|---|---|---|---|
| `q` | search pages | search | search text |
| `min` | search pages | search | lower price bound, whole currency units |
| `max` | search pages | search | upper price bound, whole currency units |
| `area` | search pages | search | area entry slug or id |
| `type` | search pages | search | value of the attribute named by the `filters` entry with key `type` (no default attribute) |
| `sort` | search pages | search | sort id |
| `page` | search pages | search | 1-based |
| `f1` | search pages | search | facet slot, mapped by `filters` |
| `f2` | search pages | search | facet slot |
| `f3` | search pages | search | facet slot |
| `f4` | search pages | search | facet slot |
| `f5` | search pages | search | facet slot |
| `f6` | search pages | search | facet slot |
| `view` | search pages | search | `grid` (default) or `list`; the map phase appends `map` |
| `t` | alerts page | alerts | a status word (`sent`, `limit`, `gone`, `unavailable`, `confirmed`, `expired`, `no_address`), a view token, or `stop-` plus a view token (the one-button unsubscribe view). The view token is random 32 bytes, 30 minutes, scoped to one alert, stored hashed in `lst_alerts` (`view_token_hash`, `view_expires_at`), minted by `GET /alerts/manage/{token}` or `GET /alerts/unsubscribe/{token}`; never the long-lived mail token |

## 7. Builder sources

Ids are `ext.listings.<name>` (the manifest declares the short name); kind `items`. 6 of 8 (`MaxBuilderSources`) used, two left for consumer kits. Common params: `limit` number 1 to 48 (default 6), `filter_attr` text, `filter_value` text, `entry` text. Every source skips entries whose status is in `hidden_statuses`. Item `attrs` keys (at most 16): `price`, `status`, `badge`, `tone`, `reduced`, `market`, `area`, `town`.

| Name | Value | Phase | Notes |
|---|---|---|---|
| `latest` | `ext.listings.latest` | blocks | newest entries |
| `featured` | `ext.listings.featured` | blocks | entries with the featured attribute true |
| `similar` | `ext.listings.similar` | blocks | same area, price within 20%, current entry excluded |
| `by_contact` | `ext.listings.by_contact` | blocks | entries whose `contact` reference is the current entry or param `entry` |
| `by_area` | `ext.listings.by_area` | blocks | entries whose `area` reference is the current entry or param `entry` |
| `archived` | `ext.listings.archived` | blocks | status in `archived_statuses` |

## 8. Funcs

Template call `plugin_listings_<name> <entry id>`; returns plain text, empty on error.

| Name | Value | Phase | Notes |
|---|---|---|---|
| `price` | e.g. `Offers over £450,000` or `£1,250 per month` | blocks | qualifier humanised first (`none` omitted; `on_request` gives `Price on request` without a number); currency from `currency`; period suffix `per week`, `per month` or `per year` (`none` omitted) |
| `badge` | `<label>;<tone>;<reduced 0 or 1>` | blocks | semicolon-separated; from the setting `status_labels`; a status without an entry is humanised with tone `neutral` |
| `geo` | `<lat>,<lng>,<radius_m>` | map | honours precision: `exact` gives radius 0, `area` gives the area centre or a rounded point with `area_radius_m`; empty without a point |
| `payment` | `<deposit>;<monthly>;<years>;<rate>` | blocks | payment estimate defaults from settings `payment_*`, whole currency units; empty without a price |
| `facts` | not a func | search | themes read the attributes themselves |

## 9. Routes

Public routes are served at `/p/listings<path>` with `public: true`; wildcards are whole segments only. Admin routes are served at `/api/v1/p/listings<path>`. Assets are not routes: `/p/listings/assets/<file>`.

| Name | Value | Phase | Notes |
|---|---|---|---|
| `POST /alerts` | public | alerts | sign-up; limits by `addr_key`, `net_key` and the recipient email hash, section 11; sends the confirm mail; lands on `alerts_path?t=<word>#lst-alerts-message` |
| `GET /alerts/confirm/{token}` | public | alerts | `{token}` is the mail token from the confirm mail; changes nothing: for a pending alert it mints a 30 minute view token and answers 303 to `alerts_path?t=confirm-<view>`, a page with one Confirm button whose POST `/alerts/confirm` (with `next=confirmed`) activates the alert and lands on `alerts_path?t=confirmed`; an unknown token or an alert that is not pending answers 303 to `alerts_path?t=expired#lst-alerts-message` (so a scanner cannot renew; the renewal mail links `GET /alerts/manage/{token}`) |
| `GET /alerts/manage/{token}` | public | alerts | `{token}` is the mail token; 303 to `alerts_path?t=<view token>`, no change to the alert (mints a fresh view token; mail scanners prefetch GET, and a scanner GET landing after the user's may expire the user's view token, accepted: the user reopens the mail link); the manage view masks the email; an unknown, tampered or expired token answers 303 to `alerts_path?t=expired#lst-alerts-message` |
| `POST /alerts/confirm` | public | alerts | form field `t` |
| `POST /alerts/update` | public | alerts | field `t`; frequency only in 0.4.0 (a visitor saves a new search to change filters) |
| `GET /alerts/unsubscribe/{token}` | public | alerts | `{token}` is the mail token from the Unsubscribe link of every mail, and of the manage link of mails sent before 0.16.1; 303 to `alerts_path?t=stop-<view token>`, no change to the alert (mints a fresh view token; the scanner prefetch race above applies, accepted); the page shows one Unsubscribe button and a link to the manage view; a bad token answers 303 to `alerts_path?t=expired#lst-alerts-message` |
| `POST /alerts/unsubscribe/{token}` | public | alerts | the RFC 8058 one-click unsubscribe of a mail client; the mail token in the path is the proof and the body is not read (size cap only); deletes the alert and its sends and answers 200; 404 for an unknown token |
| `POST /alerts/unsubscribe` | public | alerts | field `t`, the view token, like the other alerts POST routes; form POST from the one-button view and the manage view; digests and renewals send the unsubscribe link as the `List-Unsubscribe` header together with `List-Unsubscribe-Post: List-Unsubscribe=One-Click` when the site origin is https |
| `GET /admin/status` | owner+editor | scaffold | |
| `GET /admin/geocode` | owner+editor | map | |
| `POST /admin/geocode/{id}` | owner+editor | map | |
| `GET /admin/enquiries` | owner+editor | enquiries | |
| `GET /admin/alerts` | owner | alerts | |
| `POST /admin/alerts/{id}/delete` | owner | alerts | |
| `leaflet.js` | asset | map | `/p/listings/assets/leaflet.js` |
| `leaflet.css` | asset | map | |
| `plugin.js` | asset | map | needs `site.scripts` |
| `plugin.css` | asset | map | |

## 10. Settings

Value is the default; WO means write-only.

| Name | Value | Phase | Notes |
|---|---|---|---|
| `schema_slugs` | `listing` | scaffold | comma list of entry type slugs |
| `currency` | `GBP` | scaffold | ISO 4217 |
| the 14 `*_attr` keys | section 12 | scaffold | |
| `archived_statuses` | `sold,let` | search | |
| `hidden_statuses` | `withdrawn` | search | comma list; excluded everywhere the index is read: search, map results, builder sources and alert digests |
| `status_labels` | empty | blocks | comma list of `value=Label:tone`; read by the func `badge` |
| `per_page` | 12 | search | integer 1 to 48 |
| `default_location_precision` | `area` | map | `exact` or `area` |
| `area_radius_m` | 500 | map | |
| `tile_url` | empty | map | browser tile URL template with `{z}/{x}/{y}`; empty means no tiles and the map shows the marker list only |
| `tile_attribution` | empty | map | |
| `geocoder` | `nominatim` | map | `nominatim`, `maptiler`, `geoapify` or `off`; pacing and UA header in section 3 |
| `geocoder_key` | empty, WO | map | |
| `site_host` | empty | map | geocoder UA host when no entry `url` carries an origin, section 3 |
| `office_address` | empty | map | geocoded once, shown by `listing_map` mode `point` |
| `enquiry_form` | `listing-enquiry` | enquiries | form slug |
| `alerts_path` | `/alerts` | alerts | |
| `alert_frequency` | `daily` | alerts | `instant`, `daily` or `weekly`; `instant` alerts are batched within the plugin mail quota (default 360 recipients per hour); on `rate_limited` the sender stops and resumes on the next tick; confirm mails are sent at once from `POST /alerts`; digests go out in batches of at most `alerts_digest_per_run` per cron run, which leaves headroom in the quota |
| `alerts_digest_per_run` | 50 | alerts | recipients per `alerts` cron run (4 runs an hour, so 200 of the 360 quota) |
| `alerts_per_visitor_day` | 5 | alerts | per `addr_key` |
| `alerts_per_network_day` | 20 | alerts | per `net_key` |
| `payment_deposit_percent` | 10 | blocks | |
| `payment_rate_percent` | 5 | blocks | |
| `payment_years` | 25 | blocks | |

## 11. DB tables

Schema `plugin_listings`, goose Up only, append, never renumber. Value is the migration file.

| Name | Value | Phase | Notes |
|---|---|---|---|
| `lst_entries` | `001_index.sql` | scaffold | entity_id (PK), schema_slug, status, market, price_minor bigint, currency, featured, area_id, contact_id, latitude, longitude, location_precision, published, facets jsonb, updated_at |
| `lst_geocode` | `006_geocode.sql` | map | cache; address_hash (PK), latitude, longitude, provider, fetched_at |
| `lst_enquiries` | `003_enquiries.sql` | enquiries | id, submission_id, form_slug, entity_id, contact_id, kind, created_at; ids only, the answers stay in core's form submissions |
| `lst_alerts` | `004_alerts.sql` | alerts | id, email, filters jsonb, frequency, status (`pending`, `active`, `stopped`), token (random 32-byte mail token, kept because every digest links to it; unique, indexed), view_token_hash (random 32-byte view token, only the hash is stored, overwritten on each mint; unique, indexed), view_expires_at, email_hash, created_at, confirmed_at, last_sent_at |
| `lst_alert_sends` | `004_alerts.sql` | alerts | alert_id, entity_id, sent_at |
| `lst_alert_limits` | `004_alerts.sql` | alerts | key_hash, kind (`addr`, `net`, `email`), day, count; at most 1 pending confirm per email per 24 h, nothing new is stored while one is pending |
| `lst_entries` columns | `005_search.sql` | search | adds `path` (from the entity) and `photo` (first string of `gallery`: an https address or a site path), and an index on `area_id` |
| `lst_entries` columns | `004_alerts.sql` | alerts | adds `previous_status` and `status_changed_at`, set by the index upsert when the status changes (the back-on-market trigger) |
| `lst_alerts` columns | `004_alerts.sql` | alerts | adds `checked_at`, `confirm_sent_at`, `renewal_sent_at` |

## 12. Entry attrs

Name is the default attribute name, Value the setting key that overrides it. A kit cannot set plugin settings, so kits use these default names and put their own word in the field title.

| Name | Value | Phase | Notes |
|---|---|---|---|
| `price` | `price_attr` | scaffold | number, whole units |
| `status` | `status_attr` | scaffold | string |
| `market` | `market_attr` | scaffold | string |
| `price_qualifier` | `price_qualifier_attr` | scaffold | string |
| `price_period` | `price_period_attr` | scaffold | `none`, `week`, `month` or `year` |
| `latitude` | `latitude_attr` | map | number |
| `longitude` | `longitude_attr` | map | number |
| `location_precision` | `location_precision_attr` | map | `exact` or `area`; empty means `default_location_precision` |
| `address_line` | `address_line_attr` | scaffold | string |
| `town` | `town_attr` | scaffold | string |
| `postcode` | `postcode_attr` | scaffold | string |
| `featured` | `featured_attr` | scaffold | boolean |
| `area` | `area_attr` | scaffold | entry reference (array of one id); the area entry's own `latitude` and `longitude` are the area centre |
| `contact` | `contact_attr` | scaffold | entry reference (array of one id); the contact person entry |

## 13. Renamed

These names are the ones to use.

| Was | Now |
|---|---|
| `listings.latest` and the other builder source ids | `ext.listings.<name>` (the manifest declares the short name) |
| `{id}.ics` and `GET /ics/{token}` | removed before release, no data model in the first version |
| Leaflet routes | files under `assets/`, no route |
| `address_attr` | `address_line_attr` |
| `POST /alerts/unsubscribe/{token}` | `POST /alerts/unsubscribe`, field `t`; the path form came back in 0.16.1 as the one-click route of section 28 |

## 14. Enquiries additions

Appended by the enquiries phase; these rows win over section 13's removal of the calendar link (owner decision: signed link, 30 days).

| Name | Value | Phase | Notes |
|---|---|---|---|
| `mail.send` | permission | enquiries | moved forward from alerts: contact person mail, owner copy, auto-reply, appointment confirmation |
| `GET /ics/{token}` | public | enquiries | calendar file of a confirmed appointment; token = enquiry id, expiry and HMAC; tampered 404, expired 410 |
| `POST /admin/enquiries/{id}/status` | owner+editor | enquiries | `new`, `contacted`, `closed` |
| `POST /admin/enquiries/{id}/confirm` | owner+editor | enquiries | sets `booked` and the time, mails the calendar link |
| `GET /admin/enquiries.csv` | owner | enquiries | submission fields read at export time |
| `lst_enquiries` columns | `003_enquiries.sql` | enquiries | adds status, confirmed_at, routed, staff_mail, reply_mail, confirm_mail, sweep_pass, updated_at; still ids only |
| kv key `hmac` | kv | enquiries | signing key of the calendar link (hex), created on first use |
| kv key `enquiry_sweep` | kv | enquiries | state of the cleanup of rows whose submission is gone (every 8 hours from section 26 on) |
| cron `maintain` prune step | every 8 hours, UTC hours 4, 12 and 20 | enquiries | the cleanup runs before the reconcile in the same tick and budget; it was daily at UTC hour 4 before section 26 |
| `owner_email` | empty | enquiries | setting |
| `owner_copy` | `true` | enquiries | setting |
| `visit_label` | `Viewing` | enquiries | setting |
| hook timeout `form.submitted` | 9000 | enquiries | |

## 15. Map additions

Appended by the map phase; these rows win over the rows of sections 2, 4, 5, 8, 9, 10 and 11 they name.

| Name | Value | Phase | Notes |
|---|---|---|---|
| assets | `leaflet/leaflet.js`, `leaflet/leaflet.css`, `leaflet/images/`, `leaflet/LICENSE` (BSD-2, Leaflet 1.9.4), `leaflet/markercluster/` (1.5.3, MIT, LICENSE), `map.js`, `map.css` | map | no `plugin.js` / `plugin.css` (core links them on every page); replaces the section 9 asset rows |
| `site.scripts` | permission | map | render.head script-src tags on entry pages of schema_slugs and on pages in `lst_map_pages` only (replaces "assets/plugin.js starts the map") |
| hook `render.head` | tags above plus meta `lst-map-tiles` and `lst-map-credit` | map | no tags when `tile_url` is empty |
| `render_page` | `{"full_blocks": true, "sections": ["listing_search", "listing_map", "listing_alerts"]}` | map | the alerts phase appended `listing_alerts` |
| `funcs` | `["geo"]` | map | ships in the map phase (section 4 said blocks) |
| cron `geocode` | every 5m | map | at most 6 requests a tick, 1.1 s apart; `limits.hook_timeouts_ms` `on_cron_geocode` 10000 |
| `tile_url` | default `https://tile.openstreetmap.org/{z}/{x}/{y}.png` | map | owner decision 2026-12-10; replaces "empty"; empty turns the maps off (no marker-only map) |
| `tile_attribution` | default `© OpenStreetMap contributors` | map | empty with a `tile_url` shows "Map tiles: <host>" |
| `lst_geocode` | latitude/longitude NULL | map | cached miss, retried after 24 h on a save, or from the admin |
| `lst_geocode_queue` | `006_geocode.sql` | map | subject (entry id or `office`), address_hash, address, ua_host, attempts, next_at, queued_at |
| `lst_map_pages` | `006_geocode.sql` | map | entity_id, seen_at; filled by render.page, cleared by entity hooks |
| `lst_entries` columns | `006_geocode.sql` | map | adds address_hash (sha256 of the normalised address) |
| kv keys | `geocode_last`, `ua_host`, `office_hash`, `office_point` | map | |
| `view` | value `map` | map | `page_query` unchanged |
| section `listing_map` markup | `data-lst-mode`, `data-lst-points` (`[[lat,lng,radius,label,href]]`), `data-lst-geo`, `data-lst-label` | map | `listing_search` adds `data-lst-view`, `lst-map-slot`, `lst-map-note`; prop text keys `map`, `map_note` |
| `GET /admin/geocode` | owner+editor | map | geocoder state, queue counts, at most 50 rows; never the key, an address or a coordinate |
| `POST /admin/geocode/{id}` | owner+editor | map | `{id}` is an entry id or `all`; queues only, the cron fetches |
| area point | grid of `area_radius_m` plus a per-entry offset of at most a quarter radius | map | the area entry centre is not used |

## 16. Blocks additions

Appended by the blocks phase; these rows add to sections 7, 8 and 9 and change none of them.

| Name | Value | Phase | Notes |
|---|---|---|---|
| `GET /payment` | public | blocks | the answer of the `payment_estimate` form with scripts off; stores and logs nothing |
| func `payment` second argument | `deposit`, `monthly`, `years`, `rate` or `price` | blocks | gives that value alone; plugin templates cannot split the one-argument string |
| source param `market` | all sources | blocks | narrows to one market; empty for all |
| source param `type_attr` | `similar` | blocks | `similar` also keeps the same market and, when set, the same value of that field; the same area is ordered first, it is not a filter (replaces "same area" in section 8) |
| `archived` params | common params | blocks | `market`, `filter_attr`, `filter_value` and `limit` |
| `jsonld.enrich` | RealEstateListing | blocks | `offers` with the availability map, `datePosted` and `contentLocation` geo rounded to 2 decimals unless the precision is `exact` |
| funcs `price` and `badge`, setting `status_labels` | not shipped in 0.6.0 | blocks | rows of section 8 and 10 stay reserved |

## 17. Facets additions

Appended by the facets phase; these rows add to section 5 and change none of them.

| Name | Value | Phase | Notes |
|---|---|---|---|
| filter prop `options` | `"auto"` | facets | options come from the index, with counts; select, `range`, `min` and `max` kinds only |
| filter prop `depends_on` | a filter key | facets | auto select keyed `f1` to `f6` or `type` under a parent select of the same keys, depth 1; invalid values are ignored |
| filter `kind` | `min` | facets | the same as `range` (at least the value) |
| filter `kind` | `max` | facets | at most the value |
| filter `attr` | dotted path, 1 to 3 names | facets | from section props only; each name `[a-z][a-z0-9_]{0,63}` |
| filter props `step`, `option_text`, `thousands`, `pending` | text | facets | number step, label with `{v}` and `{n}`, one separator character, empty-choice label a theme script may show (`data-pending` on the select); the empty choice itself uses the any label |
| option markup | `data-parent` | facets | on every option of a dependent select; the select is never disabled; a dependent value counts alone when its parent is empty; no script |
| facet rule | body keys | facets | `body`, `content` and `excerpt` are kept in `facets` when the value is a plain string of at most 64 bytes with no `<` and no line break; `page_doc` and `page_sections` never |
| kv keys | `index_version`, `facets_<hash>` | facets | the index version token and the cached option lists (one day); the list is served after a failed count query, whatever its version, and a filtered page serves the unfiltered list |

## 18. Forms and credit additions

Phase `forms-credit`; these rows add to sections 5, 8, 10 and 16. The `payment_estimate` row of sections 4 and 5 ("not listed in render_page") is superseded.

| Name | Value | Phase | Notes |
|---|---|---|---|
| form routing prefix | `listing-` | forms-credit | every form whose slug starts with `listing-`, and `enquiry_form`, is an enquiry form |
| submission kind | field `kind`, else slug suffix | forms-credit | a valid id `[a-z][a-z0-9_]{0,31}`; the suffix has `-` changed to `_`; else `enquiry`; empty for `enquiry_form` |
| settings `reply_info`, `reply_test_drive`, `reply_finance`, `reply_part_exchange` | text | forms-credit | auto-reply text per kind; an address gets at most 3 auto-replies a day (UTC), counted per mailbox with the `+tag` dropped and for contact routes only (a `submitter` confirmation is not capped); the extra reply is marked `rate_limited` and the staff mail is still sent |
| setting `credit_apr` | number 0 to 99.99, no default | forms-credit | unset hides the full example; so does an empty `credit_statement` (the example never shows without its statement, in the section or on `GET /p/listings/payment?disclosure=full`, which answers 404) |
| setting `credit_fees` | 0 to 100000, default 0 | forms-credit | other charges, whole units |
| setting `credit_final_payment_percent` | 0 to 60, default 0 | forms-credit | optional final payment |
| setting `credit_terms` | comma list of months, default `24,36,48,60` | forms-credit | up to 12 terms |
| setting `credit_min_deposit_percent` | 0 to 95, default 10 | forms-credit | smallest deposit |
| settings `credit_statement`, `credit_frn` | text up to 1000, id up to 20 | forms-credit | shown under the example |
| func `credit_statement` | text | forms-credit | the statement and "FRN <n>", empty when unset; the last good text on a failed settings read; never an error |
| func `payment` fields | `credit_*` | forms-credit | third argument a price in whole units for a page without an entry, fourth a term index for `credit_term` |
| func `payment` field `credit_state` | `show`, `unavailable`, `none` or empty | forms-credit | empty when the plugin cannot tell; the section decides on it |
| func `payment` field `credit_statement` | text | forms-credit | the statement of the same settings read as the example |
| func `payment` marked fields | `=credit_<field>` | forms-credit | answers `=` and the plain value; empty means the call failed or this instance has no shown example (only `credit_last`, `credit_final` of a shown example answer a bare `=`) |
| func `payment` field `credit_unavailable` | `1` or empty | forms-credit | still answered: `1` when `credit_apr` is set and host trouble kept the example out; the section now uses `credit_state` and shows the fallback line "Finance details are temporarily unavailable, please call us" |
| section props | `disclosure`, `price` | forms-credit | `disclosure: "full"` or `credit_apr` set shows the full example, only when `credit_statement` is also set; `price` for a page without an entry |
| `render_page.sections` | adds `payment_estimate` | forms-credit | the template reads funcs; render.page changes nothing |
| `GET /payment` | `disclosure=full` | forms-credit | the answer of the full form; 404 without APR or entry, 400 without a price |
| migration | `007_enquiry_kinds.sql` | forms-credit | kind format check `^[a-z0-9_]{0,32}$` and an index on the kind |
| `jsonld.enrich` | reserved and specific types | forms-credit | a shown status other than available, sold, let or archived is LimitedAvailability; a specific root `@type` is kept and gains `offers` |

## 19. Directory additions

Phase `dir`; these rows add to sections 5, 6, 7, 10, 11 and 12. Names are fixed by the shared contract and are never renamed. Words are neutral: "entry", "category", "area". Section 6 lists 15 keys; with `near` the list is 16, the core maximum.

### Budgets

| Name | Value | Phase | Notes |
|---|---|---|---|
| `page_query` keys | 15 + 1 = 16 of 16 | dir | adds `near`; nothing else may add a key |
| builder sources | 6 + 1 = 7 of 8 | dir | adds `by_ref` |
| builder params of `by_ref` | 8 of 8 | dir | the core maximum |
| migration | `101_dir_index.sql` | dir | gaps after `007` are allowed; later parts use 102 to 105 |

### Settings

| Name | Value | Phase | Notes |
|---|---|---|---|
| setting `category_attr` | string, default `categories` | dir | attribute holding the category references |
| setting `hours_attr` | string, default `hours` | dir | attribute holding the opening hours |
| setting `schema_type_attr` | string, default `schema_type` | dir | attribute of a category entry that gives the structured-data type |
| setting `summary_attr` | string, default `summary` | dir | attribute whose text the search text keeps (300 characters) |
| setting `area_attr` | string, default `area` | dir | exists since the first release; its reference also feeds `refs` |
| no setting `ranking_page` | none | dir | the link under a result list comes from the section prop `text.ranking_path`, set by the theme or site type; the text key `ranking` is its words |

### Query keys, filters, sorts

| Name | Value | Phase | Notes |
|---|---|---|---|
| query key `near` | `<lat>,<lng>` | dir | rounded to 3 decimals, range checked, never stored or logged; set by the browser on a click, JavaScript only |
| filter `kind` | `ref_any` | dir | on `f1` to `f6`, no `attr`; prop `schema` names the schema of the options; the value is a comma list of at most 20 entry ids |
| filter `kind` | `rating_min` | dir | on `f1` to `f6`, no `attr`; keeps rows with `rating_count > 0` and `rating_avg` at least the value |
| filter `kind` | `claimed` | dir | on `f1` to `f6`, no `attr`; value `1` keeps claimed entries only |
| filter prop `descendants` | bool, default false | dir | on `area` and `ref_any`: also match entries below the chosen one (through `ancestors`) |
| section props | `q_fields`, `q_attrs`, `units`, `ratings`, `near` | dir | `q_fields` is a subset of `address`, `name`, `text` (default `address`); `q_attrs` is up to 6 dotted attribute paths the search text also matches; `units` is `km` or `mi`; `ratings` shows the average on cards; `near` shows the near-me button |
| sort id `rating` | sort option | dir | by `rating_avg`, then `rating_count`; allowed only when the section lists it |
| sort id `reviews` | sort option | dir | by `rating_count`; allowed only when the section lists it |
| sort id `distance` | sort option | dir | only valid together with `near`; allowed only when the section lists it; with `near` and no `sort` it is the order, without `near` it falls back to the first other listed sort; the distance on a card is measured to the public point (`publicPoint`) in the unit of `units` |

### Alerts

| Name | Value | Phase | Notes |
|---|---|---|---|
| alert filter field `desc` | bool, omitted when false | dir | the `descendants` flag of an `area` or `ref_any` filter, kept in the saved search |
| alert field `q_attrs` | list, omitted when empty | dir | the `q_attrs` of the section, kept with a search text |
| alert field `q_fields` | list, omitted when `["address"]` | dir | the search fields of the section; a snapshot of a section without the prop is unchanged |
| `near` in alerts | never kept | dir | the visitor point is not part of a saved search |

### Builder source

| Name | Value | Phase | Notes |
|---|---|---|---|
| builder source `by_ref` | `ext.listings.by_ref` | dir | entries that reference a given category or area entry |
| `by_ref` param `attr` | `categories` or `area` | dir | the setting names `category_attr` or `area_attr`; empty for either, any other name gives an empty result. Ids are unique, so `entry` alone picks the rows |
| `by_ref` param `entry` | entry id, default the current entry | dir | the referenced entry |
| `by_ref` param `descendants` | bool, default true | dir | include child categories or areas, through `ancestors` and `refs` |
| `by_ref` params `limit`, `market`, `filter_attr`, `filter_value` | as in `listing_search` | dir | 8 params in all |
| `by_ref` param `placed_first` | bool, default true | dir | active paid placements of the entry come first and their items carry the attr `placement` (section 22); without placements the result is unchanged. `descendants` and `placed_first` take `1`, `0`, `true`, `false` or a bool |

### Index columns

The manifest has 54 settings after this part (50 before). Migration `101_dir_index.sql` adds these columns to `lst_entries`. The id arrays are `text[]`, not `uuid[]` (a deliberate difference from the shared contract's `uuid[]`): every id in this plugin is text checked by the entry id pattern, and `uuid[]` would reject the ids of existing sites.

| Name | Value | Phase | Notes |
|---|---|---|---|
| `refs` | `text[]`, default `{}`, GIN | dir | ids of the category and area references of the entry, at most 16; the first area reference is also `area_id` |
| `ancestors` | `text[]`, default `{}`, GIN | dir | parent chain (depth at most 8) of every reference, without the references themselves; at most 32 entry reads for one change, and a change to a referenced entry marks the index for the next reconcile |
| `rating_avg` | `numeric(3,2)`, NULL when `rating_count` is 0 | dir | written only by the reviews part; the index upsert never touches it |
| `rating_count` | `integer`, default 0, at least 0 | dir | written only by the reviews part; the index upsert never touches it |
| `claimed` | `boolean`, default false | dir | written only by the contributors part; the index upsert never touches it |
| `search_text` | `text`, default empty | dir | summary and the names of published category references, the text of the `text` search field |
| `ld` | `jsonb`, NULL | dir | `type` (schema type of the first category) and `hours` rows, so `jsonld.enrich` needs one SELECT |

### Structured data

| Name | Value | Phase | Notes |
|---|---|---|---|
| `jsonld.enrich` | `openingHoursSpecification`, `aggregateRating` | dir | added with `add`, never replacing a key; `aggregateRating` only when `rating_count` is at least 1 |
| `jsonld.enrich` | `@type` from `ld.type` | dir | replaces the generic type only; a document with a specific type keeps it |
| constant `maxLDReviews` | 5 | dir | cap on `review` items; the reviews part supplies them from its own table, none are emitted before |

## 20. Contributors and claims

Phase `directory`; these rows add to sections 5, 6, 7, 10, 11 and 12. Names are fixed by the shared contract and are never renamed. Words are neutral: "entry", "contributor", "claim", "manager".

### Cookie

| Name | Value | Phase | Notes |
|---|---|---|---|
| cookie `sid` | session id, 64 hex characters | directory | declared in the manifest `cookies`; the browser name is `hmp_listings_sid`, HttpOnly, SameSite=Lax, `Path=/`, and `Secure` on HTTPS (set by the host); lives `session_days`; only its SHA-256 hash is stored |

### Routes

The manifest has 31 routes after this part. Public routes carry no roles; admin routes are owner only.

| Name | Value | Phase | Notes |
|---|---|---|---|
| `POST /c/signin` | form `email`, `b` | directory | mails a single-use link; every refusal that depends on the address answers like success |
| `GET /c/link/{token}` | public | directory | checks the token and answers 303 to the stored page with a view value `t` of kind `link`; changes no row |
| `POST /c/link` | form `t`, `b` | directory | consumes the link, sets `sid` and answers 303 |
| `POST /c/claim` | form `method`, `note`, `b`, `c` | directory | `method` is `listed`, `domain` or `manual`; starts or returns the open claim |
| `POST /c/claim/code` | form `code`, `t`, `b`, `c` | directory | counts a try before comparing |
| `POST /c/signout`, `POST /c/signout-all`, `POST /c/delete-me` | form `b`, `c` | directory | end this session, every session, or delete the account |
| `GET /admin/claims` | `status` (`waiting`, `approved`, `rejected`), `page` | directory | owner only; masked address; `rejected` also lists revoked claims |
| `POST /admin/claims/{id}/{action}` | `approve`, `reject`, `revoke`, `transfer` | directory | owner only; 409 `This claim changed; reload.` when the claim is no longer in the state the action needs |
| `GET /admin/contributors` | `page` | directory | owner only; masked address and the open claims count |
| `POST /admin/contributors/{id}/{action}` | `delete` | directory | owner only; the account goes with its sessions and claims |

### Settings

The manifest has 61 settings after this part (54 before).

| Name | Value | Phase | Notes |
|---|---|---|---|
| setting `signin_minutes` | integer 5 to 60, default 15 | directory | life of a sign-in link |
| setting `session_days` | integer 1 to 365, default 30 | directory | life of a session |
| setting `claim_max_managers` | integer 1 to 10, default 3 | directory | managers of one entry |
| setting `claim_code_minutes` | integer 5 to 60, default 15 | directory | life of a claim code |
| setting `claim_code_tries` | integer 3 to 10, default 5 | directory | wrong tries before a 24-hour lock |
| setting `claim_auto_approve` | `listed_and_domain`, `listed` or `none`, default `listed_and_domain` | directory | which verified claims are approved without the owner |
| setting `claim_refused_domains` | comma list, default empty | directory | adds to the shipped refused list of free-mail, social and site-builder hosts |

### Cron, func, partial, section

| Name | Value | Phase | Notes |
|---|---|---|---|
| cron `contributors` | every `1h` | directory | the retention rules of the tables below and the `claimed` re-derivation |
| func `claimed` | `claimed <entry id>` gives `1` or an empty string | directory | true when an approved claim holds the entry; reads `lst_claims` |
| partial `plugin/listings/claim_badge` | input `.id` (entry id) | directory | "Claimed", or a link `/claim?t=<id>` |
| section `contributor_dashboard` | prop `mode` `dashboard` (default), `claim` or `signin`; prop `text` | directory | a page block; `render.page` only, no cookie is set and no row changed there |
| view value `t` | `v1.<base64url json>.<mac>`, kinds `msg`, `link`, `claim` | directory | signed with the plugin key, 30 minutes (15 for the kind `link`); carries a status word `m`, the entry id `e`, the claim id `l` and the expiry `x` |
| status words of `t` | `sent`, `signed_in`, `signed_out`, `deleted`, `code_sent`, `no_listed`, `no_domain`, `already`, `busy`, `bad_code`, `expired`, `gone`, `limit`, `locked`, `mail_failed`, `no_claim`, `note_needed`, `unavailable`, `verified`, `wait`, `waiting`, `full` | directory | each is a key of the section's `text` prop |

### Tables (migration `102_contributors.sql`)

| Name | Value | Phase | Notes |
|---|---|---|---|
| `lst_contributors` | `id`, `email`, `email_hash` (unique), `created_at`, `last_signin_at` | directory | email stored plain, no `data.seal` |
| `lst_signin_tokens` | `token_hash` (primary key), `email`, `email_hash`, `back`, `expires_at`, `used_at`, `created_at` | directory | deleted 24 hours after expiry |
| `lst_sessions` | `sid_hash` (primary key), `contributor_id`, `created_at`, `last_seen_at`, `expires_at` | directory | deleted at expiry |
| `lst_claims` | `id`, `entity_id`, `contributor_id`, `method`, `status`, `slot`, `attempts`, `locked_until`, `codes_sent`, `last_code_at`, `decided_by`, `decided_at`, `created_at`, `updated_at` | directory | one active claim per contributor and entry; one claim per (entry, slot); rejected and revoked deleted 30 days after the decision |
| `lst_claim_notes` | `claim_id` (primary key), `note`, `created_at` | directory | deleted 30 days after the decision |
| `lst_claim_codes` | `claim_id` (primary key), `code_hash`, `expires_at`, `created_at` | directory | deleted 24 hours after expiry, at once when used |
| `lst_enquiries.routed` | adds `contributors` | directory | the staff mail went to the managers of the entry |

### Notes

Deviations from the shared directory contract and choices that follow from the host, each one deliberate.

1. Version `0.9.0` is set by this part; the release itself is a separate step.
2. `GET /c/link/{token}` does not consume the link, because mail scanners open links. The added route `POST /c/link` consumes it; the page asks for one more press ("Finish signing in") in the section, because a page a plugin serves has no form. Every `/c/*` POST checks `Origin` (else `Referer`) against the site origin read from the page of its signed `b` (or the stored page of the link) and answers 403 otherwise, which stops login CSRF on `POST /c/link` without a cookie or script.
3. The job `contributors` runs every hour, not daily: the first call of a job comes one period after the plugin loads, so a daily job can starve across reloads.
4. The `t` value of the claim link is the bare entry id (`/claim?t=<id>`), because a partial cannot sign; the section re-reads the entry. Redirects the plugin issues carry the signed form.
5. Refused domains apply to both code methods; an entry whose public email is at a refused host can only be claimed by a manual check.
6. The shipped refused list is code; `claim_refused_domains` only adds to it. A domain matches when it is equal or a subdomain.
7. A sign-in token holds the address, not a contributor: the account is created when the link is used.
8. Wrong tries are counted on the claim, not on the code, so the 24-hour lock survives a new code.
9. `transfer` revokes every other approved claim of the entry and then approves this one; a failure between the two leaves the entry with fewer managers, never more.
10. Admin lists show addresses masked everywhere; the full address is used only for mail.
11. The site owner gets one mail per claim that waits for a check, the claimant one mail per decision, and the current managers one mail when someone else asks to manage their entry.
12. The host runs one statement per call and refuses advisory locks, so an approval takes a free slot `1..claim_max_managers` in one statement; two approvals that pick the same slot meet at a unique index and the loser retries.
13. Every expiry is decided by the database clock; the Go clock is used only for the expiry inside signed values.

## 21. Suggested edits and new entries

Phase `directory`; these rows add to sections 5, 6, 7, 10, 11 and 12 and follow the words of section 20 ("entry", "contributor", "manager"). Nothing here writes an entry: a change reaches the site only when the site owner stages it through a run and publishes it in core's review.

### Routes

The manifest has 37 routes after this part. The public routes carry no roles and go through the signed form, `Origin` check, session and CSRF value of section 20; the admin routes are owner only.

| Name | Value | Phase | Notes |
|---|---|---|---|
| `POST /c/suggest` | form `e`, one value per suggested field, `b`, `c` | directory | a manager of the entry only; stores one open suggestion per entry and replaces it on a new send; limits 10 per contributor and 10 per entry a day |
| `POST /c/submit` | form `name`, `category`, `area`, `address`, `postcode`, `phone`, `website`, hours, `b`, `c` | directory | a signed-in contributor proposes a new entry; limits 3 per contributor and 50 for the site a day; answers `duplicate` with a claim link when the entry exists |
| `GET /admin/suggestions` | `status` (`open`, `done`), `page` | directory | owner only; masked address, the current and the suggested value of each field, `edits_on` and the run input of each open row |
| `POST /admin/suggestions/{id}/{action}` | `stage`, `decline` | directory | owner only; `stage` needs the query `v`, the `created_at` of the version the owner saw, and a newer or missing version is a 409; `decline` needs a `note` (1 to 1000 characters) that is mailed and never stored; 409 `This suggestion changed; reload.` when the row is no longer open |
| `GET /admin/submissions` | `status` (`open`, `done`), `page` | directory | owner only; masked address, the attributes, a duplicate hint and the run input |
| `POST /admin/submissions/{id}/{action}` | `stage`, `decline` | directory | owner only; same rules as the suggestion action |

### Settings

The manifest has 62 settings after this part (61 before).

| Name | Value | Phase | Notes |
|---|---|---|---|
| setting `suggest_fields` | comma list of `summary`, `body`, `phone`, `public_email`, `website`, `social`, `hours`, `hours_note`, `features`, `price_range`, `categories` | directory | the fields a contributor may suggest; empty means all, a list with no valid key means none; a name, address, location or trading status is never suggestible |

### Run, section, status words

| Name | Value | Phase | Notes |
|---|---|---|---|
| run `stage_suggestion` | input `payload` (text, required, at most 4096 bytes); stages `fetch`, `transform`; suggests the fields of `suggest_fields` for the type `listing` | directory | the payload is built by the plugin and handed to the run unchanged; the run checks it again; there is no standing approval |
| section `listing_submit` | props `category_schema`, `area_schema`, `signin_path`, `text` | directory | the "Add your business" form; `render.page` only, no row changed there |
| status words of `t` | `edit_sent`, `no_change`, `too_long`, `not_manager`, `submit_sent`, `duplicate`, `missing` | directory | added to the words of section 20; each is a key of the `text` prop |

### Tables (migration `103_suggestions.sql`)

| Name | Value | Phase | Notes |
|---|---|---|---|
| `lst_suggestions` | `id`, `entity_id`, `contributor_id`, `fields`, `status`, `created_at`, `sent_at`, `decided_at`, `decided_by` | directory | one open or sent row per entry; deleted 90 days after the decision; open and sent rows wait for the owner |
| `lst_submissions` | `id`, `contributor_id`, `fields`, `name_key`, `postcode_key`, `phone_key`, `duplicate_of`, `status`, `entity_id`, `created_at`, `sent_at`, `decided_at`, `decided_by` | directory | deleted 30 days after it is published or declined; open and sent rows wait for the owner |
| `lst_claims.method` | adds `submission` | directory | the claim a published submission gives its sender |

### Notes

1. Option (b) of the design: core has no public-route staging, so a suggestion is stored in the plugin and the owner starts the run from the admin page. `handOff` is the one function to swap when core offers a public staging call.
2. A decline is learned only from the owner's "Mark declined": core sends no event for a refused change, `changeset.entity.suggestions` is read inside a run only, and a run cannot write plugin tables. The sender is mailed the owner's note, which is not stored.
3. The feature probe `suggestEditsOn` decides whether Stage is offered; when edits are off the Edits tab shows the changes and the owner copies them with "Open in editor".
4. When an entry is published and is new to the index, the one staged submission with the same name and postcode links to it: the sender becomes its manager through an approved claim of method `submission`. The submission must have been staged (`sent_at`) in the last 30 days and before the entry's `published_at`, and when it has a phone number the entry's phone must match. A `sent` row the owner never decides is declined (`decided_by` `expired`) after 30 days. With no candidate, several candidates or an entry that already has an approved claim, nothing is linked. An entry that was already indexed is never linked. This is a match on typed details, not proof of ownership: if the owner discards a staged draft and writes the entry themselves within 30 days, the same name, postcode and phone can still link, so press "Mark declined" for drafts you throw away.
5. The list of suggestible fields is static code and equals the `suggests` list of the run, because core refuses other keys. A field whose attribute a `*_attr` setting renames (`summary`, `hours`, `categories`) is left out of the form while the name differs from the key. The edit form offers a field only when its current value survives the round trip (a text without a line break and within its limit, hours with one row per day, days as `mon`..`sun` or full names, at most three categories, at most 20 lines); posting the form back unchanged suggests nothing.
6. The payload is at most 4096 bytes, because core refuses a longer run input. It is not signed, because plugin storage is closed inside a run, so the run validates it again and trusts nothing in it.
7. `POST /c/suggest` checks each category id the manager adds with `entities.get`, as `POST /c/submit` does: it must be published and not of a listed schema. Ids already on the entry are kept without a lookup. A failed check answers the word `bad_category`.

## 22. Paid placements

Phase `placements`; these rows add to sections 3, 5, 7, 10, 11 and 12 and follow the words of section 20 ("entry", "contributor", "manager"). A manager buys a labelled, capped spot through hosted Stripe Checkout; the plugin never sees a card. No permission is added: `allowed_hosts` and `request_headers` grow only.

### Routes

The manifest has 46 routes after this part. The public routes carry no roles; the admin routes are owner only.

| Name | Value | Phase | Notes |
|---|---|---|---|
| `POST /checkout` | form `plan`, `s` (scope id), `e` (entry id), `b`, `c` | placements | a manager of the entry only (`not_manager` otherwise); holds a spot, opens a Checkout session and answers `303` to the page of `b` with a `leave` view; limit 10 holds per contributor a day |
| `GET /checkout/return` | query `b`, `p`, `x` | placements | changes nothing: answers `303` to the page of `b` with a `paid` view, or a `cancel` view when `x` is `1` |
| `POST /stripe/webhook` | Stripe event, header `stripe-signature` | placements | a bad or stale signature is 400 and changes nothing; a replayed event id answers `duplicate`; only the four Checkout session events act |
| `GET /admin/plans` | none | placements | owner only; every plan with its live count |
| `POST /admin/plans` | `{"plan": {...}}` or `{"delete": id}` | placements | owner only; creates (id 0), updates or soft-deletes a plan |
| `GET /admin/placements` | `status` (`active`, `ending`, `held`, `past`, `all`), `page` | placements | owner only; rows, counts, this month's takings, `test_mode` and `stripe_ready` |
| `POST /admin/placements` | `{plan_id, scope_id, entity_id}` | placements | owner only; a free spot (`comp`), through the same slot SQL as a hold |
| `POST /admin/placements/{id}/{action}` | `refund`, `cancel` | placements | owner only; `refund` calls Stripe `POST /v1/refunds` for the whole payment and marks the row `refunded` |
| `GET /admin/placements.csv` | none | placements | owner only; no address, session or contributor id |

### Settings

The manifest has 68 settings after this part (62 before).

| Name | Value | Phase | Notes |
|---|---|---|---|
| setting `stripe_secret_key` | empty, `rk_` or `sk_` key | placements | `writeOnly`; never logged or returned |
| setting `stripe_webhook_secret` | empty, `whsec_` secret | placements | `writeOnly`; never logged or returned |
| setting `placement_hold_minutes` | 30, range 30 to 120 | placements | how long a spot is held; the Stripe session lives this long plus one minute and the row five minutes more |
| setting `reminder_days` | 7, range 1 to 30 | placements | days before the end a reminder mail is sent, once |
| setting `featured_cap` | 3, range 1 to 6 | placements | most placed cards above one list |
| setting `test_mode_note` | true | placements | the admin page says "Stripe test mode is on." while a test key is set; only this boolean leaves the plugin |

### Sections, cron, view keys

The manifest has 8 sections after this part, the host maximum, and 6 cron jobs.

| Name | Value | Phase | Notes |
|---|---|---|---|
| section `placement_plans` | props `text` | placements | plans on offer, the buy form of each claimed entry for a signed-in manager, the contributor's own spots and the leave, paid and cancel panels; `render.page` only; no card field, no script |
| prop `kind` `site` of `placement_plans` | props as `listing_search` cards, `limit` (1 to 6), `text.ranking_path` | placements | the same section type shows the active spots of kind `site`, cached five minutes, instead of the offers (the host allows 8 sections, so one type serves both) |
| section `placed_entries` | prop `scope` (`home`, the site scope); `text.ranking_path`, `text.ranking` (a link "How results are ranked" while a spot exists) | placements, home | plain section, not in `render_page`; shows at most `featured_cap` active spots of kind `site`, each labelled "Featured · paid placement"; nothing when there are none; data from the func `placed <scope> <i> <field>` (fields of a card) read from kv `placed:home` (TTL 5 m, dropped on start, end, cancel and refund) |
| cron `placements` | every 5m | placements | releases holds past `hold_until`, ends spots past `ends_at`, mails reminders (at most 20 a run), applies retention; 8 s budget |
| view key `lst.featured` | list of cards | placements | in `listing_search`; each card has `placement` = "Featured · paid placement"; absent when there is none; `cards` is never changed |
| view key `lst.featured_label` | text | placements | "Featured · paid placement" |
| view keys of `placement_plans` | `plans`, `offers`, `mine`, `leave`, `message`, `note`, `action`, `b`, `c` | placements | `offers` and `mine` only for a signed-in manager |
| builder attr `placement` | "Featured · paid placement" | placements | on a `by_ref` item that is a placed spot |
| status words of `t` | `just_taken`, `already_live`, `pay_off`, `pay_down`, `slow_down`, `gone` and the kinds `leave`, `paid`, `cancel` | placements | added to the words of section 20; each is a key of the `text` prop |

### Tables (migration `105_placements.sql`)

| Name | Value | Phase | Notes |
|---|---|---|---|
| `lst_plans` | `id`, `title`, `scope_kind`, `scope_ids`, `days`, `price_minor`, `currency`, `spots`, `active`, `created_at`, `updated_at`, `deleted_at` | placements | soft-deleted; scope kinds `category`, `area`, `site` |
| `lst_placements` | `id`, `plan_id`, `scope_id`, `entity_id`, `contributor_id`, `slot`, `status`, `comp`, `hold_until`, `starts_at`, `ends_at`, `reminded_at`, `session_id`, `checkout_url`, `payment_intent`, `refund_id`, `amount_minor`, `currency`, `created_at`, `updated_at` | placements | unique live slot per (plan, scope, slot) and live entry per (plan, scope); kept 7 years |
| `lst_stripe_events` | `event_id`, `type`, `placement_id`, `received_at` | placements | kept 90 days |

### Notes

1. The scope of the site front page is the kind `site` with the scope id `site`; owner copy such as a page name is the plan title.
2. A placement starts at the payment time and ends after the plan's `days`. Activation uses the amount, currency and plan stored on the held row; a Stripe session that differs is not activated. A payment that arrives after the hold was released keeps its Stripe references and is listed as "paid, not placed" for the owner to refund; refunds are never automatic.
3. A list shows placements only when exactly one category or area value is the whole query (no text, no other filter, page 1). A parent never inherits the spots of a child. The normal cards, their order, ratings and JSON-LD are the same with and without placements.
4. An entry that is unpublished or in a hidden or archived status is not shown while it is paused; the spot keeps counting down.
5. Themes must set `text.ranking_path` so "How results are ranked" is shown with every list that can show a featured block.
6. Every placement statement takes the clock from the plugin (a bound timestamp), never from SQL `now()`.

## 23. Reviews and reports

Phase `reviews`; these rows add to sections 5, 6, 7, 10, 11 and 12. Names follow the shared directory contract. Words are neutral: "review", "reply", "report", "entry", "reviewer", "manager".

### Routes

The manifest has 56 routes after this part (46 before). Public routes carry no roles; admin routes are owner only.

| Name | Value | Phase | Notes |
|---|---|---|---|
| `POST /r/new` | form `e`, `stars`, `text`, `month`, `name`, `email`, `declare` | reviews | public; stores an unconfirmed review and mails the confirm and manage links; a second review for the same entry and address answers the same page and sends nothing |
| `GET /r/confirm/{token}` | `go` | reviews | public; without `go` it only checks the token and offers a link with `go`; only the `go` request confirms and applies `review_hold` |
| `GET /r/manage/{token}` | public | reviews | checks the token and answers 303 to the learned dashboard page with a signed value `t` of kind `rmanage`; without a known page it answers a delete-only page |
| `POST /r/manage/{token}` | form `action` `save` or `delete`, `stars`, `text`, `month`, `name` | reviews | `{token}` is the signed `rmanage` value, never the mail token; `save` re-validates, `delete` removes the row |
| `POST /r/report` | form `review`, `target`, `reason`, `details`, `email`; `b`, `c` from the dashboard | reviews | public; a signed-in manager of the entry (session and `c`) marks the report `from_manager` |
| `POST /c/reply/{review}` | form `text`, `b`, `c` | reviews | a manager with an approved claim on the entry; the review must be published; a second post edits the reply |
| `GET /admin/reviews` | `page` | reviews | owner only; held reviews, masked address |
| `POST /admin/reviews/{id}/{action}` | `publish`, `remove` | reviews | owner only; `remove` needs `reasons` of 10 to 2000 characters; 409 `This review changed; reload.` when the state differs |
| `GET /admin/reports` | `page` | reviews | owner only; open and asked reports, masked address |
| `POST /admin/reports/{id}/{action}` | `keep`, `ask-proof`, `remove` | reviews | owner only; `keep` and `remove` need `reasons`; 409 `This report changed; reload.` |

### Settings

The manifest has 73 settings after this part (68 before).

| Name | Value | Phase | Notes |
|---|---|---|---|
| setting `review_hold` | `first`, `all` or `none`, default `first` | reviews | which confirmed reviews wait for the owner |
| setting `review_min_chars` | integer 1 to 500, default 50 | reviews | fewest characters of a review |
| setting `review_max_chars` | integer 100 to 4000, default 2000 | reviews | most characters; a value below the minimum resets both |
| setting `review_confirm_hours` | integer 1 to 168, default 24 | reviews | life of the confirm link |
| setting `reviews_per_visitor_day` | integer 1 to 50, default 3 | reviews | reviews one visitor can submit per day |

### Cron, funcs, sections

| Name | Value | Phase | Notes |
|---|---|---|---|
| cron `reviews` | every `1h` | reviews | the retention rules of the tables below and the rating re-derivation |
| func `rating` | `rating <entry id>` gives `<average>;<count>` | reviews | plain text; the average has one decimal; an empty string when the count is 0 or the entry is not indexed; reads `lst_entries` |
| func `reviews` | `reviews "entry" <entry id>` and `reviews "latest" <n>` | reviews | JSON; `entry` gives the entry name, `rating` (`avg`, `count`, `stars`), up to 50 `items` newest first and at most 56 KiB, `more` and `form` (`min`, `max`, `months`); `latest` gives up to 12 newest published reviews with `href`; never an address |
| section `listing_reviews` | prop `entry` (the entry id) or prop `kind` `latest` with `limit` (default 6, at most 12); `text.review_policy_path`, `text.content_rules_path` | reviews | in `render_page` (filled by render.page as `lst`); the review block of an entry, or with `kind` `latest` the newest reviews of the site (nothing when there are none); one type serves both because the host allows 8 sections |
| `page_path_prefixes` | `["/places/"]` | reviews | calls `render.page` on entry pages under the prefix; they are uncached, locale-prefixed URLs are not matched; equals the Go constant `entryReviewsPrefix` |
| section `listing_reviews` | prop `claim` (truthy) | reviews | sets `lst.claimed` and prints the claim line ("Is this yours? Claim it" to `/claim?t=<id>`, or "✓ Claimed"); absent: no claim query, no claim markup |
| appended block | `listing_reviews` with `entry`, `claim` and the policy paths `/review-policy`, `/content-rules` | reviews | added by `render.page` when the path starts with the prefix, the entity is indexed with a content type in `schema_slugs`, the page holds no non-`latest` `listing_reviews` block (hidden counts) and has fewer than 200 blocks |
| section `latest_reviews` | prop `limit` (default 6, at most 12) | reviews | plain section, not in `render_page`; the newest published reviews (stars, excerpt, entry name, link); nothing when there are none; data from the func `latest <limit> <i> <field>` (`stars_text`, `entry`, `href`, `body`, `name`) read from kv `reviews:latest` (TTL 5 m, dropped when a rating is re-derived and when an entry is deleted) |
| `render_page.sections` | adds `listing_reviews` (the list stays at the host maximum of 8) | reviews | a plugin template may call only the plugin's own funcs, so render.page sets the view model `lst` instead of the template decoding the `reviews` func |
| kv key `review_dash_path` | the path of a page that holds `contributor_dashboard` | reviews | learned when `render.page` fills that section; written only when it changes; checked again before redirecting |

### Tables (migration `104_reviews.sql`)

| Name | Value | Phase | Notes |
|---|---|---|---|
| `lst_reviews` | `id`, `entity_id`, `stars`, `body`, `visit_month`, `public_name`, `email`, `declared`, `status`, `confirm_hash` (unique), `confirm_expires_at`, `manage_hash` (unique), `removed_reasons`, `created_at`, `confirmed_at`, `published_at`, `edited_at`, `removed_at` | reviews | one live review per entry and lower-cased address (unique index); unconfirmed rows go after 7 days, removed rows 12 months after the removal |
| `lst_review_replies` | `review_id` (primary key), `contributor_id`, `body`, `created_at`, `edited_at` | reviews | one reply per review; goes with the review |
| `lst_review_reports` | `id`, `review_id`, `target`, `reporter_email`, `from_manager`, `reason`, `details`, `status`, `reasons`, `decided_by`, `decided_at`, `created_at` | reviews | one open report per review, target and address; decided rows go after 12 months |
| `lst_review_limits` | `key_hash`, `kind`, `day`, `count` (primary key `kind`, `key_hash`, `day`) | reviews | daily counters; deleted after 2 days |
| `lst_entries.rating_avg`, `lst_entries.rating_count` | written by this part | reviews | the average of the published reviews and their number |

### Notes

Deviations from the brief and choices that follow from the host, each one deliberate.

1. The kit contract wins over the brief (decisions D6 to D9): the five settings above, no policy-page settings, the cron `reviews`, the func `rating` as plain text and the extra func `reviews` for the block.
2. Fixed caps, not settings (D7): 3 reviews a day per address, 20 per entry, 20 per network, 300 for the site when the host gives no visitor key; reports 10 a day per address and 10 per visitor.
3. Version `0.10.0` is set by this part; the release is a separate step.
4. The host serves plugin route HTML under a `sandbox` content policy, so a route page has no form. `GET /r/manage/{token}` therefore redirects to the learned dashboard page (D12) and `POST /r/manage/{token}` takes the signed view, never the mail token. With no dashboard page known the route page offers a delete link only.
5. `POST /r/new` and `GET /r/confirm/{token}` answer small status pages with a link back to the entry (D13), because the block is cached and cannot show per-visitor state. They never redirect with a `t` value.
6. Confirming takes two steps (D14): the mailed link only checks the token, the link inside the page (a signed value valid 15 minutes) confirms, because mail scanners follow the first link.
7. The review text is an `<input type="text">`, not a `<textarea>` (D16): the host refuses `<textarea>` in plugin templates unless the owner granted `site.scripts`.
8. One rounding for every average (D17): one decimal, half up, for cards, the func, the block and `aggregateRating`.
9. Reviews have no foreign key to `lst_entries` (D18): an unpublished entry loses its index row and keeps its reviews; a deleted entry loses them, with their replies and reports.
10. A report can target a review or its reply (D20). Removing a reply deletes it; removing a review sets `removed`. A report from a signed-in manager is marked `from_manager`.
11. For `review_hold` `first`, an address is new when it has no published review on the site (D19).
12. The host runs one statement per call and refuses advisory locks; every caps check, confirm and owner action is one statement. Every expiry is decided by the database clock; the Go clock is used only for the expiry inside signed values.
13. Admin lists show addresses masked everywhere; the full address is used only for mail. No address, hash or token is logged.

## 24. Contributors' entries

Phase `submit`; these rows add to sections 5, 6, 7, 10, 11 and 12 and follow the words of section 20 ("entry", "contributor", "manager"). Rows copied from the kit contract carry their value unchanged; rows marked "addition" were made by this part. Sections stay 8 of 8, query keys 16 of 16 and cookies 1 of 8.

### Routes

The manifest has 57 routes after this part (56 before).

| Name | Value | Phase | Notes |
|---|---|---|---|
| `POST /c/entry/{id}/{action}` | `close`, `renew` (one credit) | submit | a manager with an approved claim of method `submission` on an entry that has an `lst_entry_expiry` row; `close` queues status `closed`, `renew` queues `valid_through` and the stored `reopen` status; both are rule-field-only updates. The credit is a stub (`allowance`) until the packages part |
| `POST /c/submit` (addition) | form `s` (the spec hash), `a` (`save`, `send`) and the declared fields | submit | the shipped route; a form that carries `s` goes to the post actions, every other form to the business form unchanged |
| `GET /admin/submissions` (addition) | `view=posts` | submit | owner only; the "Waiting for you" list |
| `POST /admin/submissions/{id}/{action}` (addition) | `post_approve`, `post_stage`, `post_reject` | submit | owner only; the shipped route; the plain `stage` and `decline` keep their meaning for submissions |

### Settings

The manifest has 75 settings after this part (73 before).

| Name | Value | Phase | Notes |
|---|---|---|---|
| setting `submit_hold` | enum `none first all`, default `first`; holds submitted entries for owner review (not the customer review settings) | submit | `none` publishes on its own, `first` holds a contributor's first entry, `all` holds every entry |
| setting `contributor_retention_months` (addition) | integer 1 to 120, default 24 | submit | a contributor whose entries are all closed is deleted this many months after the last activity |

### Run, cron

| Name | Value | Phase | Notes |
|---|---|---|---|
| run `publish_entries` | cron-started (cron `publish`, every 1m), no inputs; `standing_approval` `{fields:[status, valid_through, featured, featured_until], schemas:[listing], max_per_hour:200, read_store:true, create:{schemas:[listing], max_per_hour:60, link_fields:[apply_url]}}` | submit | `link_fields` lets a link-mode post publish on its own: core refuses auto-create of an entry with a URL unless the field is listed, and it only accepts a plain `type`/`format`/`title`/`description` definition, so `apply_url` carries no `x-hm-group`; expiry covers only entries the run created, so a batch holding an owner-authored entry waits for review as a whole |
| rule (addition) | the owner allows the standing approval on the Automatic updates tab | submit | the approval is void on every update of the plugin that changes it; the owner allows it again |
| cron `publish` | every 1m; stages creates and expiry (status `closed` at `days_attr`) | submit | run-bound: it starts `publish_entries`; the run reads with `db.query` and writes nothing |
| cron `pending` (addition) | every 1m; hook cron, writable | submit | queues the expiry of entries past `ends_at`, turns a `ready` row that did not publish into `waiting_review` after 150 seconds (reason `not_staged` for a create whose slug is taken, which the run never staged and which never links; `not_auto` otherwise), and promotes `queued` rows (up to 20 updates, or 1 create, a tick; at most 55 creates and 190 updates an hour) |

### Sections, status words

| Name | Value | Phase | Notes |
|---|---|---|---|
| `listing_submit` prop `fields` | `[{attr, kind, label, required, options?, max?}]`, kinds `text textarea select multi number date url bool` | submit | the form of the post page; `fields` must not hold `name`: the built-in required name input is the entry's name; `textarea` renders as a one-line input |
| `listing_submit` prop `fixed` | attr to value, set on every new entry | submit | `status` `open` |
| `listing_submit` prop `days_attr` | date attr set to today plus the plan days | submit | `valid_through` |
| `listing_submit` prop `signin_path` | page with the sign-in form | submit | the shipped prop; also the account link after sending |
| `listing_submit` prop `days` (addition) | integer 1 to 365, default 30 | submit | the days from today to `days_attr` |
| `listing_submit` view kinds (addition) | `post` (preview), `post_edit` (edit a live entry) | submit | values of the signed view `t`; the field spec reaches the post handler through the hash `s` and kv `submit_spec:<hash>` (7 days) |
| `contributor_dashboard` mode `dashboard` (addition) | adds an entries table when the contributor has posts: status, days left, Edit, Close, Renew | submit | no new mode; prop `submit_path` (addition, default `/submit`) is the form page that Edit links to |
| status words of `t` (addition) | `post_queued`, `post_held`, `entry_closing`, `entry_renewing`, `no_allowance`, `page_changed`, `field_missing`, `field_invalid` | submit | keys of the `text` prop; owner states are `st_live`, `st_closed`, `st_review`, `st_draft`, `st_rejected`, `st_change` |

### Tables (migration `106_entry_expiry.sql`)

| Name | Value | Phase | Notes |
|---|---|---|---|
| table `lst_entry_expiry` | entry id, ends_at | submit | ownership stays in approved claims of method `submission`: the contributor dashboard and manager checks read claims, so this table holds only expiry data and no contributor id. Columns added by this part: `pending_id`, `days`, `reopen`, `created_at`, `updated_at` |
| `lst_pending` (addition) | `id`, `contributor_id`, `kind`, `action`, `entity_id`, `schema_slug`, `name`, `attrs`, `state`, `reason`, `days`, `ready_at`, `decided_at`, `decided_by`, `created_at`, `updated_at` | submit | a post or a queued change; at most one open row per entry (partial unique index); finished rows go after 7 days, drafts and staged rows after 30 days; rows waiting for the owner stay until decided |
| `lst_contributors.last_active_at` (addition) | timestamptz | submit | the last post or change, for the retention setting |
| `lst_claims.method` | `submission` | submit | the claim a published post gives its sender, written on link by the entry's address |

### Notes

1. Predict, then one path per outcome (D1): a run cannot write plugin storage and core holds a changeset without an event, so the plugin predicts the outcome when the post is sent. A post with no link-like text outside `apply_url`, a strict `apply_url` and a passing `submit_hold` is queued; every other post waits in "Waiting for you", where the owner approves it or stages it for review.
2. A deviation from the first design (A1) is narrowed by `link_fields`: a strict https `apply_url` publishes on its own; any other link waits for the owner.
3. Linking by address: every new entry gets the address `<name>-<post number>`; on publish the plugin reads the post number from the address, checks the whole address against the stored name and only then writes the `submission` claim and the expiry row. There is no match on name, phone or postcode.
4. The source key `pending:<post number>` of the first post is reused by every later update of the entry, so core maps an update to its entry.
5. The closed value is `closed`; an entry with the status `filled` is never expired and never reopened. All dates are UTC.
6. `allowance` is the seam where the packages part adds its credit check; here it never refuses.
7. Deleting an account cascades its claims and posts; the expiry row stays, so the entry still expires.
8. Sections 1 to 23 keep their names.

## 25. Credit plans and the credit ledger

Phase `packages`; these rows add to sections 5, 6, 7, 10, 11 and 12 and follow the words of sections 20 and 22 ("entry", "contributor", "credit", "plan"). A contributor buys credits through hosted Stripe Checkout, Stripe's webhook grants them once, and a new post or a renewal spends one. The plugin never sees a card. No permission is added. Rows copied from the kit contract carry their value unchanged; rows marked "addition" were made by this part. Sections stay 8 of 8, query keys 16 of 16 and cookies 1 of 8.

### Routes

The manifest has 57 routes after this part (no new route).

| Name | Value | Phase | Notes |
|---|---|---|---|
| `POST /checkout` (addition) | form `cplan` (credit plan id), optional `addon`, `b`, `c` | packages | the shipped route of section 22; a form with `cplan` buys credits, every other form holds a spot unchanged. Amount, currency and credits come from the plan row, never from the form; 10 purchases a contributor a day |
| `GET /checkout/return` (addition) | query `s` (the sale id) with `b`, `x` | packages | changes nothing: answers `303` to the page of `b` with a `credits_paid` view, or a `credits_cancel` view when `x` is `1` |
| `POST /stripe/webhook` (addition) | a `client_reference_id` that starts with `lcr-` | packages | the shipped route; the same four `checkout.session.*` events; a credits session grants once and any other event answers `ignored` |
| `GET /admin/plans` (addition) | `kind=credits` | packages | owner only; the credit plans with how many were sold, this month's takings per currency, the live and featured entry counts, `stripe_ready`, `test_mode` |
| `POST /admin/plans` (addition) | `kind=credits`, `{"plan": {...}}` or `{"delete": id}` | packages | owner only; creates (id 0), updates or soft-deletes a credit plan |
| `GET /admin/placements` (addition) | `kind=credits`, `page` | packages | owner only; one page of sales: no contributor id, no email, no payment reference |
| `GET /admin/placements.csv` (addition) | `kind=credits` | packages | owner only; the sales for the books, with the payment reference; no contributor id |
| `POST /admin/contributors/{id}/{action}` (addition) | `remove_credits` | packages | owner only; sets the contributor's unused credits to 0 and writes one negative `removed` row per grant; spent credits stay spent |
| `POST /c/entry/{id}/{action}` (addition) | `feature` (one feature credit) | packages | a manager of a live entry that has an `lst_entry_expiry` row; spends one feature credit and answers `entry_featuring`, or `no_feature_credit`; the featured update is queued by the `placements` job |

### Settings

The manifest has 78 settings after this part (75 before).

| Name | Value | Phase | Notes |
|---|---|---|---|
| setting `free_first_entry` | bool, default off | packages | a contributor's first entry needs no credit |
| setting `stripe_tax` | bool, default off | packages | `automatic_tax[enabled]` on a credits Checkout Session |
| setting `stripe_invoices` | bool, default off | packages | `invoice_creation[enabled]` on a credits Checkout Session |

### Sections, status words

| Name | Value | Phase | Notes |
|---|---|---|---|
| `placement_plans` prop `kind` value `credits` | plans that sell entry credits | packages | the same section type sells credits instead of spots (the host allows 8 section types); the plans, an optional featured upgrade, the contributor's credits left, the leave, paid and cancel panels; no card field, no script |
| view keys of a credits block | `credit_plans`, `balance`, `leave`, `free_first`, `signed_out`, `message`, `kind`, `action`, `b`, `c` | packages | `balance` and the forms only for a signed-in contributor |
| view kinds of `t` (addition) | `leave_credits`, `credits_paid`, `credits_cancel` | packages | the value of the view is the sale id; the leave address is shown only for the contributor's own open sale |
| status words of `t` (addition) | `entry_featuring`, `no_feature_credit` | packages | keys of the `text` prop of the dashboard; the dashboard action is `act_feature` |
| `contributor_dashboard` entries table (addition) | a Feature button on a live entry while the contributor has a feature credit | packages | no new mode |

### Tables (migration `107_credits.sql`)

| Name | Value | Phase | Notes |
|---|---|---|---|
| table `lst_credits` (migration `107_credits.sql`) | ledger: contributor, delta, reason, placement or plan ref | packages | one row per movement; a sale is a `purchase` row that becomes the grant when Stripe confirms the payment; a spend is a negative row; no card data, address or email |
| `lst_credit_plans` (addition) | `id`, `title`, `price_minor`, `currency`, `credits`, `days`, `featured_days`, `active`, `sort`, `created_at`, `updated_at`, `deleted_at` | packages | soft-deleted; `credits` or `featured_days` is above 0 |
| Stripe metadata `credit_id` | set on a credits Checkout Session beside the shipped `placement_id` | packages | the sale's row id; `client_reference_id` is `lcr-<id>` |

### Notes

1. Credits are required only while an active, undeleted plan with entry credits exists. Without one, a post and a renewal behave as before this part and the ledger is not written.
2. Spend, give-back and removal are each one statement, so a credit moves once: two spenders of one last credit give one success and one `no_allowance`. A spend is given back once when the post or renewal is not queued, and when the owner rejects a held post.
3. An edit of a live entry spends nothing. The days of the spent credit's plan become the days of the post.
4. Featured effects never write an entry: a spend with featured days queues one update of `featured` and `featured_until` through `lst_pending`, which `publish_entries` publishes under the owner's rule; an update that clears `featured` follows when the last date has passed.
5. The webhook handles the four events of section 22 only. A refund is not an event this plugin acts on: the owner removes the buyer's unused credits by hand.
6. Credits lapse 12 months after the payment (the free credit after the grant). The books are kept 7 years.
7. Every ledger statement takes the clock from the plugin (a bound timestamp), never from SQL `now()`.
8. Sections 1 to 24 keep their names.

## 26. Responses

Phase `responses`; these rows add to sections 2, 5, 6, 7, 10, 11 and 12 and follow the words of sections 20, 24 and 25 ("entry", "contributor", "response", "stage", "submitter"). An enquiry sent from the page of an entry that has a `submission` claim goes to the holder of that claim, who keeps a stage and a note per response and gets the answers by mail. Rows copied from the kit contract carry their value unchanged; deviations are listed in the Notes. Sections stay 8 of 8, query keys 16 of 16 and cookies 1 of 8.

### Routes

The manifest has 60 routes after this part (57 before).

| Name | Value | Phase | Notes |
|---|---|---|---|
| `POST /c/responses/{id}/{action}` | `stage`, `note`, `decline`, `link` (re-mint); id `all` with `digest` | responses | public route with a session check; the kit contract names it `POST /responses/{id}/{action}` (deviation 1) |
| `GET /c/responses.csv` | query `e` (entry id); session-checked | responses | only for the holder of the entry's `submission` claim; changes nothing; 503 when the submissions cannot all be read in time |
| `GET /out/{entry}` | counted outbound click to the entry's `apply_url`, `utm_source` added | responses | public; answers 200 with a page that continues by itself for another site and 303 for a path of this site (deviation 2) |

### Settings

The manifest has 80 settings after this part (78 before).

| Name | Value | Phase | Notes |
|---|---|---|---|
| setting `response_digest_default` | enum `instant daily`, default `instant` | responses | each submitter's own choice (`lst_digest_prefs`) wins |
| setting `response_decline_text` (addition) | text up to 1000 characters, default a short thanks | responses | mailed to the applicant by Decline (deviation 5) |

### Cron

| Name | Value | Phase | Notes |
|---|---|---|---|
| cron `responses` | every 1h | responses | mails the daily digests from the submitter's hour in site time and flushes responses that stayed pending over 15 minutes; mints at most 50 links a run (deviation 3) |
| cron `maintain` prune step (change) | every 8 hours, UTC hours 4, 12 and 20 | responses | was daily; a response row goes with its enquiry row |

### Sections, view kinds, status words

| Name | Value | Phase | Notes |
|---|---|---|---|
| `contributor_dashboard` prop `stages` | `[{id, label}]`, at most 8, ids `[a-z][a-z0-9_]{0,31}`, first is initial | responses | without it: New, Shortlisted, Interview, Declined, Hired |
| `contributor_dashboard` mode view `responses` | the responses to one entry | responses | no new mode; view kind `responses` of `t` with the entry id `e` |
| status words of `t` (addition) | `stage_saved`, `note_saved`, `digest_saved`, `no_change`, `no_file`, `gone`, `unavailable` | responses | keys of the `text` prop of the dashboard |
| entries table (addition) | the response and click counts and a Responses link | responses | counts are read per entry |

### Tables (migration `108_responses.sql`)

| Name | Value | Phase | Notes |
|---|---|---|---|
| table `lst_responses` | `enquiry_id`, `entity_id`, `contributor_id`, `stage`, `note`, `file_field`, `notify_mail`, `notified_at`, `decline_mail`, `declined_at`, `received_at`, `updated_at` | responses | ids, stage and the submitter's note only; gone with its enquiry row (cascade), so with the core submission |
| table `lst_out_clicks` | `entity_id`, `day`, `count` | responses | one row per entry and UTC day; no visitor data |
| table `lst_digest_prefs` | `contributor_id`, `mode`, `hour`, `last_sent_at`, `updated_at` | responses | gone with the contributor |
| `lst_enquiries.routed` value `submitter` (addition) | enquiries routed to the submitter of a posted entry | responses | widens the check of `102_contributors.sql` |
| permission `forms.files.link` | see section 2 | responses | `forms.file_link {submission_id, field, ttl_s: 604800}` returns `{url, expires_at}`; the sdk stays `^0.33` |

### Notes

1. Routes sit under `/c/` like the other contributor routes (D4); the kit contract's `/responses/...` is the same pair of routes without the prefix. The digest preference uses the id `all` with the action `digest`.
2. `/out/{entry}` cannot redirect to another site: core allows an absolute redirect only to hosts the manifest lists, and this plugin lists none. It answers a page with a meta refresh and a plain link instead of a 302 (D8). The target is only ever the entry's own `apply_url`, a plain https address.
3. The cron is named `responses` (D7) and is hourly; a daily digest is due from the submitter's hour (08:00 by default) in site time, once a day.
4. The submitter's note lives in the column `note` (D10), kept only for the submitter, up to 1000 characters.
5. The decline text is a setting, `response_decline_text` (D13), so the owner can word it; the applicant's address is read from the core submission when declining and is never stored.
6. The plugin stores no applicant name, email, phone, message or file name, and logs none: log lines carry ids and host codes only. File links come from `forms.file_link` and are never attached to mail.
7. The only job word is the attribute `company_name`, which names the organisation in the applicant's auto-reply (D12).
8. Sections 1 to 25 keep their names.

## 27. Search fit and feed

Phase `fit`; these rows add to sections 5, 6 and 7 and follow the words of section 26 ("entry", "filter", "feed"). Rows copied from the kit contract carry their value unchanged; deviations are listed in the Notes. Sections stay 8 of 8, query keys 16 of 16 and cookies 1 of 8.

### Routes

The manifest has 61 routes after this part (60 before).

| Name | Value | Phase | Notes |
|---|---|---|---|
| `GET /feed` | public; query `s` (a signed saved search); RSS 2.0, the 50 newest matches, asks `Cache-Control: public, max-age=300`, which the host rewrites to private/no-store because the plugin declares cookies | fit | the kit contract names it `GET /feed.xml` and an open-entries feed (deviations 1 and 2) |

### Settings

The manifest has 80 settings after this part (no new setting).

### Filter kinds

| Name | Value | Phase | Notes |
|---|---|---|---|
| filter kind `within_days` | entries listed in the last N days; options are whole numbers 1 to 365; no `attr` | fit | on `f1` to `f6`; reads the listing date |
| filter kind `range_at_least` | props `attr` (lower end) and `attr_max` (upper end); matches when the upper value, or the lower one when there is no upper value, is at least the number | fit | both are attribute paths; a value that is not a number never matches |
| filter kind `multi` | static `options`; one comma list in the query key, at most 8 distinct listed values, any of them matches | fit | on `f1` to `f6` and on `type`; matches single and list attributes; the host keeps the first value of a repeated key, so the list is one value (deviation 3) |
| saved searches | the three kinds replay in alerts and feeds; the snapshot version stays 1 | fit | the fields `attr_max` and `values` are additive |

### Feed

| Name | Value | Phase | Notes |
|---|---|---|---|
| token `s` | the saved search of a section, signed under the domain `feed:` | fit | alerts sign under `alert:`, so neither is accepted for the other; at most 8 KiB; no expiry |
| section link | a plain link to `/p/listings/feed?s=<token>` on every live search section | fit | text key `feed`; none on an archive section or without a signing key |

### Structured data type profiles

The profile is chosen by the `@type` of the page's document, which the content type declares (`x-schema-org-type`); the plugin never looks at the content type's slug. Today the only profile is `JobPosting`. A key the document has is never replaced.

| Role | Attribute | Result |
|---|---|---|
| organization name | `company_name` | `hiringOrganization` `Organization` name when there is no usable reference |
| organization reference | `company` (exactly one entry id) | one read of that entry: its name, `sameAs` from its `website` (http or https), `logo` as an absolute https address (a site path is made absolute with the site address) |
| place | `location`, `country` | `jobLocation` `Place` with a `PostalAddress` (`addressLocality`, `addressCountry`) |
| work mode | `workplace` equal to `remote` | `jobLocationType` `TELECOMMUTE`, no `jobLocation` |
| remote regions | `remote_regions` (else `country`) | `applicantLocationRequirements`, one `Country` each |
| apply | `apply_mode` equal to `on_site` | `directApply: true`; otherwise the key is left out |
| amount range | the one prefix `P` with a three-letter `P_currency` and a numeric `P_min` and/or `P_max` | `baseSalary` `MonetaryAmount` with a `QuantitativeValue` (`minValue`, `maxValue`, `unitText` from `P_period`); none when no prefix or more than one qualifies |
| title and date | the entry name; the listing date | `title`; `datePosted` |

An entry of a profile type that has ended gets `{"@type": "WebPage", "url", "name"}` in place of its document: the status is `closed`, `filled` or one of `archived_statuses`, or `validThrough` (a date or a time) is before today in UTC. No `offers`, hours or rating is added to a profile type.

### Notes

1. The route is `GET /feed`, not `GET /feed.xml` (D5): the plugin's public routes sit under `/p/listings/` without file endings.
2. A route has no page to read the search from, so the feed takes the saved search of the section that links it (D4); there is no feed from bare filter keys.
3. `multi` is a select of combinations without JavaScript (D6) and needs static options (D7).
4. The profile is read from the type and the role attributes, not from the content type's schema or from settings: the plugin cannot read a schema (D1).
5. The only vertical words in code are the role attribute names above and the schema.org type name `JobPosting`.
6. Sections 1 to 26 keep their names.

## 28. Alert links

Decisions (0.16.1, a patch release that adds two routes and one text key):

- D1. A mail link that changes data must survive a mail scanner that opens every link. The confirm link opens a page with one Confirm button, and only its POST confirms; the unsubscribe link does the same with one Unsubscribe button, and mail clients use the RFC 8058 POST.
- D2. The page query keys stay at 16 of 16. The one-button view is reached as `t=stop-<view token>`, a third value form of the key `t`.
- D3. The plugin stays generic. The words "entries" come from `defaultText`, and a kit sets its own words in the prop `text`. The one new key is `alert_all`, the alert title when no filter is chosen. 0.18.3 adds `alert_frequency` (default "How often", the name of the Daily and Instant group), `pages` ("Pages", the pager name) and `page` ("Page {n}", the name of one page link).
- D4. The site name for mails is the `site.info` title, else the host of the site address, read once per run or request.
- D5. A sign-up while the site address is empty answers `?t=no_address` and logs one line without the email address.

The manifest has 63 routes after this part (61 before).

## 29. Listings and jobs fixes

Decisions (0.16.2, a patch release with no new route, setting, permission or migration):

- D1. The manifest limit `memory_pages` is 512 (was 256), for search pages on large directories.
- D2. The setting `owner_email` has no `format`, so a save of any other setting on a fresh install is not refused over its empty default. The plugin ignores an address that is not valid.
- D3. The index rows carry card data in the column `ld.card`, read from the role attributes (`company_name`, place, work mode, employment type, pay period). Search rows, builder sources and placed entries return it with a `featured` flag; the index format number moves, and the catchup cron runs one full pass for older rows or a changed `schema_slugs`, and checks the ten newest entries of each type.
- D4. The pending cron looks up recent unlinked posts by slug and links those whose entry is live, so a post is linked when the entity event is missed.
- D5. The kv keys `alerts_page_path` and `post_page_path` hold the site path of the page that holds `listing_alerts` and of the post page. The first lets the origin be found when `alerts_path` is at its default; the second lets the head hook load `post.js` there. Both are written only when the path changes.
- D6. `assets/post.js` is loaded by the head hook on the post page and needs `site.scripts`; it is optional. Long text fields of the post form are single-line inputs marked for the script, which makes them multi-line boxes.
- D7. The enquiry kind `application` is chosen by the hidden form field `kind` and changes the words of the reply to the candidate.
- D8. The owner copy of a response holds no file link; it says the file is in the dashboard. The submitter's own instant mail is the only one that mints links. This reverses the shared set of links of section 26.
- D9. New text keys: `finish`, `finish_title`, `signed_in` and `signin_limit` (sign-in on the post page), `step_form`, `step_preview` and `cost_note` (empty by default), `balance_one` and `feature_balance_one` (singular credits), and `featured_tag` (search cards).
- D10. A publish run with nothing to stage fails with a plain reason instead of finishing an empty changeset.

The manifest still has 63 routes. Sections 1 to 28 keep their names.

## 30. Submit precheck

Decisions (0.16.3, a patch release with one new setting and no new route, permission or migration):

- D1. A post with image markup in its name or any attribute (keys included) is refused at send with the text `image_markup`. It is never stored as held and spends no credit: the draft stays and the poster reads the reason. The scan is a copy of the host's standing-rule check (tags, attributes, CSS `url(`, markdown images, `data:` addresses, decoded until stable).
- D2. The link test of the precheck also reads the host's link forms, media paths and markdown links, and map keys. A hit is the `link` hold with today's credit flow: the credit is spent at send and given back on reject.
- D3. The setting `hold_new_link_hosts` (boolean, default true) holds a new post whose strict `apply_url` host is neither the site host nor known. The kv keys with the prefix `link_host:` (then the host) mark known hosts. It is written for every published entry with a strict `apply_url` and lives 400 days from the last event. A kv error counts as unknown. The reason is `new_link_host`; the row stores the reason `link`, because the stored reasons are a fixed set. Approve queues a `link` post only when its text has no link of its own.
- D4. The text keys are `image_markup` and `post_held_link`. A post held for `link` or `new_link_host` shows `post_held_link`; the other holds keep `post_held`. Bare domains, email addresses, phone numbers and payment wording in text are not detected, as in the host.
- D5. The `/out/{entry}` page link has `rel="nofollow ugc noopener noreferrer"` and the response carries `X-Robots-Tag: noindex, nofollow`. The same-site redirect is unchanged.
- D6. An enquiry that is not a report, on an entry whose `apply_mode` is set to something other than `on_site`, goes to the owner (or to nobody). It writes no `lst_responses` row and mails no submitter, manager or contact.
- D7. A credits event whose `amount_total` is below the stored `amount_minor` and whose `amount_discount` is 0 is a mismatch: nothing is granted and the sale stays open. An equal or higher total, or a lower one with a discount, grants.
- D8. `dashFileLinkTTL` is 600 seconds for the dashboard Download. Links in mails keep 604800.
- D9. The responses view and the CSV leave out a response whose submission a complete, error-free read did not find. The cleanup deletes it after a second complete read: it is due an hour after a complete run that missed rows, instead of at the next 8-hour run.
- D10. The session cookie is `hmp_listings_sid` in the browser. The plugin cannot set `Secure`; the host adds it when the site is served over HTTPS.
- D11. The plugin exports `on_form_submission_purged` (action `form.submission.purged`, payload `form_id`, `form_slug`, `submission_ids`, `reason`). It deletes the `lst_enquiries` rows with that `form_slug` and a `submission_id` in the list, so their `lst_responses` go too. Up to 5000 ids of at most `maxRefID` characters are used, a repeat changes nothing, a failure is logged with the form slug only and returns no error. The hook is not in `limits.hook_timeouts_ms`.
- D12. The plugin exports `filter_form_submit_before` (filter `form.submit.before`, value `form_id`, `form_slug`, `fields`, `source_path`). For an enquiry form whose kind is not `report`, on a published entry whose `apply_mode` is set to something other than `on_site`, it returns a reject (`hatamoto:reject:` and a short reason), which core turns into a 422. Any other case, and any settings or entity read error, returns the value unchanged.
- D13. D11 and D12 take effect on Hatamoto 1.5.12 or later. The manifest `sdk` range stays `^0.36` and an older host ignores both exports, so the cleanup of section 26 stays the fallback. The cleanup visits five forms per run, the ones swept longest ago first.

The manifest still has 63 routes. Sections 1 to 29 keep their names.

## 31. Private mail

Decisions (0.16.4, a patch release with no new route, permission, setting or migration):

- D1. `sendMail` is the only caller of `mail.send` and sets `private: true` on every message. A host on SDK 0.36 or later keeps the body out of its email log and masks the recipients.
- D2. The subject stays in the host's log. It is fixed text, an entry title or name, the site name, a date or a count, and never a field a visitor submitted. A test pins this for the enquiry and the application flow.
- D3. The plugin needs SDK `^0.36` and so Hatamoto 1.5.10 or later. An older host decodes `mail.send` strictly and refuses the member, so it does not load this version.

The manifest still has 63 routes. Sections 1 to 30 keep their names.

# listings

Entries with a price, status and place: search with filters, a map, email alerts for saved searches and builder sources.

This release keeps an index of every published entry of the content types you choose, gives the owner and editors an Inventory tab to look at it, routes the enquiries sent from an entry page, and adds a search section for pages. Later versions add the map and alerts on top of the index. The names the parts agree on are fixed in [CONTRACT.md](CONTRACT.md).

## Use

1. Install the plugin from Admin > Settings > Plugins and grant the permissions it asks for.
2. In the plugin's **Settings** tab, name the content types to index (`schema_slugs`, default `listing`), the currency and, if your content type uses other field names than the defaults, the field behind each `*_attr` setting.
3. Open Plugins > Listings. The **Inventory** tab lists the entries in the index, newest first, 50 a page. Filter by name, status and market. Each row shows the status, the price (with the previous price when it changed), and the days since the entry was published. Enquiries and Viewings count the enquiries of the entry and those with a confirmed appointment; Alert matches shows "-" until a later version fills it. The **Enquiries** tab is the inbox (see Enquiries below). The **Alerts** tab is not available yet.
4. **Export CSV** shows an address to copy: the page cannot download a file, so paste the address into a new browser tab. The file follows the filters on the page.
5. The index fills by itself: the first hourly run after install reads every published entry. The Inventory tab says so while it is empty.

**Roles.** The owner and the editors see the same page. Only the owner can export the enquiries as CSV.

## Enquiries

The form named by `enquiry_form` (default `listing-enquiry`) carries the enquiries. Each submission is recorded in the inbox and mailed once.

- **Recipient.** An enquiry sent from an entry page goes to that entry's contact person when the contact is published and has a valid email. Otherwise it goes to the owner address. An address typed into the form is never used as a recipient; it is used only for the auto-reply to the sender.
- **Owner copy.** With `owner_copy` on, the owner address also gets a copy of an enquiry mailed to a contact person.
- **Auto-reply.** The sender gets a short acknowledgement when the enquiry came from an entry card.
- **Staff mail.** It carries the name, email, phone and message in its text, because the mail has no reply-to header.
- **Statuses.** New, Contacted, Appointment booked and Closed. Staff set New, Contacted and Closed; Appointment booked is set by Confirm.
- **Confirm.** Staff pick a time and the plugin mails the enquirer a confirmation with a calendar link, `/p/listings/ics/<token>`. The link is valid for 30 days: a tampered link answers 404, an expired one 410.
- **Inbox.** The **Enquiries** tab lists enquiries newest first, 50 a page, with filters for status and entry. The name and email are read from the core submission when the page opens; the tab also shows a copyable submission id to find it under Forms > submissions.
- **CSV.** The owner can show the address of the CSV export, copy it and open it in a new tab. Editors do not see it.

## Search

Add a **Listing search** section (`listing_search`) to a page to show the entries of the index with filters, a sort order, a grid or list view and paging. The visitor's choices travel in the address of the page (a plain GET form), so the page works without JavaScript and a result can be shared or bookmarked. Only a page that holds this section is served uncached; every other page of the site stays cached.

The section is set with props:

- `filters`: a list of `{key, attr, label, kind, options, any, schema}`. `key` is one of `f1` to `f6`, `type`, `area`, `min` or `max`. `min` and `max` are a price range in whole currency units and need no `attr`. `area` is a select of the published entries of the content type `schema` (default `area`). For the other keys `attr` names the entry field to test and `kind` is `select` (equal to the chosen value), `range` (at least the chosen value) or `bool` (a checkbox, true). `options` is a list of `{value, label}` or plain values; `any` is the label of the empty choice. At most 10 filters, 50 options each.
- `fixed`: fields that are always applied, as a field name and a value or a list of values, for example `{"market": "sale"}`. Fixing the status field to archived statuses (`archived_statuses`) makes an archive page.
- `sort`: `{"options": ["newest", "price_asc"], "default": "newest"}`. The ids are `newest`, `oldest`, `price_asc` and `price_desc`.
- `labels`: a status value to `{label, tone}`; the tone is `neutral`, `positive`, `warning` or `muted` and becomes the class `lst-tone-<tone>`.
- `per_page`: 1 to 48; the setting `per_page` applies when it is missing.
- `text`: your own words for the section (search button, sort names, "Previous", "Next", the count with `{n}`, the reduced badge, the enquiry link and the similar link). Missing words use neutral English defaults.
- `similar_path`: the path of the live search page, for the link on archive cards.

Example props:

```json
{
  "filters": [
    {"key": "area", "label": "Place", "any": "Anywhere"},
    {"key": "min", "label": "From"},
    {"key": "max", "label": "To"},
    {"key": "f1", "attr": "size", "kind": "range", "label": "Size", "options": [1, 2, 3]},
    {"key": "type", "attr": "kind", "label": "Kind", "options": [{"value": "semi", "label": "Semi"}, {"value": "flat", "label": "Flat"}]}
  ],
  "fixed": {"market": "sale"},
  "sort": {"options": ["newest", "price_asc", "price_desc"], "default": "newest"},
  "per_page": 12
}
```

The query keys are `q`, `min`, `max`, `area`, `type`, `sort`, `page`, `f1` to `f6` and `view` (`grid` or `list`). A value the section does not allow (an unknown sort, a key that is not a filter, a number that is not a number, an option that is not listed) is ignored. The search text `q` matches the address, town and postcode fields as plain text; it is never sent to a geocoder.

Each card shows the photo, the name with a link to the entry, the place, the price and the status. A card shows a "reduced" badge only when the previous price is higher than the price. When nothing matches, the section offers up to three links that each drop one filter, the one that gives the most entries first. A page that shows only archived statuses has no enquiry link; each card links to the similar-entries page instead. The entry's link and photo come from the index, so an existing install fills them within one hourly run after the update.

## Map

Add a **Listing map** section (`listing_map`) to a page. Its `mode` prop is `results` (default) or `point`:

- `results` shows the entries the page's search matches, with price chips and clusters. Next to a Listing search section it sits beside the results on wide screens, and the search section gets a Map toggle on narrow ones. A page without JavaScript shows the list; `?view=map` shows a note instead of a map.
- `point` shows one point: the `office_address` setting, geocoded within a few minutes of a change.

A theme can show the map of one entry by dispatching the section with `{entry: id}`; the template function `plugin_listings_geo` gives the `lat,lng,radius` text of an entry, empty when it has no point.

Leaflet and the map script load only on pages that hold a map and on entry pages of the configured content types, never site-wide. They need the `site.scripts` permission; without it the list and search keep working and there is no map. The map is off when `tile_url` is empty.

Tiles come from `tile_url` (OpenStreetMap by default) and the credit from `tile_attribution`; the credit is always visible on the map. The OpenStreetMap tile server is for light use: a busy site should use its own tile host or a provider with a key. Add the tile host to your privacy page: visitors' browsers request tiles from it.

Addresses are turned into points only when an owner or editor saves an entry. The save queues the address; a cron job runs every 5 minutes and sends at most one request a second, with a User-Agent that names the site host. Answers are cached by the normalised address, so equal addresses cost one request, and a miss is retried after 24 hours. Busy sites: set a MapTiler or Geoapify key (`geocoder_key`). A manual latitude and longitude pair on an entry always wins and is never geocoded. An entry with the precision `area` shows a circle of `area_radius_m` metres at a point that is offset from the real one, never the exact point. Leave latitude/longitude empty on area entries: those attributes are public on the entry; the geocoded point stays in the plugin.

The **Map** tab of the admin page shows the geocoder, the queue and the entries whose address was not found, with a Retry button on each row. **Queue all** queues every published entry without a point (up to 500 a time); use it for imported or seeded entries, which are not geocoded on import.

## Mail

Mail goes through the site's own sender. When mail is not configured, or the hourly mail quota is reached, the enquiry is still stored and the inbox says so; there is no retry. With mail switched off site-wide (`EMAIL_DISABLED`) core reports success and nothing is sent.

## Settings

| Key | Default | Meaning |
|---|---|---|
| `schema_slugs` | `listing` | Content types to index, comma separated (at most 10). |
| `currency` | `GBP` | Currency code stored with each row and used to show prices. |
| `price_attr` | `price` | Field holding the price in whole units. |
| `status_attr` | `status` | Field holding the status. |
| `market_attr` | `market` | Field holding the market. |
| `price_qualifier_attr` | `price_qualifier` | Field holding the price qualifier. |
| `price_period_attr` | `price_period` | Field holding the price period. |
| `latitude_attr` | `latitude` | Field holding the latitude. |
| `longitude_attr` | `longitude` | Field holding the longitude. |
| `location_precision_attr` | `location_precision` | Field holding the location precision (`exact` or `area`). |
| `address_line_attr` | `address_line` | Field holding the first address line. |
| `town_attr` | `town` | Field holding the town. |
| `postcode_attr` | `postcode` | Field holding the postcode. |
| `featured_attr` | `featured` | Field marking a featured entry. |
| `area_attr` | `area` | Field referencing the area entry. |
| `contact_attr` | `contact` | Field referencing the contact entry. |
| `enquiry_form` | `listing-enquiry` | Slug of the form whose submissions are enquiries. Each new submission is routed and recorded in the inbox. |
| `owner_email` | empty | Address that gets enquiries without a usable contact person, and the owner copies. Empty: such enquiries are stored in the inbox without mail. |
| `owner_copy` | on | Send the owner address a copy of each enquiry mailed to a contact person. |
| `visit_label` | `Viewing` | Word for an appointment in the inbox column, the confirm button and the mails. |
| `per_page` | `12` | Results per page of a search section that does not set its own (1 to 48). |
| `archived_statuses` | `sold,let` | Comma list. Shown only on a search section whose fixed status names them; left out of every other search section. |
| `hidden_statuses` | `withdrawn` | Comma list. Never shown by a search section. |
| `default_location_precision` | `area` | Used when an entry leaves its precision field empty. Area shows a circle, never the exact point. |
| `area_radius_m` | `500` | Radius of the area circle in metres (100 to 5000). |
| `tile_url` | OpenStreetMap tiles | Browser tile address with `{z}`, `{x}` and `{y}`. Empty turns the maps off. |
| `tile_attribution` | `© OpenStreetMap contributors` | Credit printed under every map. |
| `geocoder` | `nominatim` | Turns saved addresses into map points, only when an entry is saved. Busy sites: set a MapTiler or Geoapify key. `off` never looks up an address. |
| `geocoder_key` | empty | Key for MapTiler or Geoapify. Stored here and never shown again. |
| `site_host` | empty | Host named to the geocoder when entries carry no site address. |
| `office_address` | empty | Shown by a map section in point mode, geocoded within a few minutes of a change. |

A missing or invalid value falls back to the default of that key.

## Permissions

- `entities.read`: read published entries to index them. The plugin never writes an entry.
- `db`: keep the index in the plugin's own table.
- `settings`: read the owner's settings.
- `log`: write operational lines. They hold entry ids only, never names, prices or other content.
- `kv`: keep the reconcile position and the time of the last import, the calendar-link signing key and the cleanup state.
- `forms.read`: receive enquiry submissions and read their answers at view and export time. Nothing is copied into the plugin's table.
- `mail.send`: mail the contact person, the owner copy, the auto-reply and the confirmation.
- `http.fetch`: geocoding of saved addresses from the 5-minute cron only, to the three hosts in allowed_hosts.
- `site.scripts`: loads Leaflet and the map script on pages with a map and on entries only.

## Data kept

The table `lst_entries` has one row per published entry of a configured content type. It holds no personal data.

- `entity_id`: the entry's id (primary key).
- `schema_slug`: the content type.
- `status`, `market`: the values of the status and market fields.
- `price_minor`: the price in minor units (the price in whole units times 100), empty when the entry has none.
- `previous_price_minor`, `price_changed_at`: the price before the last change and when it changed. They change only when both the old and the new price are set and differ.
- `currency`: the currency setting at the time the row was written.
- `featured`, `area_id`, `contact_id`: the featured flag and the two references.
- `latitude`, `longitude`, `location_precision`: the place, when the entry has one.
- `published`: always true in this version, because only published entries are indexed.
- `facets`: the entry's small fields, for the filters of later versions. The body (`content`, `body`, `page_doc`, `page_sections`, `excerpt`) and any value over 256 bytes are left out.
- `name`: the entry's name, for the search box and the Inventory tab.
- `path`: the entry's public path, for the result links.
- `photo`: the first gallery image address, for the result cards.
- `listed_at`: when the entry was published (or first indexed), for Days listed.
- `version`: the entry's version when the row was written; an older write never replaces a newer one.
- `updated_at`: when the row was last written; the hourly check relies on it.

- `address_hash`: sha256 of the normalised address, the key of the geocode cache.

A row is kept while the entry is published. It is removed when the entry is unpublished or deleted, and by the hourly check when the entry is gone.

The table `lst_enquiries` has one row per enquiry. It holds no name, email, phone or message: those stay in the core submission and are read when needed.

- `id`: the row's number, used by the inbox routes.
- `submission_id`: the id of the core submission (unique), the link back to the answers.
- `form_slug`: the form the submission came from.
- `entity_id`: the entry the enquiry was sent from, empty when none.
- `contact_id`: the entry's contact person at the time, empty when none.
- `kind`: viewing, info or offer, or empty.
- `status`: new, contacted, booked or closed.
- `confirmed_at`: the confirmed appointment time, when there is one.
- `routed`: who the staff mail was addressed to (contact, owner or none).
- `staff_mail`, `reply_mail`, `confirm_mail`: the delivery outcome of each mail (sent, unavailable, rate_limited, failed or none).
- `sweep_pass`: the marker the cleanup uses to tell present submissions from gone ones.
- `created_at`, `updated_at`: when the row was written and last changed.

A row is deleted by the daily cleanup (around 04:00 UTC) once its core submission is gone, which follows the form's retention (365 days on the kit form). The cleanup reads at most 8000 submissions of a form per run and deletes nothing when it cannot read them all. The cleanup is the first step of the hourly `maintain` job: it prunes, then reconciles the index.

The table `lst_geocode` caches one answer per normalised address (hash, latitude, longitude, provider, time); empty coordinates are a cached miss. The table `lst_geocode_queue` holds the addresses waiting for the cron (subject, hash, address text, site host, attempts, next try); a row is removed when answered. The table `lst_map_pages` lists the entries whose page holds a map, so only those load the map script. The queue holds address text, so it is the one place a postal address is stored outside the entry; rows leave it within hours.

The plugin also keeps these kv keys while installed: `backfill_cursor` (the reconcile position and the time of the last complete check), `backfill_requested` (the time of the last import), `hmac` (the random key that signs calendar links), `enquiry_sweep` (when the cleanup last ran), `geocode_last` (time of the last geocoder request), `ua_host` (site host for the geocoder header), and `office_hash` and `office_point` (the office address and its point).

## Index updates

- When an entry is created, published or changed, its row is added, updated or removed at once. Entries of other content types are ignored.
- When an import finishes, the plugin only marks the index. The imported entries are picked up by the next hourly run.
- The hourly `maintain` job reconciles the index on every run: it lists the published entries of each configured content type, 200 at a time, and writes them. Rows it did not see in a complete listing are removed. A run has a time budget; when it is cut short it deletes nothing and the next run resumes where it stopped. The first run after install fills the index.

## Inventory

`GET /admin/inventory` and `GET /admin/inventory.csv` (owner and editor) back the tab; `GET /admin/status` (owner and editor) reports `{indexed, last_reconciled, pass_running, schema_slugs, currency}`. The tab and the CSV address use the filters `q`, `status` and `market`.

## Limits

- The enquiries inbox shows 50 rows a page; its CSV holds at most 10000 rows and 700 KiB. The inbox and the CSV read submissions 100 at a time.
- 200 entries a page when reading entries, 50 rows a page on the Inventory tab, at most 1000 pages.
- Search text up to 100 characters; status and market filters up to 64.
- At most 2 search sections are filled on one page, 48 entries a page, pages 1 to 1000, search text of 100 characters, 10 filters with 50 options each and 200 area options.
- The CSV holds at most 10000 rows and 700 KiB; a bigger result is refused with a message to narrow the filters.
- Prices are read as whole units with up to two decimals, from 0 to under 10^12; anything else is stored as empty.

## Contract

The names this plugin shares with later parts are fixed in [CONTRACT.md](CONTRACT.md).

## Build

From the repository root: `scripts/build-plugin.sh plugins/listings`.

## License

Apache-2.0. The files under `assets/leaflet/` are Leaflet 1.9.4 (BSD-2-Clause) and Leaflet.markercluster 1.5.3 (MIT), each with its licence file.

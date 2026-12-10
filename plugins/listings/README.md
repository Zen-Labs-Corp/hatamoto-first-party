# listings

Entries with a price, status and place: search with filters, a map, email alerts for saved searches and builder sources.

This release keeps an index of every published entry of the content types you choose, and gives the owner and editors an Inventory tab to look at it. Later versions add search, map, enquiries and alerts on top of the index. The names the parts agree on are fixed in [CONTRACT.md](CONTRACT.md).

## Use

1. Install the plugin from Admin > Settings > Plugins and grant the permissions it asks for.
2. In the plugin's **Settings** tab, name the content types to index (`schema_slugs`, default `listing`), the currency and, if your content type uses other field names than the defaults, the field behind each `*_attr` setting.
3. Open Plugins > Listings. The **Inventory** tab lists the entries in the index, newest first, 50 a page. Filter by name, status and market. Each row shows the status, the price (with the previous price when it changed), and the days since the entry was published. Enquiries, Viewings and Alert matches show "-" until a later version fills them. The **Enquiries** and **Alerts** tabs are not available yet.
4. **Export CSV** shows an address to copy: the page cannot download a file, so paste the address into a new browser tab. The file follows the filters on the page.
5. The index fills by itself: the first hourly run after install reads every published entry. The Inventory tab says so while it is empty.

**Roles.** The owner and the editors see the same page.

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
| `enquiry_form` | `listing-enquiry` | Slug of the form whose submissions are routed to the contact person. |
| `owner_email` | empty | Address that gets enquiries without a contact person, and the copies. Empty: such enquiries are stored without mail. |
| `owner_copy` | on | Send the owner address a copy of each enquiry mailed to a contact person. |
| `visit_label` | `Viewing` | Word for an appointment in the inbox and in mails. |

A missing or invalid value falls back to the default of that key.

## Permissions

- `entities.read`: read published entries to index them. The plugin never writes an entry.
- `db`: keep the index in the plugin's own table.
- `settings`: read the owner's settings.
- `log`: write operational lines. They hold entry ids only, never names, prices or other content.
- `kv`: keep the reconcile position and the time of the last import.
- `forms.read`: receive the enquiry form's submissions and read them back to show the enquirer in the inbox. Nothing is copied into the plugin's table.
- `mail.send`: mail the contact person, the owner copy, the enquirer's reply and the appointment confirmation.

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
- `listed_at`: when the entry was published (or first indexed), for Days listed.
- `version`: the entry's version when the row was written; an older write never replaces a newer one.
- `updated_at`: when the row was last written; the hourly check relies on it.

A row is kept while the entry is published. It is removed when the entry is unpublished or deleted, and by the hourly check when the entry is gone. The plugin also keeps two kv keys while installed: `backfill_cursor` (the reconcile position and the time of the last complete check) and `backfill_requested` (the time of the last import).

## Index updates

- When an entry is created, published or changed, its row is added, updated or removed at once. Entries of other content types are ignored.
- When an import finishes, the plugin only marks the index. The imported entries are picked up by the next hourly run.
- The hourly `maintain` job reconciles the index on every run: it lists the published entries of each configured content type, 200 at a time, and writes them. Rows it did not see in a complete listing are removed. A run has a time budget; when it is cut short it deletes nothing and the next run resumes where it stopped. The first run after install fills the index.

## Inventory

`GET /admin/inventory` and `GET /admin/inventory.csv` (owner and editor) back the tab; `GET /admin/status` (owner and editor) reports `{indexed, last_reconciled, pass_running, schema_slugs, currency}`. The tab and the CSV address use the filters `q`, `status` and `market`.

## Limits

- 200 entries a page when reading entries, 50 rows a page on the Inventory tab, at most 1000 pages.
- Search text up to 100 characters; status and market filters up to 64.
- The CSV holds at most 10000 rows and 700 KiB; a bigger result is refused with a message to narrow the filters.
- Prices are read as whole units with up to two decimals, from 0 to under 10^12; anything else is stored as empty.

## Contract

The names this plugin shares with later parts are fixed in [CONTRACT.md](CONTRACT.md).

## Build

From the repository root: `scripts/build-plugin.sh plugins/listings`.

## License

Apache-2.0.

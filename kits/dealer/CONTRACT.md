# Dealer contract

Canonical names for the dealer kit, its site type and the listings additions it needs. Append only once merged; never rename or renumber. Realty names (`plugins/listings/CONTRACT.md`) are reused unchanged. Dealer words live here, in kit schema titles, form labels, section props and the theme, never in `plugins/listings`. The one exception, confirmed by the owner on 2026-12-10: the kind ids `test_drive` and `part_exchange` and the `reply_` settings derived from them (`reply_test_drive`, `reply_part_exchange`) are the only dealer-flavoured neutral names. `check-contract.sh` A4 allows exactly these.

The Owner column names the part that ships each item: `listings` (merged, realty), `listings-facets`, `listings-forms-credit`, `dealer-kit`, `site-type-dealer`, `realty-theme-dealer`.

## 1. Content type

`kits/dealer/listing.schema.json` is the source: one kit `schemas[]` entry (slug `listing`, name "Used cars", title "Car", `url_pattern` `/used-cars/{slug}`, `x-schema-org-type` Car, required `status`). `dealer-kit` inlines it verbatim (it is a top-level file because core refuses a kit package that holds a directory, so `scripts/check-kit.sh` step 1 must allow `kits/dealer/{CONTRACT.md,listing.schema.json,forms.json,check-contract.sh}`); `site-type-dealer` copies `.schema.properties`. Groups use `x-hm-group`, order uses `x-hm-order`. No `sales_email`, `contact`, `market` or `price_period`.

| Name | Type | Title | schema.org | Owner | Notes |
|---|---|---|---|---|---|
| `status` | string | Status | none | dealer-kit | enum `available`, `reserved`, `sold`, default `available`; required |
| `price` | integer | Price | none | dealer-kit | whole units, minimum 0; no schema.org annotation (listings adds `offers`) |
| `price_note` | string | Price note | none | dealer-kit | at most 80 characters |
| `featured` | boolean | Featured | none | dealer-kit | default false |
| `arrived_on` | string | Arrived on | none | dealer-kit | date |
| `make` | string | Make | `brand` | dealer-kit | at most 40 characters |
| `model` | string | Model | `model` | dealer-kit |  |
| `variant` | string | Variant | none | dealer-kit |  |
| `year` | integer | Year | `vehicleModelDate` | dealer-kit | minimum 1900 |
| `registration` | string | Registration | none | dealer-kit | at most 10 characters |
| `show_registration` | boolean | Show registration | none | dealer-kit | default false; registration is never searched |
| `mileage` | object | Mileage | `mileageFromOdometer` | dealer-kit | object `{value, unit}`, `x-schema-org-type` QuantitativeValue; `value` integer minimum 0 (`value`), `unit` enum `SMI`, `KMT` default `SMI` (`unitCode`), SMI = miles, KMT = km |
| `fuel` | string | Fuel | `fuelType` | dealer-kit |  |
| `gearbox` | string | Gearbox | `vehicleTransmission` | dealer-kit |  |
| `body` | string | Body type | `bodyType` | dealer-kit |  |
| `colour` | string | Colour | `color` | dealer-kit |  |
| `doors` | integer | Doors | `numberOfDoors` | dealer-kit |  |
| `seats` | integer | Seats | `seatingCapacity` | dealer-kit |  |
| `engine_cc` | integer | Engine size (cc) | none | dealer-kit |  |
| `power_bhp` | integer | Power (bhp) | none | dealer-kit |  |
| `owners` | integer | Previous owners | `numberOfPreviousOwners` | dealer-kit |  |
| `mot_expiry` | string | MOT expiry | none | dealer-kit | date |
| `service_history` | string | Service history | none | dealer-kit | enum `full`, `part`, `none` |
| `previous_use` | string | Previous use | none | dealer-kit |  |
| `emissions_zone_ok` | boolean | Meets low emission zone rules | none | dealer-kit | boolean |
| `co2` | integer | CO2 (g/km) | `emissionsCO2` | dealer-kit |  |
| `tax_band` | string | Tax band | none | dealer-kit | at most 16 characters |
| `warranty_months` | integer | Warranty (months) | none | dealer-kit |  |
| `key_features` | array of string | Key features | none | dealer-kit | `x-hm-field: lines`, at most 12 (realty name `key_features`) |
| `description` | string | Description | `description` | dealer-kit | `x-hm-field: textarea` |
| `gallery` | array of string | Gallery | `image` | dealer-kit | `x-hm-field: image`, at most 40; first item is the card photo |
| `video_url` | string | Video URL | none | dealer-kit | uri |
| `vin` | string | VIN | none | dealer-kit | at most 17 characters; no schema.org annotation; never rendered |

## 2. Forms

`kits/dealer/forms.json` is the source: an array of kit `forms[]` entries. Every form stores submissions, keeps them 365 days, records no IP, sets no `notify_email` (a kit cannot set it; the form mails the site Notification email under Settings > General, which is empty on a fresh site) and has a `success_message`. Every field `name` equals its `id`. The consent field has id `consent`, type `consent`, is required and links to `/privacy`. Never a field: date of birth, income, licence number, a photo of a person or document.

| Name | Fields | Limits | Owner | Notes |
|---|---|---|---|---|
| `listing-enquiry` | `kind`, `name`, `email`, `phone`, `preferred_day`, `time_window`, `licence`, `message`, `consent` | none | dealer-kit | `kind` options `info` (Ask a question), `test_drive` (Book a test drive), default `info`; `preferred_day`, `time_window`, `licence` show only when `kind` is `test_drive`; routed by the `listing-` prefix (section 5) |
| `listing-finance` | `deposit`, `term`, `annual_mileage`, `part_ex`, `name`, `email`, `phone`, `consent` | `term` 24, 36, 48, 60 | dealer-kit | kind `finance` from the slug suffix |
| `listing-part-exchange` | `registration`, `mileage`, `condition`, `service_history`, `finance_owed`, `photo_1`, `photo_2`, `photo_3`, `photo_4`, `photo_5`, `photo_6`, `name`, `email`, `phone`, `consent` | 6 file fields x 4 MB = 24 MB of the 25 MB submission cap; jpg, jpeg, png, webp | dealer-kit | kind `part_exchange`; shared by `/sell-your-car` (rows without an entry) |
| `contact` | `name`, `email`, `phone`, `message`, `consent` | none | dealer-kit | realty field ids and types plus `consent` |

## 3. Search props

Props of the `listing_search` section.

| Name | Value | Owner | Notes |
|---|---|---|---|
| page `/used-cars` | `listing_search`, no `fixed` | listings | `sold` drops out through the setting `archived_statuses` |
| page `/recently-sold` | `listing_search` with `fixed` `{"status": ["sold"]}` | listings | |
| home search card | theme section `search_hero` | realty-theme-dealer | GET to `/used-cars` with the section 4 keys |
| prop `filters` `f1` | attr `make`, kind `select`, `options` `"auto"` | listings-facets | |
| prop `filters` `f2` | attr `model`, kind `select`, `options` `"auto"`, `depends_on` `"f1"` | listings-facets | |
| prop `filters` `f3` | attr `fuel`, kind `select`, `options` `"auto"` | listings-facets | |
| prop `filters` `f4` | attr `gearbox`, kind `select`, `options` `"auto"` | listings-facets | |
| prop `filters` `f5` | attr `mileage.value`, kind `max`, options 10000, 20000, 30000, 50000, 75000, 100000 | listings-facets | dotted attr and kind `max` |
| prop `filters` `f6` | attr `year`, kind `range`, `options` `"auto"` | listings-facets | `range` is realty's "at least the value" |
| prop `filters` `type` | attr `body`, kind `select`, `options` `"auto"` | listings-facets | |
| prop `filters` `min`, `max` | price bounds | listings | realty meaning |
| prop `sort` | `{options: ["newest", "price_asc", "price_desc", {id: "mileage_asc", attr: "mileage.value", dir: "asc", label: "Lowest mileage"}, {id: "year_desc", attr: "year", dir: "desc", label: "Newest year"}], default: "newest"}` | listings-facets | object items are new, plain ids keep working |
| prop `labels` | `available` {Available, positive}, `reserved` {Reserved, warning}, `sold` {Sold, muted} | listings | tones are realty's |
| prop `q_attrs` | `["make", "model", "variant", "fuel", "colour", "year"]` | listings-facets | registration is never searched; words are ANDed |
| prop `per_page` | 12 | listings | |
| prop `text` | `count` "{n} cars", `count_one` "1 car", `none` "No cars match", `q_label` "Search", `enquire` "Enquire" | listings | |
| prop `similar_path` | `/used-cars` | listings | |

## 4. Query keys

All 15 keys of `plugins/listings/CONTRACT.md` section 6, none renamed.

| Name | Dealer meaning | Owner | Notes |
|---|---|---|---|
| `q` | text search over make, model, variant, fuel, colour, year; every word must match | listings | through `q_attrs` |
| `min` | lower price bound | listings | |
| `max` | upper price bound | listings | |
| `area` | unused | listings | |
| `type` | body type | listings | |
| `sort` | sort id | listings | |
| `page` | page number | listings | |
| `f1` | make | listings | |
| `f2` | model | listings | depends on `f1` |
| `f3` | fuel | listings | |
| `f4` | gearbox | listings | |
| `f5` | maximum mileage | listings | |
| `f6` | minimum year | listings | |
| `view` | grid or list | listings | no map |
| `t` | alerts manage view | listings | only if the kit ships `listing_alerts`; unused otherwise |

## 5. Listings additions

Neutral names appended to `listings`. The Name column never holds a dealer word; the dealer use goes in Notes.

| Name | Value | Owner | Notes |
|---|---|---|---|
| `options` value `auto` | the distinct indexed values with counts; numbers give a minimum and a maximum | listings-facets | dealer `f1` to `f4`, `f6`, `type` |
| `depends_on` | a query key; the option list narrows to the entries matching that key | listings-facets | dealer `f2` on `f1` |
| filter kind `max` | at most the value | listings-facets | dealer `f5`; at least stays realty `range` |
| dotted `attr` | up to 3 segments of `[a-z0-9_]`, also in sort objects and card props | listings-facets | dealer `mileage.value` |
| sort object | `{id, attr, dir, label}`, `dir` is `asc` or `desc`; plain ids keep working | listings-facets | dealer `mileage_asc` and `year_desc` |
| prop `q_attrs` | list of attr names; default `address_line`, `town`, `postcode` | listings-facets | dealer `["make", "model", "variant", "fuel", "colour", "year"]` |
| routing prefix `listing-` | a form whose slug starts with `listing-` is an enquiry form; the setting `enquiry_form` keeps working | listings-forms-credit | dealer `listing-finance`, `listing-part-exchange` |
| submission `kind` | the submission field `kind`, else the slug suffix with `-` changed to `_` | listings-forms-credit | every submitted field of a `listing-` form is mailed |
| setting `reply_<kind>` | confirmation mail text per kind | listings-forms-credit | `reply_info`, `reply_test_drive`, `reply_finance`, `reply_part_exchange` |
| `payment_estimate` prop `disclosure` | value `full` | listings-forms-credit | `/finance` page |
| `payment_estimate` prop `price` | a whole-unit price, for use without an entry | listings-forms-credit | `/finance` page |
| `payment_estimate` in `render_page.sections` | the entry section also usable as a page block | listings-forms-credit | `/finance` page |
| setting `credit_apr` | representative APR | listings-forms-credit | the credit maths is APR driven; no `credit_rate` |
| setting `credit_fees` | fees added to the amount | listings-forms-credit | |
| setting `credit_final_payment_percent` | optional final payment, percent of the price | listings-forms-credit | |
| setting `credit_terms` | list of terms in months; default `24,36,48,60` | listings-forms-credit | |
| setting `credit_min_deposit_percent` | minimum deposit, percent of the price; default 10 | listings-forms-credit | |
| setting `credit_statement` | the regulatory statement text | listings-forms-credit | |
| setting `credit_frn` | the firm reference number | listings-forms-credit | |
| func `credit_statement` | call `plugin_listings_credit_statement`; the statement and the reference number, empty when unset | listings-forms-credit | |

## 6. Enquiry kinds

| Name | Label | Owner | Notes |
|---|---|---|---|
| `info` | Ask a question | listings | realty kind; never `question` |
| `test_drive` | Book a test drive | listings-forms-credit | appended kind, motor |
| `finance` | Finance enquiry | listings-forms-credit | appended kind, motor |
| `part_exchange` | Part exchange | listings-forms-credit | appended kind, motor |
| `new` | New | listings | enquiry status |
| `contacted` | Contacted | listings | enquiry status |
| `booked` | Appointment booked | listings | enquiry status; the admin label is already merged |
| `closed` | Closed | listings | enquiry status |
| setting `visit_label` | default `Viewing` | listings | unchanged; confirmation mails for kinds other than `viewing` say "appointment" |
| setting `owner_email` | blank means the site owner | listings | there is no `contact` attr, so every lead goes to one sales inbox |

## 7. Theme names

| Name | Value | Owner | Notes |
|---|---|---|---|
| theme | `hinata` | listings | existing theme |
| layout `single-listing` | the entry page | listings | existing |
| layout `archive-listing` | the archive page | listings | existing |
| partial `listing-card` | the result card | listings | existing |
| partial `listing-facts` | the key facts, with a vehicle variant inside | realty-theme-dealer | existing name |
| partial `listing-price` | the price block | listings | existing |
| partial `listing-enquiry` | the enquiry block | listings | existing |
| partial `listing-spec-table` | the full specification table | realty-theme-dealer | appended |
| partial `listing-contact-bar` | a call and enquire bar | realty-theme-dealer | appended |
| theme setting `listing_variant` | value `vehicle`, chosen automatically when `make` and `mileage` exist | realty-theme-dealer | |
| section `search_hero` | the home search card | realty-theme-dealer | |
| dispatched section `payment_estimate` | content `{entry: id}` | realty-theme-dealer | the car page |
| dispatched form section | one core form section per form | realty-theme-dealer | the car page |
| builder source `ext.listings.latest` | home "Just arrived" | listings | |
| builder source `ext.listings.similar` | param `type_attr` is `body` | listings | the car page |
| builder source `ext.listings.archived` | recently sold | listings | |
| undefined sections | the theme never defines `section-listing_search` or `section-payment_estimate` | realty-theme-dealer | the plugin owns them |

## 8. Status values

| Name | Label | Tone | JSON-LD | Owner |
|---|---|---|---|---|
| `available` | Available | positive | `InStock` | listings |
| `reserved` | Reserved | warning | `LimitedAvailability` | listings-forms-credit |
| `sold` | Sold | muted | `SoldOut` | listings |
| JSON-LD enrich | adds `offers` to a document with a specific root type such as `Car`, without changing `@type` | none | none | listings-forms-credit |

`reserved` maps to `LimitedAvailability` for any non-archived, non-available status. `sold` is in the setting `archived_statuses`.

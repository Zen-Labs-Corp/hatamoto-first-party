# event-calendar 0.9 contract

Names fixed for event-calendar 0.9.0. Every name here is neutral: any venue, conference or trip organiser uses it. Later releases may append; never rename. The 0.8 data and settings are unchanged; every new field is optional and every new setting has a default that keeps the 0.8 output byte for byte.

## 1. calendar-event fields (`schemas/calendar-event.json`)

| Name | Type | Notes |
|---|---|---|
| `ticket_availability` | string enum `on_sale`, `few_left`, `sold_out`, `not_yet`, `free`; empty = no chip | `x-hm-group` Price and tickets |
| `on_sale_at` | string, same format as `start_at` | shown with `not_yet`; `x-hm-group` Price and tickets |
| `lineup` | array of strings, at most 20 | billing order, the first is the main act; `x-hm-group` People |
| `previous_start_at` | string, same format as `start_at` | only with status `rescheduled`; `x-hm-group` Time |
| `event_status` | enum gains `rescheduled` (`scheduled`, `cancelled`, `postponed`, `rescheduled`) | |
| `source_kind` | enum gains `bandsintown` | set by the import |

## 2. Settings (`plugin.json` `settings_schema`)

| Name | Type | Notes |
|---|---|---|
| `event_type` | enum `Event`, `MusicEvent`, `TheaterEvent`, `ComedyEvent`, `DanceEvent`, `Festival`, `LiteraryEvent`, `ScreeningEvent`, `SportsEvent`, `BusinessEvent`, `EducationEvent`, `SocialEvent`, `ExhibitionEvent`, `ChildrensEvent`, `FoodEvent`, default `Event` | a typed event from an imported feed keeps its own type |
| `performer_name` | string | empty = site name |
| `performer_type` | enum `PerformingGroup`, `MusicGroup`, `Person`, `Organization`, default `PerformingGroup` | |
| `bandsintown_key` | string, `writeOnly` (sealed) | same pattern as `eventbrite_token` |
| `import_sources[].kind` | enum gains `bandsintown` | |
| `import_sources[].account_name` | string, title "Profile name (bandsintown kind)" | new item property |

## 3. Item and card attrs

| Name | Value |
|---|---|
| `ticket_availability` | the stored value |
| `availability_label` | "On sale", "Few left", "Sold out", "On sale Fri 15 Jan, 10:00 am" (`not_yet` with an `on_sale_at` still ahead, formatted like the event's `when` in the site date format; "Not on sale yet" without; a lapsed `on_sale_at` reads "On sale"), "Free" |
| `on_sale_at` | as stored |
| `lineup` | joined with " · " |
| `previous_when` | the formatted previous start, only with `rescheduled` |
| `status` | label gains "Rescheduled" |

A sold-out item keeps its row and drops `ticket_url` from the row's button attr only; `ticket_url` stays in JSON-LD.

## 4. Chip markup

Text is always shown; the chip never relies on colour alone. Classes follow the existing prefix `hm-ec-`: `hm-ec-chip` plus `hm-ec-chip--<value>` where `<value>` is a `ticket_availability` value with `_` as `-` (`on-sale`, `few-left`, `sold-out`, `not-yet`, `free`), and `hm-ec-chip--rescheduled` for the status. Rendered in `partials/event_details.html`, whose label and chip class come from the template funcs `ticketlabel` and `ticketstate` so they match the card (beside `hm-ec-status`, which also shows "Rescheduled", plus "from <previous date>" from the func `previouswhen`) and on the event-card badge (`badge` stays). Themes style them.

## 5. JSON-LD

| Output | Source |
|---|---|
| `@type` | setting `event_type` (an imported specific type wins) |
| `performer` | `{ "@type": performer_type, "name": performer_name or site name }`; a lineup prints one performer per entry, each with `performer_type`; without a lineup, one performer |
| `offers.availability` | `https://schema.org/InStock` (`on_sale`, `free`), `LimitedAvailability` (`few_left`), `SoldOut` (`sold_out`), `PreOrder` (`not_yet`) |
| `offers.validFrom` | `on_sale_at` |
| `eventStatus` | `https://schema.org/EventRescheduled` for `rescheduled` |
| `previousStartDate` | `previous_start_at` |

## 6. Import mapping

Kind `bandsintown`: one request per profile per run, scheduled and cached (low volume), the profile owner's own upcoming events only. Answer fields map to: datetime -> `start_at`, venue name -> `venue_name`, street address, postal code, region and country joined with ", " -> `venue_address`, city -> `venue_city`, lineup -> `lineup`, offers type Tickets -> `ticket_url`, offers status -> `ticket_availability` (`available` -> `on_sale`, `sold out` -> `sold_out`; an `on_sale_datetime` still ahead makes it `not_yet`), on_sale_datetime -> `on_sale_at`, id -> the import key `bandsintown:<id>`. The profile name is the source's `account_name`; the key is the sealed setting `bandsintown_key`, sent only in the request address and removed from every returned link; the Imports tab reuses a stored count younger than 12 hours. Fixture: `testdata/bandsintown/upcoming.json` and `upcoming-later.json`, recorded from an invented performer and venues; the first real profile owner proves the live import with their own key.

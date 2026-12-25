# Changelog

## 0.9.1

Cancelled events no longer offer tickets or calendar links, and the iCal feed is faster and can be revalidated.

- A cancelled event shows no "Get tickets" link, no ticket chip and no "Add to calendar" links on its page (Event details partial). The event card and list items of a cancelled event lose `ticket_url` and the calendar link attributes, and `plugin_event_calendar_addlink` returns an empty string for it. The event stays in lists and feeds, marked as cancelled (`STATUS:CANCELLED`).
- `/events.ics` reads event and venue details in a few list calls instead of one read per event, keeps the built feed for up to 5 minutes (dropped as soon as an event is saved, deleted or imported, or the settings change), and answers with an `ETag` and `Last-Modified`. A request with a matching `If-None-Match` (or `If-Modified-Since`) gets `304 Not Modified`.
- Upgrading: no data change, no migration and no new permission. The plugin now asks to receive the request headers `If-None-Match` and `If-Modified-Since`, so the update asks the owner to confirm, and an approval of automatic updates must be given again. `Last-Modified` reaches clients once the host forwards it; until then revalidation uses the `ETag`.

## 0.9.0

Ticket status, on-sale time, lineup and reschedules on events, richer structured data, and a Bandsintown import.

- New optional event fields: `ticket_availability` (`on_sale`, `few_left`, `sold_out`, `not_yet`, `free`), `on_sale_at`, `lineup` (acts in billing order) and `previous_start_at`. The status gains `rescheduled`. No data change, no migration and no new permission: events without the new fields look and read exactly as before.
- New settings: `event_type` (the schema.org type event pages print, default `Event`), `performer_name`, `performer_type` and `bandsintown_key` (sealed).
- List items and the event card carry the attributes `ticket_availability`, `availability_label`, `on_sale_at`, `lineup` and `previous_when`; the card status reads "Rescheduled". A sold-out event keeps its row but loses the `ticket_url` attribute, so themes show no ticket button. "Not on sale yet" with an on-sale time reads "On sale <day, time>" and becomes "On sale" by itself once that time has passed.
- The Event details card and partial show a ticket chip (`hm-ec-chip`, `hm-ec-chip--<value>` in the partial), a Lineup row and "Rescheduled from <date>". The label is always text.
- Structured data: `@type` follows `event_type` (a specific type the page already carries wins), `performer` (the lineup, else the performer name, else the site title), `offers.availability`, `offers.validFrom`, `price` 0 for free events, `eventStatus` EventRescheduled and `previousStartDate`.
- New source kind `bandsintown` with a profile name (`account_name`): upcoming events with venue, lineup, ticket link, ticket status and on-sale time, one request per source per run, the Imports tab reusing a count younger than 12 hours. The allowed host `rest.bandsintown.com` is added, so the owner confirms hosts after the update; the automatic update rule now also names `ticket_availability` and `on_sale_at` and must be allowed again.

- Upgrading: sites that installed an earlier version keep the stored choices of `event_status` and `source_kind`, because an update only adds new fields and never edits existing ones. Add the choice `rescheduled` to Status and `bandsintown` to Source kind on the Calendar event content type, or the Rescheduled status and the Bandsintown import are refused on those sites. New installs have both.

Earlier versions: see Upgrading in README.md.

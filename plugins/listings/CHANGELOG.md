# Changelog

## 0.3.0

- Adds the search section `listing_search`: filters set in the section props, a text search on the address fields, sorting, a grid or list view, paging, a result count and links that widen a search with no result.
- Archive pages: a section that fixes the status to archived statuses shows a link to similar entries instead of the enquiry link.
- Shows a reduced badge only when the previous price is higher than the price.
- Adds the settings `per_page`, `archived_statuses` and `hidden_statuses`.
- The index keeps each entry's path and first gallery image; existing entries are filled by the next hourly run.
- Needs a host with SDK 0.33 (`sdk` `^0.33`) and the core feature `plugin.page-sections`.

## 0.2.0

- Routes each enquiry to the entry's contact person, or to the owner address when there is none, and mails the owner a copy.
- Sends the sender an auto-reply for enquiries from an entry card.
- Adds the Enquiries inbox with the statuses New, Contacted, Appointment booked and Closed.
- Adds Confirm: a time, a confirmation mail and a signed calendar link.
- Adds the owner-only CSV export of enquiries.
- Shows the enquiry and viewing counts of each entry on the Inventory tab.
- Adds a daily cleanup of enquiry rows whose submission is gone.

## 0.1.0

- Keeps an index of every published entry of the configured content types, with the price history rule (previous price and change time).
- Updates the index from the entry hooks: created, published, changed and deleted.
- Marks the index when an import finishes and picks the entries up on the next hourly run.
- Reconciles the index every hour within a time budget, resumes where a cut-off run stopped and removes rows only after a complete listing.
- Adds the Inventory tab with search, status and market filters, paging and a CSV address to copy.
- Adds the `GET /admin/status`, `GET /admin/inventory` and `GET /admin/inventory.csv` routes for owner and editor.

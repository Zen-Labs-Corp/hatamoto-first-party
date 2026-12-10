# Changelog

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

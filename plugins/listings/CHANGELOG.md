# Changelog

## 0.1.0

- Keeps an index of every published entry of the configured content types, with the price history rule (previous price and change time).
- Updates the index from the entry hooks: created, published, changed and deleted.
- Marks the index when an import finishes and picks the entries up on the next hourly run.
- Reconciles the index every hour within a time budget, resumes where a cut-off run stopped and removes rows only after a complete listing.
- Adds the Inventory tab with search, status and market filters, paging and a CSV address to copy.
- Adds the `GET /admin/status`, `GET /admin/inventory` and `GET /admin/inventory.csv` routes for owner and editor.

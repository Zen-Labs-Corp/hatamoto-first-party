# ratings

Star ratings for posts and pages: visitors rate from 1 to 5 with a plain form, the average shows on the page, and you see totals per page in the admin. No JavaScript is involved. It does what plugins such as kk Star Ratings and WP ULike do on WordPress.

## Use

1. Install the plugin from Admin > Settings > Plugins and grant the permissions it asks for.
2. Open its **Settings** tab:
   - **Entity types** (`schemas`): the entity types that can be rated. The default is `post`.
   - **Allow changing a vote** (`allow_change`): when on, a visitor with a voter cookie can change their vote. When off, the second vote is ignored.
   - **Add ratings to search results data** (`min_count`): entries of an enabled type with at least this many votes (default 3) get a schema.org `AggregateRating` (average, count, 1 to 5) in the page's structured data. A value another plugin already set is kept. Search engines show review stars only for some types, such as products, recipes, courses, software and events, and the rating must also be visible on the page. Ratings of your own business are not shown.
3. In the theme template of those pages add `{{ template "plugin/ratings/form" . }}`. Call it with `.`: the partial reads `.EntityID`, `.SchemaSlug` and `.Path` of the page. It shows five submit buttons (1 to 5 stars) and, below them, the average and the number of ratings. It renders nothing without an entity (for example on a listing) or for an entity type that is not enabled.
4. Admin > Plugins > Star ratings lists the rated pages with the average, the number of ratings and how many were verified, and how many votes each star count got (5 down to 1), most rated first. The table shows at most the 200 most rated pages.

5. Verified buyers: when the cart plugin sends review request emails (cart setting `review_requests` set to `opt_in`) and the cart to ratings link is on in the Events tab, each product link in the mail (`/products/<slug>?rate=...`) carries a single-use token. The vote route reads the token from the `rate` parameter of the page the form was posted from (the browser's `Referer`; nothing is stored from it but the token's hash), and a vote with a valid, unused, unexpired token for that product is marked verified. Any other vote counts as before. For this to work on product pages, add the product type (`product`) under Entity types and put the form partial from step 3 in the product template. Otherwise nothing happens. The ichi-go-ichi-e theme places the form on product pages from version 0.3.1. The default entity type stays `post`: settings defaults are read live, so a new default would switch ratings on for products on every site that never saved the setting. With verified votes the summary reads `4.6 out of 5 (31 ratings, 18 verified buyers)`, and the admin table has a Verified column.

The summary text, for example `4.3 out of 5 (27 ratings)`, can also be placed alone with `{{ plugin_ratings_summary .EntityID }}`. It is empty while there are no ratings.

## Permissions

- `db`: store the votes per entity and voter, and read averages and distributions, in the plugin's own schema.
- `settings`: read `schemas`, `allow_change` and `min_count`. Templates cannot read settings, so the plugin answers `plugin_ratings_enabled` for the partial.
- Cookie `voter` (browser name `hmp_ratings_voter`): remembers which visitor voted, so one visitor gives one vote.
- Request header `sec-fetch-site`: a vote whose browser says it came from another site is ignored.
- Request header `referer` (sent to every plugin route by core): only its `rate` query parameter is read, and only when it is a well-formed review token. A browser or theme that sends no `Referer` casts the vote as unverified.

The plugin also receives the event `cart.review_requested` (declared as `subscribes`; an event, not a permission) and sends no event itself.

The plugin makes no outbound requests, adds no script to your site and does not read your entities.

## Data kept

- One row per entity and voter: the entity id, the voter key, the stars (1 to 5) and the created and updated times.
- A verified flag on each vote.
- The first page path posted for each entity, for the admin table.
- Per review link, only the hex sha-256 of its token, the product id and the expiry. It is deleted when used, when the product is deleted, or after its expiry.
- Per received review request event, its key (an id based on the order number) until the same expiry, to ignore repeats.

No email, name or order details are kept.

The voter key is a random 128-bit value kept in the `hmp_ratings_voter` cookie (HttpOnly, one year from the first vote, not renewed). It is never derived from an IP address or a header, and no IP address, header or User-Agent is stored. The rows of an entity are deleted when the entity is deleted. Uninstalling the plugin drops its schema.

## Build

From the repository root: `scripts/build-plugin.sh plugins/ratings`.

## Limits

- Needs Hatamoto with SDK 0.35 (plugin events). Older cores refuse a plugin that asks for SDK `^0.35`.
- A review token is single use per product. A voter's existing vote is marked verified when they later vote with a token (the stars stay unless **Allow changing a vote** is on).
- A vote cast before the review request event reaches ratings is stored as unverified and its token stays unused. Cart publishes the event from its 5 minute cron and delivery is asynchronous with retries, so a buyer who votes in the first minutes after the mail arrives can be missed. The same happens when the cart to ratings link is off in the Events tab, or ratings was disabled when the mail was sent. Such a vote becomes verified only if the buyer votes again from the link while the token is still valid.
- Expired tokens and event keys are removed when the next review request event arrives.
- The average reaches cached pages within the page cache TTL (`HATAMOTO_PAGE_CACHE_TTL`, default 5 minutes), or earlier when a settings save or an entity change clears the cache. A vote does not clear it.
- The plugin cannot check that an entity id exists (it has no `entities.read`). A forged id adds rows that stay until you clean them by hand or uninstall.
- The entity type and the page path come from the form and can be forged. They are display data only: the admin page shows the path as plain text.
- A client that sends no cookie can add votes. Core rate limits public routes per client; the plugin stores no IP address, by design.
- A cross-site post is ignored only when the browser sends `sec-fetch-site: cross-site`.
- The admin table lists at most 200 pages, the most rated first; further rated pages are stored but not shown.
- The voter cookie expires one year after the first vote and is not renewed. After that the browser counts as a new visitor and can vote again.
- A second vote is ignored unless **Allow changing a vote** is on.
- Whole stars only: no half stars and no review text.
- The structured data follows the average within the page cache TTL, like the average on the page.

## License

Apache-2.0.

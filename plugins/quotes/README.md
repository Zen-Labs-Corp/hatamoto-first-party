# quotes

Quote requests from your forms, online quotes customers accept and pay a deposit on, follow-ups, a postcode coverage check and review requests.

This version turns the answers of the forms you watch into requests in an inbox for the owner and editors, and lets you write a quote on a request, send it to the customer by email with a private link, and look at a print view of it. This version adds the customer page at `/quote` (it works without JavaScript): the customer opens the private link, ticks optional lines, accepts with a typed name, declines or asks for a change. A deposit is paid on Stripe Checkout and confirmed by a signed Stripe webhook, and an hourly job sends follow-ups and expires quotes nobody answered. This version adds the postcode coverage check and `areaServed` on service area pages. This version adds the review request after Mark done, with an opt-out link, a customer CSV you download from the Customers tab, a link from a request to its form answer with the photos, and a daily purge of old data.

## Use

1. Install the plugin from Admin > Settings > Plugins.
2. Grant the permissions it asks for.
3. The forms `quote-request`, `callback` and `enquiry` are watched by default. Upgrade note (0.5.2): `enquiry` is a new default entry, so a site whose form list was never saved now treats a form with the slug `enquiry` as a quote request (inbox entry and owner notice). If you have a general contact form with that slug, set `request_forms` explicitly without it. Saved lists are not changed. Every answer of a watched form that is not spam becomes one request. A repeated delivery of the same answer changes nothing, and a form you do not watch leaves nothing behind.
4. Open **Quotes** in the admin: the Inbox lists requests by status, a request shows what the customer sent, and Customers lists everyone who asked.
5. Move a request along its statuses: new to quoted to accepted to done. A new or quoted request can be marked lost. An accepted request can be marked lost only by the owner, with a reason (a refund happens outside the plugin). Any other move is refused with a short message.
6. The owner can download the customers as a CSV from the Customers tab (name, email, phone, postcode, address, requests, quotes accepted, last activity, opted out). On a host without downloads the tab shows the file address to copy into a new tab.
7. Start a quote: open a request and press **Start a quote**. Add lines (description, quantity, unit, price), mark a line optional if the customer may tick it, set a valid-until date and, if this quote differs from Settings, the deposit. Press **Save quote**; the totals shown are always the server's.
8. Send a quote: press **Send quote** and confirm. The customer needs an email address on the request (add it under the request details) and the site needs a page at `/quote`. The send freezes the quote as a numbered version that never changes, moves the request to quoted and emails the customer a private link.
9. Change a sent quote: edit the lines and send again. That makes the next version; earlier versions stay as they were sent. Every send makes a new link and the link of the previous email stops working.
10. If the email did not go out, the version is still saved as sent: press **Send again** to email the latest version with a new link, without a new version.
11. Print view: `GET /admin/quotes/{id}/print` (add `?version=2` for an older version) is a page set for A4. The admin page runs in a frame that cannot open tabs or print, so the Preview and Print buttons show an on-page preview; printing on paper needs a way to open that route in its own tab from the admin (a follow-up in the host).
12. The customer page: add a page at `/quote` with a content block whose anchor is `quotes`. The customer sees the quote, can tick or untick optional lines and press **Update total**, then **Accept this quote**. To accept they type their name and tick that they have read the quote terms; the cancellation notice and, when `early_start_request` is on, the early start tick are shown on that step. Every amount is worked out again on the server from the version that was sent. A customer can also ask for a change (you get an email and the quote stays open) or decline with a reason. A link to an older version shows that version without a form and points to the current one.
13. Deposits: with the deposit rule `none` (or a deposit of 0) accepting moves the request to accepted at once and Stripe is not used. Otherwise set `stripe_secret_key` and `stripe_webhook_secret`, and in Stripe add a webhook endpoint for `https://<your site>/p/quotes/stripe/webhook` with the events `checkout.session.completed`, `checkout.session.async_payment_succeeded`, `checkout.session.async_payment_failed` and `checkout.session.expired`. (The two async events matter for delayed methods such as Bacs or SEPA Direct Debit.) Try it in Stripe test mode first. If the signing secret is wrong every webhook is refused (the log says so) and no payment is recorded; before the plugin opens a second Checkout session it asks Stripe whether the last one was completed and, if so, does not open another. The customer is sent to Stripe's secure page and the request becomes accepted only when the signed webhook arrives; the page says so while it waits. Without both keys the customer sees that payment could not be started.
14. Follow-ups and expiry run every hour: a quote nobody answered gets a reminder on each of the `follow_up_days` after it was sent, and once the valid-until day has ended in the site's time zone the request is marked lost as expired and the customer is told. Answering, accepting or declining stops the reminders. A quote the customer has accepted (even when the deposit is not paid yet) is never expired by the job, and neither is one with a payment session still open; the owner decides those.
15. Have a lawyer check the cancellation notice and the early start text before you use them.
16. Customer print copy: the accepted quote page has a "Print or save this quote" link to `GET /p/quotes/q/print?t=<token>`, the same A4 page with the extras the customer ticked. The private link is the only access control; a quote that is not accepted answers 404.

17. Coverage check: add a page at `/coverage` with a content block whose anchor is `quotes`, and publish `service-area` entries with their postcode prefixes and towns. A visitor types a postcode in the `quotes_coverage` section (on that page or any other) and gets a yes with the area's towns, its reply time and links to `/get-a-quote` and `/appointments`, or a no that links to `no_match_url`. Matching ignores case, spaces and dashes; the longest prefix wins (KF3 before KF); a prefix ending in a digit never matches into a longer number (KF1 does not match KF10), and when the postcode has a space only the part before it is compared; draft areas never match. Works without JavaScript.
18. Area pages: each `service-area` page's structured data gets `areaServed` (its towns) and `provider` (the site organisation). Pick the business type and the site-wide areas in Settings > Business; the plugin does not change them.
19. Review request: when you mark a job done, the hourly job emails the customer once with your `review_link` (for example `https://g.page/r/...`), if `review_request` is on, the customer has an email and has not opted out. It is sent within an hour of Mark done, only for jobs marked done in the last 7 days, once per job, and the text is the same for every job. A mail the site refuses because mail is not set up or the hourly limit is reached is retried by the next run; other failures are not retried.
20. Opt-out: the review mail has a link to `/p/quotes/optout?t=...` and, on an https site, an unsubscribe button in the mail client. Using either stops review, follow-up and expiry mails to that customer; the quote mail and your own notices are not affected.
21. Open photos in Forms: a request with photos has an **Open photos in Forms** button that opens the form answer. It needs a host with admin links; otherwise the request shows "Photos: N (Forms > form)".
22. Purge: every day the plugin deletes open and lost requests older than `retention_open_months` and accepted or done ones older than `retention_accepted_years`, counted from the last change of the request, with their quotes and, in the same run, customers left without a request, except customers who opted out: their row stays so the opt-out is kept. Six years is an example such as tax and warranty periods; set your own. Form answers and photos keep the `retention_days` of their form.

Dates (optional). Everything below stays off until you set `resource_type`, so a site that only quotes jobs works as before.

23. Turn it on: create a content type for what people book (for example spaces, rooms or vans), publish an entry for each one, and put its slug in `resource_type`. Each entry can have a number attribute for its capacity (`resource_capacity_field`) and a true or false attribute that marks it as taking every other resource with it (`resource_exclusive_field`). To make the business structured data say it hosts events, pick "Event venue" as the business type in Settings > Business.
24. Public pages: place the `quotes_date_check`, `quotes_calendar_month` and `quotes_price_grid` blocks on any page, or visit `/dates`, which shows a date check and a calendar by itself. They work without JavaScript, show free and held dates (or only free ones with `show_held`), and never show a customer's name or request.
25. Prices: the **Prices** tab holds seasons and, for each resource, a price per day group (the weekday groups in `day_groups`), plus special dates that close a day, set a price or use another day group. The date check, the calendar, the price grid and the **Add hire line** button in the quote editor all read the same prices.
26. Holds: in the **Calendar** tab pick a day and a request to hold the date until the end of the day `hold_days` after today. With `hold_on_send`, sending a quote offers to hold its date. A hold can be extended, released or turned into a close; a closed day can be reopened. When a hold ends (`hold_expiry`), the date is released and offered to the next request in the queue, or kept with a warning to you. The customer and you get a reminder `hold_reminder_days` before.
27. Payment: a deposit paid through Stripe books the held date, in the same step that records the payment. The Checkout link lasts as long as the hold, up to 24 hours. If the date was taken meanwhile, the payment is still recorded, you get an email, and the Calendar tab offers a refund (owner only).
28. Calendar feed: the Calendar tab makes a private calendar link per resource or for all of them, for your own calendar app. It shows customer names, so keep it to yourself; **New link** replaces it and the old one stops working.
29. Templates: the **Templates** tab keeps reusable proposals. A template has lines that are fixed, per unit (quantity from the enquiry's units, never below a minimum) or priced on the date (from the Prices tab), optional lines, and a minimum spend, which can differ per day group. **From package** starts a template from a published `package` entry (its price per unit and minimum units); later changes to the package do not change the template.
30. Proposal from a template: on a request, **Proposal from a template** makes the quote if needed and fills it with the template's lines, worked out from the request's units and date. They are ordinary lines you can edit. When the lines come to less than the minimum spend, a "Minimum spend top-up" line makes up the difference, and it stays correct as you edit and save: the line is recomputed on every save, so deleting it, making it optional or adding a discount does not remove it. Only applying a template without a minimum removes it. Applying a template replaces the lines of a draft, so you are asked to confirm first.
31. Dates asked: an `enquiry` form (a default entry in `request_forms`) can carry a date, units, space and budget; the inbox and the request show them. **Hold this date** (shown when dates are on and the space is known) holds the date from the request. When two or more open requests ask for the same date, each shows "N enquiries for this date".

Each form field is matched to a part of the request by its id (see Settings). Fields without a match are kept as plain "Label: value" text and shown on the request.

## Settings

- `request_forms`: the watched forms. Each entry has the form slug and a map from a part of the request (name, email, phone, postcode, service, message, urgency, consent, photos, and date, units, resource, budget) to the id of the form field that holds it; photos is a list of field ids. The default has an `enquiry` entry that maps those ids to the roles of the same name. A date is `YYYY-MM-DD` and units a whole number; an answer that does not parse stays with the unmapped answers. No new setting key was added. Fields that are not mapped are kept as label and value text, up to 4 KiB per request.
- `notify_email`: where owner notices go. Empty turns them off.
- `retention_open_months`: how long open and lost requests are kept, 12 by default. The daily purge deletes them after this time, counted from their last change.
- `retention_accepted_years`: how long accepted requests are kept, 6 by default. The daily purge deletes them (with their quotes) after this time, counted from their last change.
- `currency`: the ISO 4217 code of the amounts on a quote, `EUR` by default.
- `tax_rate_bp`: the tax rate in basis points, 2000 is 20%, 0 by default (no tax).
- `prices_include_tax`: when on, line prices already contain the tax. Off by default.
- `deposit_rule`: `none`, `fixed` or `percent` (default), the deposit a quote asks for unless the quote overrides it.
- `deposit_percent`: the share of the total for a percent deposit, 20 by default, 100 asks for the full amount.
- `deposit_fixed_minor`: the amount of a fixed deposit in minor units (cents or pence), 0 by default.
- `valid_days`: how many days a quote stays valid when no valid-until date is set, 30 by default.
- `quote_prefix`: put before the quote number, `Q-` by default (Q-1001). It is fixed when a quote is created.
- `quote_terms`: terms copied onto every quote when it is sent, up to 4000 characters.
- `cancellation_notice`: a short notice copied onto every quote when it is sent, up to 1000 characters. Empty hides it.
- `follow_up_days`: the days after sending a quote when a reminder goes to a customer who has not answered, `[3, 7]` by default, at most five days from 1 to 60. An empty list sends none.
- `early_start_request`: when on, the accept form offers a tick to start the work within the cancellation period. Off by default.
- `no_match_url`: where the "no" answer of the coverage check links ("Ask us to call you back"), `/contact` by default. Only a path on this site is used; anything else falls back to `/contact`.
- `review_request`: whether to email the customer once after a request is marked done, on by default. Every finished job gets the same email.
- `review_link`: the address of your review page; empty means no review email.
- `early_start_text`: the words next to that tick, up to 300 characters, stored with each acceptance as shown. Have a lawyer check this text before you turn the tick on.
- `resource_type`: the slug of the content type whose entries can be booked by date. Empty (the default) turns every dated-resource feature off and the plugin works as before.
- `resource_capacity_field`: the number attribute of a resource that holds its capacity, `seated` by default.
- `resource_exclusive_field`: the true or false attribute that marks a resource as taking every other resource on a date, `exclusive` by default.
- `covers`: a map from a resource slug to the slugs it also takes on a date, empty by default. It overrides the exclusive attribute for that resource.
- `day_groups`: weekday groups that share a price, by default Mon to Wed, Thu and Sun, Friday and Saturday. A weekday is in one group.
- `hold_days`: how long a hold lasts, 7 by default (1 to 90).
- `hold_reminder_days`: how many days before a hold ends the customer and the owner are reminded, 2 by default; 0 sends none.
- `hold_expiry`: `release` (default) frees the date when a hold ends; `warn` keeps it and tells the owner.
- `queue`: when on (default), a released date is held for the next request in line.
- `show_held`: `held` (default) shows a held date as held on the public pages; `free` shows it as free.
- `show_prices`: show the price of a free date on the public pages, on by default.
- `date_window_months`: how far ahead dates can be held and shown, 36 by default.
- `enquire_path`: the page the Enquire links go to, `/enquire` by default.
- `units_label`: the word for what the capacity counts, `People` by default.
- `tour_page`: a path on this site for booking a visit, added to the business structured data. Empty adds nothing.
- `hold_on_send`: the Send dialog starts with Hold this date ticked, on by default.
- `stripe_secret_key`: a Stripe secret or restricted key for deposits on Stripe Checkout. It is write-only: stored, never shown again.
- `stripe_webhook_secret`: the signing secret of the Stripe webhook endpoint. It is write-only too.

## Permissions

- `db`: requests, customers and request history in the plugin's own tables.
- `forms.read`: receive the answers of the forms named in `request_forms`; file fields arrive as references, never as files.
- `entities.read`: show the title of the page a request came from, and read the address of the `/quote` page for the link in the quote email, and read the published service areas for the coverage check and the towns of an area page, and the published `package` entries offered by **From package**.
- `mail.send`: sends the quote email with the private link to the customer (`quote_sent`). The permission was already declared in 0.1.0, so updating needs no new grant. The email, link included, appears in the site's email log, because this plugin API version cannot mark a message private. It also sends the follow-up, expiry and review request emails to customers, and notices to `notify_email` when a customer accepts, declines, asks a question or the deposit is paid (`owner_accepted`, `owner_declined`, `owner_asked`, `owner_paid`). Follow-up and expiry emails carry no link; the review email carries your review link and the opt-out link.
- `http.fetch`: creates Stripe Checkout sessions on api.stripe.com only. The webhook route reads the header `stripe-signature` and checks it before anything is stored.
- `settings`: reads the keys listed above.
- `log`: operational lines only, never personal data.

## Data kept

Every personal field the plugin stores, why, and for how long. Nothing is kept for a form that is not in `request_forms`. The plugin never sees an IP address or a user agent (the host does not send them).

| Data | Why | Kept |
|---|---|---|
| Customer name, email, phone, postcode | To answer and to quote | 12 months after the last open or lost request; 6 years when a request was accepted |
| Address | Typed by the owner, for the quote | With its request |
| Message, service, urgency | What the customer asked | With its request |
| Other answers (unmapped fields) | Shown to staff as label and value | With its request |
| Notes | Written by staff | With its request |
| Status history and the admin user id | Who moved a request, and when | With its request |
| Quotes and their versions: lines, prices, tax, deposit, valid-until date, terms, cancellation notice, totals and a hash of each sent version | What was offered, unchanged once sent | With its request (deleted with it) |
| Link token | Only its SHA-256 hash is kept, never the token or the link | With its quote |
| Acceptance: typed name, time, hash of the version, ticked extras, the cancellation notice and early start text as shown, the early start tick, totals | Proof of what the customer agreed to | With its request |
| Payments: Stripe session and payment ids, amount, currency, status (never card data) | To match the Stripe webhook and show the deposit | With its request |
| Stripe event ids | To ignore a repeated webhook delivery | 30 days |
| Decline reason and a summary of a question | Shown in the status history; the full text of a question is only in the email to the owner | With its request |
| Follow-up log: which reminders went out | So a reminder is never sent twice | With its quote |
| Review mail log: request and time, hash of the opt-out token | So a job is asked once and the opt-out link works | With its request |
| Opt-out time | So no further review, follow-up or expiry mail is sent | With the customer; kept after the purge when the customer opted out |
| Dates: resource, day, state (held, booked, closed), the request and quote it is for, hold end and reminder times | To hold and book a date and to show the calendar | While the request is kept: 12 months when never booked, 6 years when booked. After the purge the day and its state stay, without a link to a person |
| Templates: name, notes, lines, prices and minimum spend, and the minimum a quote keeps | Owner content, reused for proposals; nothing personal | Until you delete the template; a quote's minimum goes with its quote |
| Date, units, space and budget of an enquiry | What the customer asked for, to show it and count enquiries for the same date | With its request |
| Queue: resource, day, request, place in line | So a released date goes to the next request in line | Until the date passes or the request is lost, and with its request |
| Calendar feed link: only its SHA-256 hash | So the private link can be checked and replaced | Until you replace it |
| Photo count and submission id | Photos stay in the form answer on the site and follow that form's own `retention_days` (365 by default); the request keeps only the count and the id | With its request |

The postcode a visitor checks is not stored or logged; it only travels in the page address. The private calendar feed carries customer names and is for the owner only; the public pages never do.

Retention: open and lost requests 12 months (`retention_open_months`), accepted requests and their customer 6 years (`retention_accepted_years`). The daily purge job deletes them, counted from the last change of a request; a customer left without a request is deleted in the same run, unless the customer opted out: that row stays, so the opt-out is not forgotten.

## Limits

- 50 rows per page in the Inbox and in Customers.
- The customers CSV holds up to 10,000 customers and 700 KiB; a larger list is refused.
- Unmapped answers are cut at 4 KiB, notes at 4000 characters, the address at 300 characters.
- A quote has at most 50 lines, descriptions of 200 characters, units of 20.
- Amounts stay below 10^12 minor units (cents or pence) per line and in the subtotal; larger quotes are refused.
- Money is whole minor units. A line is quantity times price, rounded half away from zero to a minor unit; tax and a percent deposit are rounded the same way. Quantities have up to two decimals.
- A quote with a negative total cannot be sent. Terms are copied from Settings at the moment of sending and cannot be edited per quote.
- Printing from the admin shows a preview only (see Use).
- A question to the quote is at most 2000 characters, a decline detail 500 and a typed name 200.
- A Checkout link lasts 1 hour; the quote page makes a new one when the customer asks. For a held date it lasts as long as the hold, up to 24 hours, and is refused when less than 30 minutes of the hold are left.
- Dates: at most 64 resources are listed in the structured data; the calendar feed holds up to 3000 events from 31 days back to the end of the booking window.
- Follow-ups are at most 5 days, each from 1 to 60. The hourly job handles 20 quotes per kind (follow-ups, expiry) and sends up to 20 review mails per run. The daily purge deletes up to 1000 rows per step per day (200 per batch, 5 batches) within its time budget and goes on the next day.
- The coverage check reads up to 500 published areas; a postcode is cut to 10 characters.
- Public date pages reuse what they read for up to 10 seconds (5 minutes when the database cannot be reached), so a hold or a price change can take that long to show there.
- The owner gets at most one mail per quote question in 10 minutes and 20 per hour in total; every question is kept in the Inbox.
- Needs Hatamoto with plugin API 0.36 or later (`sdk` `^0.36`).

## Build

From the repository root: `GOWORK=off scripts/build-plugin.sh plugins/quotes`. The database tests run when `QUOTES_PG_URL` points at a Postgres database with a plain (not superuser) role; they are skipped otherwise.

## License

Apache-2.0.

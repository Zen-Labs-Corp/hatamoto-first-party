# quotes

Quote requests from your forms, online quotes customers accept and pay a deposit on, follow-ups, a postcode coverage check and review requests.

This version turns the answers of the forms you watch into requests in an inbox for the owner and editors, and lets you write a quote on a request, send it to the customer by email with a private link, and look at a print view of it. The customer page, acceptance, payments and the coverage check come in later versions.

## Use

1. Install the plugin from Admin > Settings > Plugins.
2. Grant the permissions it asks for.
3. The forms `quote-request` and `callback` are watched by default. Every answer of a watched form that is not spam becomes one request. A repeated delivery of the same answer changes nothing, and a form you do not watch leaves nothing behind.
4. Open **Quotes** in the admin: the Inbox lists requests by status, a request shows what the customer sent, and Customers lists everyone who asked.
5. Move a request along its statuses: new to quoted to accepted to done. A new or quoted request can be marked lost. An accepted request can be marked lost only by the owner, with a reason (a refund happens outside the plugin). Any other move is refused with a short message.
6. The owner can export the customers as a CSV: the Customers tab shows the address; copy it into a new browser tab.
7. Start a quote: open a request and press **Start a quote**. Add lines (description, quantity, unit, price), mark a line optional if the customer may tick it, set a valid-until date and, if this quote differs from Settings, the deposit. Press **Save quote**; the totals shown are always the server's.
8. Send a quote: press **Send quote** and confirm. The customer needs an email address on the request (add it under the request details) and the site needs a page at `/quote`. The send freezes the quote as a numbered version that never changes, moves the request to quoted and emails the customer a private link.
9. Change a sent quote: edit the lines and send again. That makes the next version; earlier versions stay as they were sent. Every send makes a new link and the link of the previous email stops working.
10. If the email did not go out, the version is still saved as sent: press **Send again** to email the latest version with a new link, without a new version.
11. Print view: `GET /admin/quotes/{id}/print` (add `?version=2` for an older version) is a page set for A4. The admin page runs in a frame that cannot open tabs or print, so the Preview and Print buttons show an on-page preview; printing on paper needs a way to open that route in its own tab from the admin (a follow-up in the host).

Each form field is matched to a part of the request by its id (see Settings). Fields without a match are kept as plain "Label: value" text and shown on the request.

## Settings

- `request_forms`: the watched forms. Each entry has the form slug and a map from a part of the request (name, email, phone, postcode, service, message, urgency, consent, photos) to the id of the form field that holds it; photos is a list of field ids. Fields that are not mapped are kept as label and value text, up to 4 KiB per request.
- `notify_email`: where owner notices will go from a later version. Empty turns them off.
- `retention_open_months`: how long open and lost requests are kept, 12 by default. The purge job arrives in a later version; the period is stated now.
- `retention_accepted_years`: how long accepted requests are kept, 6 by default. Same note.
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
- `early_start_text`: the words next to that tick, up to 300 characters, stored with each acceptance as shown. Have a lawyer check this text before you turn the tick on.
- `stripe_secret_key`: a Stripe secret or restricted key for deposits on Stripe Checkout. It is write-only: stored, never shown again.
- `stripe_webhook_secret`: the signing secret of the Stripe webhook endpoint. It is write-only too.

## Permissions

- `db`: requests, customers and request history in the plugin's own tables.
- `forms.read`: receive the answers of the forms named in `request_forms`; file fields arrive as references, never as files.
- `entities.read`: show the title of the page a request came from, and read the address of the `/quote` page for the link in the quote email (later: service and area entries).
- `mail.send`: sends the quote email with the private link to the customer (`quote_sent`). The permission was already declared in 0.1.0, so updating needs no new grant. The email, link included, appears in the site's email log, because this plugin API version cannot mark a message private. Follow-ups and owner notices come in later versions.
- `http.fetch`: declared now for the same reason, only for api.stripe.com (and the header stripe-signature); used from a later version for deposits. This version makes no outside call.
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
| Photo count and submission id | Photos stay in the form answer on the site and follow that form's own `retention_days` (365 by default); the request keeps only the count and the id | With its request |

Retention: open and lost requests 12 months (`retention_open_months`), accepted requests and their customer 6 years (`retention_accepted_years`). The deletion job ships in a later version; until then nothing is deleted by the plugin.

## Limits

- 50 rows per page in the Inbox and in Customers.
- The customers CSV holds up to 10,000 customers and 700 KiB; a larger list is refused.
- Unmapped answers are cut at 4 KiB, notes at 4000 characters, the address at 300 characters.
- A quote has at most 50 lines, descriptions of 200 characters, units of 20.
- Amounts stay below 10^12 minor units (cents or pence) per line and in the subtotal; larger quotes are refused.
- Money is whole minor units. A line is quantity times price, rounded half away from zero to a minor unit; tax and a percent deposit are rounded the same way. Quantities have up to two decimals.
- A quote with a negative total cannot be sent. Terms are copied from Settings at the moment of sending and cannot be edited per quote.
- Printing from the admin shows a preview only (see Use).
- Needs Hatamoto with plugin API 0.30 or later (`sdk` `^0.30`).

## Build

From the repository root: `GOWORK=off scripts/build-plugin.sh plugins/quotes`. The database tests run when `QUOTES_PG_URL` points at a Postgres database with a plain (not superuser) role; they are skipped otherwise.

## License

Apache-2.0.

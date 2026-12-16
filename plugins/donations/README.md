# donations

Donations through Stripe: one-off, monthly and yearly gifts to a fund or to an entry of your site, receipts by email, a link for donors to manage their gifts, an owner notice or daily digest, and an owner view of every gift.

## Use

What a visitor sees:

1. `/donate` shows the gift form: amount presets or another amount, name, email, an optional "in memory of" line and an optional news opt-in.
2. A click on "Continue to secure payment" creates a Stripe Checkout session. The step is a link rather than an automatic redirect, because the host cannot redirect off-site yet.
3. Stripe takes the payment on its own page, then sends the visitor to `/donate/thanks`, which shows the gift and the receipt address.

Monthly and yearly gifts (and weekly ones, when switched on in `frequencies`) work the same way, except that Stripe repeats the payment. Each paid instalment gets its own receipt by email.

A donor with a running gift can change the card or stop it at `/donate/manage`:

1. The donor enters the email address and gets a link by email. The link is valid for 30 minutes and works once. The page answers the same whether or not the address is known.
2. The link opens a list of the donor's running gifts. Each has a link to Stripe's billing portal, where the card is changed or the gift is stopped.
3. The portal step is a link rather than an automatic redirect, because the host cannot redirect off-site yet.

Set up the two pages once:

- Create `/donate`, `/donate/thanks` and `/donate/manage` as published pages.
- Give each page one content block with the anchor `donations`. The plugin renders the form in that block and keeps its id and title.
- Without such a block the plugin appends its own block to the page.

Other things to know:

- Without Stripe keys the page says "Online giving opens soon."
- `/donate?for=<fund or entry path>` pre-selects where the gift goes. "Where most needed" is always offered.

## Owner setup

1. In the Stripe dashboard, create a secret key or a restricted key. A restricted key needs "Checkout Sessions: write", "Customer portal: write" (the manage page) and "Invoices: read" (finds the payment of an instalment, for refunds). Paste it into the **Stripe secret key** setting.
2. Add a webhook endpoint in Stripe with the address `https://<your site>/p/donations/stripe/webhook`.
3. Select these 8 events: `checkout.session.completed`, `checkout.session.async_payment_succeeded`, `checkout.session.async_payment_failed`, `invoice.paid`, `invoice.payment_failed`, `customer.subscription.updated`, `customer.subscription.deleted`, `charge.refunded`.
4. Copy the endpoint's signing secret (`whsec_...`) into the **Stripe webhook signing secret** setting.
5. Start in Stripe test mode (`sk_test_` keys). Test with the Stripe CLI: `stripe listen --forward-to https://<your site>/p/donations/stripe/webhook`, then `stripe trigger checkout.session.completed`. Switch to live keys when a test gift shows in Admin > Donations.

6. In Stripe, open Settings > Billing > Customer portal and turn on cancelling and updating the payment method. Whether donors may change the amount is up to you.
7. Keep Stripe's failed-payment retries and emails switched on (Settings > Billing > Subscriptions and emails). The plugin marks a gift past due and lists it under failed payments in Admin > Donations. Stripe does the retries and the reminder emails.

Both keys are stored write-only: the settings form never shows them again.

## Settings

- `currency`: three-letter ISO code of every gift, for example GBP.
- `presets`: whole-unit amounts offered as buttons, with an optional label, for each of `one_off`, `monthly`, `yearly` and `weekly`.
- `frequencies`: the gift frequencies offered. The default is monthly, yearly and one-off, and the first one is pre-selected.
- `min_amount`, `max_amount`: the smallest and largest gift, in whole units.
- `funds`: named funds (slug and label) a gift can go to.
- `designation_types`: schema slugs of entries a gift may be designated to; empty means entries that carry a goal or gift examples.
- `stripe_secret_key`: the Stripe secret or restricted key.
- `stripe_webhook_secret`: the webhook signing secret.
- `registered_number`: shown on the trust line and the receipt.
- `nonprofit_status`: a schema.org NonprofitType value such as `UKTrust`, shown on the trust line.
- `receipt_sender_name`: the "received by" name on the receipt.
- `statement_text`: the closing statement on the receipt.
- `notify_mode`: `each` mails the owner per gift, `daily` mails a digest of yesterday, `off` sends nothing.
- `notify_email`: where the owner notices go.
- `retention_years`: how long names and addresses are kept (default 7).
- `max_sessions_per_minute`: site-wide cap on new Stripe sessions (default 20).

## Permissions

| Permission | Reason |
|---|---|
| settings | Stripe keys and options |
| http.fetch to api.stripe.com only | create and read Checkout sessions, read the payment of an invoice, open a billing portal session |
| db | gifts, donors, subscriptions, events seen |
| kv | the per-minute session counter, the digest marker, manage links and sessions (30 minutes), the manage rate counter |
| mail.send | receipts, manage links and owner notices |
| entities.read | resolve `?for=` designations and the site address |
| log | step and error code lines |

The plugin asks for no `site.scripts` and no `client.key`.

## Data kept

- `donors`: one row per email address (lower-cased for matching), the marketing consent and its date, when the donor was created and last gave.
- `donors.stripe_customer_id`: one Stripe customer per email address, so the billing portal shows all of a donor's gifts. It is cleared together with the address.
- `subscriptions`: the Stripe subscription and customer ids, frequency, amount, status and the Stripe dates of a recurring gift. The row is kept with the gift. The link to the donor and the customer id are cleared `retention_years` after the gift was cancelled.
- `gifts`: names, the "in memory of" line, amount, currency, the fund or entry (with a label snapshot), status, refunded amount, the Stripe session and payment ids, receipt progress and dates. A recurring gift has one row per paid instalment, with the Stripe invoice id and the subscription it belongs to.
- `stripe_events`: the Stripe event ids already handled, with their outcome.
- No card data is ever stored: Stripe holds it.
- The six-hourly upkeep anonymises gifts and donors after `retention_years` (default 7). Names, the "in memory of" line and email addresses are cleared; amounts, currency, fund and status stay so totals do not change.
- Stripe event ids are kept for 90 days.
- The kv session counter lives for 2 minutes and the digest marker for 3 days.
- Manage links and sessions live for 30 minutes in kv. Only a hash of the token is stored, never the email address.
- A donor with a gift that is not cancelled keeps the address, so the manage page keeps working.
- The upkeep also retries receipts that failed (up to 5 tries within 3 days), marks unpaid gifts older than 24 hours as expired and sends the daily digest.

Who sees what:

- The list in Admin > Donations is for owner and editor roles and shows no email address.
- The CSV export (names, emails, marketing consent) is owner only. The admin frame cannot download, so the page shows the CSV address: copy it into a new browser tab.

## Theme integration

A theme may override the `donate_form` section. It receives `.Content` with a `view` key and these keys:

| View | Keys |
|---|---|
| all | `heading`, `trust` |
| `form` | `action`, `freqs`, `presets`, `other_amount`, `currency_symbol`, `min`, `max`, `designation` (`value`, `label`), `change_href` |
| `continue` | `pay_href`, `amount_text` |
| `thanks` | `first_name`, `amount_text`, `designation_label`, `email` |
| `processing` | none besides the common keys |
| `closed` | none besides the common keys |
| `notice` | `title`, `text`, and optionally `href` and `link_text` |

- A `notice` view shows a link under the text. `href` and `link_text` are optional: without them the link goes to `/donate` and reads "Make a gift".
- `heading` comes from the `heading` field of the anchored content block when it is filled in, else "Make a gift". The override only works in full-block mode, that is when the page carries the block anchored `donations`. A block the plugin appends itself always uses the default heading.
- The `notice` view shows `title` as its heading instead of `heading`.

The `plugin/donations/trust` partial renders the trust line: the registered number and the nonprofit status when set, then "Payments by Stripe; we never see your card." The section calls it with `{{template "plugin/donations/trust" $c.trust}}`, a map with the optional keys `registered_number` and `nonprofit_status`.

## Build

From the repository root: `scripts/build-plugin.sh plugins/donations`.

## Limits

- A manage link works once on a best effort basis: the key-value store has no atomic take, so two simultaneous opens can both succeed.
- A refund of an instalment is matched by its payment id. Newer Stripe API versions leave that id out of invoice events, so the plugin asks Stripe for it; a lookup that fails for another reason than Stripe being down leaves the instalment without it, and its refund is then not matched.
- The manage link mail is sent while the request waits, so the reply takes longer for an address with running gifts than for another. Someone who times many requests can tell the two apart.
- Anyone can ask for a link for any address: the per-address 10-minute marker and the site-wide cap of 30 requests per 10 minutes stop a flood, and also let a script delay a donor's link or use up the cap. The cap counter is read and then written, so it can be overshot a little, and it lets requests through when the key-value store fails.
- A mail scanner that opens the link first uses it up; the donor asks for a new one.
- The manage page cannot set a `Referrer-Policy` header (the host renders it). The portal links carry `rel="noreferrer"` and the plugin's own pages send `Referrer-Policy: no-referrer`.
- `max_sessions_per_minute` is a soft site-wide cap: concurrent posts can overshoot it by a few.
- The totals in Admin > Donations use UTC days and months, for gifts in the configured currency.
- Refunds happen in Stripe. The `charge.refunded` event marks the gift refunded and the totals subtract it.
- Requires the Hatamoto plugin SDK `^0.30`.

## License

Apache-2.0.

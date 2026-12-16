# donations

Donations through Stripe: one-off gifts to a fund or to an entry of your site, receipts by email, an owner notice or daily digest, and an owner view of every gift.

## Use

What a visitor sees:

1. `/donate` shows the gift form: amount presets or another amount, name, email, an optional "in memory of" line and an optional news opt-in.
2. A click on "Continue to secure payment" creates a Stripe Checkout session. The step is a link rather than an automatic redirect, because the host cannot redirect off-site yet.
3. Stripe takes the payment on its own page, then sends the visitor to `/donate/thanks`, which shows the gift and the receipt address.

Set up the two pages once:

- Create `/donate` and `/donate/thanks` as published pages.
- Give each page one content block with the anchor `donations`. The plugin renders the form in that block and keeps its id and title.
- Without such a block the plugin appends its own block to the page.

Other things to know:

- Without Stripe keys the page says "Online giving opens soon."
- Only one-off gifts are available in this version.
- `/donate?for=<fund or entry path>` pre-selects where the gift goes. "Where most needed" is always offered.

## Owner setup

1. In the Stripe dashboard, create a secret key or a restricted key. A restricted key needs the right "Checkout Sessions: write". Paste it into the **Stripe secret key** setting.
2. Add a webhook endpoint in Stripe with the address `https://<your site>/p/donations/stripe/webhook`.
3. Select these 8 events: `checkout.session.completed`, `checkout.session.async_payment_succeeded`, `checkout.session.async_payment_failed`, `invoice.paid`, `invoice.payment_failed`, `customer.subscription.updated`, `customer.subscription.deleted`, `charge.refunded`.
4. Copy the endpoint's signing secret (`whsec_...`) into the **Stripe webhook signing secret** setting.
5. Start in Stripe test mode (`sk_test_` keys). Test with the Stripe CLI: `stripe listen --forward-to https://<your site>/p/donations/stripe/webhook`, then `stripe trigger checkout.session.completed`. Switch to live keys when a test gift shows in Admin > Donations.

Both keys are stored write-only: the settings form never shows them again.

## Settings

- `currency`: three-letter ISO code of every gift, for example GBP.
- `presets`: whole-unit amounts offered as buttons, with an optional label, per frequency.
- `frequencies`: the gift frequencies in the schema; only one-off is offered in this version.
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
| http.fetch to api.stripe.com only | create and read Checkout sessions |
| db | gifts, donors, events seen |
| kv | the per-minute session counter, the digest marker |
| mail.send | receipts and owner notices |
| entities.read | resolve `?for=` designations and the site address |
| log | step and error code lines |

The plugin asks for no `site.scripts` and no `client.key`.

## Data kept

- `donors`: one row per email address (lower-cased for matching), the marketing consent and its date, when the donor was created and last gave.
- `gifts`: names, the "in memory of" line, amount, currency, the fund or entry (with a label snapshot), status, refunded amount, the Stripe session and payment ids, receipt progress and dates.
- `stripe_events`: the Stripe event ids already handled, with their outcome.
- No card data is ever stored: Stripe holds it.
- The six-hourly upkeep anonymises gifts and donors after `retention_years` (default 7). Names, the "in memory of" line and email addresses are cleared; amounts, currency, fund and status stay so totals do not change.
- Stripe event ids are kept for 90 days.
- The kv session counter lives for 2 minutes and the digest marker for 3 days.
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

- One-off gifts only.
- `max_sessions_per_minute` is a soft site-wide cap: concurrent posts can overshoot it by a few.
- The totals in Admin > Donations use UTC days and months, for gifts in the configured currency.
- Refunds happen in Stripe. The `charge.refunded` event marks the gift refunded and the totals subtract it.
- Requires the Hatamoto plugin SDK `^0.30`.

## License

Apache-2.0.

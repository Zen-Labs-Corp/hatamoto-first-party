# Donations contract

## 1. donations (neutral)

`new-donations` copies this section to `plugins/donations/CONTRACT.md` after its scaffold commit.
Nothing here names a kind of organisation; other kits read it unchanged.

### 1.1 Manifest

| Field | Value |
|---|---|
| name | `donations` |
| sdk | `^0.33` from `donations-redirect-hosts` (the SDK minor of Hatamoto v1.5.5, the first release with `redirect_hosts`; SDK 0.32.0 was never published); `^0.30` before |
| permissions | `settings` (store the Stripe keys and options), `http.fetch` (Stripe API only), `db` (gifts, donors, declarations, subscriptions), `kv` (rate counters, manage links), `mail.send` (receipts and owner digests), `entities.read` (read goal and gift example attributes), `log` (audit lines); `render.page` is implied by `page_paths`. No `site.scripts`, no `client.key` |
| allowed_hosts | `api.stripe.com`, `checkout.stripe.com`, `billing.stripe.com` |
| redirect_hosts | `checkout.stripe.com`, `billing.stripe.com` |
| request_headers | `stripe-signature` |
| page_paths | `/donate`, `/donate/thanks`, `/donate/manage` |
| page_query | `for`, `freq`, `amount`, `session_id`, `t` |
| funcs | `raised`, `percent`, `donors`, `days_left`, `goal` (entry id, entry path or `fund:<slug>` in, plain text out) |
| partials | `progress`, `trust`, `donate_button` |
| sections | `donate_form`, `designation_totals` |
| cron | `upkeep` every 6h: anonymise after the retention years, expire manage links, reconcile pending sessions |
| block anchor | `donations`: the donate, thanks and manage pages each carry one content block with `props.anchor: "donations"`; the plugin renders in its place. `donations` is added to `scripts/kit-anchor-plugins.txt` by new-donations |

### 1.2 Routes

Plugin base path `/p/donations`.

| Method and path | Access | Purpose |
|---|---|---|
| `POST /checkout` | public | start a Stripe Checkout session (amount clamp, honeypot, session cap); answers 303 to Stripe |
| `POST /stripe/webhook` | public | signed webhook, idempotent by event id |
| `POST /manage/link` | public | mail a single-use manage link (30 minutes) |
| `GET /manage/portal` | public | redirect to the Stripe billing portal for a valid link |
| `GET /admin/summary` | `owner`, `editor` | totals and recent gifts |
| `GET /admin/gifts` | `owner`, `editor` | gift list |
| `GET /admin/gifts.csv` | `owner` | gift export |
| `POST /admin/gifts/offline` | `owner`, `editor` | add a cash, cheque or bank gift |
| `GET /admin/giftaid.csv?from=&to=` | `owner` | Gift Aid export (YYYY-MM-DD, paid date), HMRC schedule columns (Title, First name, Last name, House, Postcode, Aggregated, Sponsored, Date, Amount) |
| `GET /admin/recurring` | `owner`, `editor` | recurring gifts |

Exports hold home addresses and are owner only. Nothing in Hatamoto moves money: refunds happen in Stripe and the
`charge.refunded` event marks the gift refunded.

### 1.3 Stripe events (8)

`checkout.session.completed`, `checkout.session.async_payment_succeeded`, `checkout.session.async_payment_failed`,
`invoice.paid`, `invoice.payment_failed`, `customer.subscription.updated`, `customer.subscription.deleted`,
`charge.refunded`.

### 1.4 Funcs, partials, sections

| Name | Kind | Input | Output |
|---|---|---|---|
| `raised` | func | entry id, entry path or `fund:<slug>` | amount raised for that designation, formatted |
| `percent` | func | entry id, entry path or `fund:<slug>` | whole percent of the goal, 0 when no goal |
| `donors` | func | entry id, entry path or `fund:<slug>` | number of donors |
| `days_left` | func | entry id, entry path or `fund:<slug>` | whole days until `goal_ends_on`, empty when none |
| `goal` | func | entry id, entry path or `fund:<slug>` | goal amount, formatted, empty when none |
| `progress` | partial `plugin/donations/progress` | `entry` | progress bar with raised, goal, percent, donors, days left |
| `trust` | partial `plugin/donations/trust` | none | registered number, nonprofit status and secure-payment line from settings |
| `donate_button` | partial `plugin/donations/donate_button` | `entry`, `label` | link to `/donate?for=<path of entry>` |
| `donate_form` | section | `anchor`, `default_freq`, `heading`, `intro`, `designation` | the donation form; on a page the plugin does not fill, an inline form that opens `/donate` |
| `designation_totals` | section | `heading`, `designations` (`[{for, label}]`), `limit` | totals per fund or designation |

### 1.5 Entry attributes the plugin reads

`goal_amount` (integer >= 1), `goal_ends_on` (date string), `gift_examples` (array of `{amount, label}`).
Any kit's content type may carry them.

Designation rule (setting `designation_types` empty): a `?for=<entry id or path>` is accepted when the entry is published and its
schema has a `goal_amount` or `gift_examples` property. Pages and posts are refused and the form falls back to
"where most needed".

### 1.6 Settings keys

| Key | Meaning | Write-only |
|---|---|---|
| `currency` | ISO code | |
| `presets` | per frequency, `[{amount, label}]` | |
| `frequencies` | subset of `one_off`, `monthly`, `yearly`, `weekly`; weekly off by default; monthly pre-selected | |
| `min_amount`, `max_amount` | whole units | |
| `funds` | `[{slug, label}]`, always includes `where_most_needed` | |
| `designation_types` | content type slugs allowed as designations | |
| `stripe_secret_key` | secret or restricted key | WO |
| `stripe_webhook_secret` | `whsec_` value | WO |
| `registered_number`, `nonprofit_status` | shown by `trust` and in the site graph | |
| `receipt_sender_name`, `statement_text` | receipt sender and card statement text | |
| `notify_mode` | `each`, `daily` (default), `off` | |
| `gift_aid_enabled`, `gift_aid_scope`, `gift_aid_text` | Gift Aid switch (default off, GBP only), declaration scope (`enduring` default, `this_gift`), wording (empty = HMRC model wording) | |
| `retention_years` | 1 to 10, default 7 | |

### 1.7 Data and retention

Tables: `gifts`, `donors`, `giftaid_declarations`, `subscriptions`, `stripe_events`. No card data. Gifts are anonymised
after `retention_years`; Gift Aid declarations are kept while in force plus 6 years; a declaration ends when its recurring gift is cancelled, when a single-gift declaration's gift is paid, or when the donor has not given for `retention_years` and has no running gift. Marketing consent is separate and
unticked. Session cap 20 new Checkout sessions per minute site-wide and 5 per IP per 10 minutes. Structured data:
`nonprofitStatus` and `DonateAction` on the site Organization through `render.site_graph`.


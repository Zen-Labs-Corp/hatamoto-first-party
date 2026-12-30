# Changelog

## 0.18.4

- Accessibility: each map pin that links to an entry has a name (the words of its link, then the price, for example "orchard row, £425k"), so a keyboard or screen reader user no longer lands on a button with no name when the price is empty. The permissions and the hook timeouts are unchanged.

## 0.18.3

- The finance example needs its statement: with `credit_apr` set and `credit_statement` empty, the section behaves as if `credit_apr` were unset. Set the statement to show the example.
- A mailbox gets at most 3 auto-replies a day (UTC), and `name+tag@` counts as `name@`. The next enquiry from it still reaches you, and its reply is marked `rate_limited` (the inbox says "daily limit for this address reached"). Job and directory applicants are not limited.
- `GET /p/listings/payment?disclosure=full` answers 404 when `credit_statement` is empty, like the section.
- An alert link from a mail that is expired, used or unknown opens the alerts page with the expired message instead of a bare "not found". One-click unsubscribe from a mail client is unchanged.
- Alert mails are full HTML documents with a language and a title.
- Accessibility: the Daily and Instant choices are one named group, the frequency menu and the Change, Confirm and Delete buttons name their alert, the page links have names, each Enquire link names its car, and a card with no place no longer prints an empty line. New `text` words: `alert_frequency` ("How often"), `pages` ("Pages") and `page` ("Page {n}").
- New alerts no longer store the visitor's search words in the alert title; the title says "matching your search words". Titles of existing alerts keep their text.
- Works on Hatamoto 1.5.11. The permissions and the hook timeouts are unchanged.

## 0.18.2

- Purge cleanup: when core removes submissions (deleted, past retention or form deleted), the plugin deletes their enquiry rows and responses at once instead of at the next cleanup.
- An enquiry posted straight to the form of an entry that takes its responses on another site (`apply_mode` other than `on_site`) is refused with a 422 and not stored. Reports about the entry still go through.
- The cleanup now reaches every enquiry form: it visits five forms per run, the ones swept longest ago first, where it used to visit the same first five by name.
- The purge cleanup and the refusal take effect on Hatamoto 1.5.12 or later. An older host never calls the new exports, loads the plugin as before and keeps the cleanup that runs every 8 hours. The `sdk` range, the permissions and the hook timeouts are unchanged.

## 0.18.1

- The representative example and its statement show only together: if the example, any figure or the statement cannot be produced, the section shows "Finance details are temporarily unavailable, please call us" instead of the APR. New `payment` fields `credit_state` and `credit_statement`, and the marked form `=credit_<field>`, which answers empty (not `=`) when the instance has no shown example, so the section falls back to the unavailable line.
- Not part of this plugin: the busy instance pool under load is core work.

## 0.18.0

- Option lists of auto filters fall back to the last cached list when the count query fails (a filtered page falls back to the unfiltered list), so a select is not left empty under load.
- A dependent select is never disabled in the page: without JavaScript a visitor can pick it, and it filters on its own in one submit. The `pending` prop is now the select's `data-pending` attribute, and the empty choice uses the any label.
- The `payment` and `credit_statement` funcs get 1000 ms. The credit example retries a failed settings read, reuses the last good example for up to 15 minutes, and shows a line saying the example cannot be shown (new field `credit_unavailable`) instead of an empty block.
- The credit statement keeps the last good text when settings cannot be read.
- After an alert sign-up the page lands on the status message and focuses it.
- Not part of this plugin: the confirmation focus of enquiry forms is core and kit work, and a faster core option-list query is core work.

## 0.17.0

- Staff mail subjects name the kind (`Test drive: <entry>`, `Finance: <entry>`, `Part exchange: <site name>`) and the site's name replaces "your site". Kinds the plugin does not know still read `Enquiry`.
- The README says which mail is the lead mail and how to get one mail per lead.
- Every word of the search text `q` must match (multi-word alerts now match per word, not as one phrase).
- `q_attrs` takes up to eight attributes (was six).
- Question rows in the Enquiries tab have no confirm action.
- A confirm time without offset is read in the site's time zone, and the Enquiries tab shows it in that zone.
- The default title of an alert with no filter is "All listings".
- The alert confirm link shows a page with one Confirm button; its POST confirms the alert. The page is the one that holds the `listing_alerts` section, so the confirm link needs that page on the site.
- A confirm time without offset is never read as UTC by accident: when the site zone cannot be read the confirm answers 503, and a time far outside the year answers 400 before any conversion.
- No new permission, setting, route or migration. The manifest still has 63 routes.

## 0.16.4

- Every mail is sent private. A host on Hatamoto 1.5.10 or later keeps the time, the plugin, the status and the subject in its email log, drops the body and masks the addresses. Subjects never hold what a visitor typed.
- Needs SDK 0.36 (`^0.36`), so a host older than Hatamoto 1.5.10 does not load this version.
- Log entries written before the update keep their body until the host's retention removes it.
- No new permission, setting, text key, route or migration. The manifest still has 63 routes.

## 0.16.3

- A post with image markup in its name or any attribute (an `img` tag, a markdown image, a `data:` address, also when HTML-escaped or percent-encoded) is refused at send with the text `image_markup`. This covers new posts and edits. The post stays a draft, nothing is sent and no credit is spent.
- The link test of the post precheck now also reads encoded and HTML link forms, media paths and markdown links, and looks at the keys of nested values. It flags more than before on purpose, and a post it flags still waits for the owner as before.
- New setting `hold_new_link_hosts` (on by default). A new post whose `apply_url` points to a host that is not the site host and that no live entry links to waits for the owner, and Approve queues it. After the update the first post to each host that is already live waits once. Known hosts are kept in kv for 400 days after the last event of an entry that links to them.
- A post held for a link shows the new text `post_held_link`, which says the link is the reason.
- The link on the `/out/{entry}` page is `nofollow ugc noopener noreferrer`, and the page is `noindex`.
- An enquiry on an entry whose `apply_mode` is not `on_site` goes to the owner, or to nobody without an owner address. No response row is written and the submitter, the managers and the contact get no mail.
- A credits payment that is lower than the price, with no Stripe discount (`total_details.amount_discount`), is a mismatch and grants nothing. A higher total (tax) or a discounted total still grants.
- The Download link in the dashboard lasts 10 minutes. Links in mails last 7 days as before.
- The responses view and the CSV leave out a response whose submission a complete read did not find. The cleanup confirms it an hour later instead of at the next 8-hour run, and then deletes the row.
- The README and the CONTRACT give the browser name of the session cookie, `hmp_listings_sid`, and say that the host adds `Secure` on HTTPS.
- New setting `hold_new_link_hosts`. New text keys `image_markup` and `post_held_link`. No new permission, query key, cookie, route or migration. The manifest has 63 routes.

## 0.16.2

- Search cards show the company, the place, work-mode and employment chips, the pay period after the price and a Featured tag. Alert mail cards show the company, the place and the pay period. The index keeps this card data, and an entry with no price attribute takes its price and currency from the single amount role.
- The catchup cron runs one full pass when the index rows have an older format or `schema_slugs` changed, and checks the ten newest entries of each type instead of one. The plugin asks for 512 memory pages instead of 256, so search pages on large directories no longer run out of memory. Pages with a search block read the settings once.
- The alerts section remembers its page, so mail links, redirects and the manage link find the site origin when `alerts_path` is left at its default. An alert on an auto select filter is titled with the option label. The alert confirmation mail carries the one-click unsubscribe headers on https sites.
- A sign-in link opened on the post page shows a Finish signing in button. The post page says Check your inbox after a link is requested, You are signed in after it is used, and tells a visitor over the daily sign-in limit.
- The pending cron links recent posts by their slug when the entity event does not reach the plugin. A publish run with nothing to stage fails with a plain reason.
- New text keys: `finish`, `finish_title`, `signed_in` and `signin_limit` (sign-in on the post page), `step_form`, `step_preview` and `cost_note` (empty by default), `balance_one` and `feature_balance_one` (singular credits), and `featured_tag` (search cards).
- The post page loads `post.js`, which turns marked long text inputs into multi-line boxes. It needs the `site.scripts` permission and is optional: without it the form is single-line and still works. An empty title says Fill in the name of the title field.
- The post page shows a step line and a cost note when the text prop sets `step_form`, `step_preview` or `cost_note`; all are empty by default. The credits block reads `balance_one` and `feature_balance_one` in the singular. The employer mail says Download CV and no longer repeats the note.
- A form that sends the hidden field `kind` with the value `application` gets the reply "Your application was sent" and a reply that says the employer answers the candidate directly. The CSV message column falls back to the note answer.
- The owner copy of a response no longer carries a live file link or a dashboard link; it says the file is in the admin under Forms. Links are made only for the submitter's own instant mail. This reverses the 0.15.0 choice to share one set of links.
- The Enquiries tab calls the status Booked, and hides the book-a-time action, unless the enquiries include a viewing, question or offer. The dashboard empty text shows only for an account with no claims and no posts. Held posts show readable attribute labels and plain long text.
- The owner address setting no longer has an email format, so another setting can be saved on a fresh install; the plugin still ignores an address that is not valid.
- A home with the precision `area` shows its town only in the auto-reply mail, on search and builder cards, in the feed description and in the alert digest. A home with the precision `exact` is unchanged. The confirmed-viewing mail and its calendar file still carry the full address; the README says so.
- New alerts count `jo+a@` and `jo+b@` as one mailbox for the one-pending-per-day and ten-in-all limits. An address without a tag is counted as before.
- The map is a named region (the block label, or "Map of the area" on an entry) with a "Skip map" link before it.
- No new permission, setting, query key, cookie, route or migration. The manifest has 63 routes.

## 0.16.1

- Alert mails name the site in the subject ("<subject> - <site>") and in the body with its address. The name is the site title, else the site host.
- "Manage alerts" and "Unsubscribe" are two links. `GET /alerts/manage/{token}` opens the manage view. `GET /alerts/unsubscribe/{token}` opens a page with one Unsubscribe button for that alert. Links in mails sent before keep working.
- The confirm link confirms a pending alert when opened; it never renews an active one. The renewal mail links to the manage view, where "Keep this alert" is a button. Unsubscribe links still change nothing when opened, because mail scanners open links.
- Digest and renewal mails on an https site carry `List-Unsubscribe-Post: List-Unsubscribe=One-Click`. The new route `POST /alerts/unsubscribe/{token}` deletes the alert for the one-click unsubscribe of a mail client.
- A sign-up while the site address is empty says so (`?t=no_address`) and logs a line for the owner.
- New text key `alert_all` on `listing_search` and `listing_alerts` (default "All entries"): the alert title when no filter is chosen. Card images and alert mail photos have the entry name as alt text.
- No new permission, setting, query key, cookie or migration. The manifest has 63 routes.

## 0.16.0

- Search gains three filter kinds that work without JavaScript. `within_days` ("posted within") matches entries listed in the last N days, N one of the filter's own options (1 to 365). `range_at_least` (props `attr` and `attr_max`) matches an entry whose range reaches the chosen number: the upper attribute is at least that, or the lower one when there is no upper value. `multi` (static `options` only, on `f1` to `f6` or `type`) matches any of several listed values in one comma list, at most 8, on single and list attributes. Without JavaScript a multi filter is one select of combinations (add or remove one value a time).
- Saved searches keep the new kinds: an alert made from such a search replays the same conditions and is titled in words.
- Every live search section links an RSS feed of its search. The new public route `GET /feed?s=<token>` answers RSS 2.0 with the 50 newest matches (it asks for `Cache-Control: public, max-age=300`, but the host serves a route of a plugin that declares cookies as `private`/`no-store`, so readers and proxies do not cache it). The token is the saved search, signed under its own domain, so an alert field never works as a feed token; a missing or bad token answers 404.
- Structured data has a type profile for the schema.org type `JobPosting`, chosen by the `@type` the content type declares. It adds `title`, `datePosted`, `baseSalary` (a `MonetaryAmount` from the `*_min`, `*_max`, `*_currency` and `*_period` attributes), `hiringOrganization` (from the entry the `company` attribute names, else `company_name`), `jobLocation`, or `jobLocationType: TELECOMMUTE` with `applicantLocationRequirements` for remote work, and `directApply` only for on-site apply; never `offers`. An entry that has ended (status `closed`, `filled` or one of `archived_statuses`, or a `validThrough` in the past) gets a plain `WebPage` node instead. Entries of other types are unchanged.
- No new permission, setting, query key, cookie or migration. The manifest has 61 routes.

## 0.15.0

- Responses: an enquiry sent from the page of an entry that a contributor posted now goes to the person who posted it (the holder of the entry's approved `submission` claim), not to the owner. Other managers get the staff mail and the owner copy is unchanged. The new Responses section of the README has the details.
- The poster's mail has the applicant's answers and a link to each uploaded file. Each link works for 7 days; the dashboard makes a fresh one. The applicant's auto-reply names the organisation (`company_name` of the entry, else its title).
- The dashboard lists the responses to each entry with a stage (prop `stages` of `contributor_dashboard`, default New, Shortlisted, Interview, Declined, Hired), a private note, Download and Decline, and a CSV of them. The entries table shows response and click counts.
- Each poster chooses instant mail or a daily digest from an hour in site time. The new cron job `responses` (every hour) sends the digests and retries mails that did not go out.
- New route `GET /out/{entry}` counts a click for an entry's `apply_url` and sends the visitor on with `utm_source` added. New routes `POST /c/responses/{id}/{action}` and `GET /c/responses.csv`.
- New settings `response_digest_default` (`instant` or `daily`, default `instant`) and `response_decline_text`.
- Needs the new permission `forms.files.link` (re-grant): it makes the 7-day file links.
- Enquiry cleanup runs every 8 hours (around 04:00, 12:00 and 20:00 UTC) instead of daily; a response row goes with its enquiry row.
- Adds migration `108_responses.sql`. It creates the tables `lst_responses`, `lst_out_clicks` and `lst_digest_prefs` and allows the `routed` value `submitter`.

## 0.14.1

- Entry pages under `/places/` (the manifest now declares `page_path_prefixes`) get the `listing_reviews` block when the page holds none: the summary, the reviews and replies, the report links, the review form, links to `/review-policy` and `/content-rules`, and the claim line ("Is this yours? Claim it" linking `/claim?t=<id>`, or "Claimed").
- Those pages are no longer page-cached (private, `Vary: Cookie`), so new reviews show at once. Locale-prefixed URLs are not covered.
- New prop `claim` on `listing_reviews`: it prints the claim line. A block without it is unchanged.
- `placed_entries` takes `text.ranking_path` and `text.ranking` and then links "How results are ranked" while a spot exists.
- No new permission or setting.

## 0.14.0

- Credit plans: the owner sells credits under Credits and sales, and a `placement_plans` block with the prop `kind` set to `credits` offers them. A contributor buys a plan (and an optional featured upgrade) on hosted Stripe Checkout, with promotion codes; `stripe_tax` and `stripe_invoices` switch on Stripe's tax and invoices. The price always comes from the plan row, never from the form.
- A credit ledger (`lst_credits`): the webhook grants credits once, when Stripe confirms the payment, from the same four events as paid placements. Credits last 12 months.
- Once the owner sells an entry plan, a new post and a renew each spend one credit; an edit spends nothing. The days of the plan become the entry's days. A post or renew that cannot be queued gets its credit back, and so does a post the owner rejects. With no entry plan on sale, posting stays free.
- Featured days and the new dashboard action `feature` feature an entry through `publish_entries`: the plugin queues an update of `featured` and `featured_until`, and another that clears it when the last date has passed.
- The owner's "Remove credits" action on the Contributors tab, and a Credits and sales tab with the plans, this month's takings, the sales list and its CSV (`?kind=credits` on the existing plan and placement routes).
- New settings `free_first_entry`, `stripe_tax` and `stripe_invoices` (all off by default).
- Refunds stay in Stripe; remove unused credits by hand.
- No new route.
- Adds migration `107_credits.sql`. It creates the tables `lst_credit_plans` and `lst_credits`.
- No new permission.

## 0.13.1

- New-entry submissions publish: the area is stored as a one-item list, opening hours days as `mon` to `sun`, and the address is capped at 120 characters. Submissions and suggestions stored by 0.13.0 are converted when they are staged.
- The edit form shows the opening-hours grid for entries whose days are stored as `mon` to `sun` (full day names still work); a changed grid is saved as `mon` to `sun`.
- No new permission.

## 0.13.0

- Posting entries: a signed-in contributor fills a form the site declares (the prop `fields` of `listing_submit`, with `fixed`, `days_attr`, `days` and `signin_path`), previews it and sends it. The post becomes an entry through the run `publish_entries` when the owner's rule allows it, otherwise it waits in the new "Waiting for you" view of the Submissions tab, where the owner approves it, stages it to Changes or rejects it. Without `fields` the section works as before.
- A contributor owns what they post through an approved claim of method `submission`. The dashboard (`contributor_dashboard`, mode `dashboard`) lists their entries with status, days left, and Edit, Close and Renew (prop `submit_path` names the form page). An entry past its end date closes on its own; renewing sets a new end date.
- Automatic updates: the run `publish_entries` has a standing rule (status, `valid_through`, `featured`, `featured_until`; entries may carry one web link in `apply_url`). The owner allows it on the Automatic updates tab, and has to allow it again after every update of the plugin that changes it. A post the plugin predicts to need review (a link anywhere else, a text edit) is never sent through the rule.
- 1 new route: `POST /c/entry/{id}/{action}` (`close`, `renew`). The post form posts to the existing `/c/submit`, and the owner queue is `GET /admin/submissions?view=posts` with the actions `post_approve`, `post_stage` and `post_reject`.
- New cron job `pending` (every minute); new run `publish_entries` (cron `publish`, every minute) with a standing rule the owner allows on the Automatic updates tab (entries may carry one web link in `apply_url`).
- New settings `submit_hold` (`none`, `first` or `all`, default `first`) and `contributor_retention_months` (default 24).
- Retention: finished posts are deleted 7 days after the decision, drafts and staged posts after 30 days; a contributor whose entries are all closed is deleted `contributor_retention_months` after their last activity. Deleting an account removes its claims and posts; the entries stay and still expire.
- Limits: 20 posts per contributor and 300 per site a day, 55 creates and 190 updates an hour, 12,000 bytes per post.
- Adds migration `106_entry_expiry.sql`. It creates the tables `lst_pending` and `lst_entry_expiry` and adds `last_active_at` to `lst_contributors`.
- No new permission.

## 0.12.0

- Two plain sections for a home page: `placed_entries` (prop `scope`, `home` for the site front page) shows up to `featured_cap` active placements, each labelled "Featured · paid placement", and `latest_reviews` (prop `limit`, default 6, at most 12) shows the newest published reviews. Both render nothing when there is nothing to show and are not in `render_page`, so the page stays cached.
- New template funcs `placed` and `latest` give the sections their data one field at a time. Both lists are cached in kv for five minutes and refreshed when a placement starts, ends or is cancelled or refunded, and when a review is published, edited, removed or deleted.
- No new permission.

## 0.11.0

- Reviews: a visitor writes a review of an entry (1 to 5 stars, a text, the month of the visit, a name and an address that is never shown) and confirms it with a link in a mail. One review per entry and address. `review_hold` (`first`, `all` or `none`) decides which confirmed reviews wait for the owner; the author edits or deletes the review from a manage link in the same mail (editing needs a page with the section `contributor_dashboard`, otherwise the manage link deletes only).
- A manager of an entry replies once to a published review (a second post edits the reply). A manager cannot remove or hide a review.
- Reports: anyone can report a review or a reply. Only the owner removes: the Reviews and Reports tabs hold what waits, and every decision is mailed to the reporter and the author with the written reasons, or a request for proof.
- Ratings fill the index: `rating_avg` and `rating_count` are written when a review is published, edited or removed, after a re-index and by the hourly job, so cards, the block and `aggregateRating` agree (one rounding everywhere). Entry JSON-LD also carries up to 5 `review` items (the newest published ones, never an address).
- New settings `review_hold`, `review_min_chars`, `review_max_chars`, `review_confirm_hours` and `reviews_per_visitor_day`; the other caps are fixed: 3 reviews a day per address, 20 per entry, 20 per network, 300 for the site when the host gives no visitor key, 10 reports a day per address and per visitor.
- New template funcs `rating` (`<average>;<count>`) and `reviews` (JSON for the block and the newest reviews; at most 50 items and 56 KiB), a new section `listing_reviews` (prop `kind` `latest` shows the newest reviews of the site), filled by render.page.
- New hourly cron job `reviews` (every hour): deletes reviews never confirmed after 7 days, removed reviews and decided reports after 12 months and day counters after 2 days, and re-derives every rating. A deleted entry loses its reviews.
- 10 new routes: `POST /r/new`, `GET /r/confirm/{token}`, `GET` and `POST /r/manage/{token}`, `POST /r/report`, `POST /c/reply/{review}`, `GET /admin/reviews`, `POST /admin/reviews/{id}/{action}`, `GET /admin/reports` and `POST /admin/reports/{id}/{action}`. Seven new mails (confirm, owner notices, report acknowledgement, removal, decision, proof request).
- Adds migration `104`. It creates the tables `lst_reviews`, `lst_review_replies`, `lst_review_reports` and `lst_review_limits`.
- No new permission.

## 0.10.0

- Paid placements: a business that manages an entry can buy a labelled, capped featured spot of a category, an area or the site front page through hosted Stripe Checkout. Spots are held race-safe (one buyer wins the last spot), start when the Stripe webhook confirms the payment, end after the plan's days and do not renew; one reminder mail goes out `reminder_days` before the end.
- Stripe: Checkout sessions and refunds through `api.stripe.com`; a signed, replay-safe webhook at `/p/listings/stripe/webhook` (request header `stripe-signature`). Card details never reach the site. Refunds are only made on the owner's click.
- New settings `stripe_secret_key`, `stripe_webhook_secret` (write-only), `placement_hold_minutes`, `reminder_days`, `featured_cap` and `test_mode_note`; the allowed host `api.stripe.com`; no new permission.
- New sections `placement_plans` (offers, the buyer's own spots, the leave-for-checkout page; with the prop `kind` `site` it shows the site front page spots instead); new routes `POST /checkout`, `GET /checkout/return`, `POST /stripe/webhook` and the owner routes for plans, placements and the CSV export.
- Search: a block "Featured · paid placement" above the normal results of a list filtered to one category or area; the normal results are unchanged. Set `text.ranking_path` so "How results are ranked" shows with it.
- Builder: the `by_ref` param `placed_first` now places active spots first and adds the attr `placement`.
- Admin: tabs Featured spots (spots, takings, CSV, Refund, Cancel, free spots) and Plans (owner only).
- New cron job `placements` (every 5 minutes): releases holds, ends spots, sends reminders and applies retention.
- Adds migration `105`: the tables `lst_plans`, `lst_placements` and `lst_stripe_events`.

## 0.9.0

- New settings `category_attr`, `hours_attr`, `schema_type_attr` and `summary_attr`: the entry attributes that hold category references, opening hours, the structured-data type of a category and the short summary.
- New query key `near` (16 of 16, the host maximum).
- Search: filter kinds `ref_any` (any of several categories or areas, a comma list of up to 20 ids), `rating_min` and `claimed`; `descendants` on the `area` and `ref_any` filters; the prop `q_fields` (`address`, `name`, `text`) for the search text; sorts `rating`, `reviews` and `distance` when a section lists them; the prop `ratings` shows the rating on cards; `text.ranking_path` adds a link under the result count.
- Search: a `near` point (set by an opt-in "Use my location" button, prop `near`) orders nearest first and shows the distance on cards in `km` or `mi` (prop `units`). The point is rounded to 3 decimals, never stored or logged, and a card measures to the public point of the entry.
- Saved alerts keep the `descendants` flag of a filter and the `q_fields` of the section.
- New builder source `by_ref` (entries of a category or area, with the entries below it by default); its `placed_first` param is read and ignored for now.
- Entry JSON-LD: the type of the entry's first category, `openingHoursSpecification` and `aggregateRating` (from 1 review). No `review` items are emitted. A page with no category type behaves as before.
- Index: the references of an entry, their parents, a search text and the structured-data type and hours are kept with each row; a change to a referenced category or area is applied by the next hourly run.
- Adds migration `101`: the index columns `refs`, `ancestors`, `rating_avg`, `rating_count`, `claimed`, `search_text` and `ld`. A re-index never resets the rating columns or `claimed`.
- Index: a `catchup` cron (every minute) reconciles when the index lags: the first fill one minute after install, a cut-off pass, an import, or a newest published entry that has no row. The hourly `maintain` is unchanged.
- Search: the prop `q_attrs` (up to six entry attributes) adds attributes to the search text; saved alerts keep it.
- Index: a `body`, `content` or `excerpt` value that is a short plain label (at most 64 bytes, no markup) is kept as a facet.
- The calendar file of a booked enquiry names the kind (for example "Site visit") instead of the visit word when the kind is not a viewing.
- Enquiries tab: rows of other kinds show "Book a time" instead of "Confirm viewing", and the column reads "Appointment" when the site has kinds beyond viewing, info and offer. The Inventory column "Viewings" is now "Booked".
- Digest and renewal mails carry a `List-Unsubscribe` header when the site address is https.
- README: the representative example of credit lists ten items (nine always, the last monthly payment when it differs, the optional final payment adds one).
- Contributors: sign in with an email link (single use, `signin_minutes`), a session cookie `sid` (`session_days`), "Sign out" and "Sign out everywhere", and deletion of the own account.
- Claims: an entry is claimed with a six-digit code sent to its listed email or to an address at its website domain, or by a manual check the owner decides. Free-mail, social and site-builder hosts never receive a code. A wrong code is counted and the claim is locked for 24 hours after `claim_code_tries` tries. `claim_auto_approve` chooses which verified claims need no owner; an entry has at most `claim_max_managers` managers.
- New section `contributor_dashboard` (sign-in, claim steps and account view), new template func `claimed` and new partial `claim_badge`.
- Enquiries about a claimed entry are mailed to its managers only; an entry with no manager keeps the contact person, then the owner order. Reports never go to managers.
- The admin page has the tabs Claims (approve, reject, revoke, transfer) and Contributors (delete).
- New cookie `sid` (declared in the manifest) and new settings `signin_minutes`, `session_days`, `claim_max_managers`, `claim_code_minutes`, `claim_code_tries`, `claim_auto_approve` and `claim_refused_domains`.
- New hourly job `contributors`: deletes sign-in tokens and codes 24 hours after expiry, expired sessions, notes and ended claims 30 days after the decision and unused accounts 30 days after the last sign-in, and re-derives the claimed mark.
- Suggested edits: a manager of a claimed entry suggests changes to the fields in the new setting `suggest_fields`. The owner stages one with the new run `stage_suggestion`; it then appears in core's review as "Suggested by Listings". Nothing is live before the owner publishes it, and the manager is mailed when it is.
- Add your business: the new section `listing_submit` lets a signed-in contributor propose a new entry. The Submissions tab shows duplicate hints; the sender becomes a manager of the entry when it is published.
- The admin page has the tabs Edits and Submissions (Stage for review, Open in editor, Mark declined with a note).
- Suggested edits check the categories a manager adds (published, not a listing type); a bad one is refused. A `*_attr` setting that collides with `category_attr` no longer makes "Add your business" fail.
- `suggest_fields`: an empty setting offers every field; a list with no valid key offers none (a typo no longer widens it).
- Edits tab: Stage marks the version of the suggestion the owner saw; if the manager sent a newer one meanwhile, the owner is told to reload instead of the new version being marked as staged.
- Suggested edits: the form compares what is sent back with the current value as the form shows it, and does not offer a field that cannot survive the round trip (a text with a line break or over its limit, hours with short or repeated day names, more than three categories, more than 20 lines). Sending a form unchanged is "no changes".
- A staged submission links to a published entry only within 30 days, only when staged before the entry was published, and only when its phone matches (if it has one); undecided `sent` rows are declined after 30 days by the `contributors` job.
- Outcome mails: a change is live, a change or new entry was not published or added (with the owner's note), a new entry is listed, and the owner is told when something waits.
- The hourly job `contributors` also deletes decided suggestions after 90 days and decided submissions after 30 days, and keeps an account while it has one waiting.
- Adds migrations `102` and `103`.
- Adds the dependency golang.org/x/net (public suffix list).
- No new permission.

## 0.8.0

- Every form whose slug starts with `listing-` is an enquiry form. Its kind is the field `kind` or, when that is missing, the slug suffix.
- The staff mail carries every text answer of the form (the consent answer is left out and uploaded files are counted).
- New settings `reply_info`, `reply_test_drive`, `reply_finance` and `reply_part_exchange`: the auto-reply text for that kind. The confirmation mail of a kind other than the default says appointment.
- The Enquiries tab filters by kind and shows a count per kind; the Inventory tab shows the enquiry counts per kind.
- The section `payment_estimate` has a full mode, chosen with `disclosure: "full"` or by setting `credit_apr`. It takes the prop `price` for a page without an entry and is now also a page block (listed in `render_page.sections`).
- New settings `credit_apr`, `credit_fees`, `credit_final_payment_percent`, `credit_terms`, `credit_min_deposit_percent`, `credit_statement` and `credit_frn`; new template func `credit_statement`; the func `payment` gives `credit_*` fields.
- Entry JSON-LD: the status `reserved` (and any other shown status) is LimitedAvailability, and a document with a specific root type keeps its type and gains `offers`.
- Adds migration `007` (a format check on the enquiry kind and an index on it).
- No new permission.

## 0.7.0

- A search filter can take `options: "auto"`: the options are the distinct values of the published entries with a count each (zero counts hidden), or evenly spaced steps for a number filter. The counts follow the other active filters. With no filter active the lists are cached in kv and renewed when the index changes.
- A filter can set `depends_on` to another select filter. Its select is disabled until the parent has a value, lists only the options under that parent, and its options carry `data-parent` for a theme that filters them live.
- New filter kinds `min` (the same as `range`) and `max` (at most the chosen value), and new filter props `step`, `option_text`, `thousands` and `pending`.
- A filter `attr` can be a dotted path of up to three levels, for example `size.value`.
- An alert saved from such a section keeps the same conditions in its digest.
- No new permission, setting or migration; the plugin keeps the kv keys `index_version` and `facets_<hash>`.

## 0.6.0

- Adds six page-builder sources: `latest`, `featured`, `similar`, `by_contact`, `by_area` and `archived`. They never return hidden statuses, and all but `archived` leave out archived statuses.
- Adds the section `payment_estimate` (a mortgage payment estimate, estimate only, not advice) for themes to dispatch, with a form that works without scripts through a public page.
- Entry JSON-LD becomes a `RealEstateListing` with `offers`, availability and `datePosted`; a map point is published rounded to two decimals unless the entry's precision is `exact`.
- Adds the permission `builder.data`, the settings `payment_deposit_percent`, `payment_rate_percent` and `payment_years`, the template func `payment`, the public route `GET /payment`; no migration.

## 0.5.0

- Adds the section `listing_map`: a map of the search results, of one entry, or of the office point.
- Adds a Map toggle and a split view next to the results of a search section.
- Vendors Leaflet 1.9.4 and markercluster 1.5.3 with their licences; they load only on pages that hold a map.
- Adds a geocoding queue: the cron job `geocode` turns saved addresses into points, with Nominatim by default or MapTiler or Geoapify with a key.
- An entry with the precision area shows a precision circle, not its exact point.
- Adds the settings `tile_url`, `tile_attribution`, `geocoder`, `geocoder_key`, `site_host`, `office_address`, `default_location_precision` and `area_radius_m`.
- Adds the permissions `http.fetch` and `site.scripts`, and `allowed_hosts` for the three geocoders; the owner grants them.
- Adds the Map tab with Retry and Queue all.
- Adds migration `006_geocode.sql` (geocode cache, queue, map pages, `address_hash`).

## 0.4.0

- Adds email alerts for saved searches: an "Email me new matches" form in `listing_search`, double opt-in, instant, daily or weekly digests, and a manage view in the new section `listing_alerts`.
- Mails new matches, price decreases and entries back on the market; hidden and archived entries are never mailed.
- Every alert mail ends with manage and unsubscribe links; unsubscribing deletes the alert at once. Unconfirmed alerts are deleted after 7 days; a confirmation is asked again after 12 months and the alert is deleted 14 days later without an answer.
- Sign-ups are limited per visitor, per network and per email address, and a digest run stays within the hourly mail quota (cron `alerts`, every 15 minutes).
- Adds the owner-only Alerts tab and fills the Alert matches column of the Inventory tab.
- Adds the permission `client.key` (sign-up limits only; keyed hashes are stored, never an address), the settings `alerts_path`, `alert_frequency`, `alerts_digest_per_run`, `alerts_per_visitor_day` and `alerts_per_network_day`, the query key `t` and the migration `004_alerts.sql`.
- The site address must be set for alert mail links. There is no `List-Unsubscribe` header: the mail interface takes none.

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

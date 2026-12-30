# listings

Entries with a price, status and place: search with filters, a map, email alerts for saved searches and builder sources.

This release keeps an index of every published entry of the content types you choose, gives the owner and editors an Inventory tab to look at it, routes the enquiries sent from an entry page, adds a search section for pages and lets visitors save a search as an email alert. A map section shows the results and single entries on a map. The names the parts agree on are fixed in [CONTRACT.md](CONTRACT.md).

## Use

1. Install the plugin from Admin > Settings > Plugins and grant the permissions it asks for.
2. In the plugin's **Settings** tab, name the content types to index (`schema_slugs`, default `listing`), the currency and, if your content type uses other field names than the defaults, the field behind each `*_attr` setting.
3. Open Plugins > Listings. The **Inventory** tab lists the entries in the index, newest first, 50 a page. Filter by name, status and market. Each row shows the status, the price (with the previous price when it changed), and the days since the entry was published. Enquiries and Booked count the enquiries of the entry and those with a confirmed appointment; Alert matches counts the alert mails that named the entry. The **Enquiries** tab is the inbox (see Enquiries below). The **Alerts** tab (owner only) lists the alerts with the email masked and lets the owner delete one; see Alerts below.
4. **Export CSV** shows an address to copy: the page cannot download a file, so paste the address into a new browser tab. The file follows the filters on the page.
5. The index fills by itself: a check that runs every minute reads every published entry about a minute after install, and picks up entries that were created without the site noticing (by the command line or an import). The hourly run checks everything again. The Inventory tab says so while it is empty.

**Roles.** The owner and the editors see the same page, except that only the owner can export the enquiries as CSV and only the owner sees the Alerts tab.

## Enquiries

The form named by `enquiry_form` (default `listing-enquiry`) carries the enquiries, and so does every other form whose slug starts with `listing-`. Each submission is recorded in the inbox and mailed once.

- **Kinds.** An enquiry has a kind: the form field `kind` when it is a valid id (a lowercase letter, then letters, digits or underscores, up to 32 characters), else the slug suffix (`listing-test-drive` gives `test_drive`), else `enquiry`. The form named by `enquiry_form` keeps an empty kind unless it sends the field.
- **Replies by kind.** The settings `reply_info`, `reply_test_drive`, `reply_finance` and `reply_part_exchange` set the auto-reply text for that kind. A confirmation mail for a kind other than the default says appointment.
- **Job applications.** A form that sends the hidden field `kind` with the value `application` gets the reply "Your application was sent", and the reply says the employer answers the candidate directly. The employer mail labels the file link "Download CV".
- **Mailed fields.** The staff mail lists every text answer of the form. The consent answer is left out and uploaded files are only counted.

- **Recipient.** An enquiry sent from an entry page goes to that entry's contact person when the contact is published and has a valid email. Otherwise it goes to the owner address. An address typed into the form is never used as a recipient; it is used only for the auto-reply to the sender.
- **Owner copy.** With `owner_copy` on, the owner address also gets a copy of an enquiry mailed to a contact person.
- **Auto-reply.** The sender gets a short acknowledgement when the enquiry came from an entry card. A mailbox gets at most 3 auto-replies a day (UTC), and `name+tag@` counts as `name@`; an applicant's "Your application was sent" mail is not limited. The staff mail is always sent, and the extra replies are marked `rate_limited`.
- **Lead mail.** The staff mail of this plugin is the lead mail. Its subject names the kind and the entry: `Test drive: <entry>`, `Question: <entry>`, `Finance: <entry>`, `Part exchange: <site name>`; a lead with no entry names the site (its title in site settings). Kinds the plugin does not know read `Enquiry`. Hatamoto also sends its own form notification for every form, to the form's notify address, else the site's Notification email, and a plugin cannot switch that off. To get one mail per lead, set the notify address of your other forms (the contact form) and leave the site's Notification email empty.
- **Staff mail.** It carries the name, email, phone and message in its text, because the mail has no reply-to header.
- **Statuses.** New, Contacted, Appointment booked and Closed. Staff set New, Contacted and Closed; Appointment booked is set by Confirm.
- **Confirm.** Staff pick a time, read in the site's time zone (Settings), and the inbox shows it in that zone. Question rows have no confirm action. The plugin mails the enquirer a confirmation with a calendar link, `/p/listings/ics/<token>`. The link is valid for 30 days: a tampered link answers 404, an expired one 410.
- **Inbox.** The **Enquiries** tab lists enquiries newest first, 50 a page, with filters for status, kind and entry and a count per kind. The name and email are read from the core submission when the page opens; the tab also shows a copyable submission id to find it under Forms > submissions.
- **CSV.** The owner can show the address of the CSV export, copy it and open it in a new tab. Editors do not see it.

## Search

Add a **Listing search** section (`listing_search`) to a page to show the entries of the index with filters, a sort order, a grid or list view and paging. The visitor's choices travel in the address of the page (a plain GET form), so the page works without JavaScript and a result can be shared or bookmarked. Only a page that holds this section is served uncached; every other page of the site stays cached.

The section is set with props:

- `filters`: a list of `{key, attr, label, kind, options, any, schema}`. `key` is one of `f1` to `f6`, `type`, `area`, `min` or `max`. `min` and `max` are a price range in whole currency units and need no `attr`. `area` is a select of the published entries of the content type `schema` (default `area`). For the other keys `attr` names the entry field to test and `kind` is `select` (equal to the chosen value), `range` (at least the chosen value) or `bool` (a checkbox, true). `options` is a list of `{value, label}` or plain values; `any` is the label of the empty choice. At most 10 filters, 50 options each.
  - `kind` also takes `max` (at most the chosen value) and `min` (the same as `range`). `attr` may be a dotted path of 1 to 3 names, each starting with a letter and holding lower-case letters, digits and `_`, for example `size.value`; a path is read from the section props only, never from the address.
  - `options: "auto"` (on a select, `range`, `min` or `max` filter, not on `area`, `min`/`max` price or `bool`) lists what the index holds: the distinct text, number or true/false values of the published entries with the number of entries each, A to Z without regard to case and numbers ascending, hidden statuses left out, values of more than 100 characters, lists and objects skipped, at most 200 options. A number filter lists steps from the lowest to the highest stock value, spaced by `step` (a number as text, default "1"; widened to keep at most 200). Counts follow the other filters in use, leaving out the filter's own value. `option_text` writes the label with `{v}` and `{n}` (default `{v} ({n})` for a select, `{v}` for steps), `thousands` is one separator character for step numbers, and `pending` is the empty choice of a dependent select while its parent is empty.
  - `kind` also takes `ref_any`, `rating_min` and `claimed`, which need no `attr` and are used on `f1` to `f6`. `ref_any` is a select of the published entries of the content type `schema` (default `category`, at most 200 options) and matches an entry that holds any of the chosen ids in its category or area references; the address may carry a comma list of up to 20 ids, and the select then shows them as one extra choice. `rating_min` keeps entries with at least one review and an average of at least the chosen number (`options` lists the numbers). `claimed` is a checkbox that keeps claimed entries only.
  - `kind` also takes `within_days`, `range_at_least` and `multi`, on `f1` to `f6` (`multi` also on `type`). `within_days` needs no `attr` and keeps only options that are whole numbers from 1 to 365; it matches entries listed in the last N days. `range_at_least` needs `attr` (the lower end) and `attr_max` (the upper end) and matches an entry whose upper value is at least the chosen number, or its lower value when it has no upper one; an entry with neither as a number never matches. `multi` needs a static `options` list (`"auto"` drops the filter) and matches any of several chosen options, sent as one comma list of at most 8 listed values; it works on single-value and list attributes. Without JavaScript the multi select offers the current combination and each way to add or remove one option, so several values are picked one submit at a time; a theme script may show checkboxes that write the comma list. A list value over 256 bytes is not indexed, so entries with more than that in one list attribute are missed by `multi`.
  - `descendants: true` on an `area` or `ref_any` filter also matches entries below the chosen entry (its children, their children, up to 8 levels). Without it the filter matches the chosen entry only, as before.
  - `depends_on` (a filter key, on an auto select keyed `f1` to `f6` or `type`) names a parent select keyed `f1` to `f6` or `type` that has no parent itself. The child is disabled with no parent value, and with one it lists only the options under that parent; a child value that does not exist under its parent is dropped before the search runs. Anything else is ignored.
- `fixed`: fields that are always applied, as a field name and a value or a list of values, for example `{"market": "sale"}`. Fixing the status field to archived statuses (`archived_statuses`) makes an archive page.
- `sort`: `{"options": ["newest", "price_asc"], "default": "newest"}`. The ids are `newest`, `oldest`, `price_asc` and `price_desc`; a section can also list `rating` (best average first, unrated entries last), `reviews` (most reviews first) and `distance` (nearest first, only with a `near` point; without one the default order applies). Without a list the four price and date orders are offered.
- `labels`: a status value to `{label, tone}`; the tone is `neutral`, `positive`, `warning` or `muted` and becomes the class `lst-tone-<tone>`.
- `per_page`: 1 to 48; the setting `per_page` applies when it is missing.
- `text`: your own words for the section (search button, sort names, "Previous", "Next", the count with `{n}`, the reduced badge, the enquiry link and the similar link). Missing words use neutral English defaults. The key `alert_all` is the title of an alert made with no filter chosen (default "All listings"); `listing_alerts` takes the same key. The keys `alert_frequency` (default "How often", the name of the Daily and Instant group), `pages` (default "Pages", the name of the page links) and `page` (default "Page {n}") name those controls for screen readers.
- `similar_path`: the path of the live search page, for the link on archive cards.
- `q_attrs`: up to eight entry attributes (dotted paths allowed) that the search text also matches, case-insensitively, in addition to `q_fields`. Every word of the search text must match one of the searched fields or attributes. Saved alerts keep them.
- `q_fields`: which fields the search text looks at, any of `address` (address, town and postcode, the default), `name` and `text` (the summary and the names of the entry's categories).
- `ratings`: `true` shows the average with stars and the number of reviews on each card, or the "no reviews" word for an unrated entry.
- `units`: `km` (default) or `mi`, the unit of the distance on cards. The site has no locale the plugin can read, so it is set here.
- `near`: `true` shows a "Use my location" button when the page also holds a results map. Without JavaScript or location access the button stays hidden and the area select is the way to narrow by place.
- `text.ranking_path`: a site path; when set, a link ("How results are ranked", the text key `ranking`) is shown under the result count.

Example props:

```json
{
  "filters": [
    {"key": "area", "label": "Place", "any": "Anywhere"},
    {"key": "min", "label": "From"},
    {"key": "max", "label": "To"},
    {"key": "f1", "attr": "size", "kind": "range", "label": "Size", "options": [1, 2, 3]},
    {"key": "type", "attr": "kind", "label": "Kind", "options": [{"value": "semi", "label": "Semi"}, {"value": "flat", "label": "Flat"}]}
  ],
  "fixed": {"market": "sale"},
  "sort": {"options": ["newest", "price_asc", "price_desc"], "default": "newest"},
  "per_page": 12
}
```

The query keys are `q`, `min`, `max`, `area`, `type`, `sort`, `page`, `f1` to `f6`, `view` (`grid`, `list` or `map`), `t` and `near`. `near` is `lat,lng`, set by the near-me button after a click; it is rounded to three decimals (about 100 m), range checked, used only to order and measure this request, and never stored or logged. It counts only when the section lists the `distance` sort; with it and no `sort`, the order is nearest first. The distance on a card is measured to the point the plugin publishes for that entry (an entry with an area precision shows a distance to its rounded point, never to the stored one) and no coordinate is put in the page. An auto select accepts any plain text of up to 100 characters; an auto number filter accepts any number. A value the section does not allow (an unknown sort, a key that is not a filter, a number that is not a number, an option that is not listed) is ignored. The search text `q` matches the fields chosen by `q_fields` (by default the address, town and postcode fields) as plain text; it is never sent to a geocoder.

Every option of a dependent select carries `data-parent` with its parent's value, and the section holds no script. A theme can add a small script that shows only the options of the chosen parent as it changes; without it the form still works through a plain GET. The dependent select is never disabled, its empty choice uses the any label, the `pending` prop is rendered as `data-pending` on the select, and a dependent value counts on its own when the parent is empty.

Example with dependent and nested filters:

```json
{
  "filters": [
    {"key": "f1", "attr": "brand", "label": "Brand", "options": "auto", "any": "Any brand"},
    {"key": "f2", "attr": "series", "label": "Series", "options": "auto", "depends_on": "f1", "pending": "Pick a brand first"},
    {"key": "f3", "attr": "size.value", "kind": "max", "label": "Up to", "options": "auto", "step": "10000", "thousands": ","},
    {"key": "f4", "attr": "year", "kind": "min", "label": "From year", "options": "auto"}
  ]
}
```

Each card shows the photo, the name with a link to the entry, the place, the price and the status. A card shows a "reduced" badge only when the previous price is higher than the price. When nothing matches, the section offers up to three links that each drop one filter, the one that gives the most entries first. A page that shows only archived statuses has no enquiry link; each card links to the similar-entries page instead. The entry's link and photo come from the index, so an existing install fills them within one hourly run after the update.

## Feed

Every live search section (not an archive) links the RSS feed of its search. `GET /p/listings/feed?s=<token>` answers RSS 2.0 with the 50 newest matches, newest first. The route asks for `Cache-Control: public, max-age=300`, but the plugin declares a cookie, so the host makes the response private and uncacheable (`Vary: Cookie`): every poll reaches the plugin. The token is the section's saved search, signed with the plugin's key under its own domain: it holds only the public search terms, never expires, and is not accepted as an alert sign-up field (nor the reverse). A missing, bad or changed token answers 404, as does a token for a page that is gone; an unknown site address or a host error answers 503.

## Map

Add a **Listing map** section (`listing_map`) to a page. Its `mode` prop is `results` (default) or `point`:

- `results` shows the entries the page's search matches, with price chips and clusters. Next to a Listing search section it sits beside the results on wide screens, and the search section gets a Map toggle on narrow ones. A page without JavaScript shows the list; `?view=map` shows a note instead of a map.
- `point` shows one point: the `office_address` setting, geocoded within a few minutes of a change.

A theme can show the map of one entry by dispatching the section with `{entry: id}`; the template function `plugin_listings_geo` gives the `lat,lng,radius` text of an entry, empty when it has no point.

Leaflet and the map script load only on pages that hold a map and on entry pages of the configured content types, never site-wide. They need the `site.scripts` permission; without it the list and search keep working and there is no map. The map is off when `tile_url` is empty.

Tiles come from `tile_url` (OpenStreetMap by default) and the credit from `tile_attribution`; the credit is always visible on the map. The OpenStreetMap tile server is for light use: a busy site should use its own tile host or a provider with a key. Add the tile host to your privacy page: visitors' browsers request tiles from it.

Addresses are turned into points only when an owner or editor saves an entry. The save queues the address; a cron job runs every 5 minutes and sends at most one request a second, with a User-Agent that names the site host. Answers are cached by the normalised address, so equal addresses cost one request, and a miss is retried after 24 hours. Busy sites: set a MapTiler or Geoapify key (`geocoder_key`). A manual latitude and longitude pair on an entry always wins and is never geocoded. An entry with the precision `area` shows a circle of `area_radius_m` metres at a point that is offset from the real one, never the exact point. Leave latitude/longitude empty on area entries: those attributes are public on the entry; the geocoded point stays in the plugin.

The **Map** tab of the admin page shows the geocoder, the queue and the entries whose address was not found, with a Retry button on each row. **Queue all** queues every published entry without a point (up to 500 a time); use it for imported or seeded entries, which are not geocoded on import.

## Alerts

A search section shows an "Email me new matches" form under the result count. The page that holds the `listing_alerts` section (the `alerts_path` setting, default `/alerts`) shows the manage view, and an "all entries" sign-up form when opened without a link from a mail. The site address must be set in the site settings: mail links are absolute, and without the address a sign-up says that the site address is not set, logs a line for the owner and mails nothing.

- **Double opt-in.** A sign-up stores a pending alert and mails a confirm link. Nothing else is sent until the alert is confirmed. Sign-up results land on `#lst-alerts-message`, the status line, which takes focus. The confirm page lives on the page that holds the `listing_alerts` section, so the confirm link needs that page on the site. Opening the confirm link shows the alert with one Confirm button; pressing it turns the alert on. Opening a link changes nothing, because mail scanners open links. The Unsubscribe link opens a page with one Unsubscribe button, and the Manage alerts link opens the list of alerts with a button for each change.
- **Frequencies.** `instant` (at every 15-minute run), `daily` (the first run from 08:00 site time, once a day) and `weekly` (the same, on Mondays). The default is the `alert_frequency` setting. The alerts page can change the frequency; to change the filters, save a new search.
- **What is mailed.** New entries that match since the last check, price decreases and entries back on the market (status changed from an archived status or `under_offer` to one that is neither). Entries with a hidden or archived status are never mailed. A mail shows up to 12 entries and the number of the rest, with a link to the search when the alert has one.
- **Every mail** names the site and its address and ends with two links, "Manage alerts" and "Unsubscribe". Digest and renewal mails also carry `List-Unsubscribe` and `List-Unsubscribe-Post: List-Unsubscribe=One-Click` headers when the site address is https, so the Unsubscribe button of a mail client deletes the alert at once.
- **Unsubscribe** deletes the alert and the record of what it mailed at once. "Delete all my alerts" deletes every alert of the same mailbox.
- **Yearly confirmation.** An alert confirmed over 12 months ago gets one mail asking to keep it. It is deleted 14 days after that mail unless it is confirmed again.
- **Limits.** Sign-ups are capped per visitor and per network and day (`alerts_per_visitor_day`, `alerts_per_network_day`), and per email address: one unconfirmed alert in 24 hours and 10 alerts in all. Every refusal that depends on the email address answers like success, so the form cannot be used to find out which addresses have alerts.
- **Mail quota.** One run mails at most `alerts_digest_per_run` recipients and at most three quarters of the hourly quota (default 360 recipients) less the alert mails of the last hour. It stops at the first refusal by the quota; the rest go out in the next run. A confirm mail the quota refused at sign-up is sent by the next run.
- **Pseudonymous keys.** The permission `client.key` gives the plugin a keyed visitor identifier and a keyed network identifier per request. They are used only for the sign-up limits and stored only as keyed hashes.

## Contributors

A contributor is a person who signs in with an email link and claims an entry to manage it. Only the managers of a claimed entry receive its enquiries. Put the section `contributor_dashboard` on a page (for example `/account`) to show sign-in, the claim steps and the account view; the plugin adds no page of its own. Claiming does not change the position of an entry in results or its reviews.

- **Sign in.** The visitor enters an email address and gets a link that works once, for `signin_minutes` (default 15). Opening the link changes nothing (mail scanners open links): the page it leads to shows a "Finish signing in" button, and that button signs the visitor in. The session is the cookie `sid` (declared in the manifest; the browser name is `hmp_listings_sid`, HttpOnly, SameSite=Lax; the host adds `Secure` when the site is served over HTTPS) and lasts `session_days` (default 30). "Sign out" ends the session; "Sign out everywhere" ends every session of the contributor. Every `/c/*` POST must come from a page of this site: its `Origin` header (or `Referer` when there is no `Origin`) must be the site address, otherwise the answer is 403. This stops another site from posting a sign-in link someone else asked for into a visitor's browser (login CSRF); it needs no script and no extra cookie. A contributor row is created only when a link is used. The link, the session id and the codes are never logged.
- **Claim methods.** From a page that holds the section in `claim` mode (the badge links to `/claim?t=<entry id>`) a signed-in contributor picks one of three checks. A code to the public email the entry lists (the address is shown masked and never typed by the claimant). A code to the contributor's own address, when it is at the entry's website domain (the registrable domain, so `a@other.co.uk` does not match `site.co.uk`). A manual check: the contributor writes a note about their role and the site owner decides.
- **Refused domains.** Free-mail, social and site-builder hosts, and the domains in `claim_refused_domains`, never receive a code, on either code method (an entry whose public email is at such a host can only be claimed by a manual check). The shipped list cannot be shortened.
- **Codes.** Six digits, valid for `claim_code_minutes` (default 15), kept only as a keyed hash. After `claim_code_tries` wrong tries (default 5) the claim is locked for 24 hours. At most 3 codes are mailed for one claim in 24 hours.
- **Approval.** `claim_auto_approve` decides which verified claims are approved without the owner: `listed_and_domain` (default), `listed` or `none`; a manual check always waits for the owner. When the entry already has a manager, a new verified claim waits for the owner too, and the current managers are told that someone asked, without a name. An entry has at most `claim_max_managers` managers (default 3). The owner can approve, reject, revoke or transfer (make one claim the only manager) in the Claims tab.
- **Enquiries.** An enquiry about a claimed entry is mailed to its managers only. An entry with no manager follows the earlier order: its contact person, then the site owner. Reports about an entry (`kind` `report`) never go to managers. The `routed` value of the enquiry is `contributors` for the first case.
- **Template.** The func `claimed` (argument: the entry id) gives `1` for an entry with a manager and an empty string otherwise, for example to hide a message form. The partial `claim_badge` (input `.id`, the entry id) prints "Claimed" or an "Is this yours? Claim it" link to `/claim?t=<id>`; a theme that uses another path writes its own markup with the func. The reviews block shows the same line when its prop `claim` is set.
- **Section `contributor_dashboard`.** Modes: `dashboard` (default: the account view with the entries the contributor manages), `claim` (the claim steps for the entry in `t`) and `signin` (the sign-in form; every mode shows it when nobody is signed in). The words are the keys of the prop `text`, each overriding the default: `signin_title`, `signin_note`, `email`, `send`, `finish_title`, `finish`, `signed_in_as`, `signout`, `signout_all`, `delete`, `delete_confirm`, `account`, `claimed`, `new_messages`, `reviews`, `no_claims`, `state_pending`, `state_waiting`, `claim_title`, `how`, `via_domain`, `via_listed`, `via_manual`, `note`, `send_code`, `code_title`, `code_note`, `code`, `confirm`, `verified_text`, `fairness`, `waiting_text`, `locked_text` and one word per answer: `sent`, `signed_in`, `signed_out`, `deleted`, `code_sent`, `no_listed`, `no_domain`, `already`, `busy`, `bad_code`, `expired`, `gone`, `limit`, `locked`, `mail_failed`, `no_claim`, `note_needed`, `unavailable`, `verified`, `wait`, `waiting`, `full`.
- **Suggested edits.** A manager of a claimed entry sees an "Edit details" view in the dashboard and can suggest changes to the fields in the setting `suggest_fields` (a name, address, location or trading status is never offered). A field the form cannot hand back unchanged is not offered for that entry: a text with a line break (the form has no multi-line box), a text longer than the form accepts, hours that are not one row per day (days as `mon`..`sun` or full names), more than three categories, more than 20 lines. Nothing is live before the owner publishes: the suggestion waits in the Edits tab, where the owner sees the current and the suggested value of each field. "Stage for review" starts the run `stage_suggestion`; the change then appears in core's review as "Suggested by Listings", and when the owner publishes it the manager is told it is live. "Mark declined" needs a note, which is mailed to the manager. When suggested edits are off on the site, the tab says so and the owner uses "Open in editor" to copy the changes.
- **Add your business.** The section `listing_submit` (props `category_schema`, `area_schema`, `signin_path`, `text`) lets a signed-in contributor propose a new entry. The Submissions tab lists them with a hint when the name and postcode or the phone number match an entry or another submission; the owner stages, or marks one declined with a note. Nothing is live before the owner publishes it. When the staged entry is published, the sender becomes its manager.
- **Posting entries.** Give the section `listing_submit` a prop `fields` (a list of `{attr, kind, label, required, options?, max?}`, kinds `text`, `textarea`, `select`, `multi`, `number`, `date`, `url` and `bool`; a kit ships the list) plus `fixed` (values set on every new entry), `days_attr` (the date field set to today plus `days`, default 30) and `signin_path`, and a signed-in contributor fills the form, previews it and sends it. The name is the form's own field. Nothing else changes for a section without `fields`. A post with image markup (an `img` tag, a markdown image, a `data:` address, also escaped or encoded) is refused at send with the text `image_markup`: it stays a draft and no credit is spent. A post that has no link-like text outside `apply_url`, passes `submit_hold` and has an `apply_url` on a known host is queued; the cron job `pending` offers it to the run `publish_entries`, and the entry is live a few minutes later with the address `<name>-<post number>`. `submit_hold` decides which posts wait for the owner: `first` (a contributor's first post), `all` or `none`. While `hold_new_link_hosts` is on (the default), a new post whose `apply_url` host is neither the site host nor the host of a live entry waits too (reason `new_link_host`); Approve queues it, and the post shows the text `post_held_link`. Bare domains, email addresses, phone numbers and payment wording in text are not detected as links; the Report form is the backstop.
- **Post page words.** The prop `text` of `contributor_dashboard` and `listing_submit` takes `finish` and `finish_title` (the Finish signing in button), `signed_in`, `signin_limit` (shown to a visitor over the daily sign-in limit), `step_form` and `step_preview` (a step line on the form and the preview) and `cost_note` (a line about the cost). The last three are empty by default and print nothing until set. A credits block reads `balance_one` and `feature_balance_one` for one credit and one upgrade left. Search cards take `featured_tag` (default "Featured").
- **Long text fields.** The page that holds the post form loads `assets/post.js` through the page head. It turns the marked long text inputs into multi-line boxes and needs the `site.scripts` permission; without it the form is a single line and still works.
- **Waiting for you.** Posts that wait (a link in another field, a link to a new site, a text edit, or `submit_hold`) are in the Submissions tab under "Waiting for you" (owner only). The owner approves a clean post, stages one for review (it then reads "Review in Changes" and is decided in core's review) or rejects it.
- **Automatic updates.** The run `publish_entries` has a standing rule: it may set `status`, `valid_through`, `featured` and `featured_until`, create entries of the content type `listing` and carry one web link in `apply_url`. The owner allows it on the Automatic updates tab, and has to allow it again after every update of the plugin that changes the rule (approval is needed after every update). Until then posts stay queued and move to Waiting for you after a few minutes. The automatic publish needs a host that honours `read_store` (SDK 0.34 or newer); on an older host every post goes to owner review after 150 seconds.
- **Close, renew, expiry.** A contributor closes or renews a live entry from the dashboard (`POST /c/entry/{id}/{action}`; the prop `submit_path` of the dashboard is the form page for Edit). An entry past `valid_through` closes on its own at the next minute; an entry with the status `filled` is never closed or reopened. Renewing sets the end date to the later of today and the old end date plus the post's days, and reopens the entry. Dates are UTC.
- **Ownership.** A contributor owns an entry made from their post through an approved claim of method `submission`, written when the entry goes live and linked by its address only (never by name, phone or postcode). Only the managers of that claim edit, close or renew it. Revoking the claim removes the rights; the entry still expires. Deleting an account removes its claims and posts, not the entries.
- **Owner tabs.** Edits, Submissions, Claims (waiting, approved and rejected, with the manual-check note, who asked, and Approve, Reject, Revoke and Transfer) and Contributors (masked address, created, last sign-in, open claims, and Delete). Both are for the owner only; addresses are masked.
- **Delete.** A contributor can delete their own account from the dashboard, and the owner can delete any account. Sessions and claims go with it, and the entry stops being claimed when it had no other manager.
- **Hourly job `contributors`.** Deletes what the retention rules below say and re-derives the claimed mark of every entry.

## Paid placements

A business that manages an entry can buy a featured spot: its entry is shown in a labelled block above the normal results of one category, one area or the site front page. The site owner sets this up under Admin > Listings > Plans and Featured spots. Nothing is bought from an entry's own page; the offer lives on a page of your choice with the `placement_plans` section.

- **Plans.** A plan has a title, a scope kind (`category`, `area` or `site`), the scope ids it sells (empty for `site`), a length in days, a price, a currency and a number of spots. Spots are numbered, and two buyers can never take the last one: the database refuses the second. A plan with placements keeps its scope kind; a plan is retired, not erased, because placements point at it.
- **Buying.** A signed-in contributor with an approved claim picks an entry and a spot in the `placement_plans` section and presses "Hold this spot and pay". The spot is held for `placement_hold_minutes` (30 to 120), the visitor lands on a "You are leaving for secure checkout" page on your site and then on hosted Stripe Checkout. Card details never reach this site and no page has a card field. A held spot that is not paid is released by the `placements` job a few minutes after Stripe closes the session.
- **Starting.** The spot starts when Stripe confirms the payment (the webhook), not when the visitor comes back. The price, currency and plan are the ones stored on the held spot, never values sent by the browser. A payment that arrives after the hold was released is recorded and shown as "paid, not placed" so the owner can refund it. Refunds are never automatic.
- **No queue and no renewal.** A full plan shows "Full until <date>". A spot ends after the plan's days and does not renew by itself. The business gets one reminder mail `reminder_days` before it ends.
- **Owner tools.** Featured spots lists spots (active, ending soon, held, past), shows this month's takings, exports the list as CSV (no email address, no session, no payment secret) and offers Refund (the whole payment, on Stripe) and Cancel. "Give spot" creates a free spot for an entry through the same cap and the same one-spot-per-entry rule; it shows as `comp`. Plans lets the owner add, change and delete plans.
- **Display.** On a list with a category or area filter set to exactly one value, no search text and no other filter, up to `featured_cap` placed entries of that scope appear first in their own block, labelled "Featured · paid placement". The normal results below are unchanged: same cards, same order, same ratings, no duplicates removed. A parent category never inherits the spots of its children. A `placement_plans` section with the prop `kind` set to `site` shows the spots of kind `site` instead of the offers. An entry that is unpublished or in a hidden or archived status is paused: it is not shown, and the spot keeps counting down.
- **Home section.** The plain section `placed_entries` (prop `scope` `home`) shows the active spots of the site front page, at most `featured_cap`, each with the label "Featured · paid placement". It renders nothing when no spot is active. With `text.ranking_path` (and optionally `text.ranking`, default "How results are ranked") it also links the ranking page while a spot is active. It is not in the `render_page` list, so the page that holds it stays cached; the list is cached for five minutes and refreshed when a spot starts, ends, is cancelled or refunded.
- **How results are ranked.** Every list that shows a featured block must say so. Set `text.ranking_path` and `text.ranking` on the section so that "How results are ranked" is shown with the block; the `placement_plans` section with `kind` `site` takes the same props.
- **Builder.** The `by_ref` source with `placed_first` on (the default) puts the active placements of the entry in front, adds the attr `placement` with the same label to those items, removes them from the tail and keeps the order of the rest. At most one extra query, none for the other sources.
- **Stripe setup.** Set `stripe_secret_key` (a restricted `rk_` key that can write Checkout Sessions and Refunds, or an `sk_` key) and `stripe_webhook_secret`. In Stripe add a webhook endpoint at `https://<your site>/p/listings/stripe/webhook` for the events `checkout.session.completed`, `checkout.session.async_payment_succeeded`, `checkout.session.async_payment_failed` and `checkout.session.expired`. While a test key is set and `test_mode_note` is on, the Featured spots tab says "Stripe test mode is on."; use test mode to try the flow before you go live. The keys are write-only and never logged or returned.
- **What the buyer sees.** Prices, the length, how many spots are left, their own spots ("Featured until 6 January", "Payment pending", "Ended", "Refunded"), the reminder and no-renewal copy, and "Receipt sent by Stripe". You buy position in a labelled block, never ratings or reviews.

## Credit plans

The site owner can sell credits instead of featured spots. A credit pays for one new entry or one renewal; a featured credit features one entry for the days its plan names. The owner sets this up under Admin > Listings > Credits and sales, and puts the offer on a page of their choice with the `placement_plans` section and the prop `kind` set to `credits`. The block belongs on the page that holds the post form, before `listing_submit`, and on the pricing page.

- **Plans.** A plan has a title, a price, a currency, a number of entry credits (0 to 100), the days each entry runs (1 to 365), the days of featuring it grants (0 to 366), an order and an on-sale switch. A plan that sells no entry credits must name featured days: it grants one featured credit. A plan is retired, not erased, because sales point at it. The tab lists each plan with how many were sold, this month's takings per currency and the live and featured entry counts.
- **Buying.** A signed-in contributor picks a plan (and, with an entry plan, an optional featured upgrade of the same currency) and presses "Continue to payment". The visitor lands on a "You are leaving for secure checkout" panel and then on hosted Stripe Checkout, with promotion codes allowed. Card details never reach this site and no page has a card field. The price and currency are read from the plan on the server, never from the form, and a contributor can start 10 checkouts a day. `stripe_tax` and `stripe_invoices` switch on Stripe's automatic tax and invoice creation for these checkouts.
- **Granting.** Credits are granted once, when Stripe confirms the payment (the webhook, the same endpoint and the same four `checkout.session.*` events as paid placements), never when the buyer comes back. A replayed event grants nothing. A total below the price of the sale, with no Stripe discount (`total_details.amount_discount`), is a mismatch and grants nothing; a higher total (tax) grants. Credits last 12 months from the payment.
- **Spending.** While at least one active entry plan is for sale, a new post and a renewal each spend one credit from the contributor's soonest expiring grant, and a contributor with none is told so. An edit of a live entry spends nothing. The days of the spent credit's plan become the days of the entry. If the post or renewal cannot be queued after the spend, the credit comes back; a post the owner rejects gets its credit back too. With no active entry plan nothing changes: posting and renewing stay free. Turning every entry plan off restores free posting. `free_first_entry` gives each contributor one free entry credit the first time they post.
- **Featuring.** A spent credit of a plan with featured days, and the dashboard action Feature (one featured credit, a live entry), queue an update of the entry's `featured` and `featured_until`; the run `publish_entries` publishes it under the owner's automatic-update rule within a few minutes. Several credits on one entry add up one after another. When the last date has passed, an update clears `featured`.
- **Stripe setup.** Use the same `stripe_secret_key` and `stripe_webhook_secret` as for paid placements; a restricted key needs write access to Checkout Sessions. The webhook endpoint is the same `https://<your site>/p/listings/stripe/webhook`, with the same four events. No other event is handled.
- **Refunds.** Refunds happen in Stripe and are not seen here. After a refund, open Contributors, find the buyer and press Remove credits: it sets the unused credits to 0 and keeps one negative row per grant in the ledger; credits already spent stay spent.
- **Owner tools.** Credits and sales lists the sales (no contributor, no email, no payment reference) and exports them as CSV. The Contributors tab shows each contributor's credits left.
- **What the buyer sees.** The plans, what each grants, "Use within 12 months", their credits left and when the soonest expire, and the confirmation words of the checkout. Every word is a key of the block's `text` prop.

## Reviews

Visitors review an entry; the owner checks, a manager of the entry may reply once, and anyone may report a review or a reply. Put the section `listing_reviews` (prop `entry`) on the entry page for the summary, the reviews and the form, and the same section with the prop `kind` set to `latest` (and `limit`, default 6, at most 12) on a home page for the newest reviews of the site. It is in the `render_page` list: the plugin fills it while the page renders (core lets a plugin template call only the plugin's own funcs, so a template cannot decode the JSON of a func), and a page holding one is not cached. An entry page under `/places/` (the manifest's `page_path_prefixes`) gets the block appended automatically; a theme that places the block itself reads the `reviews` func with `fromJSON` (theme templates only).

- **Automatic block.** On a page whose path starts with `/places/`, for an indexed entry of a content type in `schema_slugs`, the plugin appends a `listing_reviews` block for that entry unless the page already holds one (a block hidden on purpose counts: that is the opt-out; a `latest` block does not). The appended block links `/review-policy` and `/content-rules` (fixed paths, no setting). Cost: these pages are not page-cached (private, `Vary: Cookie`, as every page holding the section), and locale-prefixed URLs are not covered.
- **Claim line.** The prop `claim` (set on the appended block, opt-in elsewhere) prints "Is this yours? Claim it" linking `/claim?t=<entry id>`, or "✓ Claimed" once the entry has an approved manager.
- **Home section.** The plain section `latest_reviews` (prop `limit`, default 6, at most 12) shows the newest published reviews of the site with their stars, an excerpt, the entry name and a link. It renders nothing when there are none. It is not in the `render_page` list (so the page stays cached); the list is cached for five minutes and refreshed when a review is published, edited, removed or deleted.
- **Who can review.** Anyone with an email address: 1 to 5 stars, a text of `review_min_chars` to `review_max_chars` characters, the month of the visit (one of the last 24), a name shown and an address that is never shown. The visitor ticks that they have no link to the business and were not paid or rewarded. A text or name holding a link is refused. The form is plain markup (radio buttons inside a fieldset, one text input) and posts without JavaScript.
- **Confirm link.** A review is not shown until its author confirms the address. The mail holds a confirm link that works for `review_confirm_hours` (default 24). Opening it changes nothing (mail scanners open links): the page it leads to shows a "Confirm your review" link, and only that second step confirms. One review per entry and address; a second try answers like the first and sends nothing.
- **Hold modes.** `review_hold` decides what a confirmed review does: `first` (default) holds the first review of an email address until the owner publishes it (an address with a published review on this site is not held), `all` holds every review, `none` publishes at once. The owner is mailed when a review waits and `owner_email` is set.
- **Edit and delete.** The confirm mail also holds a manage link. Deleting a review needs only that link. Editing needs a page of the site that holds the section `contributor_dashboard`: the plugin learns that page when the section is first shown and sends the reviewer there with a signed value valid for 30 minutes; until then the manage link offers deleting only. An edited review is held again when `review_hold` is `all`, otherwise it keeps its state.
- **Reply once.** A signed-in manager of the entry (see Contributors) can reply to a published review from the dashboard; a second post edits the same reply. A manager can never remove or hide a review.
- **Report.** Every review and reply has a "Report" form: a reason, details and the reporter's address. A manager can report from the dashboard (marked as reported by the business). The reporter gets an acknowledgement, the owner a notice.
- **Owner decisions.** Only the site owner removes a review or a reply. The Reviews and Reports tabs list what waits (addresses masked): publish or remove a held review, keep, ask for proof or remove on a report. Removing and keeping need written reasons (10 to 2000 characters) and every decision is mailed with them to the reporter and the reviewer. A removed review stays in the table for 12 months as the trail, then goes.
- **Order and ratings.** Reviews show newest first; there is no sort by rating. Paid placement, `featured` and the claimed state never change a review, its order or the rating. The average (one decimal, rounded the same way everywhere) and the count are written to the index on publish, edit and removal and re-derived hourly, so cards, the block, the func `rating` and `aggregateRating` agree.
- **Funcs.** `rating <entry id>` gives `<average>;<count>` (for example `4.3;12`) or an empty string. `reviews "entry" <entry id>` gives JSON for the block (entry name, rating, up to 50 items newest first and at most 56 KiB, `more`, the form limits and months); `reviews "latest" <n>` gives the newest published reviews of the site (body cut at 280 characters). Neither holds an address, a hash or an unpublished review. Themes read them with `fromJSON`.
- **Words.** The review text, the reply text and the reasons are shown as plain text. The policy links ("How we check reviews", "Content rules") appear when the section's prop `text` holds `review_policy_path` and `content_rules_path`.
- **Hourly job `reviews`.** Deletes what the retention rules below say and re-derives the rating of every entry.

## Responses

A response is an enquiry sent from the page of an entry that a contributor posted (see Posting entries under Contributors). It goes to the person who posted the entry, the holder of the entry's approved `submission` claim, and not to the site owner. Other managers of the entry get the staff mail, and with `owner_copy` on the owner gets a copy at once. An entry with no such claim keeps the routing described under Enquiries; the `routed` value of a response is `submitter`. Reports about an entry never go to the poster. An enquiry on an entry whose `apply_mode` is not `on_site` goes to the owner, and no response is stored: that entry takes its responses on another site.

- **What the poster gets.** A mail with the applicant's name, email, phone and answers, and one link per uploaded file (at most 3 a mail). Each link works for 7 days; the mail says the day it stops. After that, **Download** in the dashboard makes a fresh one, which lasts 10 minutes. A link and every download is logged by core on the submission. A file that gets no link (more files than the mail takes, or the host is busy) is shown as a line that sends the poster to the dashboard.
- **Owner copy.** The owner copy of a response holds no live file link and says the file is in the dashboard. Links are made only for the submitter's own instant mail. Earlier versions shared one set of links with the owner copy.
- **Instant or daily.** The setting `response_digest_default` (`instant` or `daily`, default `instant`) is the site default; each poster picks their own on the dashboard (daily mails one digest from the hour they choose, 08:00 by default, in the site's time zone). An instant response is mailed at once; one that could not be mailed (the mail host was busy) is tried again by the hourly job `responses`, which also sends the daily digests, at most 20 responses to a mail.
- **The dashboard.** The `contributor_dashboard` section lists the responses to each entry (Responses link in the entries table, with counts), 100 at a time. Each shows when it arrived, a stage, the applicant's name, a note and the actions Download and Decline. The names and answers are read from the core submission when the view opens; nothing of them is copied. A response whose submission was purged is no longer shown.
- **Stages.** The prop `stages` of `contributor_dashboard` is a list of `{id, label}` (at most 8; ids are a lowercase letter then up to 31 letters, digits or underscores; the first is the initial one). Without it the stages are New, Shortlisted, Interview, Declined and Hired. The stage and a private note of up to 1000 characters are kept on the response; only the poster sees them.
- **Decline.** Decline mails the applicant the text of `response_decline_text` once (it names no applicant data and defaults to a short thanks), to the address in their own submission, and sets the stage Declined.
- **Auto-reply.** The applicant's acknowledgement names the organisation: the entry's `company_name` attribute when it has one, else the entry's title. It repeats nothing the applicant typed.
- **CSV.** `GET /p/listings/c/responses.csv?e=<entry id>` gives the poster a file of the responses to one entry (at most 1000, newest first: when, stage, name, email, phone, message, file names, note). It is only for the holder of the claim, never changes anything, and answers 503 when the submissions could not all be read in time.
- **Outbound link.** A card or page can link to `/p/listings/out/<entry id>` instead of the entry's `apply_url`. The route counts one click for the entry per day and then sends the visitor on: a page on this site by redirect, a link to another site by a short page that continues by itself and shows the link. That page is `noindex` and its link is `nofollow ugc noopener noreferrer`. The link target is only ever the entry's own stored `apply_url` (a plain https address), with `utm_source` set to the site host (`site_host`, else the entry's host). The poster sees the click counts beside the response counts. No visitor is recorded, only a count per entry and day.
- **Retention.** A response row goes with its enquiry row. On Hatamoto 1.5.12 or later it goes when core purges the submission (see Data kept); on older hosts it goes within a day of the purge, by the cleanup that runs every 8 hours. The click counts go with the entry, and a poster's delivery preference with the poster's account.

## Builder sources

Seven page-builder sources, `ext.listings.<name>`, each an items source for a loop. Hidden statuses (`hidden_statuses`) are never returned, and every source except `archived` also leaves out archived statuses (`archived_statuses`). Only published entries of the indexed content types are returned. The order is newest first.

| Source | Returns |
|---|---|
| `ext.listings.latest` | the newest entries |
| `ext.listings.featured` | entries with the featured field on |
| `ext.listings.similar` | entries like the current one: same market, price within 20 %, the same value of the field named by `type_attr` when it is set; the same area first, then the closest price; the entry itself and an entry without a price give nothing |
| `ext.listings.by_contact` | entries of one contact person (param `entry`, else the current entry) |
| `ext.listings.by_area` | entries in one area (param `entry`, else the current entry) |
| `ext.listings.by_ref` | entries that reference one category or area entry, and by default those below it (param `entry`, else the current entry) |
| `ext.listings.archived` | only entries with an archived status, the most recently changed first |

Params: `limit` (1 to 48, default 6, else the loop's own limit), `market` (empty for all), `filter_attr` with `filter_value` (entries whose field has that value), `entry` (`similar`, `by_contact`, `by_area`, `by_ref`) and `type_attr` (`similar`). `by_ref` also takes `attr` (`categories` or `area`, the setting names `category_attr` and `area_attr`; empty for either, any other name gives nothing), `descendants` (`1` or `0`, default `1`: include the entries below the chosen entry) and `placed_first` (`1` or `0`, default `1`: active paid placements of the entry come first and carry the attr `placement`, see Paid placements). The `by_ref` params are 8 in all, the host maximum. Values are checked and passed to the database as bound arguments only.

Each item has the title (the name), the link, the photo, the place as excerpt, the status as category, the listing date as published time and the attrs `price`, `status`, `badge`, `tone` (always `neutral`), `reduced` (`1` when the previous price was higher), `market`, `area` and `town`; an empty value is left out. A placed item of `by_ref` also has `placement` ("Featured · paid placement"). A source with a bad param, no entry or a database error gives an empty result and never fails the page.

## Payment estimate

The section `payment_estimate` shows a mortgage payment estimate on an entry page. A theme dispatches it with `{entry: <entry id>}`. It shows a form (price, deposit in percent, rate in percent, term in years) and "About <amount> a month (estimate only, not advice)". Nothing shows for an entry without a price or with a price period other than none (a rent).

The figure is a repayment loan: the price less the deposit, repaid in equal monthly amounts over the term at a fixed yearly rate, rounded to whole currency units. With a rate of 0 it is the loan divided by the months. The defaults come from the settings `payment_deposit_percent` (10), `payment_rate_percent` (5) and `payment_years` (25). Inputs are bounded: price 1 to 999,999,999,999 whole units, deposit 0 to 95 %, rate 0 to 25 %, term 1 to 50 years.

The form sends a plain GET to `/p/listings/payment` and works with scripts off: the answer is a small page with the estimate, the figures used and a link back to the entry. Nothing is stored and nothing the visitor types is logged. A live update without a page reload is not part of this release.

The template func `plugin_listings_payment <entry id>` gives `<deposit>;<monthly>;<years>;<rate>`; with a second argument (`deposit`, `monthly`, `years`, `rate` or `price`) it gives that value alone.

### Full mode

With `disclosure: "full"` in the section props, or once the setting `credit_apr` is set, the section shows a representative example of credit instead: a form (deposit in currency units, term in months) and ten items, all in the same style (nine always, plus the last monthly payment when rounding makes it differ; the optional final payment, when `credit_final_payment_percent` is set, adds one more): cash price, deposit, total amount of credit, duration, the number of monthly payments and their amount, the last monthly payment (only when it differs), the optional final payment (only when set), other charges, total amount payable, the fixed rate of interest a year and the representative APR. The statement from `credit_statement` follows, with `credit_frn` after it. The headline line is not larger or bolder than the items.

- **Hidden.** Nothing shows when `credit_apr` is not set, or when `credit_statement` is empty, when the entry has no price, a price on request or a rent period, or when the term is not in `credit_terms`.
- **Fallback.** The example, its figures and the statement show only together. When any of them cannot be produced (host trouble inside the plugin, or a func call that fails, times out or finds the plugin busy), the section shows neither the APR nor the example, but one line: "Finance details are temporarily unavailable, please call us" (with `disclosure: "full"`, or when `credit_apr` is known to be set). Without `disclosure: "full"` and without an answer, nothing shows. The settings read is tried twice, and the last good example of the same entry and price (at most 15 minutes old, kept per instance) is shown instead when there is one, together with the statement of the same read. The field `credit_unavailable` is `1` when the example was lost to host trouble and empty otherwise.
- **Price.** An entry gives its own price; a page without an entry takes the prop `price` in whole units. The section is also a page block, so it can be placed on a page such as `/finance`.
- **Settings.** `credit_apr` (no default), `credit_fees` (0), `credit_final_payment_percent` (0), `credit_terms` (`24,36,48,60`), `credit_min_deposit_percent` (10), `credit_statement` and `credit_frn`. The rate and fees come only from the settings, never from the visitor. The example shows only when `credit_statement` is set (the section and `GET /p/listings/payment?disclosure=full`, which answers 404 otherwise); with `credit_apr` and no statement the section behaves as if `credit_apr` were unset.
- **Rounding.** The APR is the yearly effective rate. Each regular payment is rounded to the minor unit and the last payment takes the difference, so the parts always add up to the total payable. The fixed rate is derived from the interest paid.
- **Inputs.** The deposit is raised to the minimum or lowered to leave the final payment and one unit to finance; a term outside the list moves to the nearest listed one (ties to the shorter). The answer page says so in a plain sentence. The first example uses the smallest deposit and 48 months when listed, else the longest term.
- **Route.** The form sends a plain GET to `/p/listings/payment` with `disclosure=full`; the answer is a small page with the same items. Nothing is stored or logged.
- **Funcs.** `plugin_listings_payment <entry id> credit_<field> [price] [index]` gives one field of the example (`credit_show`, `credit_price`, `credit_deposit`, `credit_amount`, `credit_monthly`, `credit_last`, `credit_final`, `credit_fees`, `credit_total`, `credit_months`, `credit_count`, `credit_rate`, `credit_apr`, `credit_deposit_input`, `credit_deposit_min`, `credit_deposit_max`, `credit_price_input`, `credit_term`, `credit_unavailable`). `credit_state` is `show`, `unavailable`, `none`, or empty when the plugin cannot tell; `credit_statement` is the statement of the same settings read as the example. The marked form `=credit_<field>` answers `=` and the value, so an empty answer means the call failed or this instance has no shown example (only `credit_last` and `credit_final` of a shown example answer a bare `=`). The section reads every figure in the marked form before it prints anything, and no longer calls `plugin_listings_credit_statement` (the func stays for themes and gives the statement text, the last good text when settings cannot be read).

## Structured data

The page of an indexed entry gets richer JSON-LD, only when the page's own type is generic (no type, Thing, WebPage, ItemPage, CreativeWork or Article); then it becomes a `RealEstateListing`. A key the page already has is never replaced. A page with a specific type (for example `Product`, or a list of types) keeps its type and only gains `offers`.

- `offers`: an `Offer` with the price as decimal text, the currency and the availability (`available` is InStock; `under_offer`, `sold_stc` and `let_agreed` are LimitedAvailability; `sold`, `let` and any other archived status are SoldOut; `reserved` and any other shown status are LimitedAvailability). An entry with a price period also has a `priceSpecification` with the unit (week, month or year). A price on request has no offer.
- A typed entry: when the first category of the entry has a type in its `schema_type_attr` field (letters only, for example `Service`), the page gets that `@type` instead of `RealEstateListing`, and no `datePosted` or `contentLocation`; an `offers` is added only when the entry has a price.
- `openingHoursSpecification`: from the field named by `hours_attr` (a list of rules with days, `opens` and `closes`), on every indexed entry that has valid hours.
- `aggregateRating`: from the review average and count, only when the count is at least 1.
- `review`: up to 5 `Review` items, the newest published reviews of the entry (name, stars, text and day; never an address). They are always shown in the block too.
- `datePosted`: the date the entry was first listed.
- `contentLocation`: a `Place` with `geo` coordinates. Unless the entry's location precision is `exact`, the point is rounded to two decimals (about 1 km) and the stored coordinate is never published.

**Type profiles.** When the page's own type is one with a profile (today `JobPosting`), the entry gets that profile instead of the generic parts above: no `offers`, hours or rating. The profile reads the attributes of the entry by role (contract section 27): `company_name`, `company` (one reference), `location`, `country`, `workplace` (`remote` or other), `remote_regions`, `apply_mode` (`on_site`) and, for the amount range, the one attribute prefix that has a three-letter `_currency` and a numeric `_min` and/or `_max` (`_period` is the unit). It adds `title` (the entry name), `datePosted`, `baseSalary`, `hiringOrganization` (from the referenced entry: name, `sameAs` from `website`, `logo`; else from `company_name`), `jobLocation`, or for remote work `jobLocationType: TELECOMMUTE` and `applicantLocationRequirements` (from `remote_regions`, else `country`), and `directApply: true` only for on-site apply. A key the page already has is kept. An ended entry (status `closed`, `filled` or one of `archived_statuses`, or a `validThrough` before today in UTC) gets a plain `WebPage` node with its name and address, so no `JobPosting` is published for it.

## Mail

Mail goes through the site's own sender. When mail is not configured, or the hourly mail quota is reached, the enquiry is still stored and the inbox says so; there is no retry. Alert mail shares the same quota and leaves a quarter of it free for enquiries. Contributor mail is one message per recipient: the sign-in link, the claim code, the decision on a claim (approved, declined or ended, with no note), a notice to the site owner when a manual check waits (when `owner_email` is set) and a notice to the current managers when someone else asks to manage their entry. Suggested edits and new entries add six: a notice to the site owner that a change waits, a notice that a new entry waits, "your changes are live" and "your changes were not published" (with the owner's note) to the manager, and "is now listed" and "was not added" (with the note) to the sender of a new entry. Review mail is seven messages: the confirm link with the manage link, a notice to the owner when a review waits, the acknowledgement of a report, a notice to the owner when a report waits, the removal of a review (to its author, with the reasons), the decision on a report (to the reporter and the author, with the reasons) and a request for proof (to the author). None of the other mails carries text a visitor typed. Every mail is sent private (SDK 0.36): a host on Hatamoto 1.5.10 or later keeps the body out of its email log and masks the addresses, and the subject, which stays in the log, never holds what a visitor typed. With mail switched off site-wide (`EMAIL_DISABLED`) core reports success and nothing is sent.

## Settings

| Key | Default | Meaning |
|---|---|---|
| `schema_slugs` | `listing` | Content types to index, comma separated (at most 10). |
| `currency` | `GBP` | Currency code stored with each row and used to show prices. |
| `price_attr` | `price` | Field holding the price in whole units. |
| `status_attr` | `status` | Field holding the status. |
| `market_attr` | `market` | Field holding the market. |
| `price_qualifier_attr` | `price_qualifier` | Field holding the price qualifier. |
| `price_period_attr` | `price_period` | Field holding the price period. |
| `latitude_attr` | `latitude` | Field holding the latitude. |
| `longitude_attr` | `longitude` | Field holding the longitude. |
| `location_precision_attr` | `location_precision` | Field holding the location precision (`exact` or `area`). |
| `address_line_attr` | `address_line` | Field holding the first address line. |
| `town_attr` | `town` | Field holding the town. |
| `postcode_attr` | `postcode` | Field holding the postcode. |
| `featured_attr` | `featured` | Field marking a featured entry. |
| `area_attr` | `area` | Field referencing the area entry. |
| `contact_attr` | `contact` | Field referencing the contact entry. |
| `category_attr` | `categories` | Field holding the category references (a list of entry ids). |
| `hours_attr` | `hours` | Field holding the opening hours. |
| `schema_type_attr` | `schema_type` | Field of a category entry that names its structured-data type. |
| `summary_attr` | `summary` | Field holding the short summary that the search text matches. |
| `enquiry_form` | `listing-enquiry` | Slug of the form whose submissions are enquiries. Each new submission is routed and recorded in the inbox. |
| `owner_email` | empty | Address that gets enquiries without a usable contact person, and the owner copies. Empty: such enquiries are stored in the inbox without mail. |
| `owner_copy` | on | Send the owner address a copy of each enquiry mailed to a contact person. |
| `visit_label` | `Viewing` | Word for an appointment in the inbox column, the confirm button and the mails. Rows of other kinds say "Book a time", and the column reads "Appointment" when the site has kinds beyond viewing, info and offer. |
| `reply_info` | `Thanks, we have your request and will be in touch soon.` | Auto-reply text for an enquiry of kind `info`. Plain text, up to 1000 characters; an empty value keeps the default. |
| `reply_test_drive` | `Thanks, we have your request and will be in touch soon.` | Auto-reply text for an enquiry of kind `test_drive`. Plain text, up to 1000 characters; an empty value keeps the default. |
| `reply_finance` | `Thanks, we have your request and will be in touch soon.` | Auto-reply text for an enquiry of kind `finance`. Plain text, up to 1000 characters; an empty value keeps the default. |
| `reply_part_exchange` | `Thanks, we have your request and will be in touch soon.` | Auto-reply text for an enquiry of kind `part_exchange`. Plain text, up to 1000 characters; an empty value keeps the default. |
| `per_page` | `12` | Results per page of a search section that does not set its own (1 to 48). |
| `archived_statuses` | `sold,let` | Comma list. Shown only on a search section whose fixed status names them; left out of every other search section. |
| `hidden_statuses` | `withdrawn` | Comma list. Never shown by a search section. |
| `default_location_precision` | `area` | Used when an entry leaves its precision field empty. Area shows a circle, never the exact point. |
| `area_radius_m` | `500` | Radius of the area circle in metres (100 to 5000). |
| `tile_url` | OpenStreetMap tiles | Browser tile address with `{z}`, `{x}` and `{y}`. Empty turns the maps off. |
| `tile_attribution` | `© OpenStreetMap contributors` | Credit printed under every map. |
| `geocoder` | `nominatim` | Turns saved addresses into map points, only when an entry is saved. Busy sites: set a MapTiler or Geoapify key. `off` never looks up an address. |
| `geocoder_key` | empty | Key for MapTiler or Geoapify. Stored here and never shown again. |
| `stripe_secret_key` | empty | Stripe restricted key (`rk_` or `sk_`) for paid placements and credit plans. Stored here and never shown again. |
| `stripe_webhook_secret` | empty | Signing secret (`whsec_`) of the Stripe webhook endpoint that points at this plugin. Stored here and never shown again. |
| `placement_hold_minutes` | `30` | Minutes a slot is held while a business pays, 30 to 120. |
| `reminder_days` | `7` | Days before a placement ends that the business gets one reminder mail, 1 to 30. |
| `featured_cap` | `3` | Most paid cards above the organic results of one page, 1 to 6. |
| `test_mode_note` | on | Shows "Stripe test mode is on" in the admin page while a test key is set. |
| `free_first_entry` | off | A contributor's first entry needs no credit. Only matters while a credit plan is for sale. |
| `stripe_tax` | off | Lets Stripe add tax to credit checkouts (set up tax in your Stripe account first). |
| `stripe_invoices` | off | Stripe emails an invoice for each credit sale. |
| `site_host` | empty | Host named to the geocoder when entries carry no site address. |
| `office_address` | empty | Shown by a map section in point mode, geocoded within a few minutes of a change. |
| `alerts_path` | `/alerts` | Site path of the page that holds the `listing_alerts` section. Alert mail links lead there. |
| `alert_frequency` | `daily` | Default alert frequency: `instant`, `daily` or `weekly`. |
| `alerts_digest_per_run` | `50` | Most alert mails sent by one run of the 15-minute alerts job (1 to 200). |
| `alerts_per_visitor_day` | `5` | Most alert sign-ups per visitor and day (1 to 100). |
| `alerts_per_network_day` | `20` | Most alert sign-ups per network and day (1 to 1000). |
| `signin_minutes` | `15` | How long a contributor sign-in link works (5 to 60). |
| `session_days` | `30` | How long a contributor stays signed in (1 to 365). |
| `claim_max_managers` | `3` | Most contributors that can manage one entry at a time (1 to 10). |
| `claim_code_minutes` | `15` | How long a claim code works (5 to 60). |
| `claim_code_tries` | `5` | Wrong tries before a claim is locked for 24 hours (3 to 10). |
| `claim_auto_approve` | `listed_and_domain` | Which verified claims are approved without the owner: `listed_and_domain`, `listed` or `none`. |
| `claim_refused_domains` | empty | Extra domains (comma list) that never receive a claim code. Free-mail, social and site-builder hosts are always refused. |
| `suggest_fields` | all eleven | Fields a contributor may suggest, comma separated, a subset of `summary`, `body`, `phone`, `public_email`, `website`, `social`, `hours`, `hours_note`, `features`, `price_range`, `categories`. It can only narrow the list: empty means all, and a list with no valid key means none (no "Edit details", and `/c/suggest` answers "no change"); name, address, location and trading status are never suggestible. |
| `payment_deposit_percent` | `10` | Deposit the payment estimate assumes, in percent of the price (0 to 95). |
| `payment_rate_percent` | `5` | Yearly rate the payment estimate assumes, in percent (0 to 25, two decimals). |
| `payment_years` | `25` | Term the payment estimate assumes, in years (1 to 50). |
| `credit_apr` | unset | Representative APR of the finance example in percent, for example 9.9 (0 to 99.99). The example stays hidden until it is set. |
| `credit_fees` | `0` | Fees added to the amount repaid, in currency units; shown as other charges (0 to 100000). |
| `credit_final_payment_percent` | `0` | Optional final payment as a percent of the price (0 to 60). |
| `credit_terms` | `24,36,48,60` | Terms in months a visitor can pick, a comma list of up to 12 values from 1 to 120. |
| `credit_min_deposit_percent` | `10` | Smallest deposit a visitor can choose, in percent of the price (0 to 95). |
| `credit_statement` | empty | Plain statement shown under the finance example (up to 1000 characters). Required for the finance example. |
| `credit_frn` | empty | Firm reference number shown after the statement (letters and digits, up to 20). |
| `review_hold` | `first` | Which confirmed reviews wait for the owner before they show: `first` (the first review of an email address), `all` or `none`. |
| `review_min_chars` | `50` | Fewest characters of a review text (1 to 500). |
| `review_max_chars` | `2000` | Most characters of a review text (100 to 4000); a value below the minimum resets both. |
| `review_confirm_hours` | `24` | How long the link in the review confirm mail works (1 to 168 hours). |
| `reviews_per_visitor_day` | `3` | Most reviews one visitor can submit per day (1 to 50). |
| `hold_new_link_hosts` | on | A new entry whose link field points to a site no live entry links to waits for the owner. Links to the site itself never wait. |
| `submit_hold` | `first` | Which new entries from contributors wait for the owner before the automatic-update rule publishes them: `first` (a contributor's first entry), `all` or `none`. |
| `contributor_retention_months` | `24` | Contributors whose entries are all closed are deleted this many months after their last activity (1 to 120). |
| `response_digest_default` | `instant` | How the person who posted an entry gets the responses to it: `instant` or `daily`. Each person can change it. |
| `response_decline_text` | a short thanks | The message mailed to an applicant when the poster declines the response (up to 1000 characters). |

A missing or invalid value falls back to the default of that key.

## Permissions

- `entities.read`: read published entries to index them. The plugin never writes an entry.
- `db`: keep the index in the plugin's own table.
- `settings`: read the owner's settings.
- `log`: write operational lines. They hold entry ids only, never names, prices or other content.
- `kv`: keep the reconcile position and the time of the last import, the calendar-link signing key and the cleanup state.
- `forms.read`: receive enquiry submissions and read their answers at view and export time. Nothing is copied into the plugin's table.
- No new permission: suggested edits are staged through a run, so the plugin never writes an entry.
- `mail.send`: mail the contact person, the owner copy, the auto-reply and the confirmation; every mail is sent private.
- `http.fetch`: geocoding of saved addresses from the 5-minute cron only, to the three geocoder hosts in allowed_hosts; and the Stripe API (`api.stripe.com`) for Checkout sessions (placements and credit plans) and refunds, called only from the checkout and refund routes, never from a page render. The webhook route reads the header `stripe-signature` (`request_headers`). No new permission.
- `site.scripts`: loads Leaflet and the map script on pages with a map and on entries only, and `post.js` on the post page.
- `client.key`: read the keyed visitor and network identifiers of a request, only to cap alert sign-ups and the reviews and reports of one visitor. Only keyed hashes of them are stored, never an address.
- `builder.data`: answers the page-builder sources above; no host function. New in 0.6.0: existing installs grant it again on update.
- `forms.files.link`: Send the person who posted an entry a link to the file uploaded with a response to it. Each link expires after 7 days; every link and download is logged on the submission. A link made by Download in the dashboard expires after 10 minutes. Existing installs must grant it again.

## Data kept

The enquiry kind is a short id (at most 32 characters of `a-z`, `0-9` and `_`), enforced by a format check since migration 007. The payment calculator stores nothing.

The viewing confirmation mail and its calendar file carry the full address of the home, also for an entry with the precision `area`, because staff confirm the viewing and the visitor needs to know where to go; every other mail, card and feed shows the town only for such an entry.

The table `lst_entries` has one row per published entry of a configured content type. It holds no personal data.

- `entity_id`: the entry's id (primary key).
- `schema_slug`: the content type.
- `status`, `market`: the values of the status and market fields.
- `price_minor`: the price in minor units (the price in whole units times 100), empty when the entry has none.
- `previous_price_minor`, `price_changed_at`: the price before the last change and when it changed. They change only when both the old and the new price are set and differ.
- `currency`: the currency setting at the time the row was written.
- `previous_status`, `status_changed_at`: the status before the last change and when it changed, for the back-on-market alert.
- `featured`, `area_id`, `contact_id`: the featured flag and the two references.
- `latitude`, `longitude`, `location_precision`: the place, when the entry has one.
- `published`: always true in this version, because only published entries are indexed.
- `facets`: the entry's small fields, for the filters of later versions. The body (`content`, `body`, `page_doc`, `page_sections`, `excerpt`) is left out, except that `body`, `content` and `excerpt` are kept when the value is a short plain label (at most 64 bytes, no markup, one line), so a select filter on such an attribute lists it. Any value over 256 bytes is left out.
- `name`: the entry's name, for the search box and the Inventory tab.
- `path`: the entry's public path, for the result links.
- `photo`: the first gallery image address, for the result cards.
- `listed_at`: when the entry was published (or first indexed), for Days listed.
- `version`: the entry's version when the row was written; an older write never replaces a newer one.
- `updated_at`: when the row was last written; the hourly check relies on it.

- `address_hash`: sha256 of the normalised address, the key of the geocode cache.
- `refs`: the ids of the category and area entries the entry references (at most 16), for the category and area filters and `by_ref`.
- `ancestors`: the parents, grandparents and so on (up to 8 levels) of every reference, without the references themselves, for `descendants`.
- `rating_avg`, `rating_count`: the review average (empty with no reviews) and the number of reviews. The index never writes them; the reviews part does (on publish, edit and removal, after a re-index and in the hourly job), and a re-index leaves them as they are.
- `claimed`: whether the entry has been claimed by its owner; written the same way, never by the index.
- `search_text`: the summary (300 characters) and the names of the published categories, the text the `text` search field matches. It holds no personal data.
- `ld`: the structured-data type of the first category and the opening hours rows, kept so the entry page needs one read.

A row is kept while the entry is published. It is removed when the entry is unpublished or deleted, and by the hourly check when the entry is gone.

The table `lst_enquiries` has one row per enquiry. It holds no name, email, phone or message: those stay in the core submission and are read when needed.

- `id`: the row's number, used by the inbox routes.
- `submission_id`: the id of the core submission (unique), the link back to the answers.
- `form_slug`: the form the submission came from.
- `entity_id`: the entry the enquiry was sent from, empty when none.
- `contact_id`: the entry's contact person at the time, empty when none.
- `kind`: viewing, info or offer, or empty.
- `status`: new, contacted, booked or closed.
- `confirmed_at`: the confirmed appointment time, when there is one.
- `routed`: who the staff mail was addressed to (contributors, contact, owner or none).
- `staff_mail`, `reply_mail`, `confirm_mail`: the delivery outcome of each mail (sent, unavailable, rate_limited, failed or none).
- `sweep_pass`: the marker the cleanup uses to tell present submissions from gone ones.
- `created_at`, `updated_at`: when the row was written and last changed.

A row is deleted by the cleanup, which runs every 8 hours (around 04:00, 12:00 and 20:00 UTC), once its core submission is gone, which follows the form's retention (365 days on the kit form). The responses view and the CSV hide such a response as soon as a complete read of the form does not find it, and the cleanup confirms it about an hour later with a second complete read before it deletes the row. A response row (`lst_responses`) goes with its enquiry row, so within a day of the core purge. The cleanup reads at most 8000 submissions of a form per run and deletes nothing when it cannot read them all, and it visits five forms per run, the ones swept longest ago first. The cleanup is the first step of the hourly `maintain` job: it prunes, then reconciles the index.

On Hatamoto 1.5.12 or later core also tells the plugin when it removes submissions (a deleted submission, retention or a deleted form). The plugin then deletes the matching enquiry rows, and their responses, at once. This needs no setting. An older host never sends the event, so the cleanup stays the only mechanism there, and it stays on newer hosts as the fallback for a missed event.

On the same hosts the plugin refuses a direct post of an enquiry form for an entry whose `apply_mode` is not `on_site`: core answers 422 with a short message and stores nothing. Reports about such an entry are still accepted. If the plugin cannot read the entry or its settings, the post is accepted. An older host stores such a post and the plugin mails the owner, as before.

The table `lst_geocode` caches one answer per normalised address (hash, latitude, longitude, provider, time); empty coordinates are a cached miss. The table `lst_geocode_queue` holds the addresses waiting for the cron (subject, hash, address text, site host, attempts, next try); a row is removed when answered. The table `lst_map_pages` lists the entries whose page holds a map, so only those load the map script. The queue holds address text, so it is the one place a postal address is stored outside the entry; rows leave it within hours.

The table `lst_alerts` has one row per alert. It holds the email address, because the plugin must mail it.

- `id`: the row's number.
- `email`: the address to mail. Shown masked (`j***@example.com`) in the Alerts tab and on the alerts page. It is the only place the plugin keeps it.
- `email_hash`: a keyed hash of the lowercased address, to count the alerts of one mailbox and to group them in the manage view without comparing addresses.
- `filters`: the saved search: the search page path, a title, the filter values the visitor chose and the fixed conditions of the section. Only values the section accepted are kept, so it holds no free text except the optional search text the visitor typed. It also keeps the `descendants` flag of a filter and the `q_fields` (when not the default) and `q_attrs` of the section, so the digest matches what the visitor saw; the `near` point is never part of an alert.
- `frequency`: instant, daily or weekly.
- `status`: pending, active or stopped.
- `token`: a random 32-byte mail token (hex). Every mail links to it, so it is kept as is. It can only open a page that mints a 30-minute view token; changes need that view token.
- `view_token_hash`, `view_expires_at`: the SHA-256 hash of the 30-minute view token and its expiry. The token itself is never stored.
- `created_at`: when the sign-up was made, for the 7-day rule.
- `confirmed_at`: when the alert was confirmed, for the yearly confirmation.
- `last_sent_at`: when a digest was last mailed, for the mail quota count.
- `checked_at`: the database time of the last check for changes; the next digest lists what happened after it.
- `confirm_sent_at`: when the confirm mail was sent; empty while the quota refused it, and the 15-minute job sends it.
- `renewal_sent_at`: when the yearly confirmation was mailed; the alert is deleted 14 days later unless confirmed again.

The table `lst_alert_sends` has one row per alert and entry that an alert mail named (`alert_id`, `entity_id`, `sent_at`), so an entry is not announced twice and the Inventory tab can count alert matches. The table `lst_alert_limits` counts sign-ups per day (`kind`, `key_hash`, `day`, `count`); `key_hash` is a keyed hash of the visitor or network identifier. Claims also use it, kind `glob`, with a keyed hash of the entry id: at most 30 code tries and 10 mailed codes per entry per day, over all contributors, so deleting an account does not reset them. No address, raw identifier or view token is stored. The kind `email` is reserved; the per-email limit reads `lst_alerts`.

Retention: an alert that is not confirmed is deleted after 7 days. An unsubscribed alert, with its sent records, is deleted at once. A confirmed alert is deleted 14 days after an unanswered yearly confirmation mail, which is sent after 12 months. Sign-up counters are deleted after two days and sent records after 400 days. The 15-minute `alerts` job does all of this.

Contributor data. The email address is stored as written, because the plugin must mail it, next to a keyed hash used to find the account; it is not sealed with `data.seal`. Sign-in tokens, session ids and claim codes are stored only as hashes and nothing here is logged.

| Table | Holds | Why | Kept |
|---|---|---|---|
| `lst_contributors` | email and its keyed hash, created, last sign-in | sign in, claim codes and enquiry mail | until 30 days after the last claim row is gone and the last sign-in, or until deleted on request |
| `lst_signin_tokens` | hash of the link token, email, page to return to, expiry, used | the single-use sign-in link | 24 hours after expiry |
| `lst_sessions` | hash of the session id, contributor, created, last seen, expiry | the `sid` cookie (browser name `hmp_listings_sid`); "sign out everywhere" deletes all of a contributor's | until expiry (`session_days`) |
| `lst_claims` | entry, contributor, method, status, manager slot, tries, lock, who decided and when | the owner queue and the audit | while it is active; rejected and revoked claims 30 days after the decision; unanswered claims 30 days after the last change |
| `lst_claim_notes` | the manual-check note | the owner decides on it | 30 days after the decision |
| `lst_claim_codes` | hash of the six-digit code, claim, expiry | the email check | until used, or 24 hours after expiry |

Claims in the owner queue (`waiting`) are kept until decided.

The table `lst_contributors` has one row per contributor.

- `id`: the row's number.
- `email`: the address, shown masked (`j••••@example.com`) in the admin tabs and the dashboard.
- `email_hash`: a keyed hash of the lowercased address (unique), to find the account without comparing addresses.
- `created_at`: when the first link was used.
- `last_signin_at`: the last sign-in, for the 30-day rule.
- `last_active_at`: the last time the contributor sent or changed a post, for the `contributor_retention_months` rule.

The table `lst_signin_tokens` has one row per sign-in link.

- `token_hash`: the SHA-256 hash of the link token (primary key). The token itself is never stored.
- `email`, `email_hash`: the address the link was mailed to and its keyed hash; no contributor row exists until the link is used.
- `back`: the page path the contributor returns to.
- `expires_at`: when the link stops working.
- `used_at`: when the link was used; a used link never works again.
- `created_at`: when the link was made, for the per-address limit.

The table `lst_sessions` has one row per signed-in browser.

- `sid_hash`: the SHA-256 hash of the session id (primary key). The id itself is only in the cookie.
- `contributor_id`: the account; the row goes with it.
- `created_at`, `last_seen_at`: when the session started and was last used.
- `expires_at`: when it ends, `session_days` after it started.

The table `lst_claims` has one row per claim.

- `id`: the row's number, used by the owner routes.
- `entity_id`: the entry the claim is about.
- `contributor_id`: the claimant; the row goes with the account.
- `method`: `listed_code`, `domain_code` or `manual`.
- `status`: `pending` (waiting for the code), `waiting` (waiting for the owner), `approved`, `rejected` or `revoked`.
- `slot`: the manager place (1 to `claim_max_managers`) of an approved claim, empty otherwise; it keeps an entry from having too many managers.
- `attempts`, `locked_until`: wrong code tries and the end of the 24-hour lock.
- `codes_sent`, `last_code_at`: codes mailed in the last 24 hours, for the limit.
- `decided_by`, `decided_at`: the owner's user id and the time of the decision; `decided_by` is empty for an automatic approval.
- `created_at`, `updated_at`: when the claim was made and last changed.

The table `lst_claim_notes` has one row per manual check.

- `claim_id`: the claim (primary key); the row goes with it.
- `note`: the claimant's text about their role (up to 1000 characters). It is shown to the owner as plain text and is the evidence the owner decides on.
- `created_at`: when it was written.

The table `lst_claim_codes` has at most one row per claim.

- `claim_id`: the claim (primary key); the row goes with it.
- `code_hash`: the keyed hash of the code, its claim and the method it was sent for, so a code does not work after the claim switches method. The code itself is only in the mail.
- `expires_at`: when the code stops working; a used code is deleted at once.
- `created_at`: when the code was made.

Retention of contributor data: sign-in tokens and codes are deleted 24 hours after they expire, sessions when they expire (`session_days`), notes and rejected or revoked claims 30 days after the decision, unanswered claims 30 days after their last change, and an account 30 days after its last claim row is gone and its last sign-in, or at once when the contributor or the owner deletes it. The hourly `contributors` job does all of this.

The table `lst_suggestions` has one row per suggested change. At most one is open or sent for an entry.

- `id`: the row's number, used by the owner routes.
- `entity_id`: the entry the change is about.
- `contributor_id`: the manager who suggested it; the row goes with the account.
- `fields`: the suggested values as the contributor sent them, at most 3500 bytes.
- `status`: `open`, `sent` (staged by the owner), `published` or `declined`.
- `created_at`, `sent_at`: when it was made and when the owner staged it.
- `decided_at`, `decided_by`: when it was published or declined and by whom (`publish` when the entry went live).

The table `lst_submissions` has one row per proposed new entry.

- `id`: the row's number.
- `contributor_id`: the sender; the row goes with the account.
- `fields`: the name and attributes of the proposed entry, at most 3500 bytes.
- `name_key`, `postcode_key`, `phone_key`: the name, postcode and phone number reduced for the duplicate check and for linking the published entry.
- `duplicate_of`: the entry or earlier submission that looks the same, empty when none.
- `status`: `open`, `sent` (staged by the owner), `published` or `declined`.
- `entity_id`: the entry it became, set when it is published.
- `created_at`, `sent_at`: when it was made and when the owner staged it.
- `decided_at`, `decided_by`: when it was published or declined and by whom.

| Table | Holds | Why | Kept |
|---|---|---|---|
| `lst_suggestions` | entry, contributor, suggested values, status | the Edits tab and the live mail | 90 days after it is published or declined; open and sent rows wait for the owner |
| `lst_submissions` | contributor, proposed entry, match keys, status | the Submissions tab and the link to the published entry | 30 days after it is published or declined; open and sent rows wait for the owner |

The decline note is mailed to the contributor and never stored. An account with an open or sent suggestion or submission is not deleted for being idle. The hourly `contributors` job applies these rules.

The table `lst_pending` has one row per post a contributor makes, and the few changes the plugin queues for an entry on its own (closing at the end date).

- `id`: the row's number, used by the owner routes and in the source key `pending:<id>`.
- `contributor_id`: the sender; the row goes with the account. Empty only for the changes the plugin queues itself.
- `kind`: `create` (a new entry), `edit` (a change to a live entry by its contributor) or `update` (close, renew or expiry).
- `action`: `close`, `renew` or `expire` for an `update`, otherwise empty.
- `entity_id`: the entry the row is about, empty for a `create` until it is live.
- `schema_slug`: the content type.
- `name`: the entry's name, kept to build the entry's address and to show in the owner view.
- `attrs`: the values to write, as sent by the contributor, at most 12,000 bytes.
- `state`: `draft`, `waiting_review` (waiting for the owner), `queued`, `ready` (offered to the run), `staged`, `published` or `rejected`.
- `reason`: why a post waits: `first_post`, `all_posts`, `link`, `text_edit`, `not_auto`, `not_covered` or `not_staged`; empty otherwise. A post held for a new link host (`new_link_host`) is stored with the reason `link`: the reasons are a fixed set, and Approve queues a `link` post only when its text has no link of its own.
- `days`: how many days the entry stays open, 1 to 365.
- `ready_at`: when the row was offered to the run.
- `decided_at`, `decided_by`: when it was published or rejected and by whom (the owner's user id, or `expired`).
- `created_at`, `updated_at`: when it was made and last changed.

The table `lst_entry_expiry` has one row per entry made from a post. It holds no contributor: the owner of the entry is the approved claim of method `submission`, so an entry still expires after its contributor deletes the account.

- `entity_id`: the entry (primary key).
- `ends_at`: the last day the entry is open (UTC date); the entry is closed after it.
- `pending_id`: the number of the first post, used in the source key that later updates carry.
- `days`: the plan length used when the entry is renewed.
- `reopen`: the status value of an open entry, used to tell live from closed and to renew.
- `created_at`, `updated_at`: when the row was made and last changed.

| Table | Holds | Why | Kept |
|---|---|---|---|
| `lst_pending` | contributor, kind, entry, name, values, state | the post preview, the Waiting for you view and the run | finished posts 7 days after the decision; drafts and staged posts 30 days after the last change (staged ones become rejected); posts waiting for the owner until decided |
| `lst_entry_expiry` | entry, end date, days, open status | closing and renewing an entry | as long as the entry exists; it is deleted with the entry |

A contributor who owns only closed entries made from posts, with no open post, is deleted `contributor_retention_months` (default 24 months) after the last sign-in or activity. A contributor with any other claim is kept by the usual rules.

The table `lst_reviews` has one row per review.

- `id`: the row's number, used by the owner routes.
- `entity_id`: the entry reviewed. There is no foreign key: a review survives an entry that is unpublished and goes when the entry is deleted.
- `stars`: 1 to 5.
- `body`: the review text (up to 4000 characters).
- `visit_month`: the month of the visit, `YYYY-MM`.
- `public_name`: the name shown (up to 60 characters).
- `email`: the author's address, stored plain, used only for mail and to enforce one review per entry and address; never shown, never in any func, page, structured data or log, masked in the owner tabs. It is deleted with the row.
- `declared`: always true; the ticked declaration of no link and no reward.
- `status`: `unconfirmed`, `held`, `published` or `removed`.
- `confirm_hash`, `confirm_expires_at`: the keyed hash of the confirm link and when it stops working; empty once confirmed. `manage_hash`: the keyed hash of the manage link. The links themselves are only in the mail.
- `removed_reasons`: the owner's written reasons for a removal.
- `created_at`, `confirmed_at`, `published_at`, `edited_at`, `removed_at`: when the review was written, confirmed, shown, last edited and removed.

The table `lst_review_replies` has at most one row per review.

- `review_id`: the review (primary key); the row goes with it.
- `contributor_id`: the manager who wrote it; empty when that account is deleted.
- `body`: the reply text (up to 2000 characters).
- `created_at`, `edited_at`: when it was written and last changed.

The table `lst_review_reports` has one row per report.

- `id`: the row's number, used by the owner routes.
- `review_id`: the review reported; the row goes with it.
- `target`: `review` or `reply`.
- `reporter_email`: the reporter's address, stored plain, used for the acknowledgement and the decision mail, masked in the owner tab.
- `from_manager`: true when the report came from a signed-in manager.
- `reason`: `fake`, `conflict`, `offensive`, `personal_data`, `illegal` or `other`. `details`: the reporter's text (up to 1000 characters).
- `status`: `open`, `asked` (proof requested), `kept` or `removed`. `reasons`: the owner's written reasons. `decided_by`: the owner's user id. `decided_at`, `created_at`: when it was decided and made.

The table `lst_review_limits` holds the daily counters of the review and report caps.

- `key_hash`, `kind`, `day`, `count`: the keyed hash of the visitor, network, address, entry or site, what it counts (`addr`, `net`, `email`, `entry`, `glob` or `report`), the day and the number of uses. No address is kept, only the hash.

Retention of review data: reviews never confirmed are deleted 7 days after they were written, removed reviews 12 months after the removal, decided reports 12 months after the decision, day counters after 2 days. A review's address is deleted with the review, at once when the author deletes it or the entry is deleted. The hourly `reviews` job does all of this.

The table `lst_plans` has one row per plan the owner defines. It holds no personal data.

- `id`: the row's number.
- `title`: the plan's name (1 to 80 characters).
- `scope_kind`: `category`, `area` or `site`.
- `scope_ids`: the ids of the categories or areas it sells, up to 50; empty for `site`.
- `days`: how long a spot lasts (1 to 366).
- `price_minor`, `currency`: the price in minor units and its three letter currency.
- `spots`: how many spots exist per scope (1 to 20).
- `active`: whether the plan is on sale.
- `created_at`, `updated_at`: when it was made and last changed.
- `deleted_at`: when the owner deleted it; the row stays because placements point at it.

The table `lst_placements` has one row per hold or spot. It holds no card data, ever.

- `id`: the row's number, used by the owner routes.
- `plan_id`: the plan.
- `scope_id`: the category or area id, or `site`.
- `entity_id`: the entry that is featured.
- `contributor_id`: the buyer's account, empty for a comp; set to empty when the account is deleted.
- `slot`: the spot number (1 to the plan's spots); one live row per plan, scope and slot, and one per entry, plan and scope.
- `status`: `held`, `active`, `ended`, `refunded` or `cancelled`.
- `comp`: true for a free spot the owner gave.
- `hold_until`: when a hold is released, five minutes after the Stripe session can no longer complete.
- `starts_at`, `ends_at`: the live period, set when the payment is confirmed (or at once for a comp).
- `reminded_at`: when the reminder mail was sent, so it is sent once.
- `session_id`, `checkout_url`: the Stripe Checkout session and the hosted page address; the address only goes to the buyer's browser after a check that the host is `checkout.stripe.com`.
- `payment_intent`, `refund_id`: the Stripe references used for the refund and the books; never shown in the admin list.
- `amount_minor`, `currency`: what the plan cost when the spot was held; 0 for a comp.
- `created_at`, `updated_at`: when it was made and last changed.

The table `lst_stripe_events` has one row per Stripe event handled, so a replay does nothing.

- `event_id`: Stripe's event id (primary key).
- `type`: the event type.
- `placement_id`: the spot it changed, empty when none.
- `received_at`: when it arrived.

| Table | Holds | Why | Kept |
|---|---|---|---|
| `lst_plans` | the plans | the offers and the Plans tab | until the owner deletes them (then hidden, not erased) |
| `lst_placements` | holds, spots, amounts, Stripe references | the featured block, reminders, refunds and the books | 7 years after the spot ended (or after it was held, when it never started), for accounting; the buyer link is cleared when the account is deleted |
| `lst_stripe_events` | event ids | replay protection | 90 days |

The `placements` job runs every five minutes: it releases holds past their time, ends spots past their end, mails the reminders and deletes what the table above says.

The table `lst_credit_plans` has one row per credit plan the owner defines. It holds no personal data.

- `id`: the row's number.
- `title`: the plan's name (1 to 80 characters).
- `price_minor`, `currency`: the price in minor units and its three letter currency.
- `credits`: the entry credits it grants (0 to 100).
- `days`: the days each entry runs (1 to 365).
- `featured_days`: the days of featuring it grants (0 to 366); a plan grants entry credits, featured days or both.
- `active`: whether the plan is on sale.
- `sort`: the order of the plans (0 to 999).
- `created_at`, `updated_at`: when it was made and last changed.
- `deleted_at`: when the owner deleted it; the row stays because sales point at it.

The table `lst_credits` is the credit ledger: one row per movement of credits. It holds no card data, no billing address, no tax id and no email address; the buyer is the contributor account only.

- `id`: the row's number.
- `contributor_id`: the account; set to empty when the account is deleted.
- `delta`: the credits moved: positive for a grant, negative for a spend, a give-back or a removal (never 0).
- `reason`: `purchase` (a sale), `addon` (the featured upgrade of a sale), `free` (the free first entry), `entry`, `renew` or `feature` (a spend), `returned` or `removed`.
- `kind`: `entry` or `feature`, the kind of credit.
- `plan_id`: the plan a grant came from.
- `grant_id`: the grant a spend, give-back or removal draws on.
- `entity_id`: the entry a renew or feature spend is for; filled for a post once its entry is featured.
- `pending_id`: the post a spend paid for.
- `remaining`: the credits of a grant still unspent.
- `days`, `featured_days`: the plan's days and featured days when it was bought, kept as a snapshot.
- `status`: `open`, `paid`, `expired` or `cancelled` on a sale, `done` on every other row.
- `addon_plan_id`: the featured upgrade of a sale, if any.
- `plan_title`: the plan's name when it was bought (with the upgrade's).
- `session_id`, `checkout_url`: the Stripe Checkout session and the hosted page address; the address only goes to the buyer's browser after a check that the host is `checkout.stripe.com`.
- `payment_intent`: the Stripe reference for the books; never shown in the admin list.
- `amount_minor`, `paid_minor`, `currency`: the price when it was bought and what Stripe reported as paid.
- `expires_at`: when the unspent credits of a grant lapse, 12 months after the payment.
- `paid_at`: when Stripe confirmed the payment.
- `applied_at`, `featured_until`, `unfeatured_at`: when the featured update of a spend was queued, the last date it featured the entry, and when the update that ends it was queued.
- `created_at`, `updated_at`: when it was made and last changed.

The table `lst_responses` has one row per enquiry that went to the person who posted the entry. It holds no applicant name, email, phone, message or file name: those stay in the core submission.

- `enquiry_id`: the enquiry the response belongs to; the row goes with it.
- `entity_id`: the entry the response is about.
- `contributor_id`: the poster it went to; set to empty when the account is deleted.
- `stage`: the poster's stage id for it (empty means the first stage).
- `note`: the poster's private note (up to 1000 characters).
- `file_field`: the key of the first uploaded-file answer, so a fresh link can be made; never the file name.
- `notify_mail`: the status of the last mail to the poster (`sent`, `unavailable`, `rate_limited`, `failed` or `none`).
- `notified_at`: when that mail went out; empty while the response waits for a mail.
- `decline_mail`: the status of the decline mail.
- `declined_at`: when the response was declined.
- `received_at`: when the response arrived.
- `updated_at`: when the row last changed.

The table `lst_out_clicks` counts outbound clicks, one row per entry and day. It holds no visitor data.

- `entity_id`: the entry.
- `day`: the UTC day.
- `count`: the clicks that day.

The table `lst_digest_prefs` holds a poster's choice of how responses are mailed.

- `contributor_id`: the account; the row goes with it.
- `mode`: `instant` or `daily`.
- `hour`: the hour of the daily mail, in the site's time zone (0 to 23).
- `last_sent_at`: when the last daily digest was sent.
- `updated_at`: when the choice last changed.

| Table | Holds | Why | Kept |
|---|---|---|---|
| `lst_credit_plans` | the credit plans | the offers and the Credits and sales tab | until the owner deletes them (then hidden, not erased) |
| `lst_credits` | grants, spends, sales, amounts, Stripe references | credits left, the sales list and the books | 7 years, for accounting; the buyer link is cleared when the account is deleted. An open sale that was never paid expires after 2 hours |
| `lst_responses` | ids, stage, the poster's note, mail statuses | the responses view and the digest | with its enquiry row (within a day of the core purge of the submission) |
| `lst_out_clicks` | clicks per entry and day | the click counts | with the entry |
| kv `link_host:<host>` | the host of a live entry's link field | the new-host hold | 400 days after the last event of an entry that links to it |
| `lst_digest_prefs` | delivery mode and hour | the daily digest | with the poster's account |

The `placements` job also expires unpaid credit sales and queues the featured updates; Stripe events stay 90 days as before.

The plugin also keeps these kv keys while installed: `alerts_page_path` and `post_page_path` (the pages that hold the alerts section and the post form, learned when shown, so mail links find the site address and the head loads `post.js`), `review_dash_path` (the page that holds the contributor dashboard, learned when it is shown, so the manage link can lead there), `backfill_cursor` (the reconcile position and the time of the last complete check), `backfill_requested` (the time of the last import), `catchup_failed` (when a `catchup` pass last failed; `catchup` waits 10 minutes after it and leaves the retry to the hourly run), `hmac` (the random key that signs calendar links, alert sign-up forms and contributor values, and keys the hashes of alerts and contributors), `enquiry_sweep` (when the cleanup last ran), `geocode_last` (time of the last geocoder request), `ua_host` (site host for the geocoder header), `office_hash` and `office_point` (the office address and its point), `index_version` (a token that every index write replaces) and `facets_<hash>` (cached option lists of the auto filters, kept at most one day and served after a failed count query) and `placed:site` (the cached list of site front page spots, five minutes).

## Index updates

- When an entry is created, published or changed, its row is added, updated or removed at once and its rating is derived from its published reviews. Entries of other content types are ignored. When an entry is deleted its reviews, replies and reports are deleted.
- The ratings (`rating_avg`, `rating_count`) are written by the reviews part when a review is published, edited or removed, and re-derived for every row by the hourly `reviews` job.
- The `refs`, `ancestors`, `search_text` and `ld` values need the category and area entries: the plugin reads each referenced entry (at most 32 reads for one change) and follows its parents. A change to a category or area entry that rows reference marks the index for the next `catchup` run (within a minute), which rewrites those rows; until then a renamed or moved category shows its old values. Many such changes run many full passes, at most one a minute.
- When an import finishes, the plugin only marks the index. The imported entries are picked up by the next `catchup` run (every minute).
- The `catchup` job runs every minute and reconciles only when the index is known to lag: nothing was ever reconciled (the first fill, one minute after install), a run was cut short, an import finished after the last complete check, or the newest published entry of a content type is missing from the index. Otherwise it does nothing and logs nothing.
- The hourly `maintain` job reconciles the index on every run: it lists the published entries of each configured content type, 200 at a time, and writes them. Rows it did not see in a complete listing are removed. A run has a time budget; when it is cut short it deletes nothing and the next run resumes where it stopped. The first run after install fills the index.

## Inventory

`GET /admin/inventory` and `GET /admin/inventory.csv` (owner and editor) back the tab; `GET /admin/alerts` and `POST /admin/alerts/{id}/delete` (owner) back the Alerts tab. `GET /admin/status` (owner and editor) reports `{indexed, last_reconciled, pass_running, schema_slugs, currency}`. The tab and the CSV address use the filters `q`, `status` and `market`.

## Limits

- The `payment` and `credit_statement` funcs have 1000 ms. A busy plugin cannot be retried from the plugin (the call never reaches it) and the timeouts do not cover the wait for a free instance; the section then shows the fallback line.
- The plugin asks for 512 memory pages. Index rows keep the card data of an entry (company, place, work mode, employment type, pay period) and the catchup cron rebuilds them after an upgrade.
- The cleanup covers 5 distinct form slugs.
- Responses: a digest mail holds at most 20 responses and at most 3 file links each; the job mints at most 50 links a run and mails at most 20 posters a run (it runs hourly); the dashboard lists 100 responses a view and the CSV 1000.
- The enquiries inbox shows 50 rows a page; its CSV holds at most 10000 rows and 700 KiB. The inbox and the CSV read submissions 100 at a time.
- 200 entries a page when reading entries, 50 rows a page on the Inventory tab, at most 1000 pages.
- Search text up to 100 characters; status and market filters up to 64.
- At most 2 search sections are filled on one page, 48 entries a page, pages 1 to 1000, search text of 100 characters, 10 filters with 50 options each, 200 area options and 200 auto options, filter paths of 3 levels at most. A nested value must fit the 256-byte facet limit to be indexed.
- The CSV holds at most 10000 rows and 700 KiB; a bigger result is refused with a message to narrow the filters.
- The Alerts tab shows 50 alerts a page. An alert mail shows 12 entries. A sign-up form is valid for 24 hours after the page was shown.
- 6 of 8 builder sources; one builder request returns at most 48 items, every item string stays under 2048 bytes and an item has 8 attrs. The `builder.data` hook has 500 ms.
- Sign-in links: 10 per visitor, 100 per network, 5 per address and day; 500 a day for the whole site when the host gives no visitor key. A claim code is mailed at most 3 times for one claim in 24 hours. An entry has at most 5 open claims and a contributor at most 3.
- The Claims and Contributors tabs show 50 rows a page; the Edits and Submissions tabs 20.
- A contributor may send 10 suggestions a day and an entry takes 10; 3 new entries a contributor and 50 for the site a day. A run payload is at most 4096 bytes.
- Reviews: 3 reviews a day for one address, 20 for one entry, 20 for one network and `reviews_per_visitor_day` (default 3) for one visitor; 300 a day for the whole site when the host gives no visitor key. Reports: 10 a day for one address and 10 for one visitor. A confirmed review text is 1 to 4000 characters; the block lists at most 50 reviews and the func output stays under 56 KiB (the host cap is 64 KiB), the rest is counted as `more`. The Reviews and Reports tabs show 50 rows a page.
- Posts: 20 a contributor and 300 for the site a day; the plugin queues at most 55 creates and 190 updates an hour, and a post holds at most 12,000 bytes. A post waits at most about 2.5 minutes for the run before it moves to Waiting for you.
- Credit plans: 10 credit checkouts a contributor a day, 100 credits a grant at most, 20 featured updates a five-minute run; the Credits and sales list shows 50 sales a page and its CSV holds at most 5000 rows and 700 KiB.
- Prices are read as whole units with up to two decimals, from 0 to under 10^12; anything else is stored as empty.

## Contract

The names this plugin shares with later parts are fixed in [CONTRACT.md](CONTRACT.md).

## Build

From the repository root: `scripts/build-plugin.sh plugins/listings`.

## License

Apache-2.0. The files under `assets/leaflet/` are Leaflet 1.9.4 (BSD-2-Clause) and Leaflet.markercluster 1.5.3 (MIT), each with its licence file.

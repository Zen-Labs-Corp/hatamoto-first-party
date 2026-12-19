# Jobs contract

Canonical names for the jobs kit, its site type and the listings additions it needs. Append only once merged; never rename or renumber. Listings names (`plugins/listings/CONTRACT.md`) are reused unchanged: sections `listing_search`, `listing_submit`, `placement_plans`, `contributor_dashboard`, `listing_alerts`; query key `t`; cookie `sid`; routes `/c/signin`, `/c/link`, `/c/submit`, `/checkout`, `/checkout/return`, `/stripe/webhook`; settings `stripe_secret_key`, `stripe_webhook_secret`, `owner_copy`, `enquiry_form`, `session_days`; table `lst_stripe_events`. Job words live in sections 1 to 5, in kit schema titles, form labels, section props and the theme, never in `plugins/listings`: the Name column of section 6 holds none, the job use goes in Notes.

The Owner column names the part that ships each item: `listings` (already shipped), `listings-submit`, `listings-packages`, `listings-responses`, `listings-fit`, `listings-jobs-release`, `jobs-kit`, `site-type-jobs`, `realty-theme-jobs`, or `none`.

## 1. Kit

| Name | Value | Owner | Notes |
|---|---|---|---|
| kit name | `jobs` | jobs-kit | title "Jobs"; `sdk` `^0.33` |
| requires | `kit.forms`, `plugin.page-sections` | jobs-kit | a Hatamoto 1.5.10 or later in practice (`.Forms` on kit pages, background kit apply, an email log that keeps no text of form mails); not `forms.file-links`: that is not a core feature; the file link is the listings permission `forms.files.link` (section 6) |
| plugin `listings` | `>=0.16.3 <1.0.0` | jobs-kit | 0.16.2 resolves the site origin, links posts to the employer and fills the search cards for job attributes; 0.16.3 holds risky posts before the credit, routes off-site jobs to the owner and shortens dashboard file links |
| plugin `form-alerts` | `^0.1` | jobs-kit | |
| plugin `subscriber-sync` | `^0.1` | jobs-kit | |
| plugin `share-buttons` | `^0.1` | jobs-kit | |
| theme `hinata` | `>=0.6.2 <1.0.0`, activate | realty-theme-jobs | the jobs variant ships with the theme; 0.6.2 carries the jobs fixes |
| content type `listing` | `/jobs/{slug}` | jobs-kit | section 2 |
| content type `company` | `/companies/{slug}` | jobs-kit | section 2 |
| switches | homepage `home`, comments off | jobs-kit | |
| site type `jobs` | copies each schema `.schema.properties` | site-type-jobs | |
| plugin settings | none | jobs-kit | a kit cannot set plugin settings |

## 2. Schemas

Sources: `kits/jobs/listing.schema.json` and `kits/jobs/company.schema.json`, one kit `schemas[]` entry each. They are top-level files because core refuses a kit package that holds a directory, so `scripts/check-kit.sh` step 1 allows them only in a kit named `jobs`. Rows follow `x-hm-order`. Only `x-schema-org-type` (root) and `x-schema-org-property` on flat fields are used; nested structured data is a listings addition (section 6).

### listing

Name "Jobs", title "Job", `url_pattern` `/jobs/{slug}`, `x-schema-org-type` `JobPosting`, required `status`, `employment_type`, `salary_min`, `salary_currency`, `salary_period`. There is no `price`: search sorts by date.

| Name | Type | Title | schema.org | Owner | Notes |
|---|---|---|---|---|---|
| `status` | string | Status | none | jobs-kit | enum `open`, `closed`, `filled`, default `open`; listings default attr |
| `featured` | boolean | Featured | none | jobs-kit | default false; listings default attr |
| `featured_until` | string | Featured until | none | jobs-kit | date |
| `valid_through` | string | Valid through | `validThrough` | jobs-kit | date |
| `company_name` | string | Company name | none | jobs-kit | at most 80 characters |
| `company` | array of string | Company | none | jobs-kit | single reference, `x-entity-schema` `company`, `x-multiple` false, at most 1 |
| `location` | string | Location | none | jobs-kit | at most 80 characters |
| `country` | string | Country | none | jobs-kit | two-letter ISO code |
| `workplace` | string | Workplace | none | jobs-kit | enum `on_site`, `hybrid`, `remote` |
| `remote_regions` | array of string | Remote regions | none | jobs-kit | at most 10 |
| `employment_type` | string | Employment type | `employmentType` | jobs-kit | enum `FULL_TIME`, `PART_TIME`, `CONTRACTOR`, `TEMPORARY`, `INTERN` (plain text values); required |
| `category` | string | Category | `occupationalCategory` | jobs-kit | enum `design`, `product`, `engineering`, `research`, `content`, `marketing` |
| `seniority` | string | Seniority | none | jobs-kit | enum `junior`, `mid`, `senior`, `lead` |
| `salary_min` | number | Salary minimum | none | jobs-kit | minimum 0; required |
| `salary_max` | number | Salary maximum | none | jobs-kit | minimum 0 |
| `salary_currency` | string | Salary currency | none | jobs-kit | at most 3 characters, default `GBP`; required |
| `salary_period` | string | Salary period | none | jobs-kit | enum `YEAR`, `MONTH`, `DAY`, `HOUR`; required |
| `apply_mode` | string | How to apply | none | jobs-kit | enum `on_site`, `link`, default `on_site` |
| `apply_url` | string | Apply link | none | jobs-kit | uri |
| `body` | string | Description | `description` | jobs-kit | `x-hm-field: richtext` |
| `benefits` | array of string | Benefits | `jobBenefits` | jobs-kit | `x-hm-field: lines`, at most 12 |
| `visa_sponsorship` | boolean | Visa sponsorship | none | jobs-kit | |

### company

Name "Companies", title "Company", `url_pattern` `/companies/{slug}`, `x-schema-org-type` `Organization`.

| Name | Type | Title | schema.org | Owner | Notes |
|---|---|---|---|---|---|
| `logo` | string | Logo | `logo` | jobs-kit | `x-hm-field: image`; owner only, images never pass the standing rule |
| `website` | string | Website | `url` | jobs-kit | uri |
| `about` | string | About | `description` | jobs-kit | `x-hm-field: textarea` |
| `size` | string | Size | none | jobs-kit | enum `s1_10`, `s11_50`, `s51_200`, `s201_1000`, `s1000_plus`; readable labels belong to the kit |
| `location` | string | Location | none | jobs-kit | at most 80 characters |

## 3. Forms

`kits/jobs/forms.json` is the source: an array of kit `forms[]` entries. Every form stores submissions, records no IP, sets no `notify_email`, has a `success_message`, and every field `name` equals its `id`. Never a field: date of birth, age, gender, nationality, photo, marital status, religion.

| Name | Fields | Limits | Owner | Notes |
|---|---|---|---|---|
| `listing-enquiry` | `name`, `email`, `phone`, `cv`, `profile_url`, `note`, `right_to_work`, `consent`, `kind` | 1 file x 10 MB (pdf, docx) of the 25 MB cap | jobs-kit | "Job application"; kept 180 days; `cv` required; `right_to_work` options `yes`, `sponsorship`, `unsure`; `consent` links `/candidate-privacy`; `kind` is a hidden static field with the value `application`, which gives the candidate reply job wording; the button says Send application; routed by the `listing-` prefix |
| `listing-report` | `job`, `path`, `reason`, `details`, `email` | none | jobs-kit | "Report a job"; kept 365 days; `job` is a visible required field (title or link), the fallback when the page script is off; `path` is hidden, filled from the `entry` param (needs the page script); `reason` options `misleading`, `scam`, `discriminatory`, `expired`, `other`; kind `report` from the slug |
| `contact` | `name`, `email`, `message`, `consent` | none | jobs-kit | kept 365 days; `consent` links `/privacy` |

## 4. Pages

| Name | Value | Owner | Notes |
|---|---|---|---|
| `home` | theme `search_hero`; `featured_entries`; `listing_search` with the category filter `f1` `options:"auto"` (the one live category list, with counts); two calls to action | jobs-kit | `search_hero` ships with realty-theme-jobs |
| `jobs` | `listing_search`: `fixed` `{status:["open"]}`, sort default `newest`, `q_attrs` `["company_name","location"]`, `q_fields` `["address","name","text"]` (title and summary), a content block with the headline first and a `featured_entries` block, filters `f1` category select `options:"auto"`, `f2` workplace select, `f3` employment_type select, `f4` seniority select | jobs-kit | closed and filled jobs are hidden by `fixed`, not by `archived_statuses` |
| `jobs` filters | `f5` kind `range_at_least` with `attr` `salary_min` and `attr_max` `salary_max`; `f6` kind `within_days`; `f3` (employment type) kind `multi` | listings-fit | kinds are section 6 additions |
| `remote-jobs` | headline block, then `listing_search` with `fixed` `{status:["open"], workplace:["remote"]}` and the same `q_fields` | jobs-kit | |
| `companies` | company archive | jobs-kit | |
| `post-a-job` | finished copy, `placement_plans` prop `kind` `credits`, then `listing_submit`; text props `step_form`, `step_preview`, `cost_note` and the credit labels | jobs-kit | |
| `post-a-job` credits | `placement_plans` prop `kind` `credits` | listings-packages | |
| `post-a-job` form | `listing_submit` props `fields[]`, `fixed` `{status:"open"}`, `days_attr` `valid_through`, `signin_path` `/employers` | listings-submit | listings-submit confirms the signed-out `contributor_dashboard` offers sign-in, else the kit needs a sign-in page |
| `post-done` | text | jobs-kit | |
| `employers` | a content block (pitch, how it works, pricing teaser), then `contributor_dashboard` mode `dashboard` | jobs-kit | |
| `employers` stages | prop `stages` `[{id:"new"},{id:"shortlisted"},{id:"interview"},{id:"declined"},{id:"hired"}]` with labels | listings-responses | stage ids are kit data |
| `pricing` | `placement_plans` kind `credits` | jobs-kit | |
| `job-alerts` | `listing_alerts` | jobs-kit | |
| `about` | text | jobs-kit | |
| `contact` | form `contact` | jobs-kit | |
| `report` | form `listing-report`, linked as `/report?entry=<path>` | jobs-kit | |
| `posting-terms` | text | jobs-kit | |
| `candidate-privacy` | 180 days, file links 7 days (dashboard 10 minutes), owner copy, email log (form mails no text, plugin mails 30/90 days), cookie `hmp_listings_sid` | jobs-kit | |
| `privacy` | text | jobs-kit | |
| `cookies` | names `hmp_listings_sid` (manifest name `sid`) | jobs-kit | |

The `listing_submit` `fields[]` list: `company_name`, `location`, `country`, `workplace`, `remote_regions` (multi), `employment_type`, `category`, `seniority`, `salary_min` (required), `salary_max`, `salary_currency`, `salary_period`, `apply_mode`, `apply_url`, `body`, `benefits`, `visa_sponsorship`.

## 5. Menus

| Name | Value | Owner | Notes |
|---|---|---|---|
| header | Jobs `/jobs`, Remote `/remote-jobs`, Companies `/companies`, Job alerts `/job-alerts`, Pricing `/pricing`, Employers `/employers`, Post a job `/post-a-job` | jobs-kit | 7 items |
| footer | About, Pricing, Employers, Contact, Report a job `/report`, Posting terms, Candidate privacy, Privacy, Cookies | jobs-kit | 9 items |

## 6. Listings additions

Neutral names appended to `listings`; a later part copies these rows into a new section 24 or later of `plugins/listings/CONTRACT.md`. The Name column never holds a job word; the job use goes in Notes. Budgets after these rows: sections 8 of 8, query keys 16 of 16, cookies 1 of 8, routes 61 of 64 (5 new). No new section, query key or cookie is claimed.

| Name | Value | Owner | Notes |
|---|---|---|---|
| `listing_submit` prop `fields` | `[{attr, kind, label, required, options?, max?}]`, kinds `text textarea select multi number date url bool` | listings-submit | the form of the post page |
| `listing_submit` prop `fixed` | attr to value, set on every new entry | listings-submit | `status` `open` |
| `listing_submit` prop `days_attr` | date attr set to today plus the plan days | listings-submit | `valid_through` |
| setting `submit_hold` | enum `none first all`, default `first`; holds submitted entries for owner review (not the customer review settings) | listings-submit | `none` publishes on its own, `first` holds a contributor's first entry, `all` holds every entry |
| run `publish_entries` | cron-started (cron `publish`, every 1m), no inputs; `standing_approval` `{fields:[status, valid_through, featured, featured_until], schemas:[listing], max_per_hour:200, read_store:true, create:{schemas:[listing], max_per_hour:60, link_fields:[apply_url]}}` | listings-submit | `link_fields` lets a link-mode post publish on its own: core refuses auto-create of an entry with a URL unless the field is listed, and it only accepts a plain `type`/`format`/`title`/`description` definition, so `apply_url` carries no `x-hm-group`; expiry covers only entries the run created, so a batch holding an owner-authored entry waits for review as a whole: listings-submit confirms this with a host test |
| cron `publish` | every 1m; stages creates and expiry (status `closed` at `days_attr`) | listings-submit | |
| `POST /c/entry/{id}/{action}` | `close`, `renew` (one credit) | listings-submit | |
| table `lst_entry_expiry` (migration `106_entry_expiry.sql`) | entry id, ends_at | listings-submit | ownership stays in approved claims of method `submission`: the contributor dashboard and manager checks read claims, so this table holds only expiry data and no contributor id |
| `placement_plans` prop `kind` value `credits` | plans that sell entry credits | listings-packages | |
| table `lst_credits` (migration `107_credits.sql`) | ledger: contributor, delta, reason, placement or plan ref | listings-packages | |
| Stripe metadata `credit_id` | set on a credits Checkout Session beside the shipped `placement_id` | listings-packages | |
| setting `free_first_entry` | bool, default off | listings-packages | |
| setting `stripe_tax` / `stripe_invoices` | bool, default off; `automatic_tax` / `invoice_creation` | listings-packages | |
| `contributor_dashboard` prop `stages` | `[{id, label}]`, at most 8, ids `[a-z][a-z0-9_]{0,31}`, first is initial | listings-responses | |
| table `lst_responses` (migration `108_responses.sql`) | enquiry id, entry id, stage, note; gone when the core submission is purged | listings-responses | |
| permission `forms.files.link` | `forms.file_link {submission_id, field, ttl_s: 604800}` returns `{url, expires_at}`; needs `forms.read`, present; existing installs re-grant | listings-responses | the CV link, each link valid 7 days; a signed-in click in the dashboard makes a fresh one, and a dashboard click makes a 10-minute link; the kit lists it in the review screen and the README says to tick it; core code floors the sdk at 0.32 while its docs say 0.34, listings is `^0.33`, so listings-responses checks the floor against the core pin |
| setting `response_digest_default` | enum `instant daily`, default `instant` | listings-responses | |
| `POST /c/responses/{id}/{action}` | `stage`, `note`, `decline`, `link` (re-mint) | listings-responses | one route instead of several |
| `GET /c/responses.csv` | session-checked | listings-responses | |
| `GET /out/{entry}` | counted 302 to the entry's link attr, `utm_source` added | listings-responses | `apply_url` |
| filter kind `within_days` | entries published in the last N days | listings-fit | |
| filter kind `range_at_least` | a min/max attr pair whose range reaches the value; props `attr` (min) and `attr_max` | listings-fit | |
| filter kind `multi` | any of several values, sent as one comma list in the query key, at most 8 values | listings-fit | the host keeps only the first value of a repeated key, so the list is one value |
| structured data: amount range | min/max/currency/period attrs become `MonetaryAmount` | listings-fit | |
| structured data: entry name as title | copies `name` to `title` for root types that take `title` | listings-fit | |
| structured data: organization from a name attr or a ref | the `company_name` attr, or the `company` ref, becomes an `Organization` under `hiringOrganization` | listings-fit | job use |
| structured data: remote regions and direct apply | remote region values become `applicantLocationRequirements`; an `apply_mode` of `on_site` gives `directApply` | listings-fit | |
| structured data: no `offers` | enrich adds no `offers` to root types that take none | listings-fit | |
| structured data: place and remote | location attrs become `Place`; a remote value gives `jobLocationType` `TELECOMMUTE` | listings-fit | |
| `GET /feed` | open entries feed, from the signed search token `s` of a search section | listings-fit | |
| manifest version and re-approval | sdk range only as core accepts at load; run and permission changes need owner re-approval | listings-jobs-release | |
| Stripe events | the shipped 4 only; no `charge.refunded` (refunds stay owner-initiated) | none | |
| shipped key `t` | alerts manage view | listings | already shipped, reused |
| shipped `sid` | the contributor session | listings | already shipped, reused |
| route `/c/signin`, `/c/link`, `/c/submit` | contributor sign-in, link, submit | listings | already shipped, reused |
| route `/checkout`, `/checkout/return`, `/stripe/webhook` | Stripe checkout and its webhook | listings | already shipped, reused |
| setting `stripe_secret_key`, `stripe_webhook_secret`, `owner_copy`, `session_days` | as shipped | listings | already shipped, reused |
| setting `enquiry_form` | default `listing-enquiry` | listings | already shipped, reused |
| routing prefix `listing-` | kind `report` for `listing-report` | listings | already shipped, reused |
| table `lst_stripe_events` | processed Stripe event ids | listings | already shipped, reused |
